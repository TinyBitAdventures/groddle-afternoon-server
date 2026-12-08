package main

// Feeling Called Love between players (Amorous Philtre, the Rug's Munch). Glitch:
//
//   - catalog_buffs.js 709-738 feeling_called_love: "a contagious 10% mood boost", 60 s; on_apply adds
//     10% of max mood and announces the amorous_philtre_heart indicator to the location
//     (players/inc_announcements.js announce_add_indicator 618-642: everyone on the street sees it), and
//     turns on player collisions, noting feeling_called_love_last_time = now; on_remove takes the heart
//     away.
//   - players/player.js 3168-3172 onPlayerCollision: a player with the buff who bumps one without it
//     passes it on (buffs_transfer_love).
//   - players/inc_buffs.js 645-657 buffs_transfer_love: only when the giver's last time is more than
//     2 s ago, and the receiver has none or theirs is more than 45 s ago; the receiver gets the buff
//     (its on_apply: +10% mood, the heart) with the giver's remaining time, the giver loses it, and both
//     last times become now.
//
// Here the server owns who has it online and decides the touches from the places it already has
// (each player's own moves), so a page never names whom it touched. A page tells its own buff (the
// quaff and the munch are the page's, as every buff): love_set on each connect (ms 0 for none; it also
// says the page knows these frames, so an older page is never given love it cannot show) and on each
// apply or early end.
//
// Client to server:
//
//	{"t":"love_set","ms":60000,"fresh":true}   the buff now, ms left (0 none); fresh: a new quaff or munch
//
// Server to client:
//
//	{"t":"love_got","from":7,"name":"Ada","ms":41000}   to the receiver: apply the buff with ms left (+10% mood)
//	{"t":"love_gave","to":9,"name":"Bo"}                 to the giver: the buff went (to 0: a page resending a love it gave)
//	{"t":"love","id":7,"on":true,"ms":41000}             to the rest of the street: player 7's heart shows (on false: goes)
//	{"t":"love_state","street":"G…","hearts":[{"id":7,"ms":41000}]}   to a player joining a street where someone has it
//
// Ours: love never passes between two players where either blocks the other (buddies.go
// blockedBetween, as following, gifts and trades); a touch is the Game of Crowns tag box (game-of-crowns.js CROWNS_TAG_DISTANCE 46 across plus
// the 12 px a move can lag, CROWNS_TAG_REACH_Y 70 up or down), checked every 100 ms while anyone has
// it; a fresh love_set at most once in 2 s; a page that resends (fresh false) a love the server saw
// it give away within the last minute is told love_gave again instead.

import (
	"encoding/json"
	"math"
	"time"
)

const (
	loveLife      = 60 * time.Second // catalog_buffs.js 712 duration
	loveGiveAfter = 2 * time.Second  // inc_buffs.js 647: the giver's last time over 2 s ago
	loveGetAfter  = 45 * time.Second // inc_buffs.js 648: the receiver's over 45 s ago
	loveTick      = 100 * time.Millisecond
	loveTouchX    = 46.0 + 12.0 // ours: the crowns tag box and a move's lag
	loveTouchY    = 70.0
	loveSetEvery  = 2 * time.Second // ours
	loveForget    = time.Hour       // last times older than this are dropped (both rules are long past)
)

func init() { modules = append(modules, newLove) }

type love struct {
	h      *Hub
	until  map[int64]time.Time // character -> when their buff ends (online, this server's word)
	last   map[int64]time.Time // character -> feeling_called_love_last_time
	gave   map[int64]time.Time // character -> when their love last went to someone
	ready  map[int64]bool      // sockets whose page knows love frames (sent love_set since connecting)
	setAt  map[int64]time.Time // character -> the last fresh love_set
	ticker func() bool
}

func newLove(h *Hub) Module {
	return &love{h: h, until: map[int64]time.Time{}, last: map[int64]time.Time{}, gave: map[int64]time.Time{},
		ready: map[int64]bool{}, setAt: map[int64]time.Time{}}
}

func (m *love) Register(r *Registry) {
	r.Handle("love_set", m.set)
	r.OnJoin(m.joined)
	r.OnLeave(func(cl *Client, street string) {
		if m.has(cl.ID()) {
			m.h.BroadcastStreetLocked(street, map[string]any{"t": "love", "id": cl.ID(), "on": false}, cl.ID())
		}
	})
	r.OnDisconnect(func(cl *Client) {
		delete(m.until, cl.ID())
		delete(m.ready, cl.ID())
	})
}

// has: the character has the buff now (an ended one is forgotten).
func (m *love) has(id int64) bool {
	end, ok := m.until[id]
	if !ok {
		return false
	}
	if !m.h.Now().Before(end) {
		delete(m.until, id)
		return false
	}
	return true
}

func (m *love) left(id int64) int64 {
	return max(0, m.until[id].Sub(m.h.Now()).Milliseconds())
}

func (m *love) set(cl *Client, frame json.RawMessage) {
	var msg struct {
		Ms    float64 `json:"ms"`
		Fresh bool    `json:"fresh"`
	}
	if json.Unmarshal(frame, &msg) != nil || math.IsNaN(msg.Ms) || math.IsInf(msg.Ms, 0) {
		return
	}
	id, now := cl.ID(), m.h.Now()
	m.ready[id] = true
	had := m.has(id)
	ms := time.Duration(math.Min(math.Max(msg.Ms, 0), float64(loveLife.Milliseconds()))) * time.Millisecond
	if ms <= 0 {
		if had {
			delete(m.until, id)
			m.tellStreet(cl, false)
		}
		return
	}
	if msg.Fresh {
		if at, ok := m.setAt[id]; ok && now.Sub(at) < loveSetEvery {
			return
		}
		m.setAt[id] = now
		// on_apply: collisions on, feeling_called_love_last_time = now (no pass for 2 s).
		m.last[id] = now
	} else if !had {
		// A page coming back (a reconnect) with a love this server saw it give away: it went.
		if g, ok := m.gave[id]; ok && now.Sub(g) < loveLife {
			m.h.SendLocked(cl, map[string]any{"t": "love_gave", "to": 0, "name": ""})
			return
		}
	}
	m.until[id] = now.Add(ms)
	if !had || msg.Fresh {
		m.tellStreet(cl, true)
	}
	m.arm()
}

// tellStreet shows or takes away cl's heart for the others on cl's street.
func (m *love) tellStreet(cl *Client, on bool) {
	if cl.Street() == "" {
		return
	}
	out := map[string]any{"t": "love", "id": cl.ID(), "on": on}
	if on {
		out["ms"] = m.left(cl.ID())
	}
	m.h.BroadcastStreetLocked(cl.Street(), out, cl.ID())
}

// joined: the hearts already on the street, to the one arriving; theirs, to the rest.
func (m *love) joined(cl *Client) {
	street := cl.Street()
	var hearts []map[string]any
	for _, o := range m.h.StreetLocked(street) {
		if o.ID() != cl.ID() && m.has(o.ID()) {
			hearts = append(hearts, map[string]any{"id": o.ID(), "ms": m.left(o.ID())})
		}
	}
	if len(hearts) > 0 {
		m.h.SendLocked(cl, map[string]any{"t": "love_state", "street": street, "hearts": hearts})
	}
	if m.has(cl.ID()) {
		m.tellStreet(cl, true)
	}
}

// arm runs the touch check while anyone has the buff.
func (m *love) arm() {
	if m.ticker != nil {
		return
	}
	m.ticker = m.h.After(loveTick, func() {
		m.ticker = nil
		m.tick()
	})
}

func (m *love) tick() {
	now := m.h.Now()
	for id, end := range m.until {
		if !now.Before(end) {
			delete(m.until, id)
			if cl := m.h.ClientLocked(id); cl != nil {
				m.tellStreet(cl, false)
			}
		}
	}
	for id, t := range m.last {
		if now.Sub(t) > loveForget {
			delete(m.last, id)
		}
	}
	for id, t := range m.gave {
		if now.Sub(t) > loveLife {
			delete(m.gave, id)
		}
	}
	for id, t := range m.setAt {
		if now.Sub(t) > loveSetEvery {
			delete(m.setAt, id)
		}
	}
	givers := make([]int64, 0, len(m.until))
	for id := range m.until {
		givers = append(givers, id)
	}
	for _, id := range givers {
		if !m.has(id) {
			continue // given away this tick
		}
		if t, ok := m.last[id]; ok && now.Sub(t) <= loveGiveAfter {
			continue
		}
		if a := m.h.ClientLocked(id); a != nil && a.Street() != "" {
			if b := m.touched(a, now); b != nil {
				m.transfer(a, b, now)
			}
		}
	}
	if len(m.until) > 0 {
		m.arm()
	}
}

// touched is the nearest player a's avatar touches who may take the buff (onPlayerCollision).
func (m *love) touched(a *Client, now time.Time) *Client {
	ax, ay := a.Pos()
	var best *Client
	bestD := math.Inf(1)
	for _, b := range m.h.StreetLocked(a.Street()) {
		if b.ID() == a.ID() || !m.ready[b.ID()] || m.has(b.ID()) {
			continue
		}
		// Either one blocks the other (buddies.go blockedBetween, as follows, gifts and trades): no touch.
		if blockedBetween(m.h, a.ID(), b.ID()) {
			continue
		}
		if t, ok := m.last[b.ID()]; ok && now.Sub(t) <= loveGetAfter {
			continue
		}
		bx, by := b.Pos()
		dx, dy := math.Abs(bx-ax), math.Abs(by-ay)
		if dx <= loveTouchX && dy <= loveTouchY && dx+dy < bestD {
			best, bestD = b, dx+dy
		}
	}
	return best
}

// transfer is buffs_transfer_love: b takes a's remaining time, a loses it, both last times are now.
func (m *love) transfer(a, b *Client, now time.Time) {
	ms := m.left(a.ID())
	delete(m.until, a.ID())
	m.until[b.ID()] = now.Add(time.Duration(ms) * time.Millisecond)
	m.last[a.ID()] = now
	m.last[b.ID()] = now
	m.gave[a.ID()] = now
	delete(m.gave, b.ID())
	m.h.SendLocked(a, map[string]any{"t": "love_gave", "to": b.ID(), "name": b.Name()})
	m.h.SendLocked(b, map[string]any{"t": "love_got", "from": a.ID(), "name": a.Name(), "ms": ms})
	m.h.BroadcastStreetLocked(a.Street(), map[string]any{"t": "love", "id": a.ID(), "on": false}, a.ID())
	m.h.BroadcastStreetLocked(b.Street(), map[string]any{"t": "love", "id": b.ID(), "on": true, "ms": ms}, b.ID())
}

package main

// True Colors between players (ours, #1714, idea I725; the game's js/brillah-color.js): a Rainbo Sno Cone
// shows its eater in full color for ten minutes on Brillah's grey streets, and everyone on the street
// sees them so. The buff is the page's, as every buff: this only keeps how long it lasts, never past the
// ten minutes, and tells the street. A page that lies about it changes how its own Glitch is drawn and
// nothing else.
//
// Client to server:
//
//	{"t":"colors_set","ms":600000}   the time left now (0 none): on a cone, on a connect while it lasts, when it ends early
//
// Server to client:
//
//	{"t":"colors","id":7,"ms":600000}   player 7's colors show for that long (0: no more), to the rest of the street
//	{"t":"colors_state","street":"G…","players":[{"id":7,"ms":41000}]}   to a player joining a street where someone's do

import (
	"encoding/json"
	"math"
	"time"
)

const (
	colorsLife  = 10 * time.Minute // COLORS_MS
	colorsEvery = 2 * time.Second  // a socket is heard at most three times, then once in this long
	colorsBurst = 3
)

func init() { modules = append(modules, newColors) }

type colors struct {
	h     *Hub
	until map[int64]time.Time // character -> when their colors end (online)
	rate  map[int64]*bucket
}

func newColors(h *Hub) Module {
	return &colors{h: h, until: map[int64]time.Time{}, rate: map[int64]*bucket{}}
}

func (m *colors) Register(r *Registry) {
	r.Handle("colors_set", m.set)
	r.OnJoin(m.joined)
	r.OnDisconnect(func(cl *Client) {
		delete(m.until, cl.ID())
		delete(m.rate, cl.ID())
	})
}

// left is the ms the character's colors still show (0 none; an ended one is forgotten).
func (m *colors) left(id int64) int64 {
	end, ok := m.until[id]
	if !ok {
		return 0
	}
	ms := end.Sub(m.h.Now()).Milliseconds()
	if ms <= 0 {
		delete(m.until, id)
		return 0
	}
	return ms
}

func (m *colors) set(cl *Client, frame json.RawMessage) {
	var msg struct {
		Ms float64 `json:"ms"`
	}
	if json.Unmarshal(frame, &msg) != nil || math.IsNaN(msg.Ms) || math.IsInf(msg.Ms, 0) {
		return
	}
	id := cl.ID()
	ms := int64(math.Min(math.Max(msg.Ms, 0), float64(colorsLife.Milliseconds())))
	if ms == 0 && m.left(id) == 0 {
		return
	}
	if m.rate[id] == nil {
		m.rate[id] = &bucket{}
	}
	if !m.rate[id].take(m.h.Now(), colorsBurst, colorsEvery) {
		return
	}
	if ms == 0 {
		delete(m.until, id)
	} else {
		m.until[id] = m.h.Now().Add(time.Duration(ms) * time.Millisecond)
	}
	m.tell(cl, ms)
}

// tell says cl's colors to the rest of cl's street.
func (m *colors) tell(cl *Client, ms int64) {
	if cl.Street() != "" {
		m.h.BroadcastStreetLocked(cl.Street(), map[string]any{"t": "colors", "id": cl.ID(), "ms": ms}, cl.ID())
	}
}

// joined: the colors already on the street, to the one arriving; theirs, to the rest.
func (m *colors) joined(cl *Client) {
	var players []map[string]any
	for _, o := range m.h.StreetLocked(cl.Street()) {
		if ms := m.left(o.ID()); ms > 0 && o.ID() != cl.ID() {
			players = append(players, map[string]any{"id": o.ID(), "ms": ms})
		}
	}
	if len(players) > 0 {
		m.h.SendLocked(cl, map[string]any{"t": "colors_state", "street": cl.Street(), "players": players})
	}
	if ms := m.left(cl.ID()); ms > 0 {
		m.tell(cl, ms)
	}
}

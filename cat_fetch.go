package main

// Fetch with the giant cat in the Giant Living Room (I1393, a player's idea; Austin 2026-12-31; the game's
// js/cat-fetch.js and features/cat-fetch-feature.js). Ours: in Glitch the cat and the tennis ball were scenery.
//
// The street shares one ball and one cat. Somebody picks the ball up and carries it over their head to the
// sofa, hands it over, and the cat bats it across the room, farther each time. After catFetchThrows throws the
// next ball handed over is kept: the cat naps on it, and it rolls out again after catFetchNap.
//
// Nothing ticks: a state holds until the one timer that ends it (the cat's answer, the end of the nap, a ball
// held or left away from home too long). Each page draws the flight and the cat's pose from the state and the
// server's clock, so a player who arrives in the middle sees what everyone sees. It lives in memory: a restart
// puts the ball back at home and the cat to sleep.
//
// The server checks the street, who holds the ball and where they last stood (along the street, and up by the
// cat to hand it over). It does not know the floor, so a page finds where a dropped ball comes to rest. A
// request that no longer fits (somebody else was first) gets the state again and no message. Mood and the badge
// are the game's own, as every reward of this size is; "round" says who threw in the round that ended in a nap.
//
// Client to server:
//
//	{"t":"fetch_pick"}   {"t":"fetch_drop"}   {"t":"fetch_give"}   {"t":"fetch_sync"}
//
// Server to client (a page from before the cat ignores it):
//
//	{"t":"fetch_state","street":"G…","what":"join"|"pick"|"drop"|"give"|"throw"|"nap"|"roll"|"home","by":7,"name":"…",
//	 "mode":"free"|"held"|"give"|"nap","k":""|"drop"|"throw"|"roll","x0","y0","x1","y1","t0","ms","throws":2,"round":[7,9],"now":…}

import (
	"encoding/json"
	"math"
	"math/rand"
	"slices"
	"time"
)

const (
	catFetchStreetKey = "A9S04AB15F3H53" // the Giant Living Room, without its first letter (G or L)

	// The game's js/cat-fetch.js has the same numbers (tests/cat-fetch-i1393.test.js reads them here).
	catFetchThrows = 3
	catFetchReach  = 260.0  // how near the ball along the street a pick up may come from
	catFetchCatX   = 1290.0 // where the cat takes the ball
	catFetchCatY   = 617.0
	catFetchNear   = 330.0 // how near the cat to hand it over, and how high up (the table, the sofa)
	catFetchUpY    = 790.0
	catFetchHomeX  = 2206.0
	catFetchFloorY = 925.0
	catFetchHead   = 160.0 // the ball's height over its carrier's feet
	catFetchMinX   = 60.0
	catFetchMaxX   = 5940.0

	catFetchAnswer = 2360 * time.Millisecond // look, wiggle, wind up
	catFetchNap    = 3 * time.Minute
	catFetchHold   = 3 * time.Minute // one player may carry it this long
	catFetchAway   = 5 * time.Minute // a ball nobody touches rolls home
	catFetchEvery  = 200 * time.Millisecond
	catFetchDropMs = 380
)

// catFetchSpots are where each throw of a round lands: between the two, farther each time.
var catFetchSpots = [catFetchThrows][2]float64{{2250, 2450}, {2900, 3500}, {3600, 4250}}

// catFetchRoll is where the ball stops when it rolls out after a nap.
var catFetchRoll = [2]float64{2120, 2300}

type catFetchState struct {
	mode, kind     string
	by             int64
	name           string
	x0, y0, x1, y1 float64
	t0             time.Time
	ms             int64
	throws         int
	round          []int64
	stop           func() bool
	serial         int // a timer that fires after its state is gone does nothing
}

type catFetch struct {
	h    *Hub
	s    map[string]*catFetchState
	at   map[int64]time.Time
	rand func() float64
}

func init() { modules = append(modules, newCatFetch) }

func newCatFetch(h *Hub) Module {
	return &catFetch{h: h, s: map[string]*catFetchState{}, at: map[int64]time.Time{}, rand: rand.Float64}
}

func (m *catFetch) Register(r *Registry) {
	r.Handle("fetch_pick", func(cl *Client, _ json.RawMessage) { m.act(cl, m.pick) })
	r.Handle("fetch_drop", func(cl *Client, _ json.RawMessage) { m.act(cl, m.drop) })
	r.Handle("fetch_give", func(cl *Client, _ json.RawMessage) { m.act(cl, m.give) })
	r.Handle("fetch_sync", func(cl *Client, _ json.RawMessage) { m.act(cl, func(*Client, *catFetchState) bool { return false }) })
	r.OnJoin(func(cl *Client) {
		if s := m.state(cl.Street()); s != nil {
			m.send(cl, s)
		}
	})
	r.OnLeave(m.left)
	r.OnDisconnect(func(cl *Client) { delete(m.at, cl.ID()) })
}

// state is the street's ball and cat; nil off the Giant Living Room.
func (m *catFetch) state(street string) *catFetchState {
	if len(street) < 2 || street[1:] != catFetchStreetKey || (street[0] != 'G' && street[0] != 'L') {
		return nil
	}
	s := m.s[street]
	if s == nil {
		s = &catFetchState{}
		s.home()
		m.s[street] = s
	}
	return s
}

// home puts the ball back where it lies and the cat to sleep; the round starts over.
func (s *catFetchState) home() {
	s.mode, s.kind, s.by, s.name = "free", "", 0, ""
	s.x0, s.y0, s.x1, s.y1 = catFetchHomeX, catFetchFloorY, catFetchHomeX, catFetchFloorY
	s.t0, s.ms, s.throws, s.round = time.Time{}, 0, 0, nil
}

func (m *catFetch) frame(street, what string, s *catFetchState) map[string]any {
	round := s.round
	if round == nil {
		round = []int64{}
	}
	t0 := int64(0)
	if !s.t0.IsZero() {
		t0 = s.t0.UnixMilli()
	}
	return map[string]any{"t": "fetch_state", "street": street, "what": what, "by": s.by, "name": s.name, "mode": s.mode, "k": s.kind,
		"x0": math.Round(s.x0), "y0": math.Round(s.y0), "x1": math.Round(s.x1), "y1": math.Round(s.y1), "t0": t0, "ms": s.ms,
		"throws": s.throws, "round": round, "now": m.h.Now().UnixMilli()}
}

func (m *catFetch) send(cl *Client, s *catFetchState) {
	m.h.SendLocked(cl, m.frame(cl.Street(), "join", s))
}

func (m *catFetch) tell(street, what string, s *catFetchState) {
	m.h.BroadcastStreetLocked(street, m.frame(street, what, s), 0)
}

// arm replaces the street's one timer: fn runs after d unless the state moved on before.
func (m *catFetch) arm(s *catFetchState, d time.Duration, fn func()) {
	if s.stop != nil {
		s.stop()
		s.stop = nil
	}
	s.serial++
	if fn == nil {
		return
	}
	n := s.serial
	s.stop = m.h.After(d, func() {
		if s.serial == n {
			s.stop = nil
			fn()
		}
	})
}

// act runs one request; one that does not fit is answered with the state as it is.
func (m *catFetch) act(cl *Client, fn func(*Client, *catFetchState) bool) {
	s := m.state(cl.Street())
	if s == nil {
		return
	}
	now := m.h.Now()
	if at, ok := m.at[cl.ID()]; ok && now.Sub(at) < catFetchEvery {
		return
	}
	m.at[cl.ID()] = now
	if !fn(cl, s) {
		m.send(cl, s)
	}
}

// ballX is where a free ball is now (the game's flight, js/cat-fetch.js flightX).
func (s *catFetchState) ballX(now time.Time) float64 {
	if s.ms <= 0 {
		return s.x1
	}
	t := math.Min(1, math.Max(0, float64(now.Sub(s.t0).Milliseconds())/float64(s.ms)))
	return s.x0 + (s.x1-s.x0)*(1-math.Pow(1-t, 1.7))
}

func (m *catFetch) pick(cl *Client, s *catFetchState) bool {
	px, _ := cl.Pos()
	if s.mode != "free" || math.Abs(px-s.ballX(m.h.Now())) > catFetchReach {
		return false
	}
	street, id := cl.Street(), cl.ID()
	s.mode, s.kind, s.by, s.name, s.t0, s.ms = "held", "", id, cl.Name(), m.h.Now(), 0
	m.arm(s, catFetchHold, func() { m.goHome(street, s) })
	m.tell(street, "pick", s)
	return true
}

// goHome ends a round that was left: by says who still held the ball.
func (m *catFetch) goHome(street string, s *catFetchState) {
	by, name := s.by, s.name
	if s.mode != "held" {
		by, name = 0, ""
	}
	s.home()
	m.arm(s, 0, nil)
	msg := m.frame(street, "home", s)
	msg["by"], msg["name"] = by, name
	m.h.BroadcastStreetLocked(street, msg, 0)
}

// away starts the clock on a ball that lies away from home.
func (m *catFetch) away(street string, s *catFetchState) {
	m.arm(s, catFetchAway, func() { m.goHome(street, s) })
}

func (m *catFetch) drop(cl *Client, s *catFetchState) bool {
	if s.mode != "held" || s.by != cl.ID() {
		return false
	}
	px, py := cl.Pos()
	x := math.Min(catFetchMaxX, math.Max(catFetchMinX, px))
	s.mode, s.kind, s.x0, s.y0, s.x1, s.y1, s.t0, s.ms = "free", "drop", x, py-catFetchHead, x, py, m.h.Now(), catFetchDropMs
	m.away(cl.Street(), s)
	m.tell(cl.Street(), "drop", s)
	s.by, s.name = 0, ""
	return true
}

func (m *catFetch) give(cl *Client, s *catFetchState) bool {
	if s.mode != "held" || s.by != cl.ID() {
		return false
	}
	now := m.h.Now()
	if !cl.NearRecentPos(now, 2*time.Second, func(px, py float64) bool {
		return math.Abs(px-catFetchCatX) <= catFetchNear && py <= catFetchUpY
	}) {
		return false
	}
	px, py := cl.Pos()
	street := cl.Street()
	s.mode, s.kind, s.x0, s.y0, s.x1, s.y1, s.t0, s.ms = "give", "", px, py-catFetchHead, catFetchCatX, catFetchCatY, now, catFetchAnswer.Milliseconds()
	m.arm(s, catFetchAnswer, func() { m.answer(street, s) })
	m.tell(street, "give", s)
	return true
}

// answer is the cat's: it throws the ball, or keeps it once it has thrown enough.
func (m *catFetch) answer(street string, s *catFetchState) {
	now := m.h.Now()
	s.x0, s.y0, s.t0 = catFetchCatX, catFetchCatY, now
	if s.by != 0 && !slices.Contains(s.round, s.by) {
		s.round = append(s.round, s.by)
	}
	if s.throws >= catFetchThrows {
		s.mode, s.kind, s.ms = "nap", "", catFetchNap.Milliseconds()
		m.arm(s, catFetchNap, func() { m.roll(street, s) })
		m.tell(street, "nap", s)
		return
	}
	spot := catFetchSpots[s.throws]
	s.throws++
	s.mode, s.kind = "free", "throw"
	s.fly(spot, m.rand())
	m.away(street, s)
	m.tell(street, "throw", s)
	s.by, s.name = 0, ""
}

// fly sets a flight from the cat to somewhere between the spot's two ends, longer the farther it goes.
func (s *catFetchState) fly(spot [2]float64, r float64) {
	s.x1, s.y1 = math.Round(spot[0]+(spot[1]-spot[0])*r), catFetchFloorY
	s.ms = int64(1500 + math.Abs(s.x1-s.x0)*0.5)
}

// roll ends the nap: the ball rolls out from under the cat, and a new round starts.
func (m *catFetch) roll(street string, s *catFetchState) {
	s.home()
	s.kind, s.x0, s.y0, s.t0 = "roll", catFetchCatX, catFetchCatY, m.h.Now()
	s.fly(catFetchRoll, m.rand())
	m.arm(s, 0, nil)
	m.tell(street, "roll", s)
}

// left: whoever goes with the ball leaves it behind, and it rolls home.
func (m *catFetch) left(cl *Client, street string) {
	if s := m.s[street]; s != nil && s.mode == "held" && s.by == cl.ID() {
		m.goHome(street, s)
	}
}

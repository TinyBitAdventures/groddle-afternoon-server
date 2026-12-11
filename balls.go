package main

// The Ball (lane ball1206, 2026-12-06): one ball a street shares, Glitch's on Plexus and ours on
// Nandu Pitha.
//
// In Glitch the Ball was a location item (items/ball.js; Plexus LHVDIELDQQ7228K.xml items objrefs,
// IHVOUEH1GT72GUM): one stack on the street, moved by the server and drawn by every client where the
// location events put it (glitch-client LocationItemstackView changeHandler -> animateXY, "location_events
// get sent every 300 ms"). Footage 31RQQ2jCgm0 0:18-0:23 shows a player arriving on Plexus to find it
// already flying. Its one verb, hit, called the native apiHitTheBall(200, 10, 0.5), whose code is lost:
// the flight is the game's reading (js/small-items.js planBallHit, #737 by the street's gravity).
// The "Ball" on Nandu Pitha in the archive is a player; the ball there is ours (Austin 2026-12-06).
//
// Kept cheap: a hit is an event and the server keeps x only. Each street has one flight, {x0, x1, t0,
// ms, dir}; where the ball is at any moment follows from it on the server's clock with the game's
// easing (ballLegX, 1 - (1 - t)^2), so nothing ticks. When a flight is over the server settles it to a
// rest at x1 the next time it looks (a kick or an arrival). Each page finds the floor and draws the
// arc itself (its own street gravity gives the height). The layout (data/balls.json, written by the
// game's tools/build-realtime-balls.mjs from js/small-items.js): each street's home, the x the ball
// may rest between (the ends less the game's BALL_END_CLEAR, so a player can always get behind it),
// and one hit's distance and ms under that street's gravity.
//
// A kick is checked against the street the kicker stands on and their last position (within reach of
// where the ball is now, along the street; the server does not know the floor), at most one each
// ballKickEvery a player. The game sends the way it goes (dir: away from the kicker, or the way they
// face when they stand on the ball, js/small-items.js ballKickDir); a kick with no dir goes away from
// the kicker's last position. A kick while it flies starts from where it is (the source's verb had no
// conditions). Where the balls rest lives in memory: a restart puts each back at its home.
//
// Client to server:
//
//	{"t":"ball_kick","dir":1}                              1 right, -1 left
//
// Server to client:
//
//	{"t":"ball_state","street":"G…","x0":5200,"x1":5200,"t0":0,"ms":0,"dir":1,"now":…}   after each join on a Ball street
//	{"t":"ball_kicked","street":"G…","x0":5200,"x1":5890,"t0":…,"ms":2300,"dir":1,"by":7,"now":…}  to everyone there, the kicker too
//	{"t":"error","code":"ball_far","message":"…"}          the kicker is out of reach of the ball

import (
	_ "embed"
	"encoding/json"
	"log"
	"math"
	"time"
)

//go:embed data/balls.json
var ballsJSON []byte

const ballKickEvery = 250 * time.Millisecond

// ballSpec is one Ball street as data/balls.json lays it out (screen x).
type ballSpec struct {
	Label    string  `json:"label"`
	Origin   string  `json:"origin"`
	Home     float64 `json:"home"`
	Min      float64 `json:"min"`
	Max      float64 `json:"max"`
	Distance float64 `json:"distance"`
	Ms       int64   `json:"ms"`
}

type ballLayout struct {
	Reach   float64             `json:"reach"`
	Body    float64             `json:"body"`
	Streets map[string]ballSpec `json:"streets"`
}

// ballLeg is a street's last flight; a rest is a leg with ms 0 at x0.
type ballLeg struct {
	x0, x1 float64
	t0     time.Time
	ms     int64
	dir    int
}

// xAt is the game's ballLegX: the ease-out 1 - (1 - t)^2 over ms.
func (l ballLeg) xAt(now time.Time) float64 {
	if l.ms <= 0 {
		return l.x0
	}
	t := math.Min(1, math.Max(0, float64(now.Sub(l.t0).Milliseconds())/float64(l.ms)))
	return l.x0 + (l.x1-l.x0)*(1-math.Pow(1-t, 2))
}

func (l ballLeg) over(now time.Time) bool {
	return l.ms <= 0 || now.Sub(l.t0).Milliseconds() >= l.ms
}

type balls struct {
	h      *Hub
	layout ballLayout
	legs   map[string]*ballLeg
	kickAt map[int64]time.Time
}

func init() { modules = append(modules, newBalls) }

func parseBalls(b []byte) (ballLayout, error) {
	var lay ballLayout
	if err := json.Unmarshal(b, &lay); err != nil {
		return ballLayout{}, err
	}
	if lay.Reach <= 0 {
		lay.Reach = 300
	}
	return lay, nil
}

func newBalls(h *Hub) Module {
	m := &balls{h: h, legs: map[string]*ballLeg{}, kickAt: map[int64]time.Time{}}
	lay, err := parseBalls(ballsJSON)
	if err != nil {
		log.Printf("balls: %v (no shared balls)", err)
	}
	m.layout = lay
	return m
}

func (m *balls) Register(r *Registry) {
	r.Handle("ball_kick", m.kick)
	r.OnJoin(m.joined)
	r.OnDisconnect(func(cl *Client) { delete(m.kickAt, cl.ID()) })
	// For tests: where a street's ball is now.
	r.Provide("balls.x", func(street string) (float64, bool) {
		leg := m.leg(street)
		if leg == nil {
			return 0, false
		}
		return leg.xAt(m.h.Now()), true
	})
}

// spec is the street's layout row: the game's G tsid, or the archive's L for the same street.
func (m *balls) spec(street string) (ballSpec, bool) {
	if len(street) < 2 {
		return ballSpec{}, false
	}
	s, ok := m.layout.Streets["G"+street[1:]]
	if !ok || (street[0] != 'G' && street[0] != 'L') {
		return ballSpec{}, false
	}
	return s, true
}

// leg is the street's flight, settled to a rest once it is over; nil off a Ball street.
func (m *balls) leg(street string) *ballLeg {
	s, ok := m.spec(street)
	if !ok {
		return nil
	}
	leg := m.legs[street]
	if leg == nil {
		leg = &ballLeg{x0: s.Home, x1: s.Home, dir: 1}
		m.legs[street] = leg
	}
	if leg.ms > 0 && leg.over(m.h.Now()) {
		*leg = ballLeg{x0: leg.x1, x1: leg.x1, dir: leg.dir}
	}
	return leg
}

func (m *balls) frame(kind, street string, leg *ballLeg) map[string]any {
	msg := map[string]any{"t": kind, "street": street, "x0": math.Round(leg.x0*10) / 10, "x1": math.Round(leg.x1*10) / 10,
		"t0": int64(0), "ms": leg.ms, "dir": leg.dir, "now": m.h.Now().UnixMilli()}
	if leg.ms > 0 {
		msg["t0"] = leg.t0.UnixMilli()
	}
	return msg
}

func (m *balls) joined(cl *Client) {
	street := cl.Street()
	if leg := m.leg(street); leg != nil {
		m.h.SendLocked(cl, m.frame("ball_state", street, leg))
	}
}

func (m *balls) kick(cl *Client, raw json.RawMessage) {
	street := cl.Street()
	s, ok := m.spec(street)
	if !ok {
		return
	}
	var in struct {
		Dir int `json:"dir"`
	}
	_ = json.Unmarshal(raw, &in)
	now := m.h.Now()
	if at, ok := m.kickAt[cl.ID()]; ok && now.Sub(at) < ballKickEvery {
		return
	}
	leg := m.leg(street)
	from := leg.xAt(now)
	px, _ := cl.Pos()
	if math.Abs(px-from) > m.layout.Reach {
		m.h.ErrorLocked(cl, "ball_far", "You need to be closer to the Ball.")
		return
	}
	m.kickAt[cl.ID()] = now
	dir := in.Dir
	if dir != 1 && dir != -1 {
		dir = 1
		if px > from {
			dir = -1
		}
	}
	to := math.Max(s.Min, math.Min(s.Max, from+float64(dir)*s.Distance))
	*leg = ballLeg{x0: from, x1: to, t0: now, ms: s.Ms, dir: dir}
	msg := m.frame("ball_kicked", street, leg)
	msg["by"] = cl.ID()
	m.h.BroadcastStreetLocked(street, msg, 0)
}

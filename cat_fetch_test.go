package main

import (
	"testing"
	"time"
)

const livingRoom = "GA9S04AB15F3H53"

// fetchRig is a hub with only the cat's module, a clock the test moves and timers it runs by hand.
type fetchRig struct {
	hub    *Hub
	mod    *catFetch
	now    time.Time
	timers []*fetchTimer
}

type fetchTimer struct {
	at   time.Time
	fn   func()
	dead bool
}

func newFetchRig(t *testing.T) *fetchRig {
	t.Helper()
	r := &fetchRig{now: time.Unix(1_800_000_000, 0)}
	saved := modules
	modules = []moduleFactory{func(h *Hub) Module { m := newCatFetch(h); r.mod = m.(*catFetch); return m }}
	t.Cleanup(func() { modules = saved })
	r.hub = NewHub(func() time.Time { return r.now })
	r.hub.afterFunc = func(d time.Duration, fn func()) func() bool {
		tm := &fetchTimer{at: r.now.Add(d), fn: fn}
		r.timers = append(r.timers, tm)
		return func() bool { was := !tm.dead; tm.dead = true; return was }
	}
	r.mod.rand = func() float64 { return 0.5 }
	return r
}

// wait moves the clock and runs what falls due on the way.
func (r *fetchRig) wait(d time.Duration) {
	end := r.now.Add(d)
	for {
		var next *fetchTimer
		for _, tm := range r.timers {
			if !tm.dead && !tm.at.After(end) && (next == nil || tm.at.Before(next.at)) {
				next = tm
			}
		}
		if next == nil {
			break
		}
		next.dead = true
		if next.at.After(r.now) {
			r.now = next.at
		}
		next.fn()
	}
	r.now = end
}

func (r *fetchRig) move(cl *Client, x, y float64) {
	r.wait(60 * time.Millisecond)
	send(r.hub, cl, map[string]any{"t": "move", "x": x, "y": y, "dir": 1, "anim": "stand"})
}

func (r *fetchRig) act(cl *Client, what string) {
	r.wait(catFetchEvery)
	send(r.hub, cl, map[string]any{"t": "fetch_" + what})
}

func (r *fetchRig) join(id int64, name string) *Client {
	return joinAt(r.hub, id, name, livingRoom, 2100, 915)
}

func (r *fetchRig) is(t *testing.T, cl *Client, what, mode string) map[string]any {
	t.Helper()
	s := lastOf(t, cl, "fetch_state")
	if s["what"] != what || s["mode"] != mode {
		t.Fatalf("want %s/%s, got %v", what, mode, s)
	}
	return s
}

// fetchOnce picks the ball up where it lies and hands it to the cat.
func (r *fetchRig) fetchOnce(t *testing.T, cl *Client) {
	t.Helper()
	r.wait(5 * time.Second)
	r.walk(cl, r.mod.s[livingRoom].x1, 925)
	r.act(cl, "pick")
	r.is(t, cl, "pick", "held")
	r.walk(cl, 1420, 709)
	r.act(cl, "give")
	r.is(t, cl, "give", "give")
	r.wait(catFetchAnswer)
}

// walk goes there as a player does, step by step (the hub watches how fast they move).
func (r *fetchRig) walk(cl *Client, x, y float64) {
	r.wait(20 * time.Second)
	r.move(cl, x, y)
	r.wait(3 * time.Second)
	r.move(cl, x, y)
}

func TestCatFetchARoundEndsInANap(t *testing.T) {
	r := newFetchRig(t)
	ada, bo := r.join(1, "Ada"), r.join(2, "Bo")
	r.is(t, ada, "join", "free")
	last := catFetchHomeX
	for i := 0; i < catFetchThrows; i++ {
		who := ada
		if i == 1 {
			who = bo
		}
		r.fetchOnce(t, who)
		for _, cl := range []*Client{ada, bo} {
			s := r.is(t, cl, "throw", "free")
			if s["k"] != "throw" || s["throws"].(float64) != float64(i+1) || s["by"].(float64) != float64(who.ID()) {
				t.Fatalf("throw %d: %v", i+1, s)
			}
			if x := s["x1"].(float64); x <= last-1 && i > 0 || x < catFetchSpots[i][0] || x > catFetchSpots[i][1] {
				t.Fatalf("throw %d lands at %v", i+1, x)
			}
		}
		last = r.mod.s[livingRoom].x1
	}
	// The next ball is kept: both threw, so both are in the round.
	r.fetchOnce(t, bo)
	s := r.is(t, ada, "nap", "nap")
	if round := s["round"].([]any); len(round) != 2 {
		t.Fatalf("round %v", round)
	}
	r.act(ada, "pick")
	r.is(t, ada, "join", "nap") // nobody takes it from under the cat
	r.wait(catFetchNap)
	s = r.is(t, ada, "roll", "free")
	if s["throws"].(float64) != 0 || len(s["round"].([]any)) != 0 || s["k"] != "roll" {
		t.Fatalf("roll %v", s)
	}
}

func TestCatFetchOneBallForOnePlayer(t *testing.T) {
	r := newFetchRig(t)
	ada, bo := r.join(1, "Ada"), r.join(2, "Bo")
	r.act(ada, "pick")
	r.act(bo, "pick")
	if s := r.is(t, bo, "join", "held"); s["by"].(float64) != 1 {
		t.Fatalf("held by %v", s["by"])
	}
	// Only the one who holds it puts it down or hands it over, and only up by the cat.
	r.act(bo, "drop")
	r.act(ada, "give")
	r.is(t, ada, "join", "held")
	r.walk(ada, 1420, 930) // on the floor under the table
	r.act(ada, "give")
	r.is(t, ada, "join", "held")
	r.act(ada, "drop")
	s := r.is(t, bo, "drop", "free")
	if s["x1"].(float64) != 1420 || s["by"].(float64) != 1 {
		t.Fatalf("drop %v", s)
	}
	// Too far along the street to reach it.
	r.act(bo, "pick")
	r.is(t, bo, "join", "free")
}

func TestCatFetchTheBallComesHome(t *testing.T) {
	r := newFetchRig(t)
	ada, bo := r.join(1, "Ada"), r.join(2, "Bo")
	home := func(what string, by float64) {
		t.Helper()
		s := r.is(t, bo, what, "free")
		if s["x1"].(float64) != catFetchHomeX || s["by"].(float64) != by || s["ms"].(float64) != 0 {
			t.Fatalf("home %v", s)
		}
	}
	// Held too long.
	r.act(ada, "pick")
	r.wait(catFetchHold)
	home("home", 1)
	// Left lying away from home.
	r.act(ada, "pick")
	r.walk(ada, 2600, 930)
	r.act(ada, "drop")
	r.wait(catFetchAway)
	home("home", 0)
	// Carried off the street, and by a player who goes offline.
	r.walk(ada, 2200, 925)
	r.act(ada, "pick")
	r.is(t, bo, "pick", "held")
	send(r.hub, ada, map[string]any{"t": "join", "street": "GHVDIELDQQ7228K", "x": 500, "y": 500})
	home("home", 1)
	// A timer from a state that is gone does nothing.
	r.act(bo, "pick")
	r.wait(time.Second)
	r.act(bo, "drop")
	r.wait(catFetchHold - 2*time.Second)
	r.is(t, bo, "drop", "free")
}

func TestCatFetchOnlyInTheLivingRoom(t *testing.T) {
	r := newFetchRig(t)
	cl := joinAt(r.hub, 1, "Ada", "GHVDIELDQQ7228K", 2206, 925)
	r.act(cl, "pick")
	for _, m := range drain(cl) {
		if m["t"] == "fetch_state" {
			t.Fatalf("the cat answered on another street: %v", m)
		}
	}
}

package main

import (
	"testing"
	"time"
)

// loveRig is a hub with only the love module, a fake clock and timers.
type loveRig struct {
	t      *testing.T
	hub    *Hub
	mod    *love
	now    time.Time
	timers []*fakeTimer
}

func newLoveRig(t *testing.T) *loveRig {
	t.Helper()
	r := &loveRig{t: t, now: time.UnixMilli(1_800_000_000_000)}
	saved := modules
	modules = []moduleFactory{func(h *Hub) Module { r.mod = newLove(h).(*love); return r.mod }}
	t.Cleanup(func() { modules = saved })
	r.hub = NewHub(func() time.Time { return r.now })
	r.hub.afterFunc = func(d time.Duration, fn func()) func() bool {
		ft := &fakeTimer{d: r.now.Sub(time.UnixMilli(0)) + d, fn: fn}
		r.timers = append(r.timers, ft)
		return func() bool { ft.stopped = true; return true }
	}
	return r
}

func (r *loveRig) advance(d time.Duration) {
	end := r.now.Add(d)
	for {
		var next *fakeTimer
		for _, ft := range r.timers {
			if !ft.stopped && ft.d <= end.Sub(time.UnixMilli(0)) && (next == nil || ft.d < next.d) {
				next = ft
			}
		}
		if next == nil {
			r.now = end
			return
		}
		r.now = time.UnixMilli(0).Add(next.d)
		next.stopped = true
		next.fn()
	}
}

// player joins and says its page knows love (ms 0), as every new page does on connect.
func (r *loveRig) player(id int64, name, street string, x float64) *Client {
	cl := joinAt(r.hub, id, name, street, x, 400)
	send(r.hub, cl, map[string]any{"t": "love_set", "ms": 0})
	return cl
}

func (r *loveRig) move(cl *Client, x float64) {
	send(r.hub, cl, map[string]any{"t": "move", "x": x, "y": 400, "dir": 1})
}

func TestLovePassesOnATouchWithTheGiversTimeAndTheHeartMoves(t *testing.T) {
	r := newLoveRig(t)
	ada := r.player(1, "Ada", "GLOVE", 100)
	bo := r.player(2, "Bo", "GLOVE", 600)
	cy := r.player(3, "Cy", "GLOVE", 1500)
	frames(ada)
	frames(bo)
	frames(cy)
	send(r.hub, ada, map[string]any{"t": "love_set", "ms": 60000, "fresh": true})
	if got := kinds(frames(cy), "love"); len(got) != 1 || got[0]["on"] != true || got[0]["id"].(float64) != 1 {
		t.Fatalf("the street should see Ada's heart: %v", got)
	}
	frames(bo)
	// Within 2 s of the quaff nothing passes (inc_buffs.js 647).
	r.move(ada, 590)
	r.advance(time.Second)
	if len(kinds(frames(bo), "love_got")) != 0 {
		t.Fatal("passed within 2 s of the quaff")
	}
	r.advance(time.Second + 100*time.Millisecond) // just over 2 s after the quaff
	got := kinds(frames(bo), "love_got")
	if len(got) != 1 || got[0]["from"].(float64) != 1 {
		t.Fatalf("Bo should get Ada's love: %v", got)
	}
	if ms := got[0]["ms"].(float64); ms < 57000 || ms > 58000 {
		t.Fatalf("the receiver takes the giver's remaining time, got %v ms", ms)
	}
	if gave := kinds(frames(ada), "love_gave"); len(gave) != 1 || gave[0]["to"].(float64) != 2 {
		t.Fatalf("Ada should hear it went to Bo: %v", gave)
	}
	hearts := kinds(frames(cy), "love")
	if len(hearts) != 2 || hearts[0]["id"].(float64) != 1 || hearts[0]["on"] != false || hearts[1]["id"].(float64) != 2 || hearts[1]["on"] != true {
		t.Fatalf("the heart should move from Ada to Bo for the street: %v", hearts)
	}
	if r.mod.has(1) || !r.mod.has(2) {
		t.Fatal("the server should hold Bo's love, not Ada's")
	}
	// Back to Ada at once? Bo's last time is now (2 s) and Ada's too (45 s): it stays with Bo.
	r.advance(5 * time.Second)
	if len(kinds(frames(ada), "love_got")) != 0 {
		t.Fatal("Ada got it back within 45 s of giving it")
	}
}

func TestLoveCooldownPerReceiverIs45Seconds(t *testing.T) {
	r := newLoveRig(t)
	ada := r.player(1, "Ada", "GLOVE", 100)
	bo := r.player(2, "Bo", "GLOVE", 1000)
	cy := r.player(3, "Cy", "GLOVE", 2000)
	send(r.hub, ada, map[string]any{"t": "love_set", "ms": 60000, "fresh": true})
	r.advance(3 * time.Second)
	r.move(bo, 110)
	r.advance(200 * time.Millisecond)
	if !r.mod.has(2) {
		t.Fatal("Bo should have it")
	}
	// Bo passes it on to Cy, then Cy walks into Bo again 10 s later: Bo got it under 45 s ago.
	r.move(bo, 1000)
	r.advance(3 * time.Second)
	r.move(cy, 1010)
	r.advance(200 * time.Millisecond)
	if !r.mod.has(3) {
		t.Fatal("Cy should have it")
	}
	r.advance(3 * time.Second)
	if !r.mod.has(3) || r.mod.has(2) {
		t.Fatal("Bo took it back within 45 s")
	}
	// Ada, last 6 s+ ago as a giver, is also within her 45 s.
	r.move(cy, 100)
	r.advance(3 * time.Second)
	if !r.mod.has(3) {
		t.Fatal("Ada took it back within 45 s of giving it")
	}
}

func TestLoveEndsOnItsOwnAndAJoinerSeesTheHearts(t *testing.T) {
	r := newLoveRig(t)
	ada := r.player(1, "Ada", "GLOVE", 100)
	send(r.hub, ada, map[string]any{"t": "love_set", "ms": 60000, "fresh": true})
	bo := r.player(2, "Bo", "GLOVE", 3000)
	st := kinds(frames(bo), "love_state")
	if len(st) != 1 {
		t.Fatalf("a joiner should get the street's hearts: %v", st)
	}
	if hs := st[0]["hearts"].([]any); len(hs) != 1 || hs[0].(map[string]any)["id"].(float64) != 1 {
		t.Fatalf("hearts: %v", st[0])
	}
	// Ada walks to another street: her heart goes from this one and shows on the next.
	cy := r.player(3, "Cy", "GOTHER", 2000)
	frames(cy)
	send(r.hub, ada, map[string]any{"t": "join", "street": "GOTHER", "x": 0, "y": 400})
	if got := kinds(frames(bo), "love"); len(got) != 1 || got[0]["on"] != false {
		t.Fatalf("the old street should lose Ada's heart: %v", got)
	}
	if got := kinds(frames(cy), "love"); len(got) != 1 || got[0]["on"] != true {
		t.Fatalf("the new street should see Ada's heart: %v", got)
	}
	r.advance(61 * time.Second)
	if got := kinds(frames(cy), "love"); len(got) != 1 || got[0]["on"] != false {
		t.Fatalf("the heart should go when the minute is up: %v", got)
	}
	if r.mod.has(1) {
		t.Fatal("ended love kept")
	}
}

func TestLoveSkipsOlderPagesAndCatchesAResentGivenLove(t *testing.T) {
	r := newLoveRig(t)
	ada := r.player(1, "Ada", "GLOVE", 100)
	old := joinAt(r.hub, 2, "Old", "GLOVE", 100, 400) // never said love_set: an older page
	send(r.hub, ada, map[string]any{"t": "love_set", "ms": 60000, "fresh": true})
	r.advance(5 * time.Second)
	if r.mod.has(2) || !r.mod.has(1) {
		t.Fatal("love went to a page that cannot show it")
	}
	frames(old)
	// A page that knows it: Ada passes it, drops, and comes back still showing the buff.
	bo := r.player(3, "Bo", "GLOVE", 100)
	r.advance(200 * time.Millisecond)
	if !r.mod.has(3) {
		t.Fatal("Bo should have it")
	}
	frames(bo)
	r.hub.Disconnect(ada)
	ada = r.player(1, "Ada", "GLOVE", 5000)
	frames(ada)
	send(r.hub, ada, map[string]any{"t": "love_set", "ms": 40000})
	if got := kinds(frames(ada), "love_gave"); len(got) != 1 || got[0]["to"].(float64) != 0 {
		t.Fatalf("a resend of a given love should be told it went: %v", got)
	}
	if r.mod.has(1) {
		t.Fatal("a resent given love came back")
	}
	// A fresh quaff after giving is hers.
	r.advance(3 * time.Second)
	send(r.hub, ada, map[string]any{"t": "love_set", "ms": 60000, "fresh": true})
	if !r.mod.has(1) {
		t.Fatal("a new quaff should count")
	}
}

func TestLoveNeverPassesWhereEitherBlocksTheOther(t *testing.T) {
	for _, blocker := range []int64{1, 2} {
		r := newLoveRig(t)
		blocked := 3 - blocker
		r.hub.provided["buddies.ignoring"] = func(ignorer, other int64) bool { return ignorer == blocker && other == blocked }
		ada := r.player(1, "Ada", "GLOVE", 100)
		r.player(2, "Bo", "GLOVE", 100)
		send(r.hub, ada, map[string]any{"t": "love_set", "ms": 60000, "fresh": true})
		r.advance(5 * time.Second)
		if r.mod.has(2) || !r.mod.has(1) {
			t.Fatalf("love passed though player %d blocks player %d", blocker, blocked)
		}
		// A third player nobody blocks still takes it.
		r.player(3, "Cy", "GLOVE", 110)
		r.advance(200 * time.Millisecond)
		if !r.mod.has(3) {
			t.Fatal("Cy should take it")
		}
	}
}

package main

import (
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// crackerRig is a hub with only the crackers module, a fake clock, timers and ledger.
type crackerRig struct {
	t       *testing.T
	hub     *Hub
	mod     *crackers
	now     time.Time
	timers  []*fakeTimer
	ledger  *fakeUseLedger
	credits []string // "user why class xN"
}

func newCrackerRig(t *testing.T, withLedger bool) *crackerRig {
	t.Helper()
	r := &crackerRig{t: t, now: time.UnixMilli(1_800_000_000_000)}
	saved := modules
	modules = []moduleFactory{func(h *Hub) Module { r.mod = newCrackers(h).(*crackers); return r.mod }}
	t.Cleanup(func() { modules = saved })
	r.hub = NewHub(func() time.Time { return r.now })
	r.hub.afterFunc = func(d time.Duration, fn func()) func() bool {
		ft := &fakeTimer{d: r.now.Sub(time.UnixMilli(0)) + d, fn: fn}
		r.timers = append(r.timers, ft)
		return func() bool { ft.stopped = true; return true }
	}
	r.hub.provided["credits.add"] = func(user int64, why string, got tradeGoods) string {
		for _, it := range got.Items {
			r.credits = append(r.credits, strings.Join([]string{strconv.FormatInt(user, 10), why, it.C, "x" + strconv.Itoa(it.N)}, " "))
		}
		return "cr-k-test"
	}
	r.mod.uses.spawn = func(fn func()) { fn() }
	if withLedger {
		r.ledger = newFakeUseLedger()
		r.mod.uses.ledger = r.ledger
	}
	r.mod.pick = func(n int) int { return 0 } // a joke, and the first toy row
	return r
}


func (r *crackerRig) advance(d time.Duration) {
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

func (r *crackerRig) three() (*Client, *Client, *Client) {
	ada := joinAt(r.hub, 1, "Ada", "GXMAS", 100, 400)
	bo := joinAt(r.hub, 2, "Bo", "GXMAS", 400, 400)
	cy := joinAt(r.hub, 3, "Cy", "GXMAS", 3000, 400)
	frames(ada)
	frames(bo)
	frames(cy)
	return ada, bo, cy
}

func TestCrackerPullShowsTheStreetAClickableCracker(t *testing.T) {
	r := newCrackerRig(t, false)
	ada, bo, cy := r.three()
	send(r.hub, ada, map[string]any{"t": "cracker_pull"})
	if w := kinds(frames(ada), "cracker_waiting"); len(w) != 1 {
		t.Fatalf("the puller should hear cracker_waiting: %v", w)
	}
	for _, cl := range []*Client{bo, cy} {
		got := kinds(frames(cl), "cracker_offer")
		if len(got) != 1 || got[0]["owner"].(map[string]any)["id"].(float64) != 1 || got[0]["owner"].(map[string]any)["name"] != "Ada" {
			t.Fatalf("the street should see Ada's cracker: %v", got)
		}
	}
	// One pull at a time (glitchmas_cracker.js:151).
	send(r.hub, ada, map[string]any{"t": "cracker_pull"})
	if no := kinds(frames(ada), "cracker_no"); len(no) != 1 || no[0]["text"] != crackerTextAlready {
		t.Fatalf("a second pull: %v", no)
	}
	// An arrival sees it too.
	dee := joinAt(r.hub, 4, "Dee", "GXMAS", 800, 400)
	if got := kinds(frames(dee), "cracker_offer"); len(got) != 1 {
		t.Fatalf("an arrival should see the waiting cracker: %v", got)
	}
	// Nothing times a pull out.
	r.advance(time.Hour)
	if r.mod.offers[1] == nil {
		t.Fatal("the cracker stopped waiting by itself")
	}
}

func TestCrackerHelpGrabsPopsAndPaysBothThroughTheLedger(t *testing.T) {
	r := newCrackerRig(t, true)
	r.ledger.give(1, crackerClass, 1)
	ada, bo, cy := r.three()
	send(r.hub, ada, map[string]any{"t": "cracker_pull"})
	frames(ada)
	frames(bo)
	frames(cy)
	send(r.hub, bo, map[string]any{"t": "cracker_help", "owner": 1})
	for _, cl := range []*Client{ada, bo, cy} {
		g := kinds(frames(cl), "cracker_grab")
		if len(g) != 1 || g[0]["helper"].(map[string]any)["id"].(float64) != 2 || g[0]["ms"].(float64) != 3167 {
			t.Fatalf("everyone should see the grab: %v", g)
		}
	}
	if len(r.ledger.calls) != 1 || !strings.Contains(r.ledger.calls[0], " 1 glitchmas_cracker x1") {
		t.Fatalf("the owner's cracker should be used once: %v", r.ledger.calls)
	}
	r.advance(3166 * time.Millisecond)
	if len(kinds(frames(ada), "cracker_end")) != 0 || len(r.credits) != 0 {
		t.Fatal("popped before 3167 ms")
	}
	r.advance(time.Millisecond)
	toy := kinds(frames(ada), "cracker_toy")
	if len(toy) != 1 || toy[0]["oid"] == nil || toy[0]["use"] == nil || toy[0]["text"] != "Bo got a joke from the Glitchmas Cracker!" {
		t.Fatalf("Ada's toy: %v", toy)
	}
	items := toy[0]["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["c"] != "race_ticket" {
		t.Fatalf("roll 0 is the race ticket row: %v", items)
	}
	note := kinds(frames(bo), "cracker_note")
	if len(note) != 1 || note[0]["c"] != crackerJoke || note[0]["text"] != crackerTextHelper || note[0]["prize"] != "Ada got a prize from the Glitchmas Cracker!" {
		t.Fatalf("Bo's note: %v", note)
	}
	if got := kinds(frames(cy), "cracker_end"); len(got) != 1 || got[0]["why"] != "popped" {
		t.Fatalf("the street should see it pop: %v", got)
	}
	want := []string{"2 cracker glitchmas_cracker_joke x1", "1 cracker race_ticket x1"}
	if strings.Join(r.credits, ",") != strings.Join(want, ",") {
		t.Fatalf("credits %v, want %v", r.credits, want)
	}
	if r.mod.offers[1] != nil {
		t.Fatal("the offer should be gone")
	}
	// The used cracker is gone from the ledger: a second pull and help is refused there.
	send(r.hub, ada, map[string]any{"t": "cracker_pull"})
	send(r.hub, bo, map[string]any{"t": "cracker_help", "owner": 1})
	r.advance(crackerPullMs)
	if got := kinds(frames(ada), "cracker_no"); len(got) != 1 || got[0]["code"] != "no_item" {
		t.Fatalf("a cracker the ledger no longer holds: %v", got)
	}
	if len(kinds(frames(ada), "cracker_toy")) != 0 || len(r.credits) != 2 {
		t.Fatalf("nothing more is paid: %v", r.credits)
	}
}

func TestCrackerTheRollsFollowGiveToyAndTheCoinFlip(t *testing.T) {
	r := newCrackerRig(t, false)
	cases := map[int]string{0: "race_ticket", 13: "race_ticket", 14: "fortune_cookie", 77: "potion_amorous_philtre", 99: "cubimal_package", 100: "cubimal_package_2"}
	for chance, want := range cases {
		got := r.mod.roll(chance)
		if len(got) != 1 || got[0].C != want {
			t.Fatalf("roll %d: %v, want %s", chance, got, want)
		}
	}
	if got := r.mod.roll(77); got[0].N != 4 {
		t.Fatalf("the philtre row gives 4: %v", got)
	}
	r.mod.pick = func(n int) int { return n - 1 } // a fun fact, roll 100
	ada, bo, _ := r.three()
	send(r.hub, ada, map[string]any{"t": "cracker_pull"})
	send(r.hub, bo, map[string]any{"t": "cracker_help", "owner": 1})
	r.advance(crackerPullMs)
	if note := kinds(frames(bo), "cracker_note"); len(note) != 1 || note[0]["c"] != crackerFactoid {
		t.Fatalf("pick 1 is a fun fact: %v", note)
	}
	if toy := kinds(frames(ada), "cracker_toy"); len(toy) != 1 || toy[0]["use"] != nil {
		t.Fatalf("without a ledger the toy carries no use: %v", toy)
	}
}

func TestCrackerTwoHelpersAtOnceOnlyOneGrabs(t *testing.T) {
	r := newCrackerRig(t, true)
	r.ledger.give(1, crackerClass, 1)
	ada, bo, cy := r.three()
	send(r.hub, ada, map[string]any{"t": "cracker_pull"})
	frames(ada)
	frames(bo)
	frames(cy)
	var wg sync.WaitGroup
	for _, cl := range []*Client{bo, cy} {
		wg.Add(1)
		go func(cl *Client) {
			defer wg.Done()
			send(r.hub, cl, map[string]any{"t": "cracker_help", "owner": 1})
		}(cl)
	}
	wg.Wait()
	r.advance(crackerPullMs)
	notes := len(kinds(frames(bo), "cracker_note")) + len(kinds(frames(cy), "cracker_note"))
	if notes != 1 || len(r.ledger.calls) != 1 || len(kinds(frames(ada), "cracker_toy")) != 1 {
		t.Fatalf("one helper, one use, one toy: notes %d, uses %v", notes, r.ledger.calls)
	}
	// The one who was second heard "taken".
	if r.mod.offers[1] != nil {
		t.Fatal("the offer should be gone")
	}
}

func TestCrackerSecondClickIsTakenAndOwnClickIgnored(t *testing.T) {
	r := newCrackerRig(t, false)
	ada, bo, cy := r.three()
	send(r.hub, ada, map[string]any{"t": "cracker_pull"})
	send(r.hub, ada, map[string]any{"t": "cracker_help", "owner": 1})
	if r.mod.offers[1].grabbed {
		t.Fatal("the puller grabbed their own cracker")
	}
	send(r.hub, bo, map[string]any{"t": "cracker_help", "owner": 1})
	frames(cy)
	send(r.hub, cy, map[string]any{"t": "cracker_help", "owner": 1})
	if no := kinds(frames(cy), "cracker_no"); len(no) != 1 || no[0]["code"] != "taken" {
		t.Fatalf("a second helper: %v", no)
	}
	// A helper on another street cannot reach it.
	dee := joinAt(r.hub, 4, "Dee", "GELSE", 100, 400)
	send(r.hub, ada, map[string]any{"t": "cracker_stop"})
	if !r.mod.offers[1].grabbed {
		t.Fatal("stop after the grab should not take it down")
	}
	r.advance(crackerPullMs)
	send(r.hub, ada, map[string]any{"t": "cracker_pull"})
	frames(dee)
	send(r.hub, dee, map[string]any{"t": "cracker_help", "owner": 1})
	if no := kinds(frames(dee), "cracker_no"); len(no) != 1 || no[0]["code"] != "gone" || r.mod.offers[1].grabbed {
		t.Fatalf("a helper on another street: %v", no)
	}
}

func TestCrackerEndsWhenThePullerStopsLeavesOrGoesOffline(t *testing.T) {
	r := newCrackerRig(t, false)
	ada, bo, _ := r.three()
	send(r.hub, ada, map[string]any{"t": "cracker_pull"})
	frames(bo)
	send(r.hub, ada, map[string]any{"t": "cracker_stop"})
	if got := kinds(frames(bo), "cracker_end"); len(got) != 1 || got[0]["why"] != "stopped" {
		t.Fatalf("stop: %v", got)
	}
	send(r.hub, ada, map[string]any{"t": "cracker_pull"})
	frames(bo)
	send(r.hub, ada, map[string]any{"t": "join", "street": "GELSE", "x": 100, "y": 400})
	if got := kinds(frames(bo), "cracker_end"); len(got) != 1 || got[0]["why"] != "left" || r.mod.offers[1] != nil {
		t.Fatalf("walking away: %v", got)
	}
	send(r.hub, ada, map[string]any{"t": "join", "street": "GXMAS", "x": 100, "y": 400})
	send(r.hub, ada, map[string]any{"t": "cracker_pull"})
	frames(bo)
	r.hub.Disconnect(ada)
	if got := kinds(frames(bo), "cracker_end"); len(got) != 1 || got[0]["why"] != "left" || r.mod.offers[1] != nil {
		t.Fatalf("going offline: %v", got)
	}
	// An arrival after it ended sees nothing.
	cy := joinAt(r.hub, 3, "Cy", "GXMAS", 100, 400)
	if got := kinds(frames(cy), "cracker_offer"); len(got) != 0 {
		t.Fatalf("an ended cracker was shown: %v", got)
	}
}

func TestCrackerGrabbedPopsEvenIfThePullerWalksAway(t *testing.T) {
	r := newCrackerRig(t, false)
	ada, bo, _ := r.three()
	send(r.hub, ada, map[string]any{"t": "cracker_pull"})
	send(r.hub, bo, map[string]any{"t": "cracker_help", "owner": 1})
	send(r.hub, ada, map[string]any{"t": "join", "street": "GELSE", "x": 100, "y": 400})
	frames(ada)
	r.advance(crackerPullMs)
	if len(kinds(frames(ada), "cracker_toy")) != 1 || len(kinds(frames(bo), "cracker_note")) != 1 {
		t.Fatal("the grab should pop after a walk away (the source's timer is the item's)")
	}
}

func TestCrackerNoAnswerFromTheLedgerPaysNothing(t *testing.T) {
	r := newCrackerRig(t, true)
	r.ledger.give(1, crackerClass, 1)
	r.ledger.down = true
	ada, bo, cy := r.three()
	send(r.hub, ada, map[string]any{"t": "cracker_pull"})
	send(r.hub, bo, map[string]any{"t": "cracker_help", "owner": 1})
	frames(ada)
	frames(bo)
	frames(cy)
	r.advance(crackerPullMs)
	if got := kinds(frames(cy), "cracker_end"); len(got) != 1 || got[0]["why"] != "failed" {
		t.Fatalf("the street: %v", got)
	}
	if no := kinds(frames(bo), "cracker_no"); len(no) != 1 || no[0]["text"] != crackerTextFailed {
		t.Fatalf("the helper: %v", no)
	}
	if len(r.credits) != 0 || len(kinds(frames(ada), "cracker_toy")) != 0 {
		t.Fatal("nothing should be paid")
	}
}

func TestCrackerBlockedPlayersCannotHelp(t *testing.T) {
	r := newCrackerRig(t, false)
	r.hub.provided["buddies.ignoring"] = func(ignorer, other int64) bool { return ignorer == 1 && other == 2 }
	ada, bo, _ := r.three()
	send(r.hub, ada, map[string]any{"t": "cracker_pull"})
	send(r.hub, bo, map[string]any{"t": "cracker_help", "owner": 1})
	if no := kinds(frames(bo), "cracker_no"); len(no) != 1 || no[0]["code"] != "blocked" || r.mod.offers[1].grabbed {
		t.Fatalf("a blocked helper: %v", no)
	}
}

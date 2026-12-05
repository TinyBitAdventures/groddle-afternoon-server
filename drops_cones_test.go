package main

import (
	"fmt"
	"testing"
	"time"
)

// coneSite is the site's drop/eat with counts (LedgerDrop::biteOf): each stack's count at the site,
// a bite settles once per from, and `failAt` bites in a row give no answer.
type coneSite struct {
	*fakeDropSite
	count  map[string]int
	failAt int // the bite (1-based, over the whole test) that gets no answer; 0: none
	bites  int
}

func (c *coneSite) dropEat(op string, from int) dropAnswer {
	c.eats = append(c.eats, fmt.Sprintf("%s:%d", op, from))
	c.bites++
	if c.failAt > 0 && c.bites == c.failAt {
		return dropAnswer{}
	}
	n, ok := c.count[op]
	if !ok {
		n = from
	}
	switch {
	case n == from-1:
		return dropAnswer{Status: "settled", N: &n}
	case n != from || n < 1:
		return dropAnswer{Status: "refused", Why: "stale"}
	}
	n--
	c.count[op] = n
	return dropAnswer{Status: "settled", N: &n}
}

func newConeRig(t *testing.T) (*dropRig, *coneSite) {
	r := newDropRig(t)
	cs := &coneSite{fakeDropSite: r.site, count: map[string]int{}}
	r.m.site = cs
	return r, cs
}

// settleAll runs the site's answers and the hub's 0-delay timers until none is left.
func (r *dropRig) settleAll() {
	for i := 0; i < 20; i++ {
		live := 0
		for _, tm := range r.timers {
			if tm.d == 0 && !tm.stopped {
				live++
			}
		}
		if len(r.pending) == 0 && live == 0 {
			return
		}
		r.settle()
	}
}

// dropCones: Ada drops n Blue Sno Cones at her feet and the site agrees.
func (r *dropRig) dropCones(ada *Client, n int) string {
	r.do(ada, map[string]any{"t": "ground_drop", "ref": "c1", "item": map[string]any{"c": "sno_cone_blue", "n": n}, "x": 1050, "y": -120})
	r.settleAll()
	return r.site.drops[len(r.site.drops)-1].Op
}

func coneFrames(cl *Client, kind string) []map[string]any {
	out := []map[string]any{}
	for _, f := range drain(cl) {
		if f["t"] == kind {
			out = append(out, f)
		}
	}
	return out
}

func TestAnyoneBemoansASharedSnoConeOnceAndItIsGoneForEveryone(t *testing.T) {
	r, cs := newConeRig(t)
	ada, bo, cy := r.trio()
	id := r.dropCones(ada, 2)
	drain(ada)
	drain(bo)
	drain(cy)
	// sno_cone_blue.js verbs.bemoan: anyone in the location, the whole stack (19 iMG x count, the game's).
	r.do(bo, map[string]any{"t": "ground_bemoan", "id": id})
	r.settleAll()
	if len(cs.eats) != 2 || cs.eats[0] != id+":2" || cs.eats[1] != id+":1" {
		t.Fatalf("both cones come off the site's ground, one bite each: %v", cs.eats)
	}
	got := pick(t, drain(bo), "ground_bemoaned")
	if got["status"] != "settled" || got["op"] != id+"-b2" || got["c"] != "sno_cone_blue" || got["n"] != float64(2) {
		t.Fatalf("Bo is told what he bemoaned: %v", got)
	}
	for _, cl := range []*Client{ada, cy} {
		fs := drain(cl)
		g := pick(t, fs, "ground_gone")
		if g["id"] != id || g["why"] != "bemoaned" || g["by"].(map[string]any)["name"] != "Bo" {
			t.Fatalf("the street sees it go: %v", g)
		}
		for _, f := range fs {
			if f["t"] == "ground_bemoaned" {
				t.Fatal("only the bemoaner is answered")
			}
		}
	}
	if r.m.stacks[id] != nil {
		t.Fatal("the stack is gone here")
	}
	// Asked again: gone, no second reward.
	r.now = r.now.Add(2 * time.Second)
	r.do(bo, map[string]any{"t": "ground_bemoan", "id": id})
	r.settleAll()
	if f := pick(t, drain(bo), "ground_bemoaned"); f["status"] != "refused" || f["why"] != "gone" {
		t.Fatalf("a second bemoan: %v", f)
	}
	if len(cs.eats) != 2 {
		t.Fatalf("no more bites: %v", cs.eats)
	}
}

func TestTwoPlayersBemoaningOneConeOnlyOneIsRewarded(t *testing.T) {
	r, cs := newConeRig(t)
	ada, bo, cy := r.trio()
	id := r.dropCones(ada, 1)
	drain(bo)
	drain(cy)
	r.do(bo, map[string]any{"t": "ground_bemoan", "id": id})
	r.do(cy, map[string]any{"t": "ground_bemoan", "id": id})
	// A pickup and a Piggy wait too while the site weighs it.
	r.do(ada, map[string]any{"t": "ground_pickup", "id": id})
	if f, _ := r.hub.ProvidedLocked("drops.food").(func(string, string, float64, float64, float64, float64) (string, float64))(dropStreet, id, 1050, -120, 500, 500); f != "" {
		t.Fatal("a Piggy does not go for a cone being bemoaned")
	}
	if f := pick(t, drain(cy), "ground_bemoaned"); f["status"] != "refused" || f["why"] != "busy" {
		t.Fatalf("Cy, second: %v", f)
	}
	if f := pick(t, drain(ada), "ground_taken"); f["status"] != "refused" || f["why"] != "busy" {
		t.Fatalf("Ada's pickup meanwhile: %v", f)
	}
	r.settleAll()
	if f := pick(t, drain(bo), "ground_bemoaned"); f["status"] != "settled" || f["n"] != float64(1) {
		t.Fatalf("Bo, first: %v", f)
	}
	if len(coneFrames(cy, "ground_bemoaned")) != 0 || len(cs.eats) != 1 || len(r.site.takes) != 0 {
		t.Fatalf("one bite, no take: eats %v takes %v", cs.eats, r.site.takes)
	}
}

func TestABemoanIsRefusedWhenTheSiteDoesNotAnswerAndTheConeStays(t *testing.T) {
	r, cs := newConeRig(t)
	ada, bo, _ := r.trio()
	id := r.dropCones(ada, 1)
	drain(bo)
	cs.failAt = 1
	r.do(bo, map[string]any{"t": "ground_bemoan", "id": id})
	r.settleAll()
	if f := pick(t, drain(bo), "ground_bemoaned"); f["status"] != "refused" || f["why"] != "off" {
		t.Fatalf("no answer: %v", f)
	}
	if s := r.m.stacks[id]; s == nil || s.N != 1 || s.melting {
		t.Fatalf("the cone stays, free: %+v", s)
	}
	// Asked again it goes (the site recorded nothing).
	r.now = r.now.Add(2 * time.Second)
	r.do(bo, map[string]any{"t": "ground_bemoan", "id": id})
	r.settleAll()
	if f := pick(t, drain(bo), "ground_bemoaned"); f["status"] != "settled" || f["op"] != id+"-b1" {
		t.Fatalf("again: %v", f)
	}
}

func TestOnlyASnoConeWithinReachIsBemoaned(t *testing.T) {
	r, _ := newConeRig(t)
	ada, bo, _ := r.trio()
	apples := r.dropApples(ada)
	cone := r.dropCones(ada, 1)
	drain(bo)
	r.do(bo, map[string]any{"t": "ground_bemoan", "id": apples})
	if f := pick(t, drain(bo), "ground_bemoaned"); f["why"] != "type" {
		t.Fatalf("an apple: %v", f)
	}
	r.move(bo, 3000, -100)
	drain(bo)
	r.do(bo, map[string]any{"t": "ground_bemoan", "id": cone})
	if f := pick(t, drain(bo), "ground_bemoaned"); f["why"] != "far" || f["text"] != "Oops. The Blue Sno Cone got too far away for you to bemoan. Get closer and then try again." {
		t.Fatalf("too far (main.js 2970-2979): %v", f)
	}
	if r.m.stacks[cone] == nil {
		t.Fatal("the cone stays")
	}
}

func TestASharedSnoConeMeltsThirtyMinutesAfterItsDrop(t *testing.T) {
	r, cs := newConeRig(t)
	ada, bo, _ := r.trio()
	id := r.dropCones(ada, 3)
	apples := r.dropApples(ada)
	drain(ada)
	drain(bo)
	if r.fire(snoConeMelt-time.Second) != 0 {
		t.Fatal("nothing melts before 30 minutes")
	}
	r.now = r.now.Add(snoConeMelt)
	if n := r.fire(snoConeMelt); n != 1 {
		t.Fatalf("one melt timer (sno_cone_blue.js:160), the apples have none: %d", n)
	}
	r.settleAll()
	if len(cs.eats) != 3 {
		t.Fatalf("all three come off the site's ground: %v", cs.eats)
	}
	for _, cl := range []*Client{ada, bo} {
		g := pick(t, drain(cl), "ground_gone")
		if g["id"] != id || g["why"] != "melted" || g["by"] != nil {
			t.Fatalf("onMelt (388-390): %v", g)
		}
	}
	if r.m.stacks[id] != nil || r.m.stacks[apples] == nil {
		t.Fatal("the cone melted, the apples stay")
	}
}

func TestAMeltWaitsForAPickupUnderWay(t *testing.T) {
	r, cs := newConeRig(t)
	ada, _, _ := r.trio()
	id := r.dropCones(ada, 1)
	r.m.stacks[id].picking = 9
	r.now = r.now.Add(snoConeMelt)
	r.fire(snoConeMelt)
	r.settleAll()
	if len(cs.eats) != 0 || r.m.stacks[id] == nil {
		t.Fatalf("held while picked up: %v", cs.eats)
	}
	r.m.stacks[id].picking = 0
	if r.fire(snoConeMeltAgain) != 1 {
		t.Fatal("it looks again")
	}
	r.settleAll()
	if r.m.stacks[id] != nil || len(cs.eats) != 1 {
		t.Fatalf("then melts: %v", cs.eats)
	}
}

func TestSnoConesMeltAfterARestartByTheSitesDropTime(t *testing.T) {
	r, cs := newConeRig(t)
	now := r.now.Unix()
	r.site.ground = []dropRow{
		{ID: "drop-00000000000000a1", By: 7, Name: "Ada", Street: dropStreet, X: 1000, Y: -120, C: "sno_cone_red", N: 1, At: now - 31*60},
		{ID: "drop-00000000000000a2", By: 7, Name: "Ada", Street: dropStreet, X: 1000, Y: -120, C: "sno_cone_green", N: 2, At: now - 10*60},
		{ID: "drop-00000000000000a3", By: 7, Name: "Ada", Street: dropStreet, X: 1000, Y: -120, C: "apple", N: 1, At: now - 31*60},
	}
	r.m.loaded = false
	r.m.load()
	r.settleAll()
	if r.m.stacks["drop-00000000000000a1"] != nil || len(cs.eats) != 1 || cs.eats[0] != "drop-00000000000000a1:1" {
		t.Fatalf("the cone dropped 31 minutes before melts on loading: %v", cs.eats)
	}
	if r.m.stacks["drop-00000000000000a2"] == nil || r.m.stacks["drop-00000000000000a3"] == nil {
		t.Fatal("the younger cone and the apple stay")
	}
	r.now = r.now.Add(20 * time.Minute)
	if n := r.fire(20 * time.Minute); n != 1 {
		t.Fatalf("the younger cone's timer runs from its drop, 20 minutes left: %d", n)
	}
	r.settleAll()
	if r.m.stacks["drop-00000000000000a2"] != nil || len(cs.eats) != 3 {
		t.Fatalf("then it melts: %v", cs.eats)
	}
}

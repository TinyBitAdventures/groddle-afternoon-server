package main

import (
	"encoding/json"
	"testing"
)

func TestGroundFeedBabyAndGrow(t *testing.T) {
	r, cs := newConeRig(t)
	ada, bo, _ := r.trio()
	r.m.table.Items["piglet"] = tradeClass{Name: "Piglet", Max: 1}

	r.do(ada, map[string]any{"t": "ground_drop", "ref": "p1", "item": map[string]any{"c": "piglet", "n": 1}, "x": 1050, "y": -120})
	r.settleAll()
	dropped := pick(t, drain(ada), "ground_dropped")
	id := dropped["op"].(string)
	drain(bo)

	// Feed 1/3 and 2/3 update fed count without consuming stack.
	r.do(ada, map[string]any{"t": "ground_feed_baby", "id": id, "food": "cabbage"})
	f1 := pick(t, drain(ada), "ground_baby_fed")
	if f1["status"] != "settled" || f1["fed"] != float64(1) || f1["need"] != float64(3) || f1["grew"] != false {
		t.Fatalf("feed 1 unexpected: %v", f1)
	}
	drain(bo)

	r.do(bo, map[string]any{"t": "ground_feed_baby", "id": id, "food": "cabbage"})
	f2 := pick(t, drain(bo), "ground_baby_fed")
	if f2["status"] != "settled" || f2["fed"] != float64(2) || f2["grew"] != false {
		t.Fatalf("feed 2 unexpected: %v", f2)
	}
	drain(ada)

	// Feed 3/3 grows and atomically consumes; a concurrent second feed is refused.
	r.do(ada, map[string]any{"t": "ground_feed_baby", "id": id, "food": "cabbage"})
	r.do(bo, map[string]any{"t": "ground_feed_baby", "id": id, "food": "cabbage"})
	busy := pick(t, drain(bo), "ground_baby_fed")
	if busy["status"] != "refused" || busy["why"] != "busy" {
		t.Fatalf("expected busy refusal for concurrent grow, got: %v", busy)
	}
	r.settleAll()
	f3 := pick(t, drain(ada), "ground_baby_fed")
	if f3["status"] != "settled" || f3["grew"] != true || f3["fed"] != float64(3) {
		t.Fatalf("feed 3 unexpected: %v", f3)
	}
	if len(cs.eats) != 1 {
		t.Fatalf("expected exactly 1 site eat on grow, got %d", len(cs.eats))
	}
}

func TestDropRateLimitRefusesWithRef(t *testing.T) {
	r, _ := newConeRig(t)
	ada, _, _ := r.trio()
	sendNow := func(ref string) {
		b, _ := json.Marshal(map[string]any{"t": "ground_drop", "ref": ref, "item": map[string]any{"c": "apple", "n": 1}, "x": 1050, "y": -120})
		r.hub.Handle(ada, b)
	}
	// Exhaust burst (6) at the same instant, then send a 7th drop; #1985 must answer ground_dropped with ref & why=slow.
	for i := 0; i < dropBurst; i++ {
		sendNow("r1")
		r.settleAll()
	}
	drain(ada)
	sendNow("r7")
	got := pick(t, drain(ada), "ground_dropped")
	if got["status"] != "refused" || got["why"] != "slow" || got["ref"] != "r7" {
		t.Fatalf("expected slow refusal carrying ref=r7, got: %v", got)
	}
}

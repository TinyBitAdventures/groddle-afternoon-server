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

func TestGroundFeedBabySecurity(t *testing.T) {
	r := newDropRig(t)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.m.table.Items["caterpillar"] = tradeClass{Name: "Caterpillar", Max: 1}
	r.m.table.Items["piglet"] = tradeClass{Name: "Piglet", Max: 1}

	// 1. Wrong diet food is refused before touching ledger or fed count.
	r.at(ada, dropStreet, 1050, -120)
	r.m.addRow(dropRow{ID: "drop-00000000000bb001", Street: dropStreet, C: "piglet", N: 1, X: 1050, Y: -120, By: 7, Name: "Ada", At: r.now.Unix()})
	drain(ada)
	r.do(ada, map[string]any{"t": "ground_feed_baby", "id": "drop-00000000000bb001", "food": "none"})
	if bad := pick(t, drain(ada), "ground_baby_fed"); bad["status"] != "refused" || bad["why"] != "not_food" {
		t.Fatalf("expected not_food refusal, got %v", bad)
	}

	// 2. Owner-only treehouse under-deck store baby cannot be fed by a visitor.
	storeStreet := "TREE_7"
	r.at(ada, storeStreet, 800, 823)
	r.at(bo, storeStreet, 800, 620)
	id := "drop-00000000000bb002"
	r.m.addRow(dropRow{ID: id, Street: storeStreet, C: "caterpillar", N: 1, X: 800, Y: 823, By: 7, Name: "Ada", At: r.now.Unix()})
	drain(bo)
	r.do(bo, map[string]any{"t": "ground_feed_baby", "id": id, "food": "plain_bubble"})
	if locked := pick(t, drain(bo), "ground_baby_fed"); locked["status"] != "refused" || locked["why"] != "locked" {
		t.Fatalf("expected locked refusal for visitor feeding store baby, got %v", locked)
	}
	if r.m.stacks[id] == nil {
		t.Fatalf("store baby should still exist after visitor refusal")
	}

	// 3. Wired useLedger debits food and refuses when the player lacks the food.
	u := newFakeUseLedger()
	r.m.uses.ledger = u
	r.m.uses.spawn = func(fn func()) { fn() }
	drain(ada)
	r.do(ada, map[string]any{"t": "ground_feed_baby", "id": id, "food": "plain_bubble"})
	r.settle()
	if noItem := pick(t, drain(ada), "ground_baby_fed"); noItem["status"] != "refused" || noItem["why"] != "no_item" {
		t.Fatalf("expected no_item refusal when ledger lacks food, got %v", noItem)
	}
	u.give(7, "plain_bubble", 1)
	r.do(ada, map[string]any{"t": "ground_feed_baby", "id": id, "food": "plain_bubble"})
	r.settle()
	r.settle()
	ok := pick(t, drain(ada), "ground_baby_fed")
	if ok["status"] != "settled" || ok["grew"] != true || ok["use"] == nil {
		t.Fatalf("expected settled grow with use receipt, got %v", ok)
	}
}

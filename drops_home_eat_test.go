package main

import (
	"testing"
)

func TestHomeStreetGroundEat(t *testing.T) {
	r := newDropRig(t)
	ada := r.connect(1, "Ada")
	bo := r.connect(2, "Bo")
	r.at(ada, "HOME_1", 1000, -100)
	r.at(bo, "HOME_1", 1020, -100)
	drain(ada)
	drain(bo)

	// Owner Ada drops 2 garlic on her own home street; visitor Bo sees it!
	r.do(ada, map[string]any{"t": "ground_drop", "ref": "g1", "item": map[string]any{"c": "garlic", "n": 2}, "x": 1000, "y": -100, "ox": 600})
	r.settle()
	dropped := pick(t, drain(ada), "ground_dropped")
	if dropped["status"] != "settled" {
		t.Fatalf("expected settled garlic drop, got %v", dropped)
	}
	id := dropped["op"].(string)
	addedBo := only(t, drain(bo), "ground_added")
	if addedBo["stack"].(map[string]any)["c"] != "garlic" {
		t.Fatalf("visitor Bo must see dropped garlic, got %v", addedBo)
	}

	// Visitor Bo cannot trigger ground_eat on Ada's home street.
	r.do(bo, map[string]any{"t": "ground_eat", "id": id, "pig": "pig:1"})
	r.settle()
	if got := drain(bo); len(got) != 0 {
		t.Fatalf("visitor ground_eat should be ignored, got %v", got)
	}
	if r.m.stacks[id].N != 2 {
		t.Fatalf("stack count should stay 2 after visitor attempt, got %d", r.m.stacks[id].N)
	}

	// Owner Ada's piggy eats 1 garlic -> both Ada and Bo hear ground_eaten (n=1).
	r.do(ada, map[string]any{"t": "ground_eat", "id": id, "pig": "pig:1"})
	r.settle()
	eatenAda := only(t, drain(ada), "ground_eaten")
	eatenBo := only(t, drain(bo), "ground_eaten")
	if eatenAda["n"] != float64(1) || eatenBo["n"] != float64(1) {
		t.Fatalf("expected n=1 on ground_eaten, got ada=%v bo=%v", eatenAda, eatenBo)
	}
	if r.m.stacks[id].N != 1 {
		t.Fatalf("expected stack N=1, got %d", r.m.stacks[id].N)
	}

	// Owner Ada's piggy eats the last garlic -> ground_eaten (n=0) + ground_gone (why="eaten").
	r.do(ada, map[string]any{"t": "ground_eat", "id": id, "pig": "pig:1"})
	r.settle()
	framesBo := drain(bo)
	drain(ada)
	var sawEaten, sawGone bool
	for _, f := range framesBo {
		if f["t"] == "ground_eaten" && f["n"] == float64(0) {
			sawEaten = true
		}
		if f["t"] == "ground_gone" && f["why"] == "eaten" {
			sawGone = true
		}
	}
	if !sawEaten || !sawGone || r.m.stacks[id] != nil {
		t.Fatalf("expected stack eaten & removed, sawEaten=%v sawGone=%v left=%v", sawEaten, sawGone, r.m.stacks[id])
	}

	// Non-food items cannot be eaten via ground_eat.
	r.do(ada, map[string]any{"t": "ground_drop", "ref": "s1", "item": map[string]any{"c": "shovel", "n": 1}, "x": 1000, "y": -100, "ox": 600})
	r.settle()
	shov := pick(t, drain(ada), "ground_dropped")
	drain(bo)
	shovID := shov["op"].(string)
	r.do(ada, map[string]any{"t": "ground_eat", "id": shovID, "pig": "pig:1"})
	r.settle()
	if r.m.stacks[shovID] == nil || r.m.stacks[shovID].N != 1 {
		t.Fatalf("non-food shovel must not be eaten via ground_eat")
	}
}

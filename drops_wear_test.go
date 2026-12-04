package main

import "testing"

// #964: the owner's Crafty Bot wears the tool it used on their shared floor, as Glitch's wearTool
// (npc_crafty_bot.js 3143-3186): down by the wear, stopping at 0 (broken, still there), only the owner,
// only on their own floor, only a tool.

func wearRig(t *testing.T) (*dropRig, *Client, *Client, string) {
	r := newDropRig(t)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.at(ada, "HOUSE_7", 900, 600)
	r.at(bo, "HOUSE_7", 960, 600)
	r.do(ada, map[string]any{"t": "ground_drop", "ref": "g1", "item": map[string]any{"c": "ore_grinder", "n": 1, "r": 30}, "x": 920, "y": 600, "ox": 750})
	r.settle()
	if len(r.site.drops) != 1 {
		t.Fatalf("the Grinder went down: %v", r.site.drops)
	}
	drain(ada)
	drain(bo)
	return r, ada, bo, r.site.drops[0].Op
}

func stackR(t *testing.T, f map[string]any) any {
	t.Helper()
	return f["stack"].(map[string]any)["r"]
}

func TestTheOwnersBotWearsAToolOnTheirFloorForEveryone(t *testing.T) {
	r, ada, bo, op := wearRig(t)
	r.do(ada, map[string]any{"t": "ground_wear", "id": op, "wear": 10})
	r.settle()
	if len(r.site.wears) != 1 || r.site.wears[0] != (dropWearCall{Op: op, ID: 7, From: 30, R: 20}) {
		t.Fatalf("the site records it: %+v", r.site.wears)
	}
	if f := pick(t, drain(ada), "ground_worn"); f["status"] != "settled" || f["r"] != float64(20) {
		t.Fatalf("the owner hears it: %v", f)
	}
	if f := only(t, drain(bo), "ground_added"); stackR(t, f) != float64(20) {
		t.Fatalf("the street sees the new wear: %v", f)
	}
	// Worn past what is left: 0, broken, and it stays on the ground.
	r.do(ada, map[string]any{"t": "ground_wear", "id": op, "wear": 50})
	r.settle()
	if w := r.site.wears[1]; w.From != 20 || w.R != 0 {
		t.Fatalf("clamped at 0: %+v", w)
	}
	if r.m.stacks[op] == nil || *r.m.stacks[op].R != 0 {
		t.Fatalf("the broken Grinder is still there at 0: %+v", r.m.stacks[op])
	}
	drain(ada)
	r.do(ada, map[string]any{"t": "ground_wear", "id": op, "wear": 5})
	r.settle()
	if len(r.site.wears) != 2 {
		t.Fatalf("nothing more to wear at 0: %+v", r.site.wears)
	}
	if f := pick(t, drain(ada), "ground_worn"); f["status"] != "settled" || f["r"] != float64(0) {
		t.Fatalf("already broken: %v", f)
	}
}

func TestOnlyTheOwnerWearsOnlyAToolAndOnlyDown(t *testing.T) {
	r, ada, bo, op := wearRig(t)
	r.do(bo, map[string]any{"t": "ground_wear", "id": op, "wear": 10})
	if f := only(t, drain(bo), "ground_worn"); f["why"] != "place" {
		t.Fatalf("a visitor: %v", f)
	}
	for _, w := range []any{0, -5, "x", 1.5} {
		r.do(ada, map[string]any{"t": "ground_wear", "id": op, "wear": w})
		if f := pick(t, drain(ada), "ground_worn"); f["why"] != "bad" {
			t.Fatalf("wear %v: %v", w, f)
		}
	}
	r.do(ada, map[string]any{"t": "ground_drop", "ref": "a1", "item": map[string]any{"c": "apple", "n": 3}, "x": 930, "y": 600, "ox": 750})
	r.settle()
	apple := r.site.drops[1].Op
	drain(ada)
	r.do(ada, map[string]any{"t": "ground_wear", "id": apple, "wear": 1})
	if f := pick(t, drain(ada), "ground_worn"); f["why"] != "tool" {
		t.Fatalf("not a tool: %v", f)
	}
	// Somewhere else: the stack is not on the street she stands in.
	r.at(ada, "LA5101HF7F429V", 100, 100)
	drain(ada)
	r.do(ada, map[string]any{"t": "ground_wear", "id": op, "wear": 1})
	if f := pick(t, drain(ada), "ground_worn"); f["why"] != "gone" {
		t.Fatalf("away from it: %v", f)
	}
	if len(r.site.wears) != 0 {
		t.Fatalf("nothing asked of the site: %+v", r.site.wears)
	}
	if *r.m.stacks[op].R != 30 {
		t.Fatalf("unchanged: %d", *r.m.stacks[op].R)
	}
}

func TestAStaleWearTakesTheSitesPoints(t *testing.T) {
	r, ada, bo, op := wearRig(t)
	five := 5
	r.site.wearAnswer = dropAnswer{Status: "refused", Why: "stale", R: &five}
	r.do(ada, map[string]any{"t": "ground_wear", "id": op, "wear": 10})
	r.settle()
	if f := pick(t, drain(ada), "ground_worn"); f["why"] != "stale" {
		t.Fatalf("refused: %v", f)
	}
	if f := only(t, drain(bo), "ground_added"); stackR(t, f) != float64(5) {
		t.Fatalf("the street takes the site's points: %v", f)
	}
	r.site.wearAnswer = dropAnswer{}
	r.do(ada, map[string]any{"t": "ground_wear", "id": op, "wear": 2})
	r.settle()
	if w := r.site.wears[1]; w.From != 5 || w.R != 3 {
		t.Fatalf("the next wear starts from the site's: %+v", w)
	}
}

func TestANewToolOnTheFloorWearsFromItsCapacity(t *testing.T) {
	r := newDropRig(t)
	ada := r.connect(7, "Ada")
	r.at(ada, "HOME_7", 900, 600)
	r.do(ada, map[string]any{"t": "ground_drop", "ref": "g1", "item": map[string]any{"c": "ore_grinder", "n": 1}, "x": 920, "y": 600})
	r.settle()
	op := r.site.drops[0].Op
	drain(ada)
	r.do(ada, map[string]any{"t": "ground_wear", "id": op, "wear": 7})
	r.settle()
	if len(r.site.wears) != 1 || r.site.wears[0].From != 100 || r.site.wears[0].R != 93 {
		t.Fatalf("from the Grinder's 100 (data/trade.json pts): %+v", r.site.wears)
	}
}

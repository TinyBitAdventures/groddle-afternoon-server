package main

import (
	"testing"
	"time"
)

// I936 (Austin 2026-12-29): the game's Bacon Saver badge counts a feed when the answer to it shows a street Piggy
// starving before (hunger 9 or 10) and full after (the game's js/bacon-saver.js fedFromStarving). So "before" must be
// the Piggy as this very feed found it, read when the ledger has the food and not when it was asked: of two people who
// feed one Piggy at once, one finds it starving and the other finds it full.
func TestOnlyOneOfTwoFeedersFindsTheStreetPiggyStarving(t *testing.T) {
	r, l := usesRig(t)
	pig := sharedWorld.streets[defaultStreet]["pig:2"]
	a := r.player(1, "Ada", defaultStreet, pig.x, pig.y)
	b := r.player(2, "Bo", defaultStreet, pig.x, pig.y)
	r.send(a, map[string]any{"t": "obj_sync"})
	l.give(1, "corn", 5)
	l.give(2, "corn", 5)
	ob := r.mod.streets[defaultStreet]["pig:2"]
	ob.hunger, ob.croak = pigHungerMax, true
	r.drain(a)
	r.drain(b)

	hungers := func(ok map[string]any) (float64, float64) {
		return num(ok["before"].(map[string]any)["hunger"]), num(objOf(ok, "pig:2")["hunger"])
	}
	// Both ask while it is starving; the ledger answers both after.
	r.act(a, 1, "pig:2", "feed", map[string]any{"c": "corn", "n": 1, "perks": []string{"sate"}})
	r.act(b, 1, "pig:2", "feed", map[string]any{"c": "corn", "n": 1, "perks": []string{"sate"}})
	r.advance(0)
	saved := 0
	for _, cl := range []*Client{a, b} {
		before, after := hungers(r.only(cl, "obj_ok"))
		if after != 0 {
			t.Fatalf("hungry after a feed: %v", after)
		}
		if before > 8 {
			saved++
		}
	}
	if saved != 1 {
		t.Fatalf("%d of two feeders found it starving, want 1", saved)
	}

	// Fed again: it was full. A snack leaves it starving.
	r.now = r.now.Add(time.Second)
	r.act(a, 2, "pig:2", "feed", map[string]any{"c": "corn", "n": 1, "perks": []string{"sate"}})
	r.advance(0)
	if before, _ := hungers(r.only(a, "obj_ok")); before != 0 {
		t.Fatalf("the second feed found hunger %v", before)
	}
	ob.hunger = 9
	r.now = r.now.Add(time.Second)
	r.act(a, 3, "pig:2", "feed", map[string]any{"c": "cherry", "n": 1})
	r.advance(0)
	if before, after := hungers(r.only(a, "obj_ok")); before != 9 || after != 9 {
		t.Fatalf("a snack took hunger from %v to %v", before, after)
	}
}

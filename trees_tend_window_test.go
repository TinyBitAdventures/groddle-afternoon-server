package main

import (
	"path/filepath"
	"testing"
	"time"
)

// #1720, I729 (Austin 2026-12-22, "Match Glitch: 6 to 30 minutes, and say when"): a street tree takes a
// pet and a water again a window after its last, not at the next game day (include/trants.js onTendable).
func TestATreeOpensAgainMinutesAfterItsTending(t *testing.T) {
	path := filepath.Join(t.TempDir(), "objects.json")
	r := newObjRigAt(t, path, time.Time{})
	spot := sharedWorld.streets[defaultStreet]["tree:0"] // trant_fruit, maturity 10, health 7
	a := r.player(1, "Ada", defaultStreet, spot.x, spot.y)
	b := r.player(2, "Bo", defaultStreet, spot.x, spot.y)
	r.drain(a)
	lgt := map[string]any{"skill": "light_green_thumb_1"}
	r.act(a, 1, "tree:0", "pet", lgt)
	if tree := objOf(r.only(a, "obj_ok"), "tree:0"); num(tree["reset"]) != 6*60*1000 {
		t.Fatalf("a pet starts the window: %v", tree)
	}
	// Four minutes on it has its water too: health 8, and the window starts again from there.
	r.advance(4 * time.Minute)
	r.act(b, 2, "tree:0", "pet", lgt)
	if no := r.only(b, "obj_no"); no["code"] != "not_wanted" || no["message"] != "I don't want to be petted right now! Try again in 2 minutes." {
		t.Fatalf("inside the window: %v", no)
	}
	r.act(b, 3, "tree:0", "water", lgt)
	if tree := objOf(r.only(b, "obj_ok"), "tree:0"); num(tree["health"]) != 8 || num(tree["reset"]) != 6*60*1000 {
		t.Fatalf("both together start it again: %v", tree)
	}
	r.advance(5*time.Minute + 30*time.Second)
	r.drain(b)
	r.act(b, 4, "tree:0", "water", lgt)
	if no := r.only(b, "obj_no"); no["message"] != "I don't want to be watered right now! Try again in a minute." {
		t.Fatalf("half a minute left: %v", no)
	}
	// It outlives a restart, and opens for everyone on its own.
	r = r.restart(path, r.now)
	a = r.player(1, "Ada", defaultStreet, spot.x, spot.y)
	if tree := syncOf(r, a, "tree:0"); tree["petted"] != true || num(tree["reset"]) <= 0 || num(tree["reset"]) > 30_000 {
		t.Fatalf("after a restart: %v", tree)
	}
	r.advance(31 * time.Second)
	if tree := objOf(r.only(a, "objs"), "tree:0"); tree["petted"] != false || tree["watered"] != false || num(tree["reset"]) != 0 || num(tree["health"]) != 8 {
		t.Fatalf("the window over: %v", tree)
	}
	r.act(a, 5, "tree:0", "pet", lgt)
	r.act(a, 6, "tree:0", "water", lgt)
	if ok := r.frames(a, "obj_ok"); len(ok) != 2 || num(objOf(ok[1], "tree:0")["health"]) != 9 {
		t.Fatalf("tended again: %v", ok)
	}
}

func TestATreesWindowWhenTheServerWasDown(t *testing.T) {
	for _, c := range []struct {
		name string
		core treeCore
		open bool
	}{
		{"ended while down", treeCore{petted: true, tendEnd: 500}, true},
		{"a day's marks from before windows", treeCore{petted: true, watered: true}, true},
		{"still running", treeCore{watered: true, tendEnd: 1500}, false},
	} {
		core := c.core
		if got := treeTendExpire(&core, 1000); got != c.open || (core.petted || core.watered) == c.open {
			t.Errorf("%s: %v %+v", c.name, got, core)
		}
	}
	for health, want := range map[int]int64{-1: 1, 1: 1, 2: 1, 3: 9, 4: 6, 10: 6, 11: 6} {
		if got := treeTendMs(health); got != want*60_000 {
			t.Errorf("health %d opens after %d ms", health, got)
		}
	}
}

func TestAPatchTreeOpensAgainToo(t *testing.T) {
	r := newPatchRig(t, false)
	a := r.at(1, "Ada", oldMainStreet, "patch:0")
	tr := r.tree(a, "patch:0", "bean_spice")
	tr.maturity, tr.health = 5, 7
	lgt := map[string]any{"skill": "light_green_thumb_1"}
	r.pact(a, 1, "patch:0", "pet", lgt)
	r.ok(a)
	r.pact(a, 2, "patch:0", "water", lgt)
	r.ok(a)
	r.pact(a, 3, "patch:0", "water", lgt)
	r.no(a, "not_wanted")
	r.drain(a)
	r.advance(6*time.Minute + time.Second)
	if tr.petted || tr.watered || tr.tendEnd != 0 {
		t.Fatalf("the window over: %+v", tr.treeCore)
	}
	if len(r.drain(a)) == 0 {
		t.Fatal("the street is told")
	}
	r.pact(a, 4, "patch:0", "pet", lgt)
	r.ok(a)
}

// I730's neighbour: the server holds each player to Glitch's pets of one Piggy a game day.
func TestAPiggyTakesEachPlayersPetsForTheDay(t *testing.T) {
	r := newObjRig(t)
	pig := sharedWorld.streets[defaultStreet]["pig:2"]
	a := r.player(1, "Ada", defaultStreet, pig.x, pig.y)
	b := r.player(2, "Bo", defaultStreet, pig.x, pig.y)
	r.act(a, 1, "pig:2", "pet", nil)
	r.only(a, "obj_ok")
	r.now = r.now.Add(time.Second)
	r.drain(a)
	r.act(a, 2, "pig:2", "pet", nil)
	if no := r.only(a, "obj_no"); no["code"] != "daily_limit" || num(no["uses"]) != 1 || num(no["limit"]) != 1 {
		t.Fatalf("a second pet: %v", no)
	}
	r.drain(b)
	r.act(b, 3, "pig:2", "pet", map[string]any{"skill": "animalkinship_4"})
	r.now = r.now.Add(time.Second)
	r.act(b, 4, "pig:2", "pet", map[string]any{"skill": "animalkinship_4"})
	r.now = r.now.Add(time.Second)
	r.act(b, 5, "pig:2", "pet", map[string]any{"skill": "animalkinship_4"})
	if ok := r.frames(b, "obj_ok"); len(ok) != 2 {
		t.Fatalf("Animal Kinship IV pets it twice: %v", ok)
	}
}

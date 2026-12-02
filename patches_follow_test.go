package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Austin 2026-12-02: a dead street tree's Patch (its tree:<i> plot) moves with the tree when the
// layout moves it (trees1202 moved 94 planned trees off ledges in their crowns), with whatever is
// planted or growing there, instead of staying at the old spot under the ledge.
//
// Musta Hafsum's Bean Tree tree:2 was at 142.8, 1387.3 in data/objects.json before trees1202 and is at
// 196, 1381.5 since; its street's Patches are shared (data/patches.json, hub 114 grows Bean Trees).
const (
	movedTreeStreet = "GUV1RMOG91L2F6G"
	movedTreeOldX   = 142.8
	movedTreeOldY   = 1387.3
)

func TestPatchADeadTreesPlotFollowsItsMovedTree(t *testing.T) {
	dir := t.TempDir()
	patchesFileForTest = filepath.Join(dir, "realtime-patches.json")
	defer func() { patchesFileForTest = "" }()
	tree := sharedWorld.streets[movedTreeStreet]["tree:2"]
	if tree == nil || tree.class != "trant_bean" || tree.x == movedTreeOldX {
		t.Fatalf("tree:2 on %s is %+v (the test needs the moved Bean Tree)", movedTreeStreet, tree)
	}

	// Live before the deploy: the tree died, its plot was cleared and a Bean Tree grew there.
	r := newPatchRig(t, true)
	a := r.player(1, "Ada", movedTreeStreet, tree.x, tree.y)
	r.mod.killTree(movedTreeStreet, r.mod.get(movedTreeStreet, tree), 0)
	r.pact(a, 1, "tree:2", "clear", nil)
	r.ok(a)
	r.ledger.give(1, "bean_bean", 1)
	r.pact(a, 2, "tree:2", "tend", nil)
	r.ok(a)
	r.pact(a, 3, "tree:2", "plant", map[string]any{"bean": "bean_bean"})
	r.ok(a)
	for i := 0; i < 3; i++ {
		r.pact(a, 4+i, "tree:2", "pet", nil)
		r.ok(a)
	}
	r.advance(5 * time.Minute)
	grown := r.live(movedTreeStreet, "tree:2")
	if grown == nil || grown.stage != "tree" || grown.tree == nil || grown.tree.class != "trant_bean" {
		t.Fatalf("no tree grew in the dead tree's plot: %+v", grown)
	}
	grown.tree.maturity, grown.tree.fruit = 6, 4
	r.g.save()

	// The state file as a build from before the move wrote it: the plot at the old tree's feet less 4.
	raw, _ := os.ReadFile(patchesFileForTest)
	var f patchFile
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	rec := f.Streets[movedTreeStreet]["tree:2"]
	if rec == nil || !rec.Adopted {
		t.Fatalf("the saved plot is %+v", rec)
	}
	rec.X, rec.Y = movedTreeOldX, movedTreeOldY-4
	b, _ := json.Marshal(f)
	os.WriteFile(patchesFileForTest, b, 0o600)

	// The deploy: the plot, and the tree growing in it, stand where the tree stands now.
	saved := r.now
	r2 := newPatchRig(t, true)
	r2.now = saved.Add(time.Second)
	p := r2.live(movedTreeStreet, "tree:2")
	if p == nil || p.spot.x != tree.x || p.spot.y != tree.y-4 {
		t.Fatalf("after the restart the plot stands at %+v, its tree at %.1f,%.1f", p, tree.x, tree.y)
	}
	if p.stage != "tree" || p.tree == nil || p.tree.class != "trant_bean" || p.tree.maturity != 6 || p.tree.fruit != 4 {
		t.Fatalf("the tree in the plot lost its state: %+v %+v", p, p.tree)
	}
	if n := len(r2.g.plots[movedTreeStreet]); n != 1 || len(r2.g.parked[movedTreeStreet]) != 0 {
		t.Fatalf("%d plots and %d parked on the street (one plot, no copy at the old spot)", n, len(r2.g.parked[movedTreeStreet]))
	}
	c := r2.player(2, "Bo", movedTreeStreet, tree.x, tree.y)
	r2.send(c, map[string]any{"t": "patch_sync"})
	v := plotOf(t, r2.only(c, "patches"), "tree:2")
	if v["x"] != tree.x || v["y"] != tree.y-4 || v["stage"] != "tree" {
		t.Fatalf("the street was told %v", v)
	}
	// The file is written back with the new spot, and loading it again moves nothing (idempotent).
	r2.g.save()
	raw, _ = os.ReadFile(patchesFileForTest)
	f = patchFile{}
	json.Unmarshal(raw, &f)
	if rec := f.Streets[movedTreeStreet]["tree:2"]; rec.X != tree.x || rec.Y != tree.y-4 {
		t.Fatalf("written back at %.1f,%.1f", rec.X, rec.Y)
	}
	r3 := newPatchRig(t, true)
	if p := r3.live(movedTreeStreet, "tree:2"); p == nil || p.spot.x != tree.x || p.spot.y != tree.y-4 || p.tree.maturity != 6 {
		t.Fatalf("a second load moved it to %+v", p)
	}
}

// A plot whose spot is behind its tree's while the server runs (a layout the objects module lays out
// anew, a built street upgrade) is brought under the tree at the next look, as everyone is told.
func TestPatchADeadTreesPlotFollowsItsTreeAtRunTime(t *testing.T) {
	r := newPatchRig(t, true)
	tree := sharedWorld.streets[movedTreeStreet]["tree:2"]
	a := r.player(1, "Ada", movedTreeStreet, tree.x, tree.y)
	r.mod.killTree(movedTreeStreet, r.mod.get(movedTreeStreet, tree), 0)
	p := r.live(movedTreeStreet, "tree:2")
	if p == nil || p.spot.x != tree.x {
		t.Fatalf("the dead tree's plot is %+v", p)
	}
	r.drain(a)
	p.spot = &patchSpot{key: "tree:2", class: p.spot.class, x: movedTreeOldX, y: movedTreeOldY - 4}
	r.send(a, map[string]any{"t": "patch_sync"})
	v := plotOf(t, r.only(a, "patches"), "tree:2")
	if v["x"] != tree.x || v["y"] != tree.y-4 {
		t.Fatalf("the plot was told at %v,%v, its tree at %.1f,%.1f", v["x"], v["y"], tree.x, tree.y)
	}
	if s := r.g.spotOf(movedTreeStreet, "tree:2"); s.x != tree.x || s.y != tree.y-4 {
		t.Fatalf("reach is checked at %+v", s)
	}
}

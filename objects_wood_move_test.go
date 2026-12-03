package main

import (
	"path/filepath"
	"testing"
	"time"
)

// #943 (lane trees1203, Austin 2026-12-03): the game's planner seated Lotha Harte's one Wood Tree
// (tree:1) at x 3997.5, in the street's heart, which every picture of the street shows bare (a January
// 2013 picture shows x ~3227 to ~4640 empty). The game pins it where the Nov 2012 whole-street picture
// shows a Wood Tree, west of the mailbox (js/wood-tree-spots.js), and data/objects.json is rebuilt from
// it. A tree's state is kept by its id (tree:<i>), never by its spot, so the moved tree keeps what
// players did to it; a dead tree's shared Patch follows its tree (patches.go followTree).
const (
	lothaHarte       = "GHV88RQU60B3Q0G"
	lothaHarteOldX   = 3997.5
	lothaHarteHeartW = 3600.0
	lothaHarteHeartE = 4300.0
)

func TestLothaHartesWoodTreeStandsOutOfTheHeart(t *testing.T) {
	spots := sharedWorld.streets[lothaHarte]
	wood := spots["tree:1"]
	if wood == nil || wood.kind != "wood" || wood.class != "wood_tree" {
		t.Fatalf("tree:1 on Lotha Harte is %+v (its Wood Tree)", wood)
	}
	for id, sp := range spots {
		if (sp.kind == "tree" || sp.kind == "wood") && sp.x > lothaHarteHeartW && sp.x < lothaHarteHeartE {
			t.Fatalf("%s stands in the heart at %.1f,%.1f", id, sp.x, sp.y)
		}
	}
	if wood.x != 1610 {
		t.Fatalf("the Wood Tree stands at %.1f,%.1f (west of the mailbox, 1610)", wood.x, wood.y)
	}
}

func TestAMovedWoodTreeKeepsItsStateAcrossARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "objects.json")
	r := newObjRigAt(t, path, time.Time{})
	wood := sharedWorld.streets[lothaHarte]["tree:1"]
	a := r.player(1, "Ada", lothaHarte, wood.x, wood.y)
	b := r.player(2, "Bo", lothaHarte, wood.x, wood.y)
	r.drain(a)
	// The first harvest of a grown tree marks it, the second takes a maturity (wood_tree.js endHarvest).
	r.act(a, 1, "tree:1", "harvest", nil)
	r.only(a, "obj_ok")
	r.drain(b)
	r.act(b, 1, "tree:1", "harvest", nil)
	if got := objOf(r.only(b, "obj_ok"), "tree:1"); num(got["maturity"]) != 5 {
		t.Fatalf("Bo's harvest: %v", got)
	}
	r = r.restart(path, r.now.Add(10*time.Second))
	c := r.player(3, "Cy", lothaHarte, wood.x, wood.y)
	if got := syncOf(r, c, "tree:1"); got == nil || num(got["maturity"]) != 5 {
		t.Fatalf("after the restart the Wood Tree reads %v", got)
	}
	// Both harvested it this game day, wherever it stands now.
	r.act(c, 1, "tree:1", "harvest", nil)
	r.only(c, "obj_ok")
	// Nobody reaches it at the old spot in the heart.
	d := r.player(4, "Di", lothaHarte, lothaHarteOldX, wood.y)
	r.drain(d)
	r.act(d, 1, "tree:1", "harvest", nil)
	if no := r.only(d, "obj_no"); no["code"] != "far" {
		t.Fatalf("a harvest from the heart answered %v", no)
	}
}

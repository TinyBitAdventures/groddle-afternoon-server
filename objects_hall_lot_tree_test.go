package main

import "testing"

// hallfit (Austin 2026-12-08: "Go ahead and shift the trees and new group halls around as you'd
// recommend"): Estevan Hummock's Group Hall lot had no clear ground for any hall building, so its Bubble
// Tree (tree:7, planned at x 1219.2) moves up the same floor line to x 2219 (the game's
// js/wood-tree-spots.js HALL_LOT_TREE_SPOTS; data/objects.json rebuilt from it). A tree's state is kept
// by its id, never its spot (objects_wood_move_test.go), so what players did to it goes with it.
func TestEstevanHummocksBubbleTreeStandsClearOfTheHallLot(t *testing.T) {
	tree := sharedWorld.streets["GLI32KHF0UD1AOK"]["tree:7"]
	if tree == nil || tree.class != "trant_bubble" {
		t.Fatalf("tree:7 on Estevan Hummock is %+v (its Bubble Tree)", tree)
	}
	if tree.x != 2219 {
		t.Fatalf("the Bubble Tree stands at %.1f,%.1f (moved to 2219 for the hall lot)", tree.x, tree.y)
	}
}

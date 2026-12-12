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

// beanmove2 (Austin 2026-12-12: "Should we move this bean tree? It's over a sign."): Louise Pasture's
// Bean Tree (tree:3, planned at x 4255.5, street x 1255.5) stood in front of Louise Pasture Villa's
// apartment sign (street x 1120.5 to 1399.5), so it moves 264.5 px right on the same walk line to x 4520
// (street x 1520, its 154 px canopy clear of the sign), pinned by the game's HALL_LOT_TREE_SPOTS.
func TestLouisePasturesBeanTreeStandsClearOfTheApartmentSign(t *testing.T) {
	tree := sharedWorld.streets["GLIFIG7BP8G1MU9"]["tree:3"]
	if tree == nil || tree.class != "trant_bean" {
		t.Fatalf("tree:3 on Louise Pasture is %+v (its Bean Tree)", tree)
	}
	if tree.x != 4520 || tree.y != 873 {
		t.Fatalf("the Bean Tree stands at %.1f,%.1f (moved to 4520,873, clear of the apartment sign)", tree.x, tree.y)
	}
	if left, signRight := tree.x-3000-154/2, 1399.5; left < signRight+30 {
		t.Fatalf("the Bean Tree's canopy starts at street x %.1f, within 30 px of the sign (ends at %.1f)", left, signRight)
	}
}

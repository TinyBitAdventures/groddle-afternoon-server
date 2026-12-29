package main

import (
	"fmt"
	"testing"
)

// I883 (Austin 2026-12-29: "a place to keep things under the Treehouse deck", an attic's rule): what lies on the
// shelf under a treehouse's deck is the owner's to pick up, nobody else's; a visitor can't leave anything there; the
// deck, the yard and what an old save has far down under the room are as they were, and so is every other street.
func TestTreehouseStoreIsTheOwners(t *testing.T) {
	r := newDropRig(t)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	add := func(id, street string, x, y float64) {
		r.m.addRow(dropRow{ID: id, Street: street, C: "apple", N: 3, X: x, Y: y, By: 7, Name: "Ada", At: r.now.Unix()})
	}
	for i, st := range []string{"TREE_7", "TREE_7_1", "TREE_7_12"} {
		id := fmt.Sprintf("drop-00000000000cc0%02d", i)
		add(id, st, 800, 823)
		r.at(ada, dropStreet, 900, 620)
		r.at(bo, st, 800, 823)
		drain(bo)
		takes := len(r.site.takes)
		r.do(bo, map[string]any{"t": "ground_pickup", "id": id})
		r.settle()
		if got := pick(t, drain(bo), "ground_taken"); got["status"] != "refused" || got["why"] != "locked" || got["text"] != pickTextLocked {
			t.Fatalf("a visitor's pickup in the store on %s: %v", st, got)
		}
		if len(r.site.takes) != takes {
			t.Fatalf("a refused pickup asked the site: %v", r.site.takes)
		}
		// A visitor leaves nothing there either: it stays in their pack, and the site is never asked.
		drops := len(r.site.drops)
		r.do(bo, map[string]any{"t": "ground_drop", "ref": "b", "item": map[string]any{"c": "apple", "n": 1}, "x": 820, "y": 823})
		r.settle()
		if got := pick(t, drain(bo), "ground_dropped"); got["status"] != "refused" || got["why"] != "store" || got["text"] != dropTextStore {
			t.Fatalf("a visitor's drop in the store on %s: %v", st, got)
		}
		if len(r.site.drops) != drops {
			t.Fatalf("a refused drop asked the site: %v", r.site.drops)
		}
		// On the deck over it a visitor drops as ever.
		r.at(bo, st, 800, 620)
		r.do(bo, map[string]any{"t": "ground_drop", "ref": "deck", "item": map[string]any{"c": "apple", "n": 1}, "x": 820, "y": 620})
		r.settle()
		if got := pick(t, drain(bo), "ground_dropped"); got["status"] != "settled" {
			t.Fatalf("a visitor's drop on the deck on %s: %v", st, got)
		}
		// The owner takes theirs up and puts things down there, from the deck too.
		r.at(ada, st, 800, 620)
		drain(ada)
		r.do(ada, map[string]any{"t": "ground_pickup", "id": id})
		r.settle()
		if got := pick(t, drain(ada), "ground_taken"); got["status"] != "settled" {
			t.Fatalf("the owner's pickup in the store on %s: %v", st, got)
		}
		r.at(ada, st, 700, 823)
		r.do(ada, map[string]any{"t": "ground_drop", "ref": "a", "item": map[string]any{"c": "apple", "n": 1}, "x": 700, "y": 823, "merge": false})
		r.settle()
		if got := pick(t, drain(ada), "ground_dropped"); got["status"] != "settled" {
			t.Fatalf("the owner's drop in the store on %s: %v", st, got)
		}
		r.at(ada, dropStreet, 900, 620)
		drain(ada)
	}

	r.at(ada, dropStreet, 900, 620)
	for i, tc := range []struct {
		label, street string
		x, y          float64
		store         bool
	}{
		{"the deck", "TREE_7", 800, 620, false},
		{"the deck's front depth", "TREE_7", 800, 640, false},
		{"the yard under the deck", "TREE_7", 380, 960, false},
		{"the yard in a jump at the shelf's height", "TREE_7", 380, 823, false},
		{"an old save's drop far under the room", "TREE_7", 800, 1260, false},
		{"the shelf", "TREE_7", 450, 823, true},
		{"in the air over the shelf", "TREE_7_3", 1100, 700, true},
		{"an apartment at that height", "APT_7", 800, 823, false},
		{"a house at that height", "HOUSE_7", 800, 823, false},
		{"a street at that height", dropStreet, 800, 823, false},
	} {
		if got := treehouseStoreStack(tc.street, tc.x, tc.y); got != tc.store {
			t.Errorf("%s (%s %.0f,%.0f): in the store %v, want %v", tc.label, tc.street, tc.x, tc.y, got, tc.store)
		}
		if tc.store || tc.street == dropStreet {
			continue
		}
		id := fmt.Sprintf("drop-00000000000dd0%02d", i)
		add(id, tc.street, tc.x, tc.y)
		r.at(bo, tc.street, tc.x, tc.y)
		drain(bo)
		r.do(bo, map[string]any{"t": "ground_pickup", "id": id})
		r.settle()
		if got := pick(t, drain(bo), "ground_taken"); got["status"] != "settled" {
			t.Errorf("%s: a visitor's pickup %v", tc.label, got)
		}
	}
}

package main

import (
	"testing"
)

// Austin 2026-12-26: "Every house needs a unique key and spaces." A key holder's stack dropped in an apartment
// or a treehouse was kept in the holder's own save under the room's number: nobody else saw it, a key taken back
// left it out of reach, and planks left at 240 Gregarious Towers turned up at 290. Every home with a room number
// (home_kinds.go: apartments, treehouses, model homes) has a shared floor now, as the house has.
func TestAHomesRoomsDropsAreSharedInThatVeryRoom(t *testing.T) {
	for _, c := range []struct{ street, site, next string }{
		{"APT_7", "APT-7", "APT_7_1"},
		{"APT_7_1", "APT-7-1", "APT_7"},
		{"TREE_7_2", "TREE-7-2", "TREE_7_1"},
		{"MODEL_7_1", "MODEL-7-1", "MODEL_7_2"},
	} {
		r := newDropRig(t)
		ada, bo, cy := r.connect(7, "Ada"), r.connect(9, "Bo"), r.connect(11, "Cy")
		r.at(bo, c.street, 1000, 620)
		r.at(ada, c.street, 1600, 620)
		r.at(cy, c.next, 1000, 620)
		for _, cl := range []*Client{ada, bo, cy} {
			drain(cl)
		}
		r.do(bo, map[string]any{"t": "ground_drop", "ref": "d1", "item": map[string]any{"c": "apple", "n": 3}, "x": 1050, "y": 600})
		r.settle()
		if f := pick(t, drain(bo), "ground_dropped"); f["status"] != "settled" {
			t.Fatalf("%s: the key holder's drop: %v", c.street, f)
		}
		d := r.site.drops[0]
		if d.Street != c.site || d.X != 1050 || d.ID != 9 {
			t.Fatalf("%s: the site hears %+v", c.street, d)
		}
		if f := pick(t, drain(ada), "ground_added"); f["stack"].(map[string]any)["id"] != d.Op {
			t.Fatalf("%s: the owner sees it: %v", c.street, f)
		}
		if f := drain(cy); len(f) != 0 {
			t.Fatalf("%s: the next room hears nothing: %v", c.next, f)
		}
		// The owner takes it from across the room, as in their house.
		r.move(bo, 1500, 620)
		r.do(ada, map[string]any{"t": "ground_pickup", "id": d.Op})
		r.settle()
		if f := pick(t, drain(ada), "ground_taken"); f["status"] != "settled" {
			t.Fatalf("%s: the owner's pickup: %v", c.street, f)
		}
		// The site's name for the room comes back as the room, and no other spelling is one.
		if got := dropStreetFromSite(c.site); got != c.street {
			t.Fatalf("%s from the site is %s", c.site, got)
		}
	}
	for _, s := range []string{"APT_7_0", "APT_7_01", "APT_7_100", "MODEL_7", "APT_7_1_1", "CABIN_7"} {
		if dropShared(s) || dropIndoors(s) {
			t.Fatalf("%s is no home", s)
		}
	}
}

// A home given up: what still lies on its floor goes back to whoever dropped it, the owner's too, so the next
// home with that room number starts bare. Another home of the same owner keeps what lies there.
func TestAHomeGivenUpSendsItsFloorBackToItsDroppers(t *testing.T) {
	r := newDropRig(t)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	for i, s := range []struct {
		street string
		by     int64
	}{{"APT_7_1", 9}, {"APT_7_1", 7}, {"APT_7", 9}, {"TREE_7_1", 9}} {
		r.m.addRow(dropRow{ID: "drop-00000000000000a" + string(rune('0'+i)), Street: s.street, C: "plank", N: 4, X: 300, Y: 620, By: s.by, Name: "x", At: r.now.Unix()})
	}
	gone, ok := r.hub.ProvidedLocked("drops.homeGone").(func(string))
	if !ok {
		t.Fatal("no drops.homeGone")
	}
	r.site.silent = true // the site does not answer the first time
	gone("APT_7_1")
	r.settle()
	if len(r.m.byStreet["APT_7_1"]) != 2 {
		t.Fatal("not lost while the site is away")
	}
	r.site.silent = false
	r.fire(dropSweepEvery)
	r.settle()
	if len(r.m.byStreet["APT_7_1"]) != 0 || len(r.m.byStreet["APT_7"]) != 1 || len(r.m.byStreet["TREE_7_1"]) != 1 {
		t.Fatalf("only that room's floor: %v", r.m.byStreet)
	}
	for _, cl := range []*Client{ada, bo} {
		f := pick(t, drain(cl), "ground_back")
		if f["why"] != "home" || f["item"].(map[string]any)["n"] != float64(4) {
			t.Fatalf("%s hears its stack came back: %v", cl.Name(), f)
		}
	}
}

// A floor whose home was given up while this server was not looking (a restart): the sweep asks the quarter's table.
func TestTheSweepClearsAFloorNobodysHomeHas(t *testing.T) {
	r := newDropRig(t)
	r.hub.provided["quarter.roomSold"] = func(owner int64, kind string, room int) bool {
		return owner == 7 && kind == placeApartment && room == 0
	}
	r.m.addRow(dropRow{ID: "drop-00000000000000a0", Street: "APT_7", C: "plank", N: 4, By: 7, Name: "Ada", At: r.now.Unix()})
	r.m.addRow(dropRow{ID: "drop-00000000000000a1", Street: "APT_7_1", C: "plank", N: 4, By: 7, Name: "Ada", At: r.now.Unix()})
	r.m.addRow(dropRow{ID: "drop-00000000000000a2", Street: "HOUSE_7", C: "plank", N: 4, By: 7, Name: "Ada", At: r.now.Unix()})
	r.m.sweepSoon()
	r.fire(dropSweepEvery)
	r.settle()
	if len(r.site.takes) != 1 || r.site.takes[0] != "drop-00000000000000a0:7:return" {
		t.Fatalf("takes: %v", r.site.takes)
	}
}

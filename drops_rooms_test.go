package main

import (
	"fmt"
	"strings"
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
	r.fire(dropReturnGap)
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

// returned is how many stacks the site was asked to send back, and whose came first.
func returned(r *dropRig) (n int, by []string) {
	for _, s := range r.site.takes {
		if strings.HasSuffix(s, ":return") {
			n++
			by = append(by, strings.Split(s, ":")[1])
		}
	}
	return n, by
}

// The exploit review of 2026-12-26: a floor with no limit on its stacks sent every one back at once, through the 64
// calls to the site everyone shares. Twenty at a time now, a minute apart: fewer than the 24 a save remembers as
// applied, with time for the save between. What other players dropped goes first.
func TestAFullFloorGoesBackAFewAtATimeOtherPlayersFirst(t *testing.T) {
	r := newDropRig(t)
	row := func(i int, by int64) dropRow {
		return dropRow{ID: fmt.Sprintf("drop-%016x", i), Street: "APT_7_1", C: "plank", N: 2, X: 300, Y: 620, By: by, Name: "x", At: r.now.Unix()}
	}
	for i := 0; i < 50; i++ {
		by := int64(7)
		if i >= 40 {
			by = 9
		}
		r.m.addRow(row(i, by))
	}
	r.m.homeGone("APT_7_1")
	r.m.homeGone("APT_7_1") // heard twice: nothing is asked twice
	if len(r.pending) != 20 {
		t.Fatalf("%d calls to the site at once", len(r.pending))
	}
	if r.fire(dropReturnGap); len(r.pending) != 20 {
		t.Fatalf("a slow site gets no second round: %d", len(r.pending))
	}
	r.settle()
	n, by := returned(r)
	if n != 20 || strings.Join(by[:10], "") != "9999999999" || by[10] != "7" {
		t.Fatalf("%d back, by %v", n, by)
	}
	for i := 0; i < 5; i++ {
		r.fire(dropReturnGap)
		r.settle()
	}
	if n, _ = returned(r); n != 50 || len(r.m.byStreet["APT_7_1"]) != 0 || len(r.m.stacks) != 0 {
		t.Fatalf("%d back, %d left", n, len(r.m.stacks))
	}
	seen := map[string]bool{}
	for _, s := range r.site.takes {
		if seen[s] {
			t.Fatalf("%s asked twice", s)
		}
		seen[s] = true
	}
}

// A restart in the middle: the site still has the rest on the ground, and the new server's sweep sends it back.
func TestARestartInTheMiddleOfAReturnLosesNothing(t *testing.T) {
	old := newDropRig(t)
	rows := []dropRow{}
	for i := 0; i < 50; i++ {
		rows = append(rows, dropRow{ID: fmt.Sprintf("drop-%016x", i), Street: "TREE-7-1", C: "plank", N: 2, By: 9, Name: "Bo", At: old.now.Unix()})
	}
	for _, d := range rows {
		old.m.addRow(d)
	}
	old.m.homeGone("TREE_7_1")
	old.settle()
	back := map[string]bool{}
	for _, s := range old.site.takes {
		back[strings.Split(s, ":")[0]] = true
	}
	if len(back) != 20 {
		t.Fatalf("%d before the restart", len(back))
	}
	r := newDropRig(t)
	r.hub.provided["quarter.roomSold"] = func(owner int64, kind string, room int) bool {
		return owner == 7 && kind == placeTreehouse && room == 1
	}
	for _, d := range rows {
		if !back[d.ID] {
			r.m.addRow(d) // LedgerDrop::ground: the rows still on the ground
		}
	}
	r.m.sweepSoon()
	r.fire(dropSweepEvery)
	for i := 0; i < 3; i++ {
		r.settle()
		r.fire(dropReturnGap)
	}
	for _, s := range r.site.takes {
		back[strings.Split(s, ":")[0]] = true
	}
	if len(r.site.takes) != 30 || len(back) != 50 || len(r.m.stacks) != 0 {
		t.Fatalf("%d after it, %d in all, %d left", len(r.site.takes), len(back), len(r.m.stacks))
	}
}

// A site that answers nothing: each stack is asked once a sweep, so one that cannot settle never holds up the rest.
func TestAReturnTheSiteDoesNotAnswerWaitsForTheSweep(t *testing.T) {
	r := newDropRig(t)
	for i := 0; i < 30; i++ {
		r.m.addRow(dropRow{ID: fmt.Sprintf("drop-%016x", i), Street: "PDOB1", C: "plank", N: 2, By: 9, Name: "Bo", At: r.now.Add(-dropKeep).Unix()})
	}
	r.site.silent = true
	r.m.sweepSoon()
	r.fire(dropSweepEvery)
	for i := 0; i < 5; i++ {
		r.settle()
		r.fire(dropReturnGap)
	}
	if n, _ := returned(r); n != 30 || len(r.m.stacks) != 30 {
		t.Fatalf("%d asked, %d on the ground", n, len(r.m.stacks))
	}
	r.site.silent = false
	r.fire(dropSweepEvery)
	for i := 0; i < 5; i++ {
		r.settle()
		r.fire(dropReturnGap)
	}
	if len(r.m.stacks) != 0 {
		t.Fatalf("%d left", len(r.m.stacks))
	}
}

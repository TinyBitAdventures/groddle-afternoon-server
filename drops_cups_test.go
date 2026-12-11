package main

// #1194: Glitch's cup_of_water.js onContainerChanged 193-198 / onPrototypeChanged 204-209 deletes a Cup
// of Water set down in any location (a house is a location: hubid POL_<tsid>, inc_houses.js 1127) after
// 5 minutes. Before the fix the owner's cup in their own house stayed forever (sweep skips
// dropHomeOwner == By), and a cup on a public street went back to the dropper's pack after dropKeep.

import (
	"strings"
	"testing"
	"time"
)

func TestR1194CupInTheOwnersHouseIsGoneAfterFiveMinutes(t *testing.T) {
	r := newDropRig(t)
	r.m.loaded = false
	r.site.ground = []dropRow{
		{ID: "drop-00000000000000aa", By: 7, Name: "Ada", Street: "HOUSE-7", X: 10, Y: 600, C: "cup_of_water", N: 1, At: r.now.Unix()},
	}
	r.m.load()
	r.settle()
	ada := r.connect(7, "Ada")
	r.at(ada, "HOUSE_7", 900, 600)
	r.settle()
	drain(ada)
	// Five game-world minutes, then a week (every sweep in between).
	for i := 0; i < 2+int((dropKeep+time.Hour)/dropSweepEvery); i++ {
		r.now = r.now.Add(dropSweepEvery)
		r.fire(cupOfWaterGone)
		r.fire(dropSweepEvery)
		r.settle()
	}
	if r.m.stacks["drop-00000000000000aa"] != nil {
		t.Fatalf("the owner's Cup of Water is still on their house floor a week later (Glitch: gone after 5 minutes); takes %v eats %v", r.site.takes, r.site.eats)
	}
}

func TestR1194CupOnAStreetDoesNotComeBackToThePack(t *testing.T) {
	r := newDropRig(t)
	r.m.loaded = false
	r.site.ground = []dropRow{
		{ID: "drop-00000000000000bb", By: 7, Name: "Ada", Street: "LA5PPFP86NF2FOS", X: 10, Y: 600, C: "cup_of_water", N: 1, At: r.now.Unix()},
	}
	r.m.load()
	r.settle()
	r.now = r.now.Add(dropKeep)
	r.site.silent = true // the site never answers the destroy, so the cup is still down at the sweep
	r.fire(cupOfWaterGone)
	r.fire(dropSweepEvery)
	r.settle()
	for _, tk := range r.site.takes {
		if strings.HasSuffix(tk, ":return") {
			t.Fatalf("a cup set down on a street went back to the dropper's pack after dropKeep (%s); Glitch deleted it after 5 minutes", tk)
		}
	}
}

// The cups already lying around when this shipped: on a load every cup older than five minutes goes at
// once, wherever it lies (an owner's house included), and nothing else does.
func TestR1194CupsOlderThanFiveMinutesGoOnLoad(t *testing.T) {
	r := newDropRig(t)
	r.m.loaded = false
	old := r.now.Add(-20 * 24 * time.Hour).Unix()
	r.site.ground = []dropRow{
		{ID: "drop-00000000000000c1", By: 7, Name: "Ada", Street: "HOUSE-7", X: 10, Y: 600, C: "cup_of_water", N: 1, At: old},
		{ID: "drop-00000000000000c2", By: 9, Name: "Bo", Street: "LA5PPFP86NF2FOS", X: 10, Y: 600, C: "cup_of_water", N: 1, At: r.now.Add(-6 * time.Minute).Unix()},
		{ID: "drop-00000000000000c3", By: 9, Name: "Bo", Street: "LA5PPFP86NF2FOS", X: 30, Y: 600, C: "cup_of_water", N: 1, At: r.now.Add(-2 * time.Minute).Unix()},
		{ID: "drop-00000000000000c4", By: 7, Name: "Ada", Street: "HOUSE-7", X: 50, Y: 600, C: "apple", N: 3, At: old},
		{ID: "drop-00000000000000c5", By: 7, Name: "Ada", Street: "HOUSE-7", X: 70, Y: 600, C: "water", N: 1, At: old},
	}
	r.m.load()
	for i := 0; i < 4; i++ {
		r.settle()
	}
	for _, id := range []string{"drop-00000000000000c1", "drop-00000000000000c2"} {
		if r.m.stacks[id] != nil {
			t.Fatalf("%s, a cup set down over five minutes ago, is still on the ground after the load; eats %v", id, r.site.eats)
		}
	}
	for _, id := range []string{"drop-00000000000000c3", "drop-00000000000000c4", "drop-00000000000000c5"} {
		if r.m.stacks[id] == nil {
			t.Fatalf("%s went on the load (only cups older than five minutes go); eats %v", id, r.site.eats)
		}
	}
	if len(r.site.eats) != 2 {
		t.Fatalf("the site was asked %v; want one bite of each old cup", r.site.eats)
	}
	// The young cup goes when its own five minutes are up.
	r.now = r.now.Add(3 * time.Minute)
	r.fire(cupOfWaterGone - 2*time.Minute)
	r.settle()
	if r.m.stacks["drop-00000000000000c3"] != nil {
		t.Fatal("the cup set down two minutes before the load is still there five minutes after its drop")
	}
}

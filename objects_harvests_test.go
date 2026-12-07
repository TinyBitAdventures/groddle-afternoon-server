package main

import (
	"path/filepath"
	"testing"
	"time"
)

const harvestOnce = "You can only harvest from each tree 1 time per game day."

// harvestAt asks for a harvest a second after the last one (the rate limit) and returns the answer.
func harvestAt(r *objRig, cl *Client, req int, id, skill string) map[string]any {
	r.t.Helper()
	r.advance(time.Second)
	r.drain(cl)
	r.act(cl, req, id, "harvest", map[string]any{"skill": skill})
	for _, m := range r.drain(cl) {
		if m["t"] == "obj_ok" || m["t"] == "obj_no" {
			return m
		}
	}
	r.t.Fatalf("no answer to harvest %d", req)
	return nil
}

func TestEachPlayerHarvestsATreeTheirLimitADay(t *testing.T) {
	r := newObjRig(t)
	spot := sharedWorld.streets[defaultStreet]["tree:0"]
	a := r.player(1, "Ada", defaultStreet, spot.x, spot.y)
	b := r.player(2, "Bo", defaultStreet, spot.x, spot.y)

	ok := harvestAt(r, a, 1, "tree:0", "no_skill")
	if ok["t"] != "obj_ok" || num(ok["harvests"]) != 1 || num(ok["limit"]) != 1 {
		t.Fatalf("Ada's first harvest answered %v", ok)
	}
	fruit := num(objOf(ok, "tree:0")["fruit"])
	no := harvestAt(r, a, 2, "tree:0", "no_skill")
	if no["t"] != "obj_no" || no["code"] != "daily_limit" || no["message"] != harvestOnce || num(no["harvests"]) != 1 || num(no["limit"]) != 1 {
		t.Fatalf("Ada's second harvest answered %v", no)
	}
	if got := num(objOf(no, "tree:0")["fruit"]); got != fruit {
		t.Fatalf("a refused harvest took fruit: %v, want %v", got, fruit)
	}
	// Bo is another player: the same tree is his to harvest once too.
	if ok := harvestAt(r, b, 1, "tree:0", "no_skill"); ok["t"] != "obj_ok" || num(ok["harvests"]) != 1 {
		t.Fatalf("Bo's harvest answered %v", ok)
	}
	if no := harvestAt(r, b, 2, "tree:0", "no_skill"); no["code"] != "daily_limit" {
		t.Fatalf("Bo's second harvest answered %v", no)
	}
	// Another tree is another count.
	spot1 := sharedWorld.streets[defaultStreet]["tree:1"]
	r.send(a, map[string]any{"t": "move", "x": spot1.x, "y": spot1.y})
	if ok := harvestAt(r, a, 3, "tree:1", "no_skill"); ok["t"] != "obj_ok" {
		t.Fatalf("Ada's harvest of another tree answered %v", ok)
	}
}

func TestArborologyTwoHarvestsTwice(t *testing.T) {
	r := newObjRig(t)
	spot := sharedWorld.streets[defaultStreet]["tree:0"]
	a := r.player(1, "Ada", defaultStreet, spot.x, spot.y)
	for i := 1; i <= 2; i++ {
		if ok := harvestAt(r, a, i, "tree:0", "gardening_2"); ok["t"] != "obj_ok" || num(ok["harvests"]) != float64(i) || num(ok["limit"]) != 2 {
			t.Fatalf("harvest %d answered %v", i, ok)
		}
	}
	no := harvestAt(r, a, 3, "tree:0", "gardening_2")
	if no["code"] != "daily_limit" || no["message"] != "You can only harvest from each tree 2 times per game day." {
		t.Fatalf("a third harvest answered %v", no)
	}
	// A word the table does not have is no skill: still refused.
	if no := harvestAt(r, a, 4, "tree:0", "gardening_99"); no["code"] != "daily_limit" || num(no["limit"]) != 1 {
		t.Fatalf("an unknown rank answered %v", no)
	}
}

func TestTheHarvestLimitEndsWithTheGameDay(t *testing.T) {
	r := newObjRig(t)
	spot := sharedWorld.streets[defaultStreet]["tree:0"]
	a := r.player(1, "Ada", defaultStreet, spot.x, spot.y)
	// The last minute of the game day.
	end := time.UnixMilli(gameEpochMs + (r.mod.today()+1)*gameDayMs)
	r.advance(end.Sub(r.now) - time.Minute)
	if ok := harvestAt(r, a, 1, "tree:0", "no_skill"); ok["t"] != "obj_ok" {
		t.Fatalf("the harvest before midnight answered %v", ok)
	}
	if no := harvestAt(r, a, 2, "tree:0", "no_skill"); no["code"] != "daily_limit" {
		t.Fatalf("a second before midnight answered %v", no)
	}
	// Dametime midnight (the page's own reset, js/game-day.js): a new day, a new harvest.
	r.advance(time.Minute)
	if ok := harvestAt(r, a, 3, "tree:0", "no_skill"); ok["t"] != "obj_ok" || num(ok["harvests"]) != 1 {
		t.Fatalf("the harvest after midnight answered %v", ok)
	}
	if n := len(r.mod.harvests.by); n != 1 || r.mod.harvests.day != r.mod.today() {
		t.Fatalf("yesterday's counts were kept: day %d, %v", r.mod.harvests.day, r.mod.harvests.by)
	}
}

func TestTheStreetSnapshotSaysThisPlayersHarvests(t *testing.T) {
	r := newObjRig(t)
	spot := sharedWorld.streets[defaultStreet]["tree:0"]
	a := r.player(1, "Ada", defaultStreet, spot.x, spot.y)
	b := r.player(2, "Bo", defaultStreet, spot.x, spot.y)
	harvestAt(r, a, 1, "tree:0", "no_skill")
	r.drain(a)
	r.send(a, map[string]any{"t": "obj_sync"})
	snap := r.only(a, "objs")
	got, _ := snap["harvested"].(map[string]any)
	if num(got["tree:0"]) != 1 || len(got) != 1 || num(snap["harvestDay"]) != float64(r.mod.today()) {
		t.Fatalf("Ada's snapshot says %v (day %v)", snap["harvested"], snap["harvestDay"])
	}
	r.drain(b)
	r.send(b, map[string]any{"t": "obj_sync"})
	if snap := r.only(b, "objs"); snap["harvested"] != nil {
		t.Fatalf("Bo's snapshot carries %v", snap["harvested"])
	}
}

func TestHarvestCountsOutliveARestartForTheDay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "objects.json")
	r := newObjRigAt(t, path, time.Time{})
	spot := sharedWorld.streets[defaultStreet]["tree:0"]
	a := r.player(1, "Ada", defaultStreet, spot.x, spot.y)
	if ok := harvestAt(r, a, 1, "tree:0", "no_skill"); ok["t"] != "obj_ok" {
		t.Fatalf("the harvest answered %v", ok)
	}
	// A restart a minute later, the same game day: still harvested.
	r = r.restart(path, r.now.Add(time.Minute))
	a = r.player(1, "Ada", defaultStreet, spot.x, spot.y)
	if no := harvestAt(r, a, 1, "tree:0", "no_skill"); no["code"] != "daily_limit" {
		t.Fatalf("after a restart the second harvest answered %v", no)
	}
	b := r.player(2, "Bo", defaultStreet, spot.x, spot.y)
	if ok := harvestAt(r, b, 1, "tree:0", "no_skill"); ok["t"] != "obj_ok" {
		t.Fatalf("Bo's harvest after the restart answered %v", ok)
	}
	// A restart the next game day: the old day's counts are dropped as the file is read.
	next := time.UnixMilli(gameEpochMs + (r.mod.today()+1)*gameDayMs + 1000)
	r = r.restart(path, next)
	if len(r.mod.harvests.by) != 0 {
		t.Fatalf("yesterday's counts came back: %v", r.mod.harvests.by)
	}
	a = r.player(1, "Ada", defaultStreet, spot.x, spot.y)
	if ok := harvestAt(r, a, 1, "tree:0", "no_skill"); ok["t"] != "obj_ok" {
		t.Fatalf("the next day's harvest answered %v", ok)
	}
}

func TestAnEmptyTreeSaysSoBeforeTheLimit(t *testing.T) {
	r := newObjRig(t)
	spot := sharedWorld.streets[defaultStreet]["tree:0"]
	a := r.player(1, "Ada", defaultStreet, spot.x, spot.y)
	harvestAt(r, a, 1, "tree:0", "no_skill")
	r.mod.streets[defaultStreet]["tree:0"].fruit = 0
	no := harvestAt(r, a, 2, "tree:0", "no_skill")
	if no["code"] != "empty" || num(no["harvests"]) != 1 {
		t.Fatalf("an empty tree answered %v", no)
	}
}

func TestANoteOfFruitAlreadyGoneIsTakenQuietly(t *testing.T) {
	r := newObjRig(t)
	spot := sharedWorld.streets[defaultStreet]["tree:0"]
	a := r.player(1, "Ada", defaultStreet, spot.x, spot.y)
	r.send(a, map[string]any{"t": "obj_note", "id": "tree:0", "verb": "harvest", "c": "cherry", "n": 3})
	if got := r.drain(a); len(got) != 0 {
		t.Fatalf("a note was answered: %v", got)
	}
}

// The repro (v0.96.0): the only count was the one in the player's save, so a cleared save (or a
// second device) harvested the same tree twice in a game day. The server refuses the second.
func TestAClearedSaveHarvestsATreeOnlyOnceADay(t *testing.T) {
	r := newObjRig(t)
	spot := sharedWorld.streets[defaultStreet]["tree:0"]
	a := r.player(1, "Ada", defaultStreet, spot.x, spot.y)
	if ok := harvestAt(r, a, 1, "tree:0", "no_skill"); ok["t"] != "obj_ok" {
		t.Fatalf("the first harvest answered %v", ok)
	}
	// The page's own count is gone (a cleared save, another device): it asks again.
	r.send(a, map[string]any{"t": "leave"})
	a = r.player(1, "Ada", defaultStreet, spot.x, spot.y)
	if no := harvestAt(r, a, 2, "tree:0", "no_skill"); no["t"] != "obj_no" || no["code"] != "daily_limit" || no["message"] != harvestOnce {
		t.Fatalf("the second harvest the same day answered %v", no)
	}
}

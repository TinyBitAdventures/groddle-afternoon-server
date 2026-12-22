package main

import (
	"testing"
	"time"
)

// #1721: the page's own count of an animal's uses can fall behind (a reload from an older save), so
// a day-limit refusal and the street's snapshot say this player's own.
func TestTheSnapshotAndTheRefusalSayThisPlayersUses(t *testing.T) {
	r := newObjRig(t)
	ch := sharedWorld.streets[defaultStreet]["chicken:0"]
	a := r.player(1, "Ada", defaultStreet, ch.x, ch.y)
	b := r.player(2, "Bo", defaultStreet, ch.x, ch.y)
	r.act(a, 1, "chicken:0", "squeeze", map[string]any{"skill": "no_skill"})
	r.only(a, "obj_ok")
	r.drain(b)
	r.act(a, 2, "chicken:0", "squeeze", nil)
	if no := r.only(a, "obj_no"); no["code"] != "daily_limit" || num(no["uses"]) != 1 || num(no["limit"]) != 1 {
		t.Fatalf("the refusal: %v", no)
	}
	r.send(a, map[string]any{"t": "obj_sync"})
	snap := r.only(a, "objs")
	used, _ := snap["used"].(map[string]any)
	hen, _ := used["chicken:0"].(map[string]any)
	if num(hen["squeeze"]) != 1 || len(used) != 1 || num(snap["usedDay"]) != float64(r.mod.today()) {
		t.Fatalf("Ada's snapshot: used %v day %v", snap["used"], snap["usedDay"])
	}
	r.send(b, map[string]any{"t": "obj_sync"})
	if other := r.only(b, "objs"); other["used"] != nil {
		t.Fatalf("Bo is told Ada's uses: %v", other["used"])
	}
	r.advance(5 * time.Hour)
	r.drain(a)
	r.send(a, map[string]any{"t": "obj_sync"})
	if next := r.only(a, "objs"); next["used"] != nil {
		t.Fatalf("yesterday's uses on a new day: %v", next["used"])
	}
}

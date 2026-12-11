package main

import (
	"path/filepath"
	"testing"
	"time"
)

// #930: a street's Fireflies are everyone's, as Glitch's npc_firefly items were.
const fireflyTestStreet = "GA91161VALA21D4"

func fliesOf(m map[string]any) [][]float64 {
	raw, _ := m["flies"].([]any)
	out := make([][]float64, 0, len(raw))
	for _, r := range raw {
		row, _ := r.([]any)
		f := make([]float64, 0, len(row))
		for _, v := range row {
			f = append(f, num(v))
		}
		out = append(out, f)
	}
	return out
}

func fflyFrames(frames []map[string]any) []map[string]any {
	var out []map[string]any
	for _, m := range frames {
		if m["t"] == "obj_fflies" {
			out = append(out, m)
		}
	}
	return out
}

// The street's own: one drawn into a jar is gone for everyone until the spawner's 10 s are up
// (firefly_jar.js addFirefly, npc_firefly.js attracting apiDelete, spawner.js spawn_interval).
func TestAStreetFireflyCaughtIsGoneForEveryoneUntilItRespawns(t *testing.T) {
	spot := sharedWorld.streets[fireflyTestStreet]["node:npc_firefly:0"]
	if spot == nil || spot.kind != "node" || spot.class != fireflyClass {
		t.Fatalf("no shared Firefly on %s: %+v", fireflyTestStreet, spot)
	}
	if rule := sharedWorld.rules.Nodes[fireflyClass]; rule.Model != "respawn" || rule.Max != 1 || len(rule.Verbs) != 1 || rule.Verbs[0] != "catch" || rule.Regrow[0] != 10000 {
		t.Fatalf("the Firefly's rule: %+v", rule)
	}
	r := newObjRig(t)
	got := r.credited()
	a := r.player(1, "Ada", fireflyTestStreet, spot.x+300, spot.y)
	b := r.player(2, "Bo", fireflyTestStreet, spot.x-300, spot.y)
	r.drain(a)
	r.drain(b)
	r.act(a, 1, "node:npc_firefly:0", "catch", nil)
	ok := r.only(a, "obj_ok")
	if st := objOf(ok, "node:npc_firefly:0"); num(st["units"]) != 0 || num(st["in"]) != 10000 {
		t.Fatalf("Ada's jar catches it: %v", ok)
	}
	if len(*got) != 0 {
		t.Fatalf("a Firefly goes into the jar, not the pack: credited %v", *got)
	}
	if _, seen := lastObj(r.drain(b), "node:npc_firefly:0"); seen == nil || num(seen["units"]) != 0 {
		t.Fatalf("Bo sees it gone: %v", seen)
	}
	r.act(b, 1, "node:npc_firefly:0", "catch", nil)
	if no := r.only(b, "obj_no"); no["code"] != "not_ready" || no["message"] != fflyGoneText {
		t.Fatalf("Bo's jar reaches for a caught one: %v", no)
	}
	r.advance(10 * time.Second)
	if st := syncOf(r, b, "node:npc_firefly:0"); st != nil {
		t.Fatalf("10 s on the spawner has put another out (fresh, so forgotten): %v", st)
	}
	r.act(b, 2, "node:npc_firefly:0", "catch", nil)
	if ok := r.only(b, "obj_ok"); ok["verb"] != "catch" {
		t.Fatalf("Bo catches the new one: %v", ok)
	}
}

// Let out of a jar: the street's, seen escaping by everyone there, in the snapshot of anyone who comes
// later, and gone for good for everyone once one jar catches it.
func TestFirefliesLetOutAreTheStreetsUntilOneJarCatchesThem(t *testing.T) {
	r := newObjRig(t)
	a := r.player(1, "Ada", fireflyTestStreet, 1000, 500)
	b := r.player(2, "Bo", fireflyTestStreet, 1400, 500)
	r.drain(a)
	r.drain(b)
	r.send(a, map[string]any{"t": "obj_ffly", "req": 1, "do": "out", "x": 605.5, "y": 520, "fx": 1000, "fy": 400})
	ok := r.only(a, "obj_ok")
	if ok["id"] != "ffly:1" || ok["verb"] != "out" || num(ok["n"]) != 1 {
		t.Fatalf("Ada lets one out: %v", ok)
	}
	seen := fflyFrames(r.drain(b))
	if len(seen) != 1 || num(seen[0]["by"]) != 1 {
		t.Fatalf("Bo sees it escape: %v", seen)
	}
	add, _ := seen[0]["add"].([]any)
	if row, _ := add[0].(map[string]any); len(add) != 1 || num(row["n"]) != 1 || num(row["x"]) != 606 || num(row["fx"]) != 1000 || num(row["fy"]) != 400 {
		t.Fatalf("from over Ada's head to its box: %v", add)
	}
	r.send(a, map[string]any{"t": "obj_ffly", "req": 2, "do": "out", "x": 2988, "y": 600, "fx": 1000, "fy": 400})
	r.only(a, "obj_ok")
	r.drain(b)

	c := r.player(3, "Cy", fireflyTestStreet, 600, 500)
	r.drain(c)
	r.send(c, map[string]any{"t": "obj_sync"})
	if flies := fliesOf(r.only(c, "objs")); len(flies) != 2 || flies[0][0] != 1 || flies[0][1] != 606 || flies[1][0] != 2 {
		t.Fatalf("Cy, coming later, sees both: %v", flies)
	}

	r.send(c, map[string]any{"t": "obj_ffly", "req": 3, "do": "catch", "n": 1})
	if ok := r.only(c, "obj_ok"); ok["id"] != "ffly:1" || ok["verb"] != "catch" {
		t.Fatalf("Cy's jar catches number 1: %v", ok)
	}
	for _, cl := range []*Client{a, b} {
		gone := fflyFrames(r.drain(cl))
		if list, _ := gone[0]["gone"].([]any); len(gone) != 1 || len(list) != 1 || num(list[0]) != 1 {
			t.Fatalf("everyone else sees it go: %v", gone)
		}
	}
	r.send(b, map[string]any{"t": "obj_ffly", "req": 4, "do": "catch", "n": 1})
	if no := r.only(b, "obj_no"); no["code"] != "gone" {
		t.Fatalf("one jar's catch is everyone's: %v", no)
	}
	// Gone for good: no spawner brings a let-out one back.
	r.advance(time.Minute)
	r.send(b, map[string]any{"t": "obj_sync"})
	if flies := fliesOf(r.only(b, "objs")); len(flies) != 1 || flies[0][0] != 2 {
		t.Fatalf("only number 2 is left: %v", flies)
	}
	// Too far from the player is refused (the jar is over your head; the whistle draws from 500 px).
	r.send(b, map[string]any{"t": "obj_ffly", "req": 5, "do": "out", "x": 600, "y": 500, "fx": 5000, "fy": 400})
	if no := r.only(b, "obj_no"); no["code"] != "far" {
		t.Fatalf("let out far from Bo: %v", no)
	}
}

// npc_firefly.js wandering_onMsg player_enter 440-443: a player coming onto a street holding 50 or
// more Fireflies sends each let-out one away with chance 0.5; fewer, none go.
func TestAStreetOfFiftyFirefliesThinsWhenSomeoneArrives(t *testing.T) {
	r := newObjRig(t)
	own := ownFireflies(sharedWorld.streets[fireflyTestStreet])
	a := r.player(1, "Ada", fireflyTestStreet, 1000, 500)
	r.drain(a)
	for i := 0; i < fflyThinAt-own-1; i++ {
		r.advance(time.Second)
		r.send(a, map[string]any{"t": "obj_ffly", "req": i + 1, "do": "out", "x": 900, "y": 400, "fx": 1000, "fy": 400})
	}
	r.drain(a)
	rolls := []float64{0.1, 0.9}
	k := 0
	r.mod.roll = func() float64 { k++; return rolls[k%2] }
	r.send(a, map[string]any{"t": "obj_sync"})
	if flies := fliesOf(r.only(a, "objs")); len(flies) != fflyThinAt-own-1 {
		t.Fatalf("49 on the street: none go (%d)", len(flies))
	}
	r.send(a, map[string]any{"t": "obj_ffly", "req": 99, "do": "out", "x": 900, "y": 400, "fx": 1000, "fy": 400})
	r.drain(a)
	b := r.player(2, "Bo", fireflyTestStreet, 1200, 500)
	r.drain(b)
	r.send(b, map[string]any{"t": "obj_sync"})
	left := fliesOf(r.only(b, "objs"))
	if len(left) != (fflyThinAt-own)/2 {
		t.Fatalf("50 on the street: half the let-out ones go (%d left of %d)", len(left), fflyThinAt-own)
	}
	gone := fflyFrames(r.drain(a))
	if list, _ := gone[0]["gone"].([]any); len(gone) != 1 || len(list) != fflyThinAt-own-len(left) {
		t.Fatalf("Ada sees them go: %v", gone)
	}
}

func TestLetOutFirefliesOutliveARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "objects.json")
	r := newObjRigAt(t, path, time.Time{})
	a := r.player(1, "Ada", fireflyTestStreet, 1000, 500)
	r.drain(a)
	for i := 1; i <= 3; i++ {
		r.send(a, map[string]any{"t": "obj_ffly", "req": i, "do": "out", "x": 600 + float64(i), "y": 400, "fx": 1000, "fy": 400})
	}
	r.send(a, map[string]any{"t": "obj_ffly", "req": 4, "do": "catch", "n": 2})
	r.drain(a)
	r2 := r.restart(path, r.now.Add(time.Hour))
	b := r2.player(2, "Bo", fireflyTestStreet, 1000, 500)
	r2.drain(b)
	r2.send(b, map[string]any{"t": "obj_sync"})
	flies := fliesOf(r2.only(b, "objs"))
	if len(flies) != 2 || flies[0][0] != 1 || flies[1][0] != 3 || flies[1][1] != 603 {
		t.Fatalf("after a restart: %v", flies)
	}
	r2.send(b, map[string]any{"t": "obj_ffly", "req": 1, "do": "out", "x": 600, "y": 400, "fx": 1000, "fy": 400})
	if ok := r2.only(b, "obj_ok"); num(ok["n"]) != 4 {
		t.Fatalf("numbers carry on: %v", ok)
	}
}

// A save's let-out Fireflies from before the street shared them are handed over once and are the
// street's from then on, where they wander (the others see them appear, no escape).
func TestASavesLetOutFirefliesBecomeTheStreets(t *testing.T) {
	r := newObjRig(t)
	a := r.player(1, "Ada", fireflyTestStreet, 1000, 500)
	b := r.player(2, "Bo", fireflyTestStreet, 1400, 500)
	r.drain(a)
	r.drain(b)
	r.send(a, map[string]any{"t": "obj_ffly", "req": 1, "do": "keep", "flies": [][2]float64{{3500, 300}, {4000.4, 320}}})
	ok := r.only(a, "obj_ok")
	if ns, _ := ok["ns"].([]any); ok["verb"] != "keep" || len(ns) != 2 || num(ns[0]) != 1 || num(ns[1]) != 2 {
		t.Fatalf("Ada's two are the street's: %v", ok)
	}
	seen := fflyFrames(r.drain(b))
	add, _ := seen[0]["add"].([]any)
	if row, _ := add[1].(map[string]any); len(add) != 2 || num(row["x"]) != 4000 || row["fx"] != nil {
		t.Fatalf("Bo sees them where they wander: %v", add)
	}
	r.send(b, map[string]any{"t": "obj_ffly", "req": 1, "do": "keep", "flies": make([][2]float64, fflyKeepMax+1)})
	if bad := r.only(b, "error"); bad["code"] != "bad_obj" {
		t.Fatalf("more than a keep holds: %v", bad)
	}
}

package main

import (
	"path/filepath"
	"testing"
	"time"
)

// Community Gardens: its pen is the street's left end, held by a one-way wall at x 701.
const penStreet = "GCR101NQ4BU1SKS"

func TestAPennedPiggysPlaceAndWalkKeepInsideItsWalls(t *testing.T) {
	pens := 0
	for tsid, spots := range sharedWorld.streets {
		penned := false
		for id, spot := range spots {
			penned = penned || spot.penned
			if spot.kind != "pig" || (spot.lo == 0 && spot.hi == 0) {
				continue
			}
			if spot.x-spot.rng <= spot.lo || spot.x+spot.rng >= spot.hi {
				t.Errorf("%s %s walks %v each way of %v, past %v..%v", tsid, id, spot.rng, spot.x, spot.lo, spot.hi)
			}
		}
		if penned {
			pens++
		}
	}
	if pens != 7 {
		t.Fatalf("%d streets with a pen, not 7", pens)
	}
}

// dropBy is a player standing at x dropping an apple stack there; it answers the stack's id.
func (r *pigDropRig) dropBy(id int64, pig *objSpot, n int, x float64) string {
	r.t.Helper()
	cl := r.player(id, "Bo", penStreet, x, pig.y)
	op := r.dropAt(cl, "apple", n, x, pig.y-20)
	if s := r.drops.stacks[op]; s == nil || s.X != x {
		r.t.Fatalf("the stack lies at %+v, not %v", s, x)
	}
	return op
}

func penRig(t *testing.T) (*pigDropRig, *liveObj, *objSpot) {
	t.Helper()
	r := newPigDropRig(t)
	pig := sharedWorld.streets[penStreet]["pig:2"] // the one nearest the wall
	a := r.player(1, "Ada", penStreet, pig.hi+300, pig.y)
	r.send(a, map[string]any{"t": "obj_sync"})
	r.drain(a)
	for _, other := range r.mod.streets[penStreet] {
		if other.spot.kind == "pig" {
			other.hunger = 0
		}
	}
	ob := r.mod.streets[penStreet]["pig:2"]
	ob.hunger = 4
	return r, ob, pig
}

func TestAPennedPiggyLeavesFoodPastItsWallAndEatsWhatIsInside(t *testing.T) {
	r, ob, pig := penRig(t)
	out := r.dropBy(2, pig, 2, pig.hi+40)
	if ob.trip != nil || ob.eatingFood != "" {
		t.Fatalf("it set off for food past its wall: %+v", ob.trip)
	}
	// Its twice-daily look finds the nearest of all past the wall, and goes for the one inside.
	ob.hunger = 0
	in := r.dropBy(3, pig, 2, pig.lo+80)
	ob.hunger = 2
	if !r.mod.goForFood(penStreet, ob, "") || ob.eatingFood != in {
		t.Fatalf("it goes for the food inside: %q, not %q (outside %q)", ob.eatingFood, in, out)
	}
	if ob.trip.X1 <= pig.lo || ob.trip.X1 >= pig.hi {
		t.Fatalf("it stops inside: %v", ob.trip.X1)
	}
	r.advance(2 * time.Minute)
	r.settle()
	if ob.hunger != 0 || r.drops.stacks[in].N != 1 || r.drops.stacks[out].N != 2 {
		t.Fatalf("it ate one of the inside stack: hunger %d", ob.hunger)
	}
}

func TestFoodRightAtTheWallIsEatenFromInside(t *testing.T) {
	r, ob, pig := penRig(t)
	r.dropBy(2, pig, 1, pig.hi-4)
	if ob.trip == nil || ob.trip.X1 != pig.inside(ob.trip.X1) {
		t.Fatalf("it stops half a body off the wall: %+v", ob.trip)
	}
}

func TestATreePastTheWallSendsNoPennedPiggy(t *testing.T) {
	r, ob, pig := penRig(t)
	for _, spot := range sharedWorld.streets[penStreet] {
		if spot.kind != "tree" {
			continue
		}
		r.mod.pigsToTree(penStreet, spot)
		if !pig.holds(spot.x) && ob.trip != nil {
			t.Fatalf("it set off for %s at %v", spot.id, spot.x)
		}
	}
	if tree := r.mod.fruitWhere(penStreet, pig.x, pig.y, pig.holds); tree != nil && !pig.holds(tree.spot.x) {
		t.Fatalf("fruit past its wall: %v", tree.spot.x)
	}
}

func TestAPageFromBeforeThePensStillReachesItsChickens(t *testing.T) {
	r := newObjRigAt(t, filepath.Join(t.TempDir(), "objects.json"), time.Time{})
	hen := sharedWorld.streets[penStreet]["chicken:1"]
	// Such a page draws it where the street planned it then, 4,500 px off.
	a := r.player(1, "Ada", penStreet, hen.x+4500, hen.y+200)
	r.act(a, 1, "chicken:1", "squeeze", nil)
	if no := r.frames(a, "obj_no"); len(no) != 0 {
		t.Fatalf("refused: %v", no)
	}
}

func TestANamedPiggyIsTheSameOneInsideAfterARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "objects.json")
	r := newObjRigAt(t, path, time.Time{})
	pig := sharedWorld.streets[penStreet]["pig:1"]
	a := r.player(1, "Ada", penStreet, pig.x, pig.y)
	r.send(a, map[string]any{"t": "obj_sync"})
	ob := r.mod.streets[penStreet]["pig:1"]
	ob.userName, ob.namer, ob.namedAt = "Truffle", 1, r.now
	ob.hunger = 3
	// A walk that set out from its old place, far past the wall.
	ob.trip = &pigTrip{X0: 5816, X1: 5600, C0: r.mod.pathClock(ob), Leg: 5000, Eat: 3000, Stack: "aa"}
	ob.eatingFood = "aa"
	r.mod.saveSoon()
	r2 := r.restart(path, r.now.Add(time.Second))
	b := r2.player(2, "Bo", penStreet, pig.x, pig.y)
	got := syncOf(r2, b, "pig:1")
	if got == nil || got["name"] != "Truffle" {
		t.Fatalf("the named Piggy: %v", got)
	}
	back := r2.mod.streets[penStreet]["pig:1"]
	if back.trip != nil || back.eatingFood != "" || back.hunger != 3 {
		t.Fatalf("a walk from outside is dropped, its hunger kept: %+v, %d", back.trip, back.hunger)
	}
	if x := r2.mod.pigX(penStreet, back); x <= pig.lo || x >= pig.hi {
		t.Fatalf("it stands inside: %v", x)
	}
}

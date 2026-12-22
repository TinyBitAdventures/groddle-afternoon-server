package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

func TestTheStreetAnimalsAreLaidOut(t *testing.T) {
	counts := map[string]int{}
	fly := 0
	for _, spots := range sharedWorld.streets {
		for _, s := range spots {
			if isCreature(s.kind) {
				counts[s.kind]++
				if s.fly {
					fly++
				}
			}
		}
	}
	// The census (the game's street-ecology.json): 1,547 Chickens, 1,722 Butterflies, 139 Batterflies.
	// Every Butterfly flies (ticket 25: npc_butterfly.js flyAround 886-969 never sets a healthy one down).
	if counts["chicken"] < 1000 || counts["butterfly"] < 1000 || counts["batterfly"] < 100 || fly != counts["butterfly"] {
		t.Fatalf("animals laid out: %v, %d flying", counts, fly)
	}
	for i := 0; i < 4; i++ {
		if b := sharedWorld.streets[defaultStreet][fmt.Sprintf("butterfly:%d", i)]; b == nil || !b.fly {
			t.Fatalf("Hechey Track's four Butterflies all fly: butterfly:%d %v", i, b)
		}
	}
	if rows := sharedWorld.rules.Ak["npc_chicken:squeeze"]; len(rows) != 8 || rows[0][0] != 1 || rows[0][1] != 60 || rows[1][0] != 2 {
		t.Fatalf("ak_chicken_squeeze: %v", rows)
	}
	if sharedWorld.rules.Incubate.Hatches["chicken_egg"] != "chick" || sharedWorld.rules.Incubate.Ms != 60000 {
		t.Fatalf("incubation rules: %+v", sharedWorld.rules.Incubate)
	}
	if pigFoods["grain"].Cost != 1 || pigFoods["meat"].Cost < 5 {
		t.Fatalf("food costs: %+v %+v", pigFoods["grain"], pigFoods["meat"])
	}
}

func TestASqueezedChickenIsEveryonesButTheLimitIsEachPlayers(t *testing.T) {
	r := newObjRig(t)
	got := r.credited()
	ch := sharedWorld.streets[defaultStreet]["chicken:0"]
	a := r.player(1, "Ada", defaultStreet, ch.x, ch.y)
	b := r.player(2, "Bo", defaultStreet, ch.x+80, ch.y)
	r.send(a, map[string]any{"t": "obj_sync"})
	snap := r.only(a, "objs")
	// Four Butterflies, three Chickens and (slice 2) its Crab.
	if animals, _ := snap["animals"].([]any); snap["creatures"] != true || num(snap["now"]) != float64(r.now.UnixMilli()) || objOf(snap, "chicken:0") != nil || len(animals) != 8 || animals[0] != "butterfly:0" || animals[7] != "crab:0" {
		t.Fatalf("a fresh street's snapshot: %v", snap)
	}
	// No skill: a 60% squeeze rolled 0.5 lands, held 2.5 s for everyone, one Grain credited.
	r.act(a, 1, "chicken:0", "squeeze", map[string]any{"skill": "no_skill"})
	ok := r.only(a, "obj_ok")
	c := objOf(ok, "chicken:0")
	if ok["success"] != true || num(ok["uses"]) != 1 || num(ok["limit"]) != 1 || num(c["sq"]) != 1 || num(c["lag"]) != 2500 || num(c["hold"]) != 2500 {
		t.Fatalf("Ada's squeeze answered %v", ok)
	}
	var seen, ev bool
	for _, m := range r.drain(b) {
		if m["t"] == "objs" && num(objOf(m, "chicken:0")["sq"]) == 1 && num(m["now"]) > 0 {
			seen = true
		}
		if m["t"] == "obj_ev" && m["ev"] == "squeeze" && num(m["by"]) == 1 && m["id"] == "chicken:0" {
			ev = true
		}
	}
	if !seen || !ev {
		t.Fatal("Bo did not see the squeeze")
	}
	if strings.Join(*got, ",") != "1:take:grainx1" {
		t.Fatalf("credited %v", *got)
	}
	// Ada's one squeeze a day is used; Bo still has his.
	r.now = r.now.Add(3 * time.Second)
	r.act(a, 2, "chicken:0", "squeeze", nil)
	if no := r.only(a, "obj_no"); no["code"] != "daily_limit" || no["message"] != "You can only squeeze this Chicken 1 time per game day." {
		t.Fatalf("Ada's second squeeze answered %v", no)
	}
	r.act(b, 1, "chicken:0", "squeeze", map[string]any{"skill": "animalkinship_2"})
	if ok := r.only(b, "obj_ok"); ok["success"] != true || num(ok["limit"]) != 3 || num(objOf(ok, "chicken:0")["sq"]) != 2 {
		t.Fatalf("Bo's squeeze answered %v", ok)
	}
	// A missed roll uses nothing (finishSkillPackage: the roll first).
	r.mod.roll = func() float64 { return 0.7 }
	r.now = r.now.Add(time.Second)
	c3 := r.player(3, "Cy", defaultStreet, ch.x, ch.y)
	r.act(c3, 1, "chicken:0", "squeeze", nil)
	if ok := r.only(c3, "obj_ok"); ok["success"] != false || ok["uses"] != nil {
		t.Fatalf("a missed squeeze answered %v", ok)
	}
	if len(*got) != 2 {
		t.Fatalf("a miss credited %v", *got)
	}
	// The next game day: everyone may squeeze again.
	r.mod.roll = func() float64 { return 0.1 }
	r.now = r.now.Add(time.Duration(gameDayMs) * time.Millisecond)
	r.act(a, 3, "chicken:0", "squeeze", nil)
	if ok := r.only(a, "obj_ok"); ok["success"] != true || num(objOf(ok, "chicken:0")["sq"]) != 1 {
		t.Fatalf("a new day's squeeze answered %v", ok)
	}
}

func TestMilkNeedsYourOwnMassageAndEveryoneSeesIt(t *testing.T) {
	r := newObjRig(t)
	got := r.credited()
	bf := sharedWorld.streets[defaultStreet]["butterfly:0"]
	a := r.player(1, "Ada", defaultStreet, bf.x, bf.y)
	b := r.player(2, "Bo", defaultStreet, bf.x, bf.y)
	r.act(a, 1, "butterfly:0", "milk", nil)
	if no := r.only(a, "obj_no"); no["code"] != "needs_massage" || no["message"] != butterflyNoWarmup {
		t.Fatalf("milk before a massage answered %v", no)
	}
	r.act(a, 2, "butterfly:0", "massage", nil)
	r.only(a, "obj_ok")
	r.now = r.now.Add(time.Second)
	r.act(a, 3, "butterfly:0", "milk", map[string]any{"skill": "animalkinship_2"})
	ok := r.only(a, "obj_ok")
	if ok["success"] != true || num(objOf(ok, "butterfly:0")["mk"]) != 1 || num(objOf(ok, "butterfly:0")["ms"]) != 1 {
		t.Fatalf("Ada's milk answered %v", ok)
	}
	var evs []string
	for _, m := range r.frames(b, "obj_ev") {
		evs = append(evs, m["ev"].(string))
	}
	if strings.Join(evs, ",") != "massage,milk" {
		t.Fatalf("Bo saw %v", evs)
	}
	// Ada's massage is not Bo's warmup; Animal Kinship VI needs none.
	r.now = r.now.Add(time.Second)
	r.act(b, 1, "butterfly:0", "milk", nil)
	if no := r.only(b, "obj_no"); no["code"] != "needs_massage" {
		t.Fatalf("Bo's milk on Ada's massage answered %v", no)
	}
	r.act(b, 2, "butterfly:0", "milk", map[string]any{"skill": "animalkinship_6"})
	if ok := r.only(b, "obj_ok"); ok["success"] != true || num(ok["limit"]) != 2 {
		t.Fatalf("Bo's AK VI milk answered %v", ok)
	}
	if strings.Join(*got, ",") != "1:take:milk_butterflyx2,2:take:milk_butterflyx4" {
		t.Fatalf("credited %v", *got)
	}
	// A flyer is milked from anywhere along the street (every street Butterfly flies, ticket 25).
	fl := sharedWorld.streets[defaultStreet]["butterfly:2"]
	far2 := r.player(4, "Di", defaultStreet, fl.x+creatureReachX+10, fl.y)
	r.act(far2, 1, "butterfly:2", "massage", nil)
	r.only(far2, "obj_ok")
}

func TestAChickenSitsOnOneEggForEveryoneAndHatchesItForItsOwner(t *testing.T) {
	r, l := usesRig(t)
	got := r.credited()
	ch := sharedWorld.streets[defaultStreet]["chicken:1"]
	a := r.player(1, "Ada", defaultStreet, ch.x, ch.y)
	b := r.player(2, "Bo", defaultStreet, ch.x, ch.y)
	r.act(a, 1, "chicken:1", "incubate", map[string]any{"c": "chicken_egg"})
	r.advance(0)
	if no := r.only(a, "obj_no"); no["code"] != "no_item" || no["obj"].(map[string]any)["inc"] != nil {
		t.Fatalf("an egg Ada lacks answered %v", no)
	}
	l.give(1, "chicken_egg", 1)
	l.give(2, "piggy_egg", 1)
	r.act(a, 2, "chicken:1", "incubate", map[string]any{"c": "chicken_egg"})
	r.advance(0)
	ok := r.only(a, "obj_ok")
	inc, _ := objOf(ok, "chicken:1")["inc"].(map[string]any)
	if inc == nil || inc["egg"] != "chicken_egg" || num(inc["by"]) != 1 || num(inc["in"]) != 60000 || ok["use"] == nil || num(objOf(ok, "chicken:1")["hold"]) != 60000 {
		t.Fatalf("Ada's incubation answered %v", ok)
	}
	r.drain(b)
	r.act(b, 1, "chicken:1", "incubate", map[string]any{"c": "piggy_egg"})
	r.advance(0)
	if no := r.only(b, "obj_no"); no["code"] != "busy" || no["message"] != chickenBusy {
		t.Fatalf("a second egg answered %v", no)
	}
	r.act(b, 2, "chicken:1", "squeeze", nil)
	if no := r.only(b, "obj_no"); no["code"] != "sitting" || no["message"] != chickenSitting {
		t.Fatalf("a squeeze on a sitting Chicken answered %v", no)
	}
	if l.held[2]["piggy_egg"] != 1 {
		t.Fatal("Bo's egg was taken")
	}
	r.advance(60 * time.Second)
	var hatched bool
	for _, m := range r.frames(b, "obj_ev") {
		hatched = hatched || (m["ev"] == "hatched" && num(m["by"]) == 1)
	}
	if !hatched || strings.Join(*got, ",") != "1:take:chickx1" {
		t.Fatalf("the hatch: seen %v, credited %v", hatched, *got)
	}
	// Bo's egg: he walks off before it hatches, and it is lost.
	r.act(b, 3, "chicken:1", "incubate", map[string]any{"c": "piggy_egg"})
	r.advance(0)
	r.only(b, "obj_ok")
	r.send(b, map[string]any{"t": "join", "street": "GA5101HF7F429V5", "x": 100, "y": 100})
	r.advance(61 * time.Second)
	var lost bool
	for _, m := range r.frames(a, "obj_ev") {
		lost = lost || (m["ev"] == "lost" && num(m["by"]) == 2)
	}
	if !lost || len(*got) != 1 {
		t.Fatalf("a hatch with its owner gone: lost %v, credited %v", lost, *got)
	}
}

func TestABatterflysFoodCounterIsEveryones(t *testing.T) {
	r, l := usesRig(t)
	got := r.credited()
	var street string
	var spot *objSpot
	for tsid, spots := range sharedWorld.streets {
		if s := spots["batterfly:0"]; s != nil && (street == "" || tsid < street) {
			street, spot = tsid, s
		}
	}
	a := r.player(1, "Ada", street, spot.x, spot.y)
	b := r.player(2, "Bo", street, spot.x, spot.y)
	l.give(1, "grain", 10)
	l.give(2, "grain", 10)
	// Ten Grain (base cost 1 each): 10, no Guano yet.
	r.act(a, 1, "batterfly:0", "feed", map[string]any{"c": "grain", "n": 10})
	r.advance(0)
	ok := r.only(a, "obj_ok")
	if num(ok["guano"]) != 0 || num(objOf(ok, "batterfly:0")["food"]) != 10 {
		t.Fatalf("Ada's feed answered %v", ok)
	}
	// Bo's five more tip the shared counter to 15: one Guano, his.
	r.now = r.now.Add(5 * time.Second)
	r.act(b, 1, "batterfly:0", "feed", map[string]any{"c": "grain", "n": 5})
	r.advance(0)
	ok = r.only(b, "obj_ok")
	if num(ok["guano"]) != 1 || num(objOf(ok, "batterfly:0")["food"]) != 0 || strings.Join(*got, ",") != "2:take:guanox1" {
		t.Fatalf("Bo's feed answered %v, credited %v", ok, *got)
	}
	r.act(a, 2, "batterfly:0", "feed", map[string]any{"c": "pick", "n": 1})
	r.advance(0)
	if no := r.only(a, "obj_no"); no["code"] != "not_food" {
		t.Fatalf("a Pick answered %v", no)
	}
	if batterflyGuano(50, nil) != 2 || batterflyGuano(50, map[string]bool{"guano1": true}) != 3 || batterflyGuano(80, map[string]bool{"guano2": true}) != 5 || batterflyGuano(100, nil) != 3 || batterflyGuano(14, nil) != 0 {
		t.Fatal("the Guano thresholds")
	}
}

func TestAHoldStillsThePathForEveryone(t *testing.T) {
	r := newObjRig(t)
	ob := &liveObj{spot: &objSpot{id: "chicken:0", kind: "chicken"}}
	r.mod.hold(ob, 2*time.Second)
	if ob.lag != 2000 || !ob.holdEnd.Equal(r.now.Add(2*time.Second)) {
		t.Fatalf("a hold: lag %d", ob.lag)
	}
	// A hold within a hold extends it by what is new.
	r.now = r.now.Add(time.Second)
	r.mod.hold(ob, 3*time.Second)
	if ob.lag != 4000 {
		t.Fatalf("an extended hold: lag %d", ob.lag)
	}
	// Path time: frozen at (holdEnd - lag) the whole while.
	if ob.holdEnd.UnixMilli()-ob.lag != r.now.Add(-time.Second).UnixMilli() {
		t.Fatal("the path did not stand still from the first hold")
	}
	r.mod.hold(ob, time.Second)
	if ob.lag != 4000 {
		t.Fatal("a shorter hold inside a longer one changed the lag")
	}
}

// Lane PIGSTUCK (Austin, 2026-11-01, Groddle Forest Junction: Chickens "hop, like they're restarting
// their animation from the other side"): a menu open on a shared Chicken stopped it only on that
// player's screen while its path ran on, so it jumped ahead when the menu closed and the others saw
// it walk. A "wait" holds it for everyone (npc.js onInteractionStarting, npc_chicken.js onWaitStart).
// G755 (#331): Larceny Ladder's Butterflies have their spots high on the street (512 and 789 px down),
// but every page draws them along the flight floor (js/street-creatures.js flyerAt): about 1,880 and
// 1,837, the floor under them 1,970 and 1,949. A player on the bottom floor under one, more than
// 1,000 px below its spot, massages it and holds it (wait) like anyone else.
func TestAButterflyIsReachedWhereThePageDrawsItOnATallStreet(t *testing.T) {
	const ladder = "GCR12SD8J4K1PCV"
	r := newObjRig(t)
	for _, c := range []struct {
		id      string
		spotY   float64
		x, feet float64 // the floor under it, where a player stands
	}{{"butterfly:0", 512.3, 1402.5, 1969.7}, {"butterfly:1", 788.7, 495, 1949.4}} {
		bf := sharedWorld.streets[ladder][c.id]
		if bf == nil || !bf.fly || bf.x != c.x || bf.y != c.spotY {
			t.Fatalf("Larceny Ladder's %s: %+v", c.id, bf)
		}
		if c.feet-bf.y <= creatureReachY {
			t.Fatalf("%s: the case needs a player further below the spot than the old reach", c.id)
		}
	}
	a := r.player(1, "Ada", ladder, 1402.5, 1969.7)
	r.send(a, map[string]any{"t": "obj_sync"})
	r.drain(a)
	r.act(a, 1, "butterfly:0", "wait", nil)
	if c := objOf(r.only(a, "objs"), "butterfly:0"); num(c["hold"]) != float64(creatureWait.Milliseconds()) {
		t.Fatalf("the wait holds it for everyone: %v", c)
	}
	r.act(a, 2, "butterfly:0", "massage", nil)
	if ok := r.only(a, "obj_ok"); ok["verb"] != "massage" {
		t.Fatalf("the massage answered %v", ok)
	}
	b := r.player(2, "Bo", ladder, 495, 1949.4)
	r.drain(b)
	r.act(b, 1, "butterfly:1", "massage", nil)
	r.only(b, "obj_ok")
	// A Chicken on the same street keeps its reach up and down.
	ch := sharedWorld.streets[ladder]["chicken:0"]
	cy := r.player(3, "Cy", ladder, ch.x, ch.y-creatureReachY-10)
	r.act(cy, 1, "chicken:0", "squeeze", nil)
	if no := r.only(cy, "obj_no"); no["code"] != "far" {
		t.Fatalf("a Chicken far above answered %v", no)
	}
}

func TestAChickenWaitsForEveryoneWhileAPlayerIsAtIt(t *testing.T) {
	r := newObjRig(t)
	ch := sharedWorld.streets[defaultStreet]["chicken:0"]
	a := r.player(1, "Ada", defaultStreet, ch.x, ch.y)
	b := r.player(2, "Bo", defaultStreet, ch.x+80, ch.y)
	r.send(a, map[string]any{"t": "obj_sync"})
	r.send(b, map[string]any{"t": "obj_sync"})
	r.drain(a)
	r.drain(b)
	waitMs := float64(creatureWait.Milliseconds())
	r.act(a, 1, "chicken:0", "wait", nil)
	for _, cl := range []*Client{a, b} {
		m := r.only(cl, "objs")
		if c := objOf(m, "chicken:0"); num(c["hold"]) != waitMs || num(c["lag"]) != waitMs {
			t.Fatalf("the wait as heard: %v", m)
		}
	}
	// Ada's menu stays open: each wait holds it on from now, the lag grows by what is new.
	r.now = r.now.Add(700 * time.Millisecond)
	r.act(a, 2, "chicken:0", "wait", nil)
	if c := objOf(r.only(b, "objs"), "chicken:0"); num(c["hold"]) != waitMs || num(c["lag"]) != waitMs+700 {
		t.Fatalf("a second wait: %v", c)
	}
	r.drain(a)
	// A Batterfly waits for everyone too (npc_batterfly.js onWaitStart 1074-1081), now that it flies
	// the whole street (lane flyk); a far player is refused a Chicken.
	var bfStreet string
	var bf *objSpot
	for tsid, spots := range sharedWorld.streets {
		if s := spots["batterfly:0"]; s != nil && (bfStreet == "" || tsid < bfStreet) {
			bfStreet, bf = tsid, s
		}
	}
	cy := r.player(3, "Cy", bfStreet, bf.x, bf.y)
	r.act(cy, 1, "batterfly:0", "wait", nil)
	if c := objOf(r.only(cy, "objs"), "batterfly:0"); num(c["hold"]) != waitMs {
		t.Fatalf("a Batterfly's wait: %v", c)
	}
	far := r.player(4, "Di", defaultStreet, ch.x+creatureReachX+10, ch.y)
	r.act(far, 1, "chicken:0", "wait", nil)
	if no := r.only(far, "obj_no"); no["code"] != "far" {
		t.Fatalf("a far wait answered %v", no)
	}
	// Once nobody is at it, the hold runs out and the path goes on from where it stood.
	r.now = r.now.Add(5 * time.Second)
	r.send(a, map[string]any{"t": "obj_sync"})
	if c := objOf(r.only(a, "objs"), "chicken:0"); num(c["hold"]) != 0 || num(c["lag"]) != waitMs+700 {
		t.Fatalf("after the wait: %v", c)
	}
}

// Austin 2026-11-01 (lane CHICKLOOP): "I'm still seeing chickens jump around." The player's screen
// stops a Chicken when its menu opens, a trip before the wait reaches the server: the hold starts
// where that screen stopped it, so it carries on from there for everyone (npc_chicken.js onWaitStart
// 1635-1643, onWaitEnd 1626-1633).
func TestAWaitHoldsTheChickenWhereThePlayersScreenStoppedIt(t *testing.T) {
	r := newObjRig(t)
	ch := sharedWorld.streets[defaultStreet]["chicken:0"]
	a := r.player(1, "Ada", defaultStreet, ch.x, ch.y)
	b := r.player(2, "Bo", defaultStreet, ch.x+80, ch.y)
	r.send(a, map[string]any{"t": "obj_sync"})
	r.send(b, map[string]any{"t": "obj_sync"})
	r.drain(a)
	r.drain(b)
	// The path's clock on the server: now minus lag (nothing held yet, lag 0).
	clock := func(lag float64) int64 { return r.now.UnixMilli() - int64(lag) }
	waitMs := float64(creatureWait.Milliseconds())
	// Ada's screen stopped it 180 ms ago (its path clock then); the wait arrives now.
	r.act(a, 1, "chicken:0", "wait", map[string]any{"at": clock(0) - 180})
	c := objOf(r.only(b, "objs"), "chicken:0")
	if num(c["hold"]) != waitMs || num(c["lag"]) != waitMs+180 {
		t.Fatalf("the first wait: %v", c)
	}
	// Where it stands for everyone: the hold's end minus lag = where Ada's screen stopped it.
	frozen := r.now.UnixMilli() + int64(num(c["hold"])) - int64(num(c["lag"]))
	if frozen != clock(0)-180 {
		t.Fatalf("held at %d, Ada stopped it at %d", frozen, clock(0)-180)
	}
	r.drain(a)
	// Her next waits keep it there: an "at" while it is held moves nothing back.
	r.now = r.now.Add(700 * time.Millisecond)
	r.act(a, 2, "chicken:0", "wait", map[string]any{"at": frozen})
	c = objOf(r.only(b, "objs"), "chicken:0")
	if got := r.now.UnixMilli() + int64(num(c["hold"])) - int64(num(c["lag"])); got != frozen || num(c["lag"]) != waitMs+880 {
		t.Fatalf("a second wait: %v", c)
	}
	r.drain(a)
	// Bo opens it too, from a screen that drew it a little further on: it stays where it stands.
	r.now = r.now.Add(100 * time.Millisecond)
	r.act(b, 1, "chicken:0", "wait", map[string]any{"at": frozen + 40})
	c = objOf(r.only(a, "objs"), "chicken:0")
	if got := r.now.UnixMilli() + int64(num(c["hold"])) - int64(num(c["lag"])); got != frozen {
		t.Fatalf("Bo's wait moved it: %v", c)
	}
	r.drain(b)
	// Both leave: once the hold runs out it walks on from there.
	r.now = r.now.Add(5 * time.Second)
	r.send(a, map[string]any{"t": "obj_sync"})
	c = objOf(r.only(a, "objs"), "chicken:0")
	// The path's clock is now = where it stood plus the time since the last hold ran out.
	if lastEnd := r.now.Add(-5*time.Second).UnixMilli() + creatureWait.Milliseconds(); num(c["hold"]) != 0 || clock(num(c["lag"])) != frozen+r.now.UnixMilli()-lastEnd {
		t.Fatalf("after the waits: %v", c)
	}
	held := int64(num(c["lag"]))
	// A stale or forged "at" moves nothing: from the future, or further back than creatureWaitBack.
	r.act(a, 3, "chicken:0", "wait", map[string]any{"at": clock(float64(held)) + 500})
	if c = objOf(r.only(b, "objs"), "chicken:0"); num(c["lag"]) != float64(held)+waitMs {
		t.Fatalf("a wait from the future: %v", c)
	}
	r.drain(a)
	r.now = r.now.Add(5 * time.Second)
	held = int64(num(c["lag"]))
	r.act(a, 4, "chicken:0", "wait", map[string]any{"at": clock(float64(held)) - creatureWaitBack.Milliseconds() - 1})
	if c = objOf(r.only(b, "objs"), "chicken:0"); num(c["lag"]) != float64(held)+waitMs {
		t.Fatalf("a wait from too long ago: %v", c)
	}
	r.drain(a)
	// An old page (no "at") holds it from now, as before.
	r.now = r.now.Add(5 * time.Second)
	held = int64(num(c["lag"]))
	r.act(a, 5, "chicken:0", "wait", nil)
	if c = objOf(r.only(b, "objs"), "chicken:0"); num(c["lag"]) != float64(held)+waitMs {
		t.Fatalf("a wait without at: %v", c)
	}
}

func TestANibbleIsHeldToTheDailyLimitAndCreditsItsMeat(t *testing.T) {
	r := newObjRig(t)
	got := r.credited()
	pig := sharedWorld.streets[defaultStreet]["pig:2"]
	a := r.player(1, "Ada", defaultStreet, pig.x, pig.y)
	r.act(a, 1, "pig:2", "pet", nil)
	r.only(a, "obj_ok")
	r.act(a, 2, "pig:2", "nibble", map[string]any{"skill": "animalkinship_2"})
	if ok := r.only(a, "obj_ok"); ok["success"] != true {
		t.Fatalf("the nibble answered %v", ok)
	}
	r.now = r.now.Add(time.Second)
	r.act(a, 3, "pig:2", "nibble", map[string]any{"skill": "animalkinship_2"})
	if no := r.only(a, "obj_no"); no["code"] != "daily_limit" {
		t.Fatalf("a second nibble answered %v", no)
	}
	if strings.Join(*got, ",") != "1:take:meatx2" {
		t.Fatalf("credited %v", *got)
	}
}

func TestStreetAnimalsOutliveARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "objects.json")
	r := newObjRigAt(t, path, time.UnixMilli(gameEpochMs+1000*gameDayMs+3_600_000))
	ch := sharedWorld.streets[defaultStreet]["chicken:0"]
	a := r.player(1, "Ada", defaultStreet, ch.x, ch.y)
	r.mod.roll = func() float64 { return 0.1 }
	r.act(a, 1, "chicken:0", "squeeze", nil)
	r.only(a, "obj_ok")
	// The egg goes in from beside chicken:2 (the street's layout puts its Chickens wherever its floors allow).
	ch2 := sharedWorld.streets[defaultStreet]["chicken:2"]
	b := r.player(2, "Bea", defaultStreet, ch2.x, ch2.y)
	r.act(b, 2, "chicken:2", "incubate", map[string]any{"c": "butterfly_egg"})
	r.advance(0)
	r.only(b, "obj_ok")
	r.mod.save()
	r2 := r.restart(path, r.now.Add(10*time.Second))
	a2 := r2.player(1, "Ada", defaultStreet, ch.x, ch.y)
	c := syncOf(r2, a2, "chicken:0")
	if num(c["lag"]) != 2500 || num(c["sq"]) != 1 {
		t.Fatalf("after a restart chicken:0 reads %v", c)
	}
	inc, _ := syncOf(r2, a2, "chicken:2")["inc"].(map[string]any)
	if inc == nil || num(inc["in"]) != 50000 {
		t.Fatalf("after a restart the egg reads %v", inc)
	}
	r2.act(a2, 1, "chicken:0", "squeeze", nil)
	if no := r2.only(a2, "obj_no"); no["code"] != "daily_limit" {
		t.Fatalf("Ada's squeeze after a restart answered %v", no)
	}
	r2.advance(51 * time.Second)
	if syncOf(r2, a2, "chicken:2")["inc"] != nil {
		t.Fatal("the egg did not hatch after the restart")
	}
}

// The cost of the street animals: a street's snapshot with every animal on it touched, and the
// whole world's animals in memory and on disk (go test -run TestStreetAnimalCost -v).
func TestStreetAnimalCost(t *testing.T) {
	r := newObjRig(t)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	start := time.Now()
	n := 0
	for street, spots := range sharedWorld.streets {
		for _, s := range spots {
			if !isCreature(s.kind) {
				continue
			}
			ob := r.mod.get(street, s)
			r.mod.hold(ob, creatureHold)
			ob.use(int64(n%50+1), "squeeze")
			ob.usesDay = r.mod.today()
			n++
		}
	}
	touch := time.Since(start)
	runtime.GC()
	runtime.ReadMemStats(&after)
	start = time.Now()
	sync := 0
	cl := r.player(1, "Ada", defaultStreet, 0, 0)
	for i := 0; i < 100; i++ {
		r.send(cl, map[string]any{"t": "obj_sync"})
		sync += len(r.drain(cl))
		r.mod.limits = map[int64]*objBucket{}
	}
	snap := time.Since(start) / 100
	path := filepath.Join(t.TempDir(), "objects.json")
	r.mod.path = path
	start = time.Now()
	r.mod.save()
	saveT := time.Since(start)
	st, _ := os.Stat(path)
	t.Logf("%d street animals touched in %v, %.1f KB held; one street's snapshot %v; the state file %.0f KB written in %v",
		n, touch, float64(after.HeapAlloc-before.HeapAlloc)/1024, snap, float64(st.Size())/1024, saveT)
	if n < 3000 || snap > 50*time.Millisecond {
		t.Fatalf("%d animals, snapshot %v", n, snap)
	}
}

// Lane flyk (2026-11-24, "street butterflies and batterflies seeming to loop spawn"): every page
// flies a Batterfly at random over the whole street in the 400 px over the floor (npc_batterfly.js
// flyAround 1039-1052, the game's js/street-creatures.js flierAt; tests/flier-wander.test.js keeps
// every path inside the street). The server keeps no flyer's place, so a verb on any Batterfly is
// taken from anywhere on its street, up and down too, as a Butterfly's (G755): a player under it a
// street's width from its spot holds it. Its Guano pile stays at its spot, and so does pickup's reach.
func TestABatterflyIsReachedAnywhereItFliesOnItsStreet(t *testing.T) {
	r := newObjRig(t)
	id := int64(10)
	n := 0
	streets := make([]string, 0, len(sharedWorld.streets))
	for tsid := range sharedWorld.streets {
		streets = append(streets, tsid)
	}
	sort.Strings(streets)
	for _, tsid := range streets {
		for sid, spot := range sharedWorld.streets[tsid] {
			if spot.kind != "batterfly" {
				continue
			}
			if rx, ry := creatureReach(spot); !math.IsInf(rx, 1) || !math.IsInf(ry, 1) {
				t.Fatalf("%s %s reach %v, %v", tsid, sid, rx, ry)
			}
			for _, d := range [][2]float64{{-20000, 0}, {20000, 0}, {-9000, -3000}, {9000, 3000}} {
				id++
				cl := r.player(id, "Ada", tsid, spot.x+d[0], spot.y+d[1])
				r.act(cl, 1, sid, "wait", nil)
				for _, m := range r.drain(cl) {
					if m["t"] == "obj_no" {
						t.Fatalf("%s %s from %v: %v", tsid, sid, d, m)
					}
				}
			}
			n++
		}
	}
	if n < 100 {
		t.Fatalf("only %d Batterflies checked", n)
	}
	// Its pile is where it always was: a pickup from across the street is too far.
	var street string
	var spot *objSpot
	for _, tsid := range streets {
		if s := sharedWorld.streets[tsid]["batterfly:0"]; s != nil {
			street, spot = tsid, s
			break
		}
	}
	far := r.player(id+1, "Bo", street, spot.x+creatureReachX+10, spot.y)
	r.act(far, 1, "batterfly:0", "pickup", nil)
	if no := r.only(far, "obj_no"); no["code"] != "far" {
		t.Fatalf("a far pickup answered %v", no)
	}
}

func TestSlowConnectionWaitAndRewindBounds(t *testing.T) {
	if creatureWait != 2500*time.Millisecond || creatureWaitBack != 4*time.Second {
		t.Fatalf("wait window = %v / back = %v, want 2.5s / 4s", creatureWait, creatureWaitBack)
	}
	r := newObjRig(t)
	ch := sharedWorld.streets[defaultStreet]["chicken:0"]
	a := r.player(1, "Ada", defaultStreet, ch.x, ch.y)
	r.send(a, map[string]any{"t": "obj_sync"})
	r.drain(a)

	// A slow wait arriving 3.5 s after the client paused (within 4 s creatureWaitBack) rewinds cleanly.
	stopClock := r.now.UnixMilli() - 3500
	r.act(a, 1, "chicken:0", "wait", map[string]any{"at": stopClock})
	c := objOf(r.only(a, "objs"), "chicken:0")
	if gotHold, gotLag := int64(num(c["hold"])), int64(num(c["lag"])); gotHold != 2500 || gotLag != 6000 {
		t.Fatalf("3.5s rewind wait: hold=%d lag=%d, want 2500/6000", gotHold, gotLag)
	}
	if frozen := r.now.UnixMilli() + int64(num(c["hold"])) - int64(num(c["lag"])); frozen != stopClock {
		t.Fatalf("frozen path clock = %d, want %d", frozen, stopClock)
	}

	// Past the 4 s bound (4001 ms): does not rewind.
	r.now = r.now.Add(10 * time.Second)
	ob := r.mod.get(defaultStreet, ch)
	lagBefore := ob.lag
	r.mod.rewindCreature(ob, r.now.UnixMilli()-lagBefore-creatureWaitBack.Milliseconds()-1)
	if ob.lag != lagBefore {
		t.Fatalf("rewind past creatureWaitBack shifted lag from %d to %d", lagBefore, ob.lag)
	}
	// Future at: does not advance or rewind.
	r.mod.rewindCreature(ob, r.now.UnixMilli()-lagBefore+100)
	if ob.lag != lagBefore {
		t.Fatalf("future at shifted lag from %d to %d", lagBefore, ob.lag)
	}
	// Active hold: rewindCreature is a no-op so another player's stale at cannot shift it.
	r.mod.hold(ob, time.Second)
	lagHeld := ob.lag
	r.mod.rewindCreature(ob, r.now.UnixMilli()-lagHeld-500)
	if ob.lag != lagHeld {
		t.Fatalf("active hold shifted lag from %d to %d", lagHeld, ob.lag)
	}
}

func TestSlowConnectionAnimalVerbsRewindAndHold(t *testing.T) {
	// 1. tendCreature hit AND miss (squeeze on Chicken, massage on Butterfly)
	r := newObjRig(t)
	ch := sharedWorld.streets[defaultStreet]["chicken:0"]
	bf := sharedWorld.streets[defaultStreet]["butterfly:0"]
	pig := sharedWorld.streets[defaultStreet]["pig:2"]
	a := r.player(1, "Ada", defaultStreet, ch.x, ch.y)
	b := r.player(2, "Bo", defaultStreet, bf.x, bf.y)
	pCl := r.player(3, "Cy", defaultStreet, pig.x, pig.y)

	// Hit squeeze after 1.8 s transit delay (no active hold)
	r.mod.roll = func() float64 { return 0.1 }
	stopHit := r.now.UnixMilli() - 1800
	r.act(a, 1, "chicken:0", "squeeze", map[string]any{"at": stopHit})
	ok := r.only(a, "obj_ok")
	st := objOf(ok, "chicken:0")
	if ok["success"] != true || int64(num(st["hold"])) != creatureHold.Milliseconds() {
		t.Fatalf("hit squeeze: %v", ok)
	}
	if frozen := r.now.UnixMilli() + int64(num(st["hold"])) - int64(num(st["lag"])); frozen != stopHit {
		t.Fatalf("hit squeeze frozen = %d, want %d", frozen, stopHit)
	}

	// Missed squeeze after wait expired (3 s later): rewinds AND holds creatureHold without consuming a use
	r.now = r.now.Add(10 * time.Second)
	r.mod.roll = func() float64 { return 0.99 }
	obCh := r.mod.get(defaultStreet, ch)
	stopMiss := r.now.UnixMilli() - obCh.lag - 2200
	r.act(b, 1, "chicken:0", "squeeze", map[string]any{"at": stopMiss})
	ok = r.only(b, "obj_ok")
	st = objOf(ok, "chicken:0")
	if ok["success"] != false || ok["uses"] != nil || int64(num(st["hold"])) != creatureHold.Milliseconds() {
		t.Fatalf("missed squeeze must rewind and hold without using: %v", ok)
	}
	if frozen := r.now.UnixMilli() + int64(num(st["hold"])) - int64(num(st["lag"])); frozen != stopMiss {
		t.Fatalf("missed squeeze frozen = %d, want %d", frozen, stopMiss)
	}

	// Butterfly massage and milk: both rewind and hold creatureHold
	stopBf := r.now.UnixMilli() - 1500
	r.act(b, 2, "butterfly:0", "massage", map[string]any{"at": stopBf})
	ok = r.only(b, "obj_ok")
	st = objOf(ok, "butterfly:0")
	if ok["success"] != true || int64(num(st["hold"])) != creatureHold.Milliseconds() {
		t.Fatalf("massage hit: %v", ok)
	}
	if frozen := r.now.UnixMilli() + int64(num(st["hold"])) - int64(num(st["lag"])); frozen != stopBf {
		t.Fatalf("massage hit frozen = %d, want %d", frozen, stopBf)
	}
	r.now = r.now.Add(10 * time.Second)
	obBf := r.mod.get(defaultStreet, bf)
	stopMilk := r.now.UnixMilli() - obBf.lag - 1900
	r.act(b, 3, "butterfly:0", "milk", map[string]any{"at": stopMilk})
	ok = r.only(b, "obj_ok")
	st = objOf(ok, "butterfly:0")
	if ok["success"] != true || int64(num(st["hold"])) != creatureHold.Milliseconds() {
		t.Fatalf("milk hit: %v", ok)
	}
	if frozen := r.now.UnixMilli() + int64(num(st["hold"])) - int64(num(st["lag"])); frozen != stopMilk {
		t.Fatalf("milk hit frozen = %d, want %d", frozen, stopMilk)
	}

	// 2. tendPig: pet (hit + miss), nibble (hit), feed (no ledger), name
	r.mod.roll = func() float64 { return 0.0 }
	stopPig := r.now.UnixMilli() - 2000
	r.act(pCl, 1, "pig:2", "pet", map[string]any{"at": stopPig})
	ok = r.only(pCl, "obj_ok")
	st = objOf(ok, "pig:2")
	if ok["success"] != true || int64(num(st["hold"])) != creatureHold.Milliseconds() {
		t.Fatalf("pig pet hit: %v", ok)
	}
	if frozen := r.now.UnixMilli() + int64(num(st["hold"])) - int64(num(st["lag"])); frozen != stopPig {
		t.Fatalf("pig pet frozen = %d, want %d", frozen, stopPig)
	}

	r.now = r.now.Add(10 * time.Second)
	obPig := r.mod.get(defaultStreet, pig)
	stopNibble := r.now.UnixMilli() - obPig.lag - 1900
	r.act(pCl, 2, "pig:2", "nibble", map[string]any{"at": stopNibble})
	ok = r.only(pCl, "obj_ok")
	st = objOf(ok, "pig:2")
	if ok["success"] != true || int64(num(st["hold"])) != creatureHold.Milliseconds() {
		t.Fatalf("pig nibble hit: %v", ok)
	}
	if frozen := r.now.UnixMilli() + int64(num(st["hold"])) - int64(num(st["lag"])); frozen != stopNibble {
		t.Fatalf("pig nibble frozen = %d, want %d", frozen, stopNibble)
	}

	r.now = r.now.Add(10 * time.Second)
	obPig = r.mod.get(defaultStreet, pig)
	stopFeed := r.now.UnixMilli() - obPig.lag - 2400
	r.act(pCl, 3, "pig:2", "feed", map[string]any{"at": stopFeed})
	ok = r.only(pCl, "obj_ok")
	st = objOf(ok, "pig:2")
	if int64(num(st["hold"])) != creatureHold.Milliseconds() {
		t.Fatalf("pig feed: %v", ok)
	}
	if frozen := r.now.UnixMilli() + int64(num(st["hold"])) - int64(num(st["lag"])); frozen != stopFeed {
		t.Fatalf("pig feed frozen = %d, want %d", frozen, stopFeed)
	}

	r.now = r.now.Add(10 * time.Second)
	obPig = r.mod.get(defaultStreet, pig)
	stopName := r.now.UnixMilli() - obPig.lag - 1700
	r.act(pCl, 4, "pig:2", "name", map[string]any{"name": "Wilbur", "perks": []string{"ak5"}, "at": stopName})
	ok = r.only(pCl, "obj_ok")
	st = objOf(ok, "pig:2")
	if int64(num(st["hold"])) != creatureHold.Milliseconds() {
		t.Fatalf("pig name: %v", ok)
	}
	if frozen := r.now.UnixMilli() + int64(num(st["hold"])) - int64(num(st["lag"])); frozen != stopName {
		t.Fatalf("pig name frozen = %d, want %d", frozen, stopName)
	}

	// Missed pig pet rewinds without holding (preserving TestStreetPiggiesWalkAPath contract)
	r.now = r.now.Add(10 * time.Second)
	r.mod.roll = func() float64 { return 0.9999 }
	obPig = r.mod.get(defaultStreet, pig)
	stopPigMiss := r.now.UnixMilli() - obPig.lag - 1600
	delete(obPig.uses, pCl.ID()) // her one pet of it today was the hit above
	r.act(pCl, 5, "pig:2", "pet", map[string]any{"at": stopPigMiss})
	ok = r.only(pCl, "obj_ok")
	st = objOf(ok, "pig:2")
	if ok["success"] != false || int64(num(st["hold"])) != 0 {
		t.Fatalf("pig pet miss: %v", ok)
	}
	if clockNow := r.now.UnixMilli() - int64(num(st["lag"])); clockNow != stopPigMiss {
		t.Fatalf("pig pet miss clock = %d, want %d", clockNow, stopPigMiss)
	}

	// 3. Ledger-backed verbs: askIncubate, askBatterfly, and askFeed
	r2, l := usesRig(t)
	ch1 := sharedWorld.streets[defaultStreet]["chicken:1"]
	incCl := r2.player(1, "Ada", defaultStreet, ch1.x, ch1.y)
	l.give(1, "chicken_egg", 1)
	stopInc := r2.now.UnixMilli() - 2500
	r2.act(incCl, 1, "chicken:1", "incubate", map[string]any{"c": "chicken_egg", "at": stopInc})
	r2.advance(0)
	ok = r2.only(incCl, "obj_ok")
	st = objOf(ok, "chicken:1")
	if int64(num(st["hold"])) != 60000 {
		t.Fatalf("askIncubate: %v", ok)
	}
	if frozen := r2.now.UnixMilli() + int64(num(st["hold"])) - int64(num(st["lag"])); frozen != stopInc {
		t.Fatalf("askIncubate frozen = %d, want %d", frozen, stopInc)
	}

	var batStreet string
	var batSpot *objSpot
	for tsid, spots := range sharedWorld.streets {
		if s := spots["batterfly:0"]; s != nil && (batStreet == "" || tsid < batStreet) {
			batStreet, batSpot = tsid, s
		}
	}
	batCl := r2.player(2, "Bo", batStreet, batSpot.x, batSpot.y)
	l.give(2, "grain", 5)
	stopBat := r2.now.UnixMilli() - 3100
	r2.act(batCl, 1, "batterfly:0", "feed", map[string]any{"c": "grain", "n": 5, "at": stopBat})
	r2.advance(0)
	ok = r2.only(batCl, "obj_ok")
	st = objOf(ok, "batterfly:0")
	if int64(num(st["hold"])) != batterflyChew.Milliseconds() {
		t.Fatalf("askBatterfly: %v", ok)
	}
	if frozen := r2.now.UnixMilli() + int64(num(st["hold"])) - int64(num(st["lag"])); frozen != stopBat {
		t.Fatalf("askBatterfly frozen = %d, want %d", frozen, stopBat)
	}

	// askFeed on Piggy with ledger (crop goes through ledger)
	pig2 := sharedWorld.streets[defaultStreet]["pig:2"]
	pigCl := r2.player(3, "Cy", defaultStreet, pig2.x, pig2.y)
	l.give(3, "corn", 1)
	stopAskFeed := r2.now.UnixMilli() - 2900
	r2.act(pigCl, 1, "pig:2", "feed", map[string]any{"c": "corn", "n": 1, "at": stopAskFeed})
	r2.advance(0)
	ok = r2.only(pigCl, "obj_ok")
	st = objOf(ok, "pig:2")
	if int64(num(st["hold"])) != creatureHold.Milliseconds() {
		t.Fatalf("askFeed: %v", ok)
	}
	if frozen := r2.now.UnixMilli() + int64(num(st["hold"])) - int64(num(st["lag"])); frozen != stopAskFeed {
		t.Fatalf("askFeed frozen = %d, want %d", frozen, stopAskFeed)
	}
}

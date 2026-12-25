package main

import (
	"path/filepath"
	"testing"
	"time"
)

// W147: the life of a shared Chicken and Butterfly (npc_chicken.js 1641-1672, npc_butterfly.js 1533-1562).

const ak7 = "animalkinship_7"

// leave sets how much life an animal has left, as if the rest had been used.
func (r *objRig) leave(street, id string, left int) *liveObj {
	ob := r.mod.get(street, sharedWorld.streets[street][id])
	ob.lifeUsed = animalLife[ob.spot.kind] - left
	return ob
}

func (r *objRig) nextDay() {
	today := gameEpochMs + (r.mod.today()+1)*gameDayMs
	r.advance(time.UnixMilli(today).Sub(r.now) + time.Second)
}

func TestASqueezeUsesLifeAndTheLastOneAscendsForEveryoneOnce(t *testing.T) {
	r := newObjRig(t)
	ch := sharedWorld.streets[defaultStreet]["chicken:0"]
	a := r.player(1, "Ada", defaultStreet, ch.x, ch.y)
	b := r.player(2, "Bo", defaultStreet, ch.x+80, ch.y)
	r.act(a, 1, "chicken:0", "squeeze", map[string]any{"skill": ak7})
	if ok := r.only(a, "obj_ok"); ok["ascend"] != nil || r.mod.streets[defaultStreet]["chicken:0"].lifeUsed != 1 {
		t.Fatalf("a whole life at first, one point a squeeze: %v", ok)
	}
	ob := r.leave(defaultStreet, "chicken:0", 1)
	ob.userName, ob.namer, ob.namedAt = "Betty", 1, r.now
	r.drain(b)
	// Ada and Bo squeeze at the same moment: the first to land gets it, the other nothing.
	r.act(a, 2, "chicken:0", "squeeze", map[string]any{"skill": ak7})
	r.act(b, 1, "chicken:0", "squeeze", map[string]any{"skill": ak7})
	ok := r.only(a, "obj_ok")
	if c := objOf(ok, "chicken:0"); ok["ascend"] != true || c["gone"] != true || num(c["going"]) != 6000 || num(c["hold"]) != 6000 {
		t.Fatalf("the last squeeze: %v", ok)
	}
	var no map[string]any
	seen := false
	for _, m := range r.drain(b) {
		if m["t"] == "objs" && objOf(m, "chicken:0")["gone"] == true {
			seen = true
		}
		if m["t"] == "obj_no" {
			no = m
		}
	}
	if !seen || no == nil || no["code"] != "gone" || no["ascend"] != nil {
		t.Fatalf("Bo sees it go and is refused: %v %v", seen, no)
	}
	// Asked again (the same request, or any other verb): nothing more, ever.
	for i, verb := range []string{"squeeze", "squeeze", "incubate", "name"} {
		r.now = r.now.Add(time.Second)
		r.act(a, 2+i, "chicken:0", verb, map[string]any{"skill": ak7, "c": "chicken_egg", "name": "Bob", "perks": []string{"ak5"}})
		if no := r.only(a, "obj_no"); no["code"] != "gone" {
			t.Fatalf("%s on one that is gone: %v", verb, no)
		}
	}
	// A page that comes later finds it gone, with no goodbye to play.
	r.advance(10 * time.Second)
	c := r.player(3, "Cy", defaultStreet, ch.x, ch.y)
	r.send(c, map[string]any{"t": "obj_sync"})
	if o := objOf(r.only(c, "objs"), "chicken:0"); o["gone"] != true || o["going"] != nil {
		t.Fatalf("Cy's snapshot: %v", o)
	}
	// The next game day a new one is there, whole and unnamed.
	r.drain(a)
	r.nextDay()
	back := false
	for _, m := range r.drain(a) {
		if o := objOf(m, "chicken:0"); m["t"] == "objs" && o != nil && o["gone"] == nil && o["name"] == nil {
			back = true
		}
	}
	if !back || ob.lifeUsed != 0 || ob.userName != "" {
		t.Fatalf("back at the next game day, a new one: %v %+v", back, ob.lifeUsed)
	}
	r.act(a, 9, "chicken:0", "squeeze", map[string]any{"skill": ak7})
	if ok := r.only(a, "obj_ok"); ok["success"] != true || ok["ascend"] != nil {
		t.Fatalf("a squeeze of the new one: %v", ok)
	}
}

// npc_chicken.js 1649-1653: the only one of its class on a public street never wears out.
func TestAStreetsLastChickenLivesOn(t *testing.T) {
	r := newObjRig(t)
	ch := sharedWorld.streets[defaultStreet]["chicken:0"]
	a := r.player(1, "Ada", defaultStreet, ch.x, ch.y)
	n := 0
	for id, s := range sharedWorld.streets[defaultStreet] {
		if s.kind == "chicken" && id != "chicken:0" {
			n++
			ob := r.leave(defaultStreet, id, 1)
			ob.goneDay, ob.goneWhy = r.mod.today(), "ascend"
		}
	}
	if n == 0 {
		t.Fatal("the street has others")
	}
	ob := r.leave(defaultStreet, "chicken:0", 1)
	for i := 1; i <= 3; i++ {
		r.now = r.now.Add(5 * time.Second)
		r.act(a, i, "chicken:0", "squeeze", map[string]any{"skill": ak7})
		if ok := r.only(a, "obj_ok"); ok["success"] != true || ok["ascend"] != nil || ob.lifeUsed != animalLife["chicken"]-1 {
			t.Fatalf("squeeze %d of the last one: %v %d", i, ok, ob.lifeUsed)
		}
	}
}

// A milking by hand takes 2 (1212), a massage nothing; a song gives 1, 2 or 3 back, once a game day a
// player, never past a whole life (641-655, 837-856).
func TestMilkingAButterflyAndSingingToIt(t *testing.T) {
	r := newObjRig(t)
	bf := sharedWorld.streets[defaultStreet]["butterfly:0"]
	a := r.player(1, "Ada", defaultStreet, bf.x, bf.y)
	b := r.player(2, "Bo", defaultStreet, bf.x, bf.y)
	used := func() int { return r.mod.streets[defaultStreet]["butterfly:0"].lifeUsed }
	step := func(cl *Client, req int, verb, skill string) map[string]any {
		r.now = r.now.Add(5 * time.Second)
		r.act(cl, req, "butterfly:0", verb, map[string]any{"skill": skill})
		for _, m := range r.drain(cl) {
			if m["t"] == "obj_ok" || m["t"] == "obj_no" {
				return m
			}
		}
		t.Fatalf("%s: no answer", verb)
		return nil
	}
	step(b, 1, "sing_to", ak7)
	if used() != 0 {
		t.Fatalf("a whole life is no longer for a song: %d", used())
	}
	step(a, 1, "massage", "")
	if used() != 0 {
		t.Fatal("a massage takes none")
	}
	step(a, 2, "milk", ak7)
	step(a, 3, "milk", ak7)
	if used() != 4 {
		t.Fatalf("two milkings: %d", used())
	}
	if ok := step(a, 4, "sing_to", "animalkinship_6"); ok["t"] != "obj_ok" || used() != 1 {
		t.Fatalf("a song at Animal Kinship VI gives 3: %v %d", ok, used())
	}
	if no := step(a, 5, "sing_to", ak7); no["t"] != "obj_no" || no["code"] != "daily_limit" || used() != 1 {
		t.Fatalf("once a game day: %v %d", no, used())
	}
	r.leave(defaultStreet, "butterfly:0", 2)
	r.nextDay()
	r.drain(a)
	if ok := step(a, 6, "milk", ak7); ok["ascend"] != true || objOf(ok, "butterfly:0")["gone"] != true {
		t.Fatalf("the last milking: %v", ok)
	}
	if no := step(b, 2, "sing_to", ak7); no["code"] != "gone" {
		t.Fatalf("no song brings it back: %v", no)
	}
}

// npc_chicken.js 926: an egg hatched takes ten, and the end of the life is on the hatch, once.
func TestHatchingAnEggTakesTenOfAChickensLife(t *testing.T) {
	r, l := usesRig(t)
	got := r.credited()
	ch := sharedWorld.streets[defaultStreet]["chicken:0"]
	a := r.player(1, "Ada", defaultStreet, ch.x, ch.y)
	l.give(1, "chicken_egg", 2)
	r.act(a, 1, "chicken:0", "incubate", map[string]any{"c": "chicken_egg"})
	r.advance(0)
	r.advance(61 * time.Second)
	if u := r.mod.streets[defaultStreet]["chicken:0"].lifeUsed; u != 10 {
		t.Fatalf("a hatch: %d", u)
	}
	r.leave(defaultStreet, "chicken:0", 10)
	r.drain(a)
	r.act(a, 2, "chicken:0", "incubate", map[string]any{"c": "chicken_egg"})
	r.advance(0)
	r.advance(61 * time.Second)
	n := 0
	for _, m := range r.frames(a, "obj_ev") {
		if m["ev"] == "hatched" && m["ascend"] == true && num(m["by"]) == 1 {
			n++
		}
	}
	if n != 1 || len(*got) != 2 {
		t.Fatalf("the last hatch still gives its Chick, and says so once: %d %v", n, *got)
	}
}

// Life used up, and one that has gone, last through a restart; a file from before has whole lives.
func TestAnimalLifeIsKeptAcrossARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "objects.json")
	r := newObjRig(t).restart(path, time.UnixMilli(gameEpochMs+1000*gameDayMs+3_600_000))
	ch := sharedWorld.streets[defaultStreet]["chicken:0"]
	a := r.player(1, "Ada", defaultStreet, ch.x, ch.y)
	r.act(a, 1, "chicken:0", "squeeze", map[string]any{"skill": ak7})
	r.leave(defaultStreet, "chicken:1", 7)
	gone := r.leave(defaultStreet, "chicken:2", 1)
	r.now = r.now.Add(5 * time.Second)
	r.drain(a)
	r.act(a, 2, "chicken:2", "squeeze", map[string]any{"skill": ak7})
	if ok := r.only(a, "obj_ok"); ok["ascend"] != true {
		t.Fatalf("the last squeeze: %v", ok)
	}
	if !gone.ascended() || !r.mod.save() {
		t.Fatal("saved")
	}
	flushStateWrites(path)
	r2 := r.restart(path, r.now.Add(time.Minute))
	r2.player(1, "Ada", defaultStreet, ch.x, ch.y)
	room := r2.mod.streets[defaultStreet]
	if room["chicken:0"].lifeUsed != 1 || room["chicken:1"].lifeUsed != animalLife["chicken"]-7 || !room["chicken:2"].ascended() {
		t.Fatalf("after a restart: %d %d %v", room["chicken:0"].lifeUsed, room["chicken:1"].lifeUsed, room["chicken:2"].ascended())
	}
	r2.nextDay()
	if ob := r2.mod.streets[defaultStreet]["chicken:2"]; ob != nil && (ob.ascended() || ob.lifeUsed != 0) {
		t.Fatal("the day timer brings it back after a restart too")
	}
	if ob := r2.mod.revive(ch, &objRec{Kind: "chicken", Lag: 5}); ob.lifeUsed != 0 || ob.ascended() {
		t.Fatal("a record from before W147 is a whole life")
	}
}

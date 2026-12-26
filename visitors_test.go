package main

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

const (
	visStreet   = "GA510OD56BH2CBJ" // 4000 x 1000, the Rube and the Frog
	visSavanna  = "GA5101HF7F429V5" // Empty Via 5, Baqala: 6000 x 1000, a Juju Bandit too
	visNoStreet = "GNOWHERE"
)

// newVisitorRig is rare_vendor_test.go's rig with the visitors and the block lists.
func newVisitorRig(t *testing.T, more ...moduleFactory) *rareRig {
	t.Helper()
	r := &rareRig{now: time.Unix(1_800_000_000, 0)}
	saved := modules
	modules = append([]moduleFactory{newVisitors}, more...)
	t.Cleanup(func() { modules = saved })
	r.hub = NewHub(func() time.Time { return r.now })
	r.hub.afterFunc = func(d time.Duration, fn func()) func() bool {
		ft := &toyTimer{at: r.now.Add(d), fn: fn}
		r.timers = append(r.timers, ft)
		return func() bool { ft.stopped = true; return true }
	}
	return r
}

func rubeAt(x, y float64) map[string]any {
	return map[string]any{"t": "visitor", "kind": "rube", "look": "", "clip": "walk", "x": x, "y": y, "dir": -1}
}

func TestEverybodyOnTheStreetSeesAVisitorAndLaterArrivalsToo(t *testing.T) {
	r := newVisitorRig(t)
	ada := joinAt(r.hub, 1, "Ada", visStreet, 100, 500)
	hello := lastOf(t, ada, "visitors")
	if fmt.Sprint(hello["kinds"]) != "[frog rube]" || len(hello["list"].([]any)) != 0 || hello["street"] != visStreet {
		t.Fatalf("on arrival: %v", hello)
	}
	bo := joinAt(r.hub, 2, "Bo", visStreet, 200, 500)
	drain(bo)
	// The name and the id are the socket's, whatever the frame says.
	f := rubeAt(812.34, 640)
	f["name"], f["id"], f["street"] = "Mallory", 99, "GELSE"
	send(r.hub, ada, f)
	got := lastOf(t, bo, "visitor")
	if got["name"] != "Ada" || got["id"] != float64(1) || got["street"] != visStreet || got["kind"] != "rube" || got["clip"] != "walk" || got["x"] != 812.3 || got["dir"] != float64(-1) {
		t.Fatalf("Bo sees %v", got)
	}
	noneOf(t, ada, "visitor") // never back to its own player
	cy := joinAt(r.hub, 3, "Cy", visStreet, 200, 500)
	list := lastOf(t, cy, "visitors")["list"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["name"] != "Ada" || list[0].(map[string]any)["x"] != 812.3 {
		t.Fatalf("Cy arrives to %v", list)
	}
	drain(bo)
	send(r.hub, ada, map[string]any{"t": "visitor_end", "kind": "rube"})
	for _, cl := range []*Client{bo, cy} {
		if g := lastOf(t, cl, "visitor_gone"); g["why"] != "done" || g["id"] != float64(1) || g["kind"] != "rube" {
			t.Fatalf("gone: %v", g)
		}
	}
	// Ended twice says nothing more.
	send(r.hub, ada, map[string]any{"t": "visitor_end", "kind": "rube"})
	noneOf(t, bo, "visitor_gone")
}

func TestAVisitorLeavesWithItsPlayer(t *testing.T) {
	r := newVisitorRig(t)
	ada := joinAt(r.hub, 1, "Ada", visStreet, 100, 500)
	bo := joinAt(r.hub, 2, "Bo", visStreet, 200, 500)
	leave := []func(){
		func() { send(r.hub, ada, map[string]any{"t": "join", "street": visSavanna, "x": 1, "y": 1}) },
		func() { send(r.hub, ada, map[string]any{"t": "leave"}) },
		func() { r.hub.Disconnect(ada) },
	}
	for i, go_ := range leave {
		r.now = r.now.Add(10 * time.Second) // within joinRate (hub.go)
		send(r.hub, ada, map[string]any{"t": "join", "street": visStreet, "x": 100, "y": 500})
		send(r.hub, ada, rubeAt(300, 500))
		lastOf(t, bo, "visitor")
		go_()
		if g := lastOf(t, bo, "visitor_gone"); g["why"] != "left" {
			t.Fatalf("way %d: %v", i, g)
		}
		cy := joinAt(r.hub, 3, "Cy", visStreet, 0, 0)
		if l := lastOf(t, cy, "visitors")["list"].([]any); len(l) != 0 {
			t.Fatalf("way %d: still listed: %v", i, l)
		}
		r.hub.Disconnect(cy)
		drain(bo)
	}
	// A new socket in place of the old one: the old one's visitor goes, and the new one may tell it again.
	ada = joinAt(r.hub, 1, "Ada", visStreet, 100, 500)
	send(r.hub, ada, rubeAt(300, 500))
	drain(bo)
	again := joinAt(r.hub, 1, "Ada", visStreet, 100, 500)
	send(r.hub, again, rubeAt(310, 500))
	fr := frames(bo)
	if len(kinds(fr, "visitor_gone")) != 1 || len(kinds(fr, "visitor")) != 1 {
		t.Fatalf("a replaced socket: %v", fr)
	}
}

func TestOnlyTheTablesWordsPlacesAndStreets(t *testing.T) {
	r := newVisitorRig(t)
	ada := joinAt(r.hub, 1, "Ada", visStreet, 100, 500)
	bo := joinAt(r.hub, 2, "Bo", visStreet, 200, 500)
	drain(bo)
	bad := []map[string]any{
		{"kind": "npc_piggy"}, {"kind": "deimaginator"}, {"kind": "smuggler", "look": "red_1", "clip": "idleWithBox"}, {"kind": ""},
		{"kind": "juju", "look": "red_blue", "clip": "walk"}, // no Savanna street
		{"look": "gold"}, {"clip": "dance"}, {"clip": "idleWithBox"},
		{"x": nil}, {"y": nil}, {"x": -1.0}, {"x": 4001.0}, {"y": -1.0}, {"y": 1001.0}, {"x": "12"},
	}
	for _, b := range bad {
		r.now = r.now.Add(time.Second)
		f := rubeAt(300, 500)
		for k, v := range b {
			f[k] = v
		}
		send(r.hub, ada, f)
		noneOf(t, bo, "visitor")
	}
	// The Frog flies in and out over the edges, no further than frogMargin.
	frog := map[string]any{"t": "visitor", "kind": "frog", "look": "red_box", "clip": "move", "x": -200, "y": -300, "dir": 1}
	send(r.hub, ada, frog)
	lastOf(t, bo, "visitor")
	frog["y"] = -801
	send(r.hub, ada, frog)
	noneOf(t, bo, "visitor")
	// A street visitors never come to, and a home: nothing on arrival, nothing passed on.
	drain(ada)
	for _, street := range []string{visNoStreet, "HOME_1", "PARTY_AB12"} {
		send(r.hub, ada, map[string]any{"t": "join", "street": street, "x": 1, "y": 1})
		send(r.hub, bo, map[string]any{"t": "join", "street": street, "x": 1, "y": 1})
		drain(bo)
		noneOf(t, ada, "visitors")
		send(r.hub, ada, rubeAt(10, 10))
		noneOf(t, bo, "visitor")
		r.now = r.now.Add(time.Minute)
	}
}

func TestAVisitorsLineIsAWordNeverText(t *testing.T) {
	r := newVisitorRig(t)
	ada := joinAt(r.hub, 1, "Ada", visSavanna, 100, 500)
	if k := fmt.Sprint(lastOf(t, ada, "visitors")["kinds"]); k != "[frog juju rube]" {
		t.Fatalf("the Savanna: %s", k)
	}
	bo := joinAt(r.hub, 2, "Bo", visSavanna, 200, 500)
	juju := map[string]any{"t": "visitor", "kind": "juju", "look": "red_blue", "clip": "idle1", "x": 10, "y": 10, "dir": 1, "say": "steal3", "item": "paper"}
	send(r.hub, ada, juju)
	if g := lastOf(t, bo, "visitor"); g["say"] != "steal3" || g["item"] != "paper" {
		t.Fatalf("line: %v", g)
	}
	// Someone arriving after it was said doesn't hear it.
	cy := joinAt(r.hub, 3, "Cy", visSavanna, 200, 500)
	if v := lastOf(t, cy, "visitors")["list"].([]any)[0].(map[string]any); v["say"] != nil {
		t.Fatalf("said again: %v", v)
	}
	juju["say"], juju["item"] = "buy my stuff at example.com", "a rude word"
	send(r.hub, ada, juju)
	if g := lastOf(t, bo, "visitor"); g["say"] != nil || g["item"] != nil {
		t.Fatalf("free text went out: %v", g)
	}
	juju["say"], juju["item"] = "got", "A Rude Word"
	send(r.hub, ada, juju)
	if g := lastOf(t, bo, "visitor"); g["say"] != "got" || g["item"] != nil {
		t.Fatalf("item: %v", g)
	}
	// Past sayBurst the line is lost, not the visitor.
	send(r.hub, ada, juju)
	drain(bo)
	send(r.hub, ada, juju)
	if g := lastOf(t, bo, "visitor"); g["say"] != nil {
		t.Fatalf("no pace on lines: %v", g)
	}
}

func TestAFloodOfVisitorsIsPaced(t *testing.T) {
	r := newVisitorRig(t)
	ada := joinAt(r.hub, 1, "Ada", visStreet, 100, 500)
	bo := joinAt(r.hub, 2, "Bo", visStreet, 200, 500)
	drain(bo)
	for i := 0; i < 200; i++ {
		send(r.hub, ada, rubeAt(float64(i), 500))
	}
	if n := len(kinds(frames(bo), "visitor")); n != visitorBurst {
		t.Fatalf("%d frames of a burst of 200", n)
	}
	r.now = r.now.Add(time.Second)
	for i := 0; i < 200; i++ {
		send(r.hub, ada, rubeAt(float64(i), 500))
	}
	if n := len(kinds(frames(bo), "visitor")); n != 10 {
		t.Fatalf("%d a second", n)
	}
	// One of each kind, and no flicker: ended, the next one waits out visitorEvery.
	send(r.hub, ada, map[string]any{"t": "visitor_end", "kind": "rube"})
	r.now = r.now.Add(time.Second)
	drain(bo)
	send(r.hub, ada, rubeAt(5, 500))
	if r.now.Sub(time.Unix(1_800_000_000, 0)) >= visitorEvery {
		t.Fatal("the test waited too long")
	}
	noneOf(t, bo, "visitor")
	r.now = r.now.Add(visitorEvery)
	send(r.hub, ada, rubeAt(5, 500))
	lastOf(t, bo, "visitor")
}

func TestAVisitorStandsNoLongerThanItsLife(t *testing.T) {
	r := newVisitorRig(t)
	ada := joinAt(r.hub, 1, "Ada", visStreet, 100, 500)
	bo := joinAt(r.hub, 2, "Bo", visStreet, 200, 500)
	send(r.hub, ada, rubeAt(5, 500))
	drain(bo)
	r.run(r.now.Add(visitorLife))
	if g := lastOf(t, bo, "visitor_gone"); g["why"] != "old" {
		t.Fatalf("%v", g)
	}
	cy := joinAt(r.hub, 3, "Cy", visStreet, 0, 0)
	if l := lastOf(t, cy, "visitors")["list"].([]any); len(l) != 0 {
		t.Fatalf("still listed: %v", l)
	}
	// Its game goes on telling it: nobody sees it until that visit has ended.
	send(r.hub, ada, rubeAt(9, 500))
	noneOf(t, bo, "visitor")
	send(r.hub, ada, map[string]any{"t": "visitor_end", "kind": "rube"})
	noneOf(t, bo, "visitor_gone")
	send(r.hub, ada, rubeAt(9, 500))
	lastOf(t, bo, "visitor")
}

func TestABlockedPlayersVisitorIsNotSeen(t *testing.T) {
	blocks := map[[2]int64]bool{{2, 1}: true, {1, 3}: true} // Bo blocks Ada, Ada blocks Cy
	r := newVisitorRig(t, func(*Hub) Module { return blockStub(blocks) })
	ada := joinAt(r.hub, 1, "Ada", visStreet, 100, 500)
	bo := joinAt(r.hub, 2, "Bo", visStreet, 200, 500)
	cy := joinAt(r.hub, 3, "Cy", visStreet, 200, 500)
	di := joinAt(r.hub, 4, "Di", visStreet, 200, 500)
	send(r.hub, ada, rubeAt(5, 500))
	noneOf(t, bo, "visitor")
	noneOf(t, cy, "visitor")
	lastOf(t, di, "visitor")
	send(r.hub, bo, map[string]any{"t": "join", "street": visStreet, "x": 1, "y": 1})
	if l := lastOf(t, bo, "visitors")["list"].([]any); len(l) != 0 {
		t.Fatalf("listed to a blocker: %v", l)
	}
}

type blockStub map[[2]int64]bool

func (b blockStub) Register(r *Registry) {
	r.Provide("buddies.ignoring", func(a, c int64) bool { return b[[2]int64{a, c}] })
}

// Players coming, going and telling at once, for go test -race.
func TestVisitorsFromManySocketsAtOnce(t *testing.T) {
	saved := modules
	modules = []moduleFactory{newVisitors}
	t.Cleanup(func() { modules = saved })
	hub := NewHub(time.Now)
	var wg sync.WaitGroup
	for id := int64(1); id <= 8; id++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				cl := joinAt(hub, id, "P", visStreet, 1, 1)
				send(hub, cl, rubeAt(float64(i), 500))
				send(hub, cl, map[string]any{"t": "visitor_end", "kind": "rube"})
				send(hub, cl, map[string]any{"t": "visitor", "kind": "frog", "look": "blue_box", "clip": "idle", "x": 5, "y": 5})
				drain(cl)
				hub.Disconnect(cl)
			}
		}()
	}
	wg.Wait()
	hub.mu.Lock()
	defer hub.mu.Unlock()
	if len(hub.streets) != 0 {
		t.Fatal("somebody is still there")
	}
}

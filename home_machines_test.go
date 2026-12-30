package main

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"
)

// fakeMachines stands in for the site's groddle/v1/homes/machines.
type fakeMachines struct {
	calls  []machineAct
	answer machineAnswer
}

func (f *fakeMachines) homeMachine(a machineAct) machineAnswer {
	f.calls = append(f.calls, a)
	return f.answer
}

type machineRig struct {
	*homesRig
	mach    *homeMachines
	site    *fakeMachines
	pending []func()
}

func newMachineRig(t *testing.T) *machineRig {
	machine := json.RawMessage(`{"id":"hm-00000000000000aa","class":"fuelmaker","rx":120,"fuel":50,"music":true,"job":null,"waiting":[]}`)
	r := &machineRig{homesRig: &homesRig{t: t, now: time.Unix(1_700_000_000, 0), ign: &fakeIgnores{ign: map[[2]int64]bool{}}}, site: &fakeMachines{answer: machineAnswer{Status: "settled", Machine: machine, Now: 1}}}
	savedSecret := homesSecretForTest
	homesSecretForTest = homesTestSecret
	saved := modules
	modules = []moduleFactory{
		func(h *Hub) Module { r.m = newHomes(h).(*homes); return r.m },
		func(h *Hub) Module { r.mach = newHomeMachines(h).(*homeMachines); return r.mach },
		func(h *Hub) Module { return r.ign },
	}
	r.hub = NewHub(func() time.Time { return r.now })
	modules = saved
	homesSecretForTest = savedSecret
	r.hub.afterFunc = func(d time.Duration, fn func()) func() bool {
		tm := &rigTimer{d: d, fn: fn}
		r.timers = append(r.timers, tm)
		return func() bool { was := !tm.stopped; tm.stopped = true; return was }
	}
	r.mach.site = r.site
	r.mach.spawn = func(fn func()) { r.pending = append(r.pending, fn) }
	n := 0
	r.mach.newID = func() string { n++; return strings.Repeat("0", 15) + string(rune('0'+n)) }
	return r
}

func (r *machineRig) settle() {
	for len(r.pending) > 0 {
		fn := r.pending[0]
		r.pending = r.pending[1:]
		fn()
	}
	r.fire(0)
}

// onHerStreet puts Ada (7) on her own home street, Bo (9) and Cy (11) visiting it.
func (r *machineRig) onHerStreet() (ada, bo, cy *Client) {
	ada, bo, cy = r.connect(7, "Ada"), r.connect(9, "Bo"), r.connect(11, "Cy")
	r.join(ada, home(7))
	r.pass(bo, 7, "Ada", false)
	r.join(bo, home(7))
	r.pass(cy, 7, "Ada", false)
	r.join(cy, home(7))
	drain(ada)
	drain(bo)
	drain(cy)
	return ada, bo, cy
}

func TestTheOwnerSetsAMachineDownAndEveryoneSeesIt(t *testing.T) {
	r := newMachineRig(t)
	ada, bo, cy := r.onHerStreet()
	r.do(ada, map[string]any{"t": "home_machine", "req": 1, "owner": 7, "verb": "place", "class": "fuelmaker", "rx": 120, "fuel": 50})
	if got := drain(ada); len(got) != 0 {
		t.Fatalf("nothing until the site answers: %v", got)
	}
	r.settle()
	if len(r.site.calls) != 1 {
		t.Fatalf("one call: %v", r.site.calls)
	}
	c := r.site.calls[0]
	if c.Op != "hm-0000000000000001" || c.Owner != 7 || c.Actor != 7 || c.Verb != "place" || c.Class != "fuelmaker" || c.Rx == nil || *c.Rx != 120 || c.Fuel == nil || *c.Fuel != 50 {
		t.Fatalf("the call names the place: %+v", c)
	}
	f := only(t, drain(ada), "home_machine_done")
	if f["status"] != "settled" || f["req"] != float64(1) || f["op"] != "hm-0000000000000001" || f["machine"].(map[string]any)["class"] != "fuelmaker" {
		t.Fatalf("Ada is answered: %v", f)
	}
	for _, who := range []*Client{bo, cy} {
		a := only(t, drain(who), "home_machine_changed")
		if a["owner"] != float64(7) || a["verb"] != "place" || a["by"].(map[string]any)["name"] != "Ada" || a["machine"].(map[string]any)["rx"] != float64(120) {
			t.Fatalf("the visitors see it: %v", a)
		}
	}
}

func TestOnlyTheOwnerSetsOneDownAndOnlyOnHerStreet(t *testing.T) {
	r := newMachineRig(t)
	ada, bo, _ := r.onHerStreet()
	r.do(bo, map[string]any{"t": "home_machine", "req": 1, "owner": 7, "verb": "place", "class": "fuelmaker", "rx": 120})
	if f := only(t, drain(bo), "home_machine_done"); f["why"] != "own" {
		t.Fatalf("a visitor can't set one down on her street: %v", f)
	}
	r.do(bo, map[string]any{"t": "home_machine", "req": 1, "owner": 9, "verb": "place", "class": "fuelmaker", "rx": 120})
	if f := only(t, drain(bo), "home_machine_done"); f["why"] != "away" {
		t.Fatalf("nor on his own while he stands on hers: %v", f)
	}
	r.join(ada, "LA5101HF7F429V")
	drain(ada)
	r.do(ada, map[string]any{"t": "home_machine", "req": 1, "owner": 7, "verb": "place", "class": "fuelmaker", "rx": 120})
	if f := only(t, drain(ada), "home_machine_done"); f["why"] != "away" {
		t.Fatalf("never on a public street: %v", f)
	}
	if len(r.site.calls) != 0 {
		t.Fatalf("the site is never asked: %v", r.site.calls)
	}
}

// HOMES2: in the house and on a Tower floor too; the site hears the place, and only those standing there see it.
func TestMachinesStandInTheHouseAndTheTower(t *testing.T) {
	r := newMachineRig(t)
	ada, bo, cy := r.onHerStreet()
	if p, _ := machinePlace("TOWER_7_3", 7); p != "tower:3" {
		t.Fatalf("a Tower floor: %q", p)
	}
	for _, s := range []string{"TOWER_9_3", "HOUSE_9", "HOME_9", "TOWER_7_x", "LA5101HF7F429V", ""} {
		if p, _ := machinePlace(s, 7); p != "" {
			t.Fatalf("%s is not Ada's home: %q", s, p)
		}
	}
	r.join(ada, house(7))
	r.pass(bo, 7, "Ada", true)
	r.join(bo, house(7))
	drain(ada)
	drain(bo)
	drain(cy)
	r.do(ada, map[string]any{"t": "home_machine", "req": 1, "owner": 7, "verb": "place", "class": "woodworker", "rx": 300})
	r.settle()
	if c := r.site.calls[0]; c.Place != "house" || c.Verb != "place" {
		t.Fatalf("the site hears it is the house: %+v", c)
	}
	only(t, drain(ada), "home_machine_done")
	if a := only(t, drain(bo), "home_machine_changed"); a["verb"] != "place" {
		t.Fatalf("a key-holder in the house sees it: %v", a)
	}
	if got := drain(cy); len(got) != 0 {
		t.Fatalf("Cy on the street is not told of the house's machine: %v", got)
	}
	r.join(cy, "TOWER_7_2")
	drain(cy)
	drain(ada)
	drain(bo)
	r.do(cy, map[string]any{"t": "home_machine", "req": 2, "owner": 7, "verb": "refuel", "id": "hm-00000000000000aa"})
	r.settle()
	if c := r.site.calls[1]; c.Place != "tower:2" || c.Actor != 11 {
		t.Fatalf("a visitor on her Tower's third floor: %+v", c)
	}
	only(t, drain(cy), "home_machine_done")
	if a := only(t, drain(ada), "home_machine_changed"); a["verb"] != "refuel" {
		t.Fatalf("the owner is told wherever she is: %v", a)
	}
	if got := drain(bo); len(got) != 0 {
		t.Fatalf("Bo in the house is not: %v", got)
	}
}

// G1249 (#669): a machine on an upper floor of the house. Glitch's house was one location (every
// floor of it), so a machine stood and ran on any floor; here the floor is HOUSE_<owner>_<floor>,
// which whoever may enter the house reaches (R5, G1313), and the site hears "house:<floor>".
func TestMachinesStandOnAnUpperFloorOfTheHouse(t *testing.T) {
	r := newMachineRig(t)
	for street, place := range map[string]string{"HOUSE_7_1": "house:1", "HOUSE_7_2": "house:2", "HOUSE_7": "house"} {
		if p, s := machinePlace(street, 7); p != place || s != street {
			t.Fatalf("%s: %q %q", street, p, s)
		}
	}
	for _, s := range []string{"HOUSE_9_1", "HOUSE_7_3", "HOUSE_7_0"} {
		if p, _ := machinePlace(s, 7); p != "" {
			t.Fatalf("%s is not an upper floor of Ada's house: %q", s, p)
		}
	}
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.join(ada, "HOUSE_7_1")
	r.pass(bo, 7, "Ada", true)
	r.join(bo, house(7))
	drain(ada)
	drain(bo)
	for i, verb := range []map[string]any{
		{"verb": "place", "class": "woodworker", "rx": 400},
		{"verb": "use", "id": "hm-00000000000000aa", "key": "board", "qty": 2},
		{"verb": "collect", "id": "hm-00000000000000aa"},
		{"verb": "take", "id": "hm-00000000000000aa"},
	} {
		frame := map[string]any{"t": "home_machine", "req": i + 1, "owner": 7}
		for k, v := range verb {
			frame[k] = v
		}
		r.do(ada, frame)
		r.settle()
		if c := r.site.calls[i]; c.Place != "house:1" || c.Verb != verb["verb"] || c.Actor != 7 {
			t.Fatalf("the site hears the second floor: %+v", c)
		}
		if a := only(t, drain(ada), "home_machine_done"); a["status"] != "settled" {
			t.Fatalf("%v: %v", verb["verb"], a)
		}
	}
	if got := drain(bo); len(got) != 0 {
		t.Fatalf("Bo on the ground floor is not told of the second floor's machine: %v", got)
	}
	// Bo cannot reach it from the ground floor: there it is the house's place, which the site matches to the row.
	r.do(bo, map[string]any{"t": "home_machine", "req": 9, "owner": 7, "verb": "refuel", "id": "hm-00000000000000aa"})
	r.settle()
	if c := r.site.calls[len(r.site.calls)-1]; c.Place != "house" {
		t.Fatalf("an act from the ground floor names the ground floor: %+v", c)
	}
	// R5 (G1313): the key-holder walks upstairs and uses it there, as on the ground floor.
	drain(bo)
	r.now = r.now.Add(time.Minute)
	r.join(bo, "HOUSE_7_1")
	if f := drain(bo); f[0]["t"] != "street" {
		t.Fatalf("Bo goes upstairs: %v", f)
	}
	r.do(bo, map[string]any{"t": "home_machine", "req": 10, "owner": 7, "verb": "refuel", "id": "hm-00000000000000aa"})
	r.settle()
	if c := r.site.calls[len(r.site.calls)-1]; c.Place != "house:1" || c.Actor != 9 {
		t.Fatalf("the site hears Bo on the second floor: %+v", c)
	}
}

func TestMachineActsMustBeWellFormed(t *testing.T) {
	r := newMachineRig(t)
	ada, bo, _ := r.onHerStreet()
	cases := []struct {
		who *Client
		msg map[string]any
	}{
		{ada, map[string]any{"t": "home_machine", "req": 1, "owner": 7, "verb": "place", "class": "still", "rx": 120}},
		{ada, map[string]any{"t": "home_machine", "req": 1, "owner": 7, "verb": "place", "class": "fuelmaker"}},
		{ada, map[string]any{"t": "home_machine", "req": 1, "owner": 7, "verb": "place", "class": "fuelmaker", "rx": 999999}},
		{ada, map[string]any{"t": "home_machine", "req": 1, "owner": 7, "verb": "place", "class": "fuelmaker", "rx": 0, "fuel": 500}},
		{bo, map[string]any{"t": "home_machine", "req": 1, "owner": 7, "verb": "use", "id": "hm-00000000000000aa", "key": "fuel_cell", "qty": 0}},
		{bo, map[string]any{"t": "home_machine", "req": 1, "owner": 7, "verb": "use", "id": "nope", "key": "fuel_cell", "qty": 1}},
		{bo, map[string]any{"t": "home_machine", "req": 1, "owner": 7, "verb": "dance", "id": "hm-00000000000000aa"}},
		{bo, map[string]any{"t": "home_machine", "req": 1, "owner": 7, "verb": "collect"}},
	}
	for _, c := range cases {
		r.do(c.who, c.msg)
		if f := only(t, drain(c.who), "home_machine_done"); f["status"] != "refused" || f["why"] != "bad" {
			t.Fatalf("%v: refused, got %v", c.msg, f)
		}
	}
	if len(r.site.calls) != 0 {
		t.Fatalf("the site is never asked: %v", r.site.calls)
	}
}

func TestAVisitorUsesTheMachineAndTheOwnerAnywhereIsTold(t *testing.T) {
	r := newMachineRig(t)
	ada, bo, cy := r.onHerStreet()
	r.join(ada, "LA5101HF7F429V")
	drain(ada)
	drain(bo)
	drain(cy)
	r.do(bo, map[string]any{"t": "home_machine", "req": 4, "owner": 7, "verb": "use", "id": "hm-00000000000000aa", "key": "fuel_cell", "qty": 2, "rx": 5, "class": "woodworker"})
	r.settle()
	c := r.site.calls[0]
	if c.Verb != "use" || c.Actor != 9 || c.Key != "fuel_cell" || c.Qty != 2 || c.Class != "" || c.Rx != nil {
		t.Fatalf("a use names the recipe and the count, nothing else: %+v", c)
	}
	only(t, drain(bo), "home_machine_done")
	for _, who := range []*Client{ada, cy} {
		only(t, drain(who), "home_machine_changed")
	}
}

func TestAPayAnsweredWithARefusalStillTellsTheStreet(t *testing.T) {
	r := newMachineRig(t)
	ada, bo, _ := r.onHerStreet()
	r.site.answer = machineAnswer{Status: "refused", Why: "busy", Text: "Someone else is using this. 4 seconds remaining.", Paid: json.RawMessage(`[{"user":11,"amount":7}]`)}
	r.do(bo, map[string]any{"t": "home_machine", "req": 2, "owner": 7, "verb": "collect", "id": "hm-00000000000000aa"})
	r.settle()
	if f := only(t, drain(bo), "home_machine_done"); f["status"] != "refused" || f["why"] != "busy" {
		t.Fatalf("Bo hears the site's refusal: %v", f)
	}
	if a := only(t, drain(ada), "home_machine_changed"); a["verb"] != "check" || a["paid"] == nil {
		t.Fatalf("the owner hears of the job the site settled on the way: %v", a)
	}
	r.site.answer = machineAnswer{Status: "refused", Why: "nothing", Text: "There is nothing in it for you.", Paid: json.RawMessage(`[]`)}
	r.do(bo, map[string]any{"t": "home_machine", "req": 3, "owner": 7, "verb": "collect", "id": "hm-00000000000000aa"})
	r.settle()
	only(t, drain(bo), "home_machine_done")
	if got := drain(ada); len(got) != 0 {
		t.Fatalf("a plain refusal tells nobody else: %v", got)
	}
}

func TestABlockedVisitorIsRefusedBeforeTheSite(t *testing.T) {
	r := newMachineRig(t)
	_, bo, _ := r.onHerStreet()
	r.ign.ign[[2]int64{7, 9}] = true
	r.do(bo, map[string]any{"t": "home_machine", "req": 1, "owner": 7, "verb": "refuel", "id": "hm-00000000000000aa"})
	if f := only(t, drain(bo), "home_machine_done"); f["why"] != "blocked" {
		t.Fatalf("blocked: %v", f)
	}
	if len(r.site.calls) != 0 {
		t.Fatalf("the site is never asked: %v", r.site.calls)
	}
}

func TestNoAnswerFromTheSiteIsARefusal(t *testing.T) {
	r := newMachineRig(t)
	_, bo, _ := r.onHerStreet()
	r.site.answer = machineAnswer{}
	r.do(bo, map[string]any{"t": "home_machine", "req": 1, "owner": 7, "verb": "refuel", "id": "hm-00000000000000aa", "all": true})
	r.settle()
	if f := only(t, drain(bo), "home_machine_done"); f["status"] != "refused" || f["why"] != "off" {
		t.Fatalf("no answer: %v", f)
	}
	if c := r.site.calls[0]; !c.All {
		t.Fatalf("refuel all reaches the site: %+v", c)
	}
}

func TestNoSiteMeansNoMachines(t *testing.T) {
	r := newMachineRig(t)
	ada, _, _ := r.onHerStreet()
	r.mach.site = nil
	r.do(ada, map[string]any{"t": "home_machine", "req": 1, "owner": 7, "verb": "place", "class": "fuelmaker", "rx": 120})
	if f := only(t, drain(ada), "home_machine_done"); f["why"] != "off" {
		t.Fatalf("off: %v", f)
	}
}

func TestMachineActsAreRateLimited(t *testing.T) {
	r := newMachineRig(t)
	_, bo, _ := r.onHerStreet()
	slowed := false
	for i := 0; i < machineBurst+3; i++ {
		r.do(bo, map[string]any{"t": "home_machine", "req": i, "owner": 7, "verb": "check", "id": "hm-00000000000000aa"})
		for _, f := range drain(bo) {
			if f["t"] == "error" && f["code"] == "slow_down" {
				slowed = true
			}
		}
	}
	if !slowed {
		t.Fatal("a burst past the limit is slowed")
	}
}

// Lane machines (#152): in a Community Machine Room anyone sets their own machine down and acts
// on anyone's; everyone in the room and the owner anywhere are told; nowhere else but a home.
func TestMachinesStandInTheCommunityMachineRooms(t *testing.T) {
	r := newMachineRig(t)
	for street, place := range map[string]string{"GCR101Q98A12EHH": "mr:meadow", "GA9MU59GB792T80": "mr:besara", "GIF16EM56A12FSB": "mr:forest"} {
		for _, owner := range []int64{7, 9, 12345} {
			if p, s := machinePlace(street, owner); p != place || s != street {
				t.Fatalf("%s for %d: %q %q", street, owner, p, s)
			}
		}
	}
	if p, _ := machinePlace("LCR101Q98A12EHH", 7); p != "" {
		t.Fatalf("the room's L tsid is not a street anyone stands on: %q", p)
	}
	ada, bo, cy := r.connect(7, "Ada"), r.connect(9, "Bo"), r.connect(11, "Cy")
	r.join(ada, "GIF16EM56A12FSB")
	r.join(bo, "GIF16EM56A12FSB")
	r.join(cy, "LA5101HF7F429V")
	drain(ada)
	drain(bo)
	drain(cy)
	r.do(bo, map[string]any{"t": "home_machine", "req": 1, "owner": 7, "verb": "place", "class": "fuelmaker", "rx": 200})
	if f := only(t, drain(bo), "home_machine_done"); f["why"] != "own" {
		t.Fatalf("only your own machine goes down, in a room too: %v", f)
	}
	r.do(ada, map[string]any{"t": "home_machine", "req": 2, "owner": 7, "verb": "place", "class": "fuelmaker", "rx": 200, "fuel": 80})
	r.settle()
	if c := r.site.calls[0]; c.Place != "mr:forest" || c.Owner != 7 || c.Actor != 7 || c.Verb != "place" {
		t.Fatalf("the site hears the room: %+v", c)
	}
	only(t, drain(ada), "home_machine_done")
	if a := only(t, drain(bo), "home_machine_changed"); a["verb"] != "place" || a["owner"] != float64(7) {
		t.Fatalf("Bo in the room sees it go down: %v", a)
	}
	// Cy walks in and uses Ada's machine; Ada is told, so is Bo.
	r.join(cy, "GIF16EM56A12FSB")
	drain(ada)
	drain(bo)
	drain(cy)
	r.do(cy, map[string]any{"t": "home_machine", "req": 3, "owner": 7, "verb": "use", "id": "hm-00000000000000aa", "key": "fuel_cell", "qty": 1})
	r.settle()
	if c := r.site.calls[1]; c.Place != "mr:forest" || c.Owner != 7 || c.Actor != 11 || c.Key != "fuel_cell" {
		t.Fatalf("a stranger uses it: %+v", c)
	}
	only(t, drain(cy), "home_machine_done")
	only(t, drain(ada), "home_machine_changed")
	only(t, drain(bo), "home_machine_changed")
	// Ada leaves for a public street: she is still told; acts from there are refused.
	r.join(ada, "LA5101HF7F429V")
	drain(ada)
	r.do(cy, map[string]any{"t": "home_machine", "req": 4, "owner": 7, "verb": "collect", "id": "hm-00000000000000aa"})
	r.settle()
	if a := only(t, drain(ada), "home_machine_changed"); a["verb"] != "collect" {
		t.Fatalf("the owner is told wherever she is: %v", a)
	}
	r.do(ada, map[string]any{"t": "home_machine", "req": 5, "owner": 7, "verb": "take", "id": "hm-00000000000000aa"})
	if f := only(t, drain(ada), "home_machine_done"); f["why"] != "away" {
		t.Fatalf("picked up only from in the room: %v", f)
	}
	if len(r.site.calls) != 3 {
		t.Fatalf("the refusal never reaches the site: %d", len(r.site.calls))
	}
}

// G1303 (#669): a place carries where the player stands, as this server last saw them move, read
// against the game's x 0 and walk line for the place (Glitch's canDrop measured the 200 px from the
// player, machine_stand.js 775-783 and players/player.js 1152-1186). The game's own word for where
// it stands is never read.
func TestAPlaceCarriesWhereThePlayerStands(t *testing.T) {
	r := newMachineRig(t)
	ada, _, _ := r.onHerStreet()
	r.do(ada, map[string]any{"t": "move", "x": 1000.4, "y": 450, "dir": 1, "anim": "stand"})
	r.do(ada, map[string]any{"t": "home_machine", "req": 1, "owner": 7, "verb": "place", "class": "fuelmaker", "rx": 120, "ox": 640, "oy": 570,
		"from": map[string]any{"rx": 9999, "dy": 9999}})
	r.settle()
	if len(r.site.calls) != 1 {
		t.Fatalf("one call: %v", r.site.calls)
	}
	c := r.site.calls[0]
	if c.From == nil || c.From.Rx != 360 || c.From.Dy != -120 || c.Rx == nil || *c.Rx != 120 {
		t.Fatalf("from is the server's position less the game's origin, the machine where it was let go: %+v %+v", c, c.From)
	}
	body, _ := json.Marshal(c)
	if !strings.Contains(string(body), `"rx":120,"from":{"rx":360,"dy":-120}`) {
		t.Fatalf("the site reads it as from {rx, dy}: %s", body)
	}
	drain(ada)

	// Without the game's origin (an older game) no from goes: the site measures from where it goes.
	r.do(ada, map[string]any{"t": "home_machine", "req": 2, "owner": 7, "verb": "place", "class": "fuelmaker", "rx": 120, "ox": 640})
	r.settle()
	if c := r.site.calls[1]; c.From != nil {
		t.Fatalf("half an origin is none: %+v", c.From)
	}
	drain(ada)
	r.do(ada, map[string]any{"t": "home_machine", "req": 3, "owner": 7, "verb": "place", "class": "fuelmaker", "rx": 120, "ox": 2e6, "oy": 570})
	r.settle()
	if c := r.site.calls[2]; c.From != nil {
		t.Fatalf("an origin out of reach is none: %+v", c.From)
	}
	drain(ada)

	// Only a place carries it.
	r.do(ada, map[string]any{"t": "home_machine", "req": 4, "owner": 7, "verb": "refuel", "id": "hm-00000000000000aa", "ox": 640, "oy": 570})
	r.settle()
	if c := r.site.calls[3]; c.From != nil || c.Rx != nil {
		t.Fatalf("a refuel carries no place: %+v", c)
	}
}

func TestMachineFromPos(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	nan := math.NaN()
	cases := []struct {
		px, py float64
		ox, oy *float64
		want   *machineFrom
	}{
		{700, 570, f(700), f(570), &machineFrom{0, 0}},
		{940.5, 420, f(700), f(570), &machineFrom{241, -150}},
		{0, 0, nil, f(0), nil},
		{0, 0, f(0), nil, nil},
		{0, 0, f(nan), f(0), nil},
		{0, 0, f(0), f(math.Inf(1)), nil},
		{1e6, 1e6, f(-1e6), f(-1e6), &machineFrom{2000000, 2000000}},
	}
	for i, c := range cases {
		got := machineFromPos(c.px, c.py, c.ox, c.oy)
		if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
			t.Fatalf("case %d: %+v, want %+v", i, got, c.want)
		}
	}
}

// Report #730 (G1333; Austin 2026-11-27: "slide them as Glitch: drag to move, no 200 px rule on a move"):
// the owner slides a placed machine along her floor; the site hears the place she stands in and the new
// x; a key-holder in the house cannot (Glitch's doModifyItem, main.js 4853, only for the one at home);
// everyone on that floor is told how it stands now.
func TestTheOwnerSlidesAPlacedMachineAlongHerFloor(t *testing.T) {
	r := newMachineRig(t)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.join(ada, "HOUSE_7_2")
	r.pass(bo, 7, "Ada", true)
	r.join(bo, "HOUSE_7_2")
	drain(ada)
	drain(bo)
	r.site.answer.Machine = json.RawMessage(`{"id":"hm-00000000000000aa","class":"blockmaker","place":"house:2","rx":460,"fuel":150,"music":true,"job":{"user":"7","qty":2},"waiting":[]}`)
	r.do(ada, map[string]any{"t": "home_machine", "req": 1, "owner": 7, "verb": "move", "id": "hm-00000000000000aa", "rx": 460, "class": "fuelmaker", "fuel": 3})
	r.settle()
	if len(r.site.calls) != 1 {
		t.Fatalf("one call: %v", r.site.calls)
	}
	if c := r.site.calls[0]; c.Verb != "move" || c.Place != "house:2" || c.ID != "hm-00000000000000aa" || c.Rx == nil || *c.Rx != 460 || c.Class != "" || c.Fuel != nil || c.From != nil {
		t.Fatalf("the site hears the move, its floor and its x, nothing else: %+v", c)
	}
	if f := only(t, drain(ada), "home_machine_done"); f["status"] != "settled" || f["verb"] != "move" {
		t.Fatalf("Ada is answered: %v", f)
	}
	if a := only(t, drain(bo), "home_machine_changed"); a["verb"] != "move" || a["machine"].(map[string]any)["rx"] != float64(460) {
		t.Fatalf("Bo on her third floor sees it move: %v", a)
	}
	r.do(bo, map[string]any{"t": "home_machine", "req": 2, "owner": 7, "verb": "move", "id": "hm-00000000000000aa", "rx": 300})
	if f := only(t, drain(bo), "home_machine_done"); f["why"] != "own" || f["text"] != machineTextMove {
		t.Fatalf("a key-holder cannot move it: %v", f)
	}
	r.do(ada, map[string]any{"t": "home_machine", "req": 3, "owner": 7, "verb": "move", "id": "hm-00000000000000aa"})
	if f := only(t, drain(ada), "home_machine_done"); f["why"] != "bad" {
		t.Fatalf("a move names its x: %v", f)
	}
	if len(r.site.calls) != 1 {
		t.Fatalf("the site is not asked again: %v", r.site.calls)
	}
}

// #781: a placed machine is taken apart where it stands, as Glitch did (fuelmaker.js 46-420,
// machine_stand.js 114-505): disassemble, disassemble_full and pickup go to the site, which decides
// who may and what comes off; taking it apart with others' output in it carries the yes (force), as a
// pick up does (verifyDisassemble 1570-1585); a pickup never does.
func TestMachinesComeApartWhereTheyStand(t *testing.T) {
	r := newMachineRig(t)
	ada, _, _ := r.onHerStreet()
	for i, verb := range []string{"disassemble", "pickup", "disassemble_full"} {
		r.do(ada, map[string]any{"t": "home_machine", "req": i + 1, "owner": 7, "verb": verb, "id": "hm-00000000000000aa", "force": true})
		r.settle()
		if a := only(t, drain(ada), "home_machine_done"); a["status"] != "settled" || a["verb"] != verb {
			t.Fatalf("%s: %v", verb, a)
		}
		c := r.site.calls[i]
		if c.Verb != verb || c.ID != "hm-00000000000000aa" || c.Actor != 7 || c.Place != "street" {
			t.Fatalf("the site hears %s: %+v", verb, c)
		}
		if c.Force != (verb != "pickup") {
			t.Fatalf("%s carries the yes only for a take-apart: %+v", verb, c)
		}
	}
	r.do(ada, map[string]any{"t": "home_machine", "req": 9, "owner": 7, "verb": "pickup"})
	if f := only(t, drain(ada), "home_machine_done"); f["why"] != "bad" {
		t.Fatalf("a pickup names the machine: %v", f)
	}
}

// #774 (Austin 2026-11-28: machines in the back yard, as Glitch): the back yard is part of the house's
// street (Glitch's house-right location began at minus the yard's width, locations/inc_homes.js
// 520-526). A place there is the house's ("house"), at a negative room x, and where Ada stands is read
// against the yard's ground the game sends (oy 680, the house's floor being 620), so standing on that
// ground she is on the line; a visitor in the house is told.
func TestABackYardPlaceIsTheHousesAndReadAgainstTheYardGround(t *testing.T) {
	r := newMachineRig(t)
	ada, bo, _ := r.onHerStreet()
	r.join(ada, house(7))
	r.pass(bo, 7, "Ada", true)
	r.join(bo, house(7))
	drain(ada)
	drain(bo)
	// The yard is 750 px wide: the house's left end (room x 0) at world x 750; Ada on the yard ground.
	r.do(ada, map[string]any{"t": "move", "x": 600, "y": 680, "dir": -1, "anim": "stand"})
	drain(bo)
	r.do(ada, map[string]any{"t": "home_machine", "req": 1, "owner": 7, "verb": "place", "class": "fuelmaker", "rx": -150, "ox": 750, "oy": 680})
	r.settle()
	c := r.site.calls[0]
	if c.Place != "house" || c.Rx == nil || *c.Rx != -150 || c.From == nil || c.From.Rx != -150 || c.From.Dy != 0 {
		t.Fatalf("the house's place, at room x -150, from where she stands on the yard ground: %+v %+v", c, c.From)
	}
	only(t, drain(ada), "home_machine_done")
	if a := only(t, drain(bo), "home_machine_changed"); a["verb"] != "place" {
		t.Fatalf("a key-holder in the house sees it: %v", a)
	}
	// The yard's far end is the site's to judge: the server passes any rx in reach.
	r.do(ada, map[string]any{"t": "home_machine", "req": 2, "owner": 7, "verb": "move", "id": "hm-00000000000000aa", "rx": -2900})
	r.settle()
	if c := r.site.calls[1]; c.Verb != "move" || c.Place != "house" || c.Rx == nil || *c.Rx != -2900 {
		t.Fatalf("a slide into a 20-segment yard reaches the site: %+v", c)
	}
}

func TestPartsGoBackOnWhereTheyStand(t *testing.T) {
	r := newMachineRig(t)
	ada, _, _ := r.onHerStreet()
	cases := []struct {
		verb, class string
	}{{"stand_assemble", ""}, {"add", "fuelmaker_case"}, {"install", ""}, {"assemble_full", "fuelmaker"}}
	for i, c := range cases {
		frame := map[string]any{"t": "home_machine", "req": i + 1, "owner": 7, "verb": c.verb, "id": "hm-00000000000000aa", "rx": 5, "fuel": 9}
		if c.class != "" {
			frame["class"] = c.class
		}
		r.do(ada, frame)
		r.settle()
		if a := only(t, drain(ada), "home_machine_done"); a["status"] != "settled" || a["verb"] != c.verb {
			t.Fatalf("%s: %v", c.verb, a)
		}
		got := r.site.calls[i]
		if got.Verb != c.verb || got.ID != "hm-00000000000000aa" || got.Class != c.class || got.Rx != nil || got.Fuel != nil || got.Force {
			t.Fatalf("the site hears %s with only what it needs: %+v", c.verb, got)
		}
	}
	for _, bad := range []map[string]any{
		{"verb": "add", "id": "hm-00000000000000aa"},
		{"verb": "add", "id": "hm-00000000000000aa", "class": "Fuelmaker Case"},
		{"verb": "assemble_full", "id": "hm-00000000000000aa", "class": "fuelmaker_case"},
		{"verb": "install"},
	} {
		bad["t"], bad["req"], bad["owner"] = "home_machine", 20, 7
		r.do(ada, bad)
		if f := only(t, drain(ada), "home_machine_done"); f["why"] != "bad" {
			t.Fatalf("%v is refused: %v", bad, f)
		}
	}
}

// #781 (reopened): the folded Machine Stand is set down from the pack as a machine is (machine_stand.js
// place 507-650), by the owner only; it has no tank, so the site never hears a fuel for it. It is no
// machine to assemble in one go.
func TestTheOwnerSetsAFoldedStandDown(t *testing.T) {
	r := newMachineRig(t)
	ada, bo, cy := r.onHerStreet()
	r.do(ada, map[string]any{"t": "home_machine", "req": 1, "owner": 7, "verb": "place", "class": "machine_stand", "rx": 300, "fuel": 50})
	r.settle()
	if a := only(t, drain(ada), "home_machine_done"); a["status"] != "settled" || a["verb"] != "place" {
		t.Fatalf("Ada is answered: %v", a)
	}
	c := r.site.calls[0]
	if c.Verb != "place" || c.Class != "machine_stand" || c.Rx == nil || *c.Rx != 300 || c.Fuel != nil || c.Actor != 7 || c.Owner != 7 {
		t.Fatalf("the site hears the stand with no tank: %+v", c)
	}
	for _, who := range []*Client{bo, cy} {
		only(t, drain(who), "home_machine_changed")
	}
	r.do(bo, map[string]any{"t": "home_machine", "req": 2, "owner": 7, "verb": "place", "class": "machine_stand", "rx": 600})
	if f := only(t, drain(bo), "home_machine_done"); f["why"] != "own" {
		t.Fatalf("a visitor sets no stand down on her street: %v", f)
	}
	for _, bad := range []map[string]any{
		{"verb": "assemble_full", "id": "hm-00000000000000aa", "class": "machine_stand"},
		{"verb": "place", "class": "machine_stands", "rx": 300},
	} {
		bad["t"], bad["req"], bad["owner"] = "home_machine", 20, 7
		r.do(ada, bad)
		if f := only(t, drain(ada), "home_machine_done"); f["why"] != "bad" {
			t.Fatalf("%v is refused: %v", bad, f)
		}
	}
	if len(r.site.calls) != 1 {
		t.Fatalf("the site heard only the owner's stand: %+v", r.site.calls)
	}
}

// #1507: built-in Community Machine Room machines (all 3 public rooms + all 10 Group Hall rooms)
// route through home_machine with owner 0 and id rm-..., broadcasting changes to everyone in the
// room and refusing any pick-up, move, place, or disassemble verb before reaching the site.
func TestFixedCommunityRoomMachinesSyncAcrossAllThirteenRooms(t *testing.T) {
	r := newMachineRig(t)
	allRooms := map[string]string{
		"GCR101Q98A12EHH": "mr:meadow",
		"GA9MU59GB792T80": "mr:besara",
		"GIF16EM56A12FSB": "mr:forest",
		"GHALLROOM00689":  "mr:h689",
		"GHALLROOM00690":  "mr:h690",
		"GHALLROOM00691":  "mr:h691",
		"GHALLROOM00692":  "mr:h692",
		"GHALLROOM00693":  "mr:h693",
		"GHALLROOM00694":  "mr:h694",
		"GHALLROOM00695":  "mr:h695",
		"GHALLROOM00696":  "mr:h696",
		"GHALLROOM00697":  "mr:h697",
		"GHALLROOM00698":  "mr:h698",
	}
	for street, place := range allRooms {
		if p, s := machinePlace(street, 0); p != place || s != street {
			t.Fatalf("fixed machinePlace(%s, 0) = (%q, %q), want (%q, %q)", street, p, s, place, street)
		}
	}
	// Player-placed machines (owner > 0) are not allowed in Group Hall rooms; fixed machines (owner 0) are not allowed in homes or public streets.
	for _, s := range []string{"HOME_7", "HOUSE_7", "TOWER_7_0", "LA5101HF7F429V", "GHALLROOM00999"} {
		if p, _ := machinePlace(s, 0); p != "" {
			t.Fatalf("fixed machinePlace(%s, 0) = %q, want empty", s, p)
		}
	}
	if p, _ := machinePlace("GHALLROOM00689", 7); p != "" {
		t.Fatalf("player-placed machinePlace(GHALLROOM00689, 7) = %q, want empty", p)
	}

	ada, bo, cy := r.connect(7, "Ada"), r.connect(9, "Bo"), r.connect(11, "Cy")
	r.join(ada, "GHALLROOM00689")
	r.join(bo, "GHALLROOM00689")
	r.join(cy, "GCR101Q98A12EHH")
	drain(ada)
	drain(bo)
	drain(cy)

	fixedResp := json.RawMessage(`{"id":"rm-hall689-3","owner":0,"class":"woodworker","place":"mr:h689","rx":169,"fuel":190,"music":true,"job":null,"waiting":[],"fixed":true}`)
	r.site.answer = machineAnswer{Status: "settled", Machine: fixedResp, Cells: 3, Now: 100}

	// Ada refuels the Woodworker in GHALLROOM00689; Bo in the same room sees home_machine_changed, Cy in Meadow does not.
	r.do(ada, map[string]any{"t": "home_machine", "req": 500000001, "owner": 0, "verb": "refuel", "id": "rm-hall689-3", "all": true})
	r.settle()
	if len(r.site.calls) != 1 {
		t.Fatalf("expected 1 site call, got %d", len(r.site.calls))
	}
	c := r.site.calls[0]
	if c.Owner != 0 || c.Actor != 7 || c.Place != "mr:h689" || c.Verb != "refuel" || c.ID != "rm-hall689-3" || !c.All {
		t.Fatalf("unexpected site call: %+v", c)
	}
	done := only(t, drain(ada), "home_machine_done")
	if done["status"] != "settled" || done["owner"] != float64(0) || done["cells"] != float64(3) {
		t.Fatalf("Ada done frame: %v", done)
	}
	changed := only(t, drain(bo), "home_machine_changed")
	if changed["owner"] != float64(0) || changed["verb"] != "refuel" || changed["machine"].(map[string]any)["fuel"] != float64(190) {
		t.Fatalf("Bo changed frame: %v", changed)
	}
	if got := drain(cy); len(got) != 0 {
		t.Fatalf("Cy in another room should not receive broadcast: %v", got)
	}

	// All allowed fixed verbs work (use, collect, music, check).
	for i, msg := range []map[string]any{
		{"verb": "use", "id": "rm-hall689-3", "key": "board", "qty": 2},
		{"verb": "collect", "id": "rm-hall689-3"},
		{"verb": "music", "id": "rm-hall689-4", "on": false},
		{"verb": "check", "id": "rm-hall689-3"},
	} {
		msg["t"], msg["req"], msg["owner"] = "home_machine", 500000010+i, 0
		r.do(ada, msg)
		r.settle()
		if f := only(t, drain(ada), "home_machine_done"); f["status"] != "settled" {
			t.Fatalf("verb %s failed: %v", msg["verb"], f)
		}
		only(t, drain(bo), "home_machine_changed")
	}

	// Forbidden verbs on fixed machines and ID/owner spoofing are all refused before hitting the site.
	callsBefore := len(r.site.calls)
	badCases := []struct {
		wantWhy string
		msg     map[string]any
	}{
		{"bad", map[string]any{"owner": 0, "verb": "take", "id": "rm-hall689-3"}},
		{"bad", map[string]any{"owner": 0, "verb": "move", "id": "rm-hall689-3", "rx": 100}},
		{"bad", map[string]any{"owner": 0, "verb": "place", "class": "woodworker", "rx": 100}},
		{"bad", map[string]any{"owner": 0, "verb": "disassemble", "id": "rm-hall689-3"}},
		{"bad", map[string]any{"owner": 0, "verb": "disassemble_full", "id": "rm-hall689-3"}},
		{"bad", map[string]any{"owner": 0, "verb": "pickup", "id": "rm-hall689-3"}},
		{"bad", map[string]any{"owner": 0, "verb": "stand_assemble", "id": "rm-hall689-3"}},
		{"bad", map[string]any{"owner": 0, "verb": "add", "id": "rm-hall689-3", "class": "woodworker_fuser"}},
		{"bad", map[string]any{"owner": 0, "verb": "install", "id": "rm-hall689-3"}},
		{"bad", map[string]any{"owner": 0, "verb": "assemble_full", "id": "rm-hall689-3", "class": "woodworker"}},
		{"bad", map[string]any{"owner": 0, "verb": "refuel", "id": "hm-00000000000000aa"}},
		{"bad", map[string]any{"owner": 7, "verb": "take", "id": "rm-hall689-3"}},
		{"bad", map[string]any{"owner": 7, "verb": "refuel", "id": "rm-hall689-3"}},
	}
	for i, tc := range badCases {
		r.now = r.now.Add(time.Second)
		tc.msg["t"], tc.msg["req"] = "home_machine", 500000100+i
		r.do(ada, tc.msg)
		if f := only(t, drain(ada), "home_machine_done"); f["status"] != "refused" || f["why"] != tc.wantWhy {
			t.Fatalf("case %d (%v): got %v, want refused/%s", i, tc.msg, f, tc.wantWhy)
		}
	}
	// Standing on a public street and acting on a fixed machine is refused with "away".
	r.now = r.now.Add(time.Second)
	r.join(ada, "LA5101HF7F429V")
	drain(ada)
	r.do(ada, map[string]any{"t": "home_machine", "req": 500000200, "owner": 0, "verb": "refuel", "id": "rm-hall689-3"})
	if f := only(t, drain(ada), "home_machine_done"); f["status"] != "refused" || f["why"] != "away" {
		t.Fatalf("fixed act away from machine room: got %v", f)
	}
	if len(r.site.calls) != callsBefore {
		t.Fatalf("refused fixed acts must never reach the site: before=%d after=%d", callsBefore, len(r.site.calls))
	}
}

// I1277 (Austin 2026-12-30): the owner's apartment, treehouse and extra Quarter house take a machine too,
// each by its own place; an Alakol estate, another's home and a misspelt one never.
func TestMachinesStandInTheOwnersOtherHomes(t *testing.T) {
	for street, place := range map[string]string{
		"APT_7": "apartment", "APT_7_2": "apartment:2", "TREE_7": "treehouse", "TREE_7_99": "treehouse:99", "LOT_7_1": "lot:1",
	} {
		if p, s := machinePlace(street, 7); p != place || s != street {
			t.Fatalf("%s: %q %q", street, p, s)
		}
	}
	for _, s := range []string{"MODEL_7_1", "MODEL_7", "LOT_7", "LOT_7_0", "APT_9", "TREE_9_1", "LOT_9_1", "APT_7_0", "APT_7_01", "APT_7_100", "TREE_7_1_1", "APT_"} {
		if p, _ := machinePlace(s, 7); p != "" {
			t.Fatalf("%s takes no machine of Ada's: %q", s, p)
		}
	}
	r := newMachineRig(t)
	ada, bo, cy := r.connect(7, "Ada"), r.connect(9, "Bo"), r.connect(11, "Cy")
	r.join(ada, "APT_7")
	r.placePass(bo, 7, "Ada", false, true)
	r.join(bo, "APT_7")
	r.pass(cy, 7, "Ada", true)
	r.join(cy, "APT_7")
	drain(ada)
	drain(bo)
	drain(cy)
	r.do(ada, map[string]any{"t": "home_machine", "req": 1, "owner": 7, "verb": "place", "class": "woodworker", "rx": 300})
	r.settle()
	if c := r.site.calls[0]; c.Place != "apartment" || c.Owner != 7 || c.Actor != 7 {
		t.Fatalf("the site hears the apartment: %+v", c)
	}
	only(t, drain(ada), "home_machine_done")
	if a := only(t, drain(bo), "home_machine_changed"); a["verb"] != "place" {
		t.Fatalf("one let into it sees it: %v", a)
	}
	// Someone with that apartment's key uses it, and sets none of their own down there.
	r.do(bo, map[string]any{"t": "home_machine", "req": 2, "owner": 7, "verb": "refuel", "id": "hm-00000000000000aa"})
	r.settle()
	if c := r.site.calls[1]; c.Place != "apartment" || c.Actor != 9 {
		t.Fatalf("the site hears Bo there: %+v", c)
	}
	drain(bo)
	r.do(bo, map[string]any{"t": "home_machine", "req": 3, "owner": 7, "verb": "place", "class": "woodworker", "rx": 600})
	r.settle()
	if a := only(t, drain(bo), "home_machine_done"); a["why"] != "own" || len(r.site.calls) != 2 {
		t.Fatalf("only the owner sets one down: %v", a)
	}
	// The house's key opens no apartment: Cy never got in, so nothing of his reaches the site.
	r.do(cy, map[string]any{"t": "home_machine", "req": 4, "owner": 7, "verb": "take", "id": "hm-00000000000000aa"})
	r.settle()
	if a := only(t, drain(cy), "home_machine_done"); a["why"] != "away" || len(r.site.calls) != 2 {
		t.Fatalf("Cy is not in the apartment: %v", a)
	}
}

package main

import (
	"testing"
	"time"
)

// A croak upstairs in your own house (Osprey 2026-12-20: "in my house so no one can mourn me"): the grave
// stands on that floor, and a holder of the house's key can still walk in while its owner is dead or
// offline and mourn it, as Glitch's key-holders could (inc_pols.js pols_canEnter 461-476). Someone without
// a key cannot get in, so cannot mourn it.
func TestAKeyHolderMournsAGraveUpstairsInTheHouse(t *testing.T) {
	r := newHomesRig(t)
	// The homes rig's hub with the graves module beside homes.
	saved, savedSecret := modules, homesSecretForTest
	homesSecretForTest = homesTestSecret
	modules = []moduleFactory{
		func(h *Hub) Module { r.m = newHomes(h).(*homes); return r.m },
		func(h *Hub) Module { return r.ign },
		func(h *Hub) Module { return r.quart },
		newGraves,
	}
	r.hub = NewHub(func() time.Time { return r.now })
	modules, homesSecretForTest = saved, savedSecret
	r.hub.afterFunc = func(d time.Duration, fn func()) func() bool {
		tm := &rigTimer{d: d, fn: fn}
		r.timers = append(r.timers, tm)
		return func() bool { was := !tm.stopped; tm.stopped = true; return was }
	}

	floor := house(7) + "_2"
	ada := r.connect(7, "Ada")
	r.join(ada, floor)
	drain(ada)
	r.do(ada, map[string]any{"t": "grave_set", "croak": 1, "street": floor, "x": 200, "y": -40, "giant": "alph", "age": 0, "state": "none"})
	r.join(ada, hellOne)
	drain(ada)
	r.hub.Disconnect(ada) // dead, and offline too

	bo := r.connect(9, "Bo")
	r.pass(bo, 7, "Ada", true) // a key to Ada's house
	drain(bo)
	r.join(bo, floor)
	frames := drain(bo)
	if bo.Street() != floor {
		t.Fatalf("the key opens the floor while its owner is away: %q %v", bo.Street(), frames)
	}
	if list := one(t, frames, "graves")["graves"].([]any); len(list) != 1 || list[0].(map[string]any)["name"] != "Ada" {
		t.Fatalf("Bo sees Ada's grave upstairs: %v", list)
	}
	r.do(bo, map[string]any{"t": "grave_act", "owner": 7, "verb": "mourn"})
	if d := one(t, drain(bo), "grave_done"); d["ok"] != true || d["name"] != "Ada" {
		t.Fatalf("Bo mourns it: %v", d)
	}

	cy := r.connect(11, "Cy")
	r.pass(cy, 7, "Ada", false) // no key
	drain(cy)
	r.join(cy, floor)
	if cy.Street() == floor {
		t.Fatal("no key, no way into the house while Ada is away")
	}
}

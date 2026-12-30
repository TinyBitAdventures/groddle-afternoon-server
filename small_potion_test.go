package main

import (
	"strings"
	"testing"
	"time"
)

func oneSmall(t *testing.T, cl *Client, kind string) map[string]any {
	t.Helper()
	var got map[string]any
	for _, m := range frames(cl) {
		if m["t"] == kind {
			got = m
		}
	}
	if got == nil {
		t.Fatalf("no %s", kind)
	}
	return got
}

// I1292: one drink from the ledger, 30 minutes small, seen by the street and by whoever comes later.
func TestPocketSizePotionIsSeenByTheStreetForHalfAnHour(t *testing.T) {
	r := newPotionRig(t, false) // its clock and timers; this module in place of its own
	var mod *smallPotion
	modules = []moduleFactory{func(h *Hub) Module { mod = newSmallPotion(h).(*smallPotion); return mod }}
	r.hub = NewHub(func() time.Time { return r.now })
	r.hub.afterFunc = func(d time.Duration, fn func()) func() bool {
		ft := &fakeTimer{d: r.now.Sub(time.UnixMilli(0)) + d, fn: fn}
		r.timers = append(r.timers, ft)
		return func() bool { ft.stopped = true; return true }
	}
	led := newFakeUseLedger()
	mod.uses.ledger = led
	mod.uses.spawn = func(fn func()) { fn() }
	led.give(1, usePocketSize, 1)
	ada := r.join(1, "Ada", "GSMALL", 500, 400)
	bo := r.join(2, "Bo", "GSMALL", 900, 400)
	frames(ada)
	frames(bo)
	drink := func(cl *Client) { send(r.hub, cl, map[string]any{"t": "small_drink"}); r.advance(0) }

	drink(ada)
	ok := oneSmall(t, ada, "small_ok")
	if ok["ms"].(float64) != float64(smallLife.Milliseconds()) || ok["use"] == nil || ok["pass"] == "" {
		t.Fatalf("small_ok %v", ok)
	}
	if m := oneSmall(t, bo, "small"); m["id"].(float64) != 1 || m["ms"].(float64) <= 0 {
		t.Fatalf("the street hears %v", m)
	}
	// Twice is refused before the ledger is asked; a player with no bottle uses nothing.
	drink(ada)
	if m := oneSmall(t, ada, "small_no"); m["why"] != "again" {
		t.Fatalf("again: %v", m)
	}
	drink(bo)
	if m := oneSmall(t, bo, "small_no"); m["why"] != "no_item" {
		t.Fatalf("no bottle: %v", m)
	}
	r.advance(10 * time.Minute)
	cy := r.join(3, "Cy", "GSMALL", 100, 400)
	st := oneSmall(t, cy, "small_state")
	row := st["small"].([]any)[0].(map[string]any)
	if row["id"].(float64) != 1 || row["ms"].(float64) != float64((20*time.Minute).Milliseconds()) {
		t.Fatalf("arriving: %v", st)
	}
	// Grow back, at once and for everyone.
	send(r.hub, ada, map[string]any{"t": "small_stop"})
	if m := oneSmall(t, ada, "small_me"); m["ms"].(float64) != 0 {
		t.Fatalf("grown back: %v", m)
	}
	if m := oneSmall(t, bo, "small"); m["ms"].(float64) != 0 {
		t.Fatalf("the street: %v", m)
	}
}

// The pass brings a small player back after a restart; nobody else's, and no written one, does.
func TestPocketSizePassAfterARestart(t *testing.T) {
	now := time.UnixMilli(1_800_000_000_000)
	var mod *smallPotion
	saved := modules
	modules = []moduleFactory{func(h *Hub) Module { mod = newSmallPotion(h).(*smallPotion); return mod }}
	t.Cleanup(func() { modules = saved })
	hub := NewHub(func() time.Time { return now })
	mod.until[1] = now.Add(smallLife)
	pass := mod.pass(1)
	hub = NewHub(func() time.Time { return now }) // the restart
	now = now.Add(5 * time.Minute)
	ada := joinAt(hub, 1, "Ada", "GSMALL", 0, 0)
	bo := joinAt(hub, 2, "Bo", "GSMALL", 0, 0)
	frames(ada)
	frames(bo)
	end, sig, _ := strings.Cut(pass, ".")
	for _, p := range []string{pass, end + "9." + sig, "x." + sig, end, "."} {
		send(hub, bo, map[string]any{"t": "small_show", "pass": p})
		if m := oneSmall(t, bo, "small_me"); m["ms"].(float64) != 0 {
			t.Fatalf("%q made Bo small: %v", p, m)
		}
	}
	send(hub, ada, map[string]any{"t": "small_show", "pass": pass})
	if m := oneSmall(t, ada, "small_me"); m["ms"].(float64) != float64((25 * time.Minute).Milliseconds()) {
		t.Fatalf("Ada's own pass: %v", m)
	}
	oneSmall(t, bo, "small")
	now = now.Add(26 * time.Minute)
	send(hub, ada, map[string]any{"t": "small_show", "pass": pass})
	if m := oneSmall(t, ada, "small_me"); m["ms"].(float64) != 0 {
		t.Fatalf("a spent pass: %v", m)
	}
}

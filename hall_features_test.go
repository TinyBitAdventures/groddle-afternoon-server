package main

import (
	"net/http"
	"os"
	"testing"
)

// hallFeaturesFor turns the hall work (hall_features.go) on for one test.
func hallFeaturesFor(t testing.TB) {
	t.Helper()
	was := hallFeatures
	hallFeatures = true
	t.Cleanup(func() { hallFeatures = was })
}

// hallFeaturesOff turns the hall work off for one test (as by default, without GRODDLE_HALL_FEATURES=1).
func hallFeaturesOff(t testing.TB) {
	t.Helper()
	was := hallFeatures
	hallFeatures = false
	t.Cleanup(func() { hallFeatures = was })
}

// Austin 2026-12-08: the hall work is off unless GRODDLE_HALL_FEATURES=1.
func TestHallFeaturesAreOffByDefault(t *testing.T) {
	if os.Getenv("GRODDLE_HALL_FEATURES") != "1" && hallFeatures {
		t.Fatal("hallFeatures is on without GRODDLE_HALL_FEATURES=1")
	}
	if os.Getenv("GRODDLE_HALL_FEATURES") == "1" && !hallFeatures {
		t.Fatal("GRODDLE_HALL_FEATURES=1 left the hall work off")
	}
	hallFeaturesFor(t)
	if hallShut("GA947SLPDPB22IF", "697") || hallShut("GHALLROOM00692", "692") || hallShut("HALLCLUB_692", "692") {
		t.Error("a hall place is shut with the hall work on")
	}
}

// Off (the kill switch), the hall work answers as v0.61.0 did: Doon Way's street and every hall room
// refuse a join, the upgrades take nothing, the open house and the site's hall calls are not there,
// and Archimedes Acres's street still lets its members in.
func TestHallFeaturesKillSwitch(t *testing.T) {
	hallFeaturesOff(t)
	for _, c := range []struct {
		street, job string
		shut        bool
	}{
		{"GA947SLPDPB22IF", "697", true},
		{"GHALLROOM00692", "692", true},
		{"GHALLROOM00697", "697", true},
		{"HALLCLUB_692", "692", true},
		{"GA51318ODPB2UF7", "692", false},
		{"GA9499BQDPB2P0S", "694", true}, // a template hall's street (lane hallstreets)
		{"GHALLROOM00694", "694", true},
		{"GCR10157DMK1L0G", "", false}, // its lot street
	} {
		if got := hallShut(c.street, c.job); got != c.shut {
			t.Errorf("hallShut(%s, %s) = %v, want %v", c.street, c.job, got, c.shut)
		}
	}
	for _, call := range []string{"hall_open", "hall_note", "hall_upgrades", "hall_up_start"} {
		if code, _ := serviceHandlers[call](nil, []byte(`{"job":"692","group":1}`)); code != http.StatusNotFound {
			t.Errorf("%s answered %d while off", call, code)
		}
	}
	r := newHallRoomRig(t)
	if why := r.m.hallUpgradeGate("hall692-garden", r.m.t.Jobs["hall692-garden"]); why != hallUpTextNoHall {
		t.Errorf("the garden upgrade while off: %q", why)
	}
	if r.m.hallOpenNow("692") {
		t.Error("an open house while off")
	}
	if ok, _, why := (&hallSocial{}).roomGate(nil, "HALLCLUB_692"); ok || why != hallTextNotBuilt {
		t.Errorf("the Hall Room's gate while off: %v %q", ok, why)
	}
}

// The hello frame says whether the hall work is on, so the game follows the kill switch.
func TestHelloCarriesTheHallSwitch(t *testing.T) {
	for _, on := range []bool{true, false} {
		if on {
			hallFeaturesFor(t)
		} else {
			hallFeaturesOff(t)
		}
		url := startServer(t)
		p := dial(t, url)
		p.send(map[string]any{"t": "auth", "ticket": altTicket(t, 9, 0, "Ada", "")})
		if h := p.next("hello"); h["halls"] != on {
			t.Errorf("hello halls = %v, want %v", h["halls"], on)
		}
	}
}

package main

import (
	"encoding/json"
	"testing"
	"time"
)

// I273 (#845, Austin 2026-12-07): a door never leads to a street still being built. Glitch's
// items/portal.js initPortal 101-107 skipped set_active_portal on a street locked by a street project
// (locations/inc_jobs.js jobs_is_street_locked 723-735): the door stood, with no destination, and no
// other door ever led to it, so the next pour linked to the last door on a built street.
func TestADoorOnAnUnbuiltStreetStaysOutOfTheChain(t *testing.T) {
	r := newPortalRig(t, false)
	r.hub.provided["projects.locked"] = func(street string) bool { return street == "GUNBUILT1" }
	ada := r.join(1, "Ada", "GSTREET1", 500, -80)
	first := r.pour(ada, nil)["door"].(map[string]any)
	r.advance(portalPourEvery)
	goTo(r.hub, ada, "GUNBUILT1", 100, 0)
	lone := r.pour(ada, nil)
	door := lone["door"].(map[string]any)
	if lone["ok"] != true || targetOf(door) != "none" || door["locked"] != true {
		t.Fatalf("the door on the unbuilt street %v", lone)
	}
	if a, _ := r.hub.ProvidedLocked("portals.active").(func() int64); a() != int64(first["id"].(float64)) {
		t.Fatalf("active %d, want the first door", a())
	}
	r.advance(portalPourEvery)
	goTo(r.hub, ada, "GSTREET2", 300, 0)
	third := r.pour(ada, nil)["door"].(map[string]any)
	if targetOf(third) != "GSTREET1@500,-80" {
		t.Fatalf("the next door leads to %s, want the last door on a built street", targetOf(third))
	}
	r.advance(time.Minute)
	if n := r.hub.ProvidedLocked("portals.count").(func(string) int)("GUNBUILT1"); n != 1 {
		t.Fatalf("the lone door went: %d doors on the unbuilt street", n)
	}
	for _, d := range r.mod.on("GUNBUILT1") {
		if d.Target != nil || d.Gone != 0 {
			t.Fatalf("the lone door was retargeted or timed: %+v", d)
		}
	}
	// It survives a restart as it was.
	b, _ := json.Marshal(r.mod.doors[int64(door["id"].(float64))])
	var back portalDoor
	if json.Unmarshal(b, &back) != nil || !back.Locked {
		t.Fatalf("saved as %s", b)
	}
}

// A door left active on a street now being built (state from before) is nobody's destination: the
// next pour starts fresh and the old door goes with the other old doors.
func TestAnActiveDoorOnAnUnbuiltStreetIsNoDestination(t *testing.T) {
	r := newPortalRig(t, false)
	ada := r.join(1, "Ada", "GUNBUILT1", 100, 0)
	old := r.pour(ada, nil)["door"].(map[string]any)
	r.hub.provided["projects.locked"] = func(street string) bool { return street == "GUNBUILT1" }
	r.advance(portalPourEvery)
	goTo(r.hub, ada, "GSTREET1", 500, -80)
	next := r.pour(ada, nil)["door"].(map[string]any)
	if targetOf(next) != "none" {
		t.Fatalf("the new door leads to %s", targetOf(next))
	}
	r.advance(time.Minute)
	if r.mod.doors[int64(old["id"].(float64))] != nil {
		t.Fatal("the old door on the unbuilt street stayed")
	}
}

// The hub's projects module answers projects.locked from its street projects (closedStreets).
func TestProjectsSayWhichStreetsAreLocked(t *testing.T) {
	var table projTable
	if err := json.Unmarshal(projectsJSON, &table); err != nil {
		t.Fatal(err)
	}
	h := NewHub(func() time.Time { return time.Unix(1_700_000_000, 0) })
	m := newProjectsWith(NewHub(func() time.Time { return time.Unix(1_700_000_000, 0) }), table, "")
	locked, ok := h.ProvidedLocked("projects.locked").(func(string) bool)
	if !ok {
		t.Fatal("no projects.locked")
	}
	var shut string
	for s := range m.closedStreets() {
		shut = s
		break
	}
	if shut == "" || !locked(shut) || !locked("L"+shut[1:]) {
		t.Fatalf("closed street %q not locked", shut)
	}
	if locked(table.Start) {
		t.Fatalf("the starter street %s is locked", table.Start)
	}
}

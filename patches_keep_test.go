package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// #1078 (R2, R57): the layout moves soil plots off the front art (data/patches.json "was": where a
// moved plot stood). Never move what players own: a plot planted there before the move (a Seedling, a
// tree, the dead tree it left) stays where it was, and goes to the layout's new spot only once
// nothing grows in it; an unplanted plot moves at once. Old Main Street's patch:0 stood behind front
// art at 3982.1, 910.9 and its patch:3 at 1752.9, 990.

func TestPatchAPlantedPlotTheLayoutMovedStaysWhereItWas(t *testing.T) {
	st := patchWorldData.streets[oldMainStreet]
	was0, ok0 := st.was["patch:0"]
	was3, ok3 := st.was["patch:3"]
	if !ok0 || !ok3 || was0 != [2]float64{3982.1, 910.9} || was3 != [2]float64{1752.9, 990} {
		t.Fatalf("data/patches.json was for %s: %v (the test needs patch:0 and patch:3 moved)", oldMainStreet, st.was)
	}
	if _, ok := st.was["patch:1"]; ok {
		t.Fatal("patch:1 did not move")
	}
	dir := t.TempDir()
	patchesFileForTest = filepath.Join(dir, "realtime-patches.json")
	defer func() { patchesFileForTest = "" }()

	// Live before the deploy: a Seedling in patch:0, a tended (unplanted) patch:3, a Seedling in patch:1.
	r := newPatchRig(t, false)
	a := r.at(1, "Ada", oldMainStreet, "patch:0")
	r.seedling(a, "patch:0", "bean_spice")
	r.walk(a, "patch:3")
	r.pact(a, 1, "patch:3", "tend", nil)
	r.ok(a)
	r.walk(a, "patch:1")
	r.seedling(a, "patch:1", "bean_spice")
	r.g.save()
	raw, _ := os.ReadFile(patchesFileForTest)
	var f patchFile
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	if f.SoilFront != 1 {
		t.Fatalf("this build writes soilFront 1, got %d", f.SoilFront)
	}
	// As a build from before the move wrote it: no soilFront, no spots of its own.
	f.SoilFront = 0
	b, _ := json.Marshal(f)
	os.WriteFile(patchesFileForTest, b, 0o600)

	r2 := newPatchRig(t, false)
	p0 := r2.live(oldMainStreet, "patch:0")
	if p0 == nil || !p0.kept || p0.spot.x != was0[0] || p0.spot.y != was0[1] || p0.stage != "seedling" {
		t.Fatalf("the Seedling in patch:0 is %+v (kept at %v)", p0, was0)
	}
	if p3 := r2.live(oldMainStreet, "patch:3"); p3 == nil || p3.kept || p3.spot != r2.spot(oldMainStreet, "patch:3") || p3.stage != "clean" {
		t.Fatalf("the tended patch:3 is %+v (it moves: nothing grows in it)", p3)
	}
	if p1 := r2.live(oldMainStreet, "patch:1"); p1 == nil || p1.kept || p1.spot != r2.spot(oldMainStreet, "patch:1") {
		t.Fatalf("patch:1 is %+v (the layout never moved it)", p1)
	}
	c := r2.player(2, "Bo", oldMainStreet, was0[0], was0[1])
	r2.send(c, map[string]any{"t": "patch_sync"})
	snap := r2.only(c, "patches")
	if v := plotOf(t, snap, "patch:0"); v["x"] != was0[0] || v["y"] != was0[1] {
		t.Fatalf("patch:0 was told at %v,%v, kept at %v", v["x"], v["y"], was0)
	}
	if v := plotOf(t, snap, "patch:3"); v["x"] != nil {
		t.Fatalf("patch:3 was told a spot of its own: %v", v)
	}
	// Reached where it stands, not at the layout's new spot.
	r2.pact(c, 1, "patch:0", "pet", nil)
	r2.ok(c)

	// Written back with its own spot: a later restart keeps it, by soilFront 1.
	r2.g.save()
	r3 := newPatchRig(t, false)
	p0 = r3.live(oldMainStreet, "patch:0")
	if p0 == nil || !p0.kept || p0.spot.x != was0[0] || p0.spot.y != was0[1] {
		t.Fatalf("after a second restart patch:0 is %+v", p0)
	}
	// A plot planted after the move, at the layout's spot, stays there (no "was" for a soilFront file).
	d := r3.at(3, "Cy", oldMainStreet, "patch:3")
	r3.ledger.give(3, "bean_spice", 1)
	r3.pact(d, 1, "patch:3", "plant", map[string]any{"bean": "bean_spice"})
	r3.ok(d)
	r3.g.save()
	r4 := newPatchRig(t, false)
	if p3 := r4.live(oldMainStreet, "patch:3"); p3 == nil || p3.kept || p3.spot != r4.spot(oldMainStreet, "patch:3") || p3.stage != "seedling" {
		t.Fatalf("a Seedling planted after the move is %+v", p3)
	}

	// Once nothing grows in it (withered), the kept plot goes to the layout's spot.
	p0 = r4.live(oldMainStreet, "patch:0")
	p0.seed, p0.stage = nil, "dirty"
	if got := r4.g.spotOf(oldMainStreet, "patch:0"); got != r4.spot(oldMainStreet, "patch:0") || p0.kept {
		t.Fatalf("the withered patch:0 stands at %+v, kept %v", got, p0.kept)
	}
}

func TestPatchLayoutWasNamesOnlyItsOwnPlots(t *testing.T) {
	if _, err := loadPatchWorld([]byte(`{"rules":{},"streets":{}}`)); err == nil {
		t.Fatal("bad rules loaded")
	}
	var file map[string]any
	if err := json.Unmarshal(patchesJSON, &file); err != nil {
		t.Fatal(err)
	}
	streets := file["streets"].(map[string]any)
	row := streets[oldMainStreet].(map[string]any)
	row["was"] = map[string]any{"patch:99": []any{1.0, 2.0}}
	b, _ := json.Marshal(file)
	if _, err := loadPatchWorld(b); err == nil {
		t.Fatal("a was for a key the layout does not have loaded")
	}
}

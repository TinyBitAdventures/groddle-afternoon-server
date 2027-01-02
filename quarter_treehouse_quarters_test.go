package main

import (
	"fmt"
	"testing"
)

// Lane treeq (Austin 2026-12-08: "open the other three"): Groddle Forest's other three treehouse quarters, one
// block each, as data: Pasha's Place, Fairgower Lane and Tii Street Treehouses' 1100 blocks (seven lots 1105 ..
// 1165 each, as Doon Way's 1100 block), written by the game's tools/build-realtime-quarters.mjs. No code names a
// block; these tests read the embedded data/quarters.json.

var newTreehouseBlocks = map[string]string{
	"GTRPP1100BLOCK1": "Pasha's Place Treehouses, 1100 block",
	"GTRFL1100BLOCK1": "Fairgower Lane Treehouses, 1100 block",
	"GTRTS1100BLOCK1": "Tii Street Treehouses, 1100 block",
	"GTRVB1100BLOCK1": "Vuos Bosca Treehouses, 1100 block",
}

func TestTheOtherThreeTreehouseQuartersAreData(t *testing.T) {
	d := parseQuarterData(quartersJSON)
	for street, label := range newTreehouseBlocks {
		b, ok := d.Streets[street]
		if !ok || b.Label != label || b.Kind != "treehouse" {
			t.Fatalf("%s: %+v", street, b)
		}
		if fmt.Sprint(b.Lots) != "[1105 1115 1125 1135 1145 1155 1165]" {
			t.Fatalf("%s: seven lots 1105 .. 1165: %v", street, b.Lots)
		}
	}
	// Doon Way and Tii Street each have four blocks (#1687, W316, dec-30-evening-check).
	for id, name := range map[string]string{"DW": "Doon Way", "TS": "Tii Street"} {
		for i, n := range []int{1100, 1200, 1300, 1400} {
			b := d.Streets[fmt.Sprintf("GTR%s%dBLOCK1", id, n)]
			if b.Kind != "treehouse" || b.Label != fmt.Sprintf("%s Treehouses, %d block", name, n) || len(b.Lots) != 7 || b.Lots[0] != 1105+100*i || b.Lots[6] != 1165+100*i {
				t.Fatalf("%s's %d block: %+v", name, n, b)
			}
		}
	}
	m := &quarter{data: d}
	spots := m.treehouseSpots()
	// Pasha's Place's tall block (I1649) is open to walk round, its twelve not for sale yet (Austin 2027-01-01).
	if tall := d.Streets["GTRPP3100BLOCK1"]; len(spots) != 91 || !tall.Soon || len(tall.Lots) != 12 || !m.closedBlock("GTRPP3100BLOCK1") || m.closedBlock("GTRPP1200BLOCK1") {
		t.Fatalf("thirteen blocks of seven for sale and a tall block that sells none yet: %d %+v", len(spots), tall)
	}
	for street := range newTreehouseBlocks {
		if !hasSpot(spots, street, 1105) || !hasSpot(spots, street, 1165) {
			t.Fatalf("%s's lots are for sale: %v", street, spots)
		}
	}
}

// A lot in a new quarter is bought online as one in Doon Way's: the claim goes to the site with its street, the
// listing marks it sold on every treehouse block. Its 1125 is not Doon Way's 1125: a Doon Way owner keeps theirs,
// and (one treehouse each, across every quarter) is refused a second in a new quarter.
func TestALotInANewQuarterSellsOnlineAndDoonWaysOwnersKeepTheirs(t *testing.T) {
	site := newFakeQuarterSite()
	doon := treehouseSpot{Street: "GTRDW1100BLOCK1", Lot: 1125}
	site.rows[doon.Street+"#1125"] = quarterRow{Street: doon.Street, Lot: 1125, Owner: 9, Name: "Bo", At: 1_600_000_000}
	r := newQuarterRigWith(t, site, func(r *quarterRig) { r.now = treehouseNow(treehouseDay) })
	owner := r.hub.provided["quarter.owner"].(func(string, int) int64)
	heldOn := r.hub.provided["quarter.heldOn"].(func(string, int64, int) (int, string, int))
	_, listed, _ := r.m.listing()
	if len(listed) != 90 || hasSpot(listed, doon.Street, doon.Lot) || !hasSpot(listed, "GTRPP1100BLOCK1", 1125) {
		t.Fatalf("every free lot of every quarter: %v", listed)
	}

	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.at(ada, "GTRPP1100BLOCK1")
	frames := drain(ada)
	if st := pick(t, frames, "quarter_lots"); st["street"] != "GTRPP1100BLOCK1" || len(st["lots"].([]any)) != 0 {
		t.Fatalf("Pasha's Place Treehouses' own table: %v", st)
	}
	pick(t, frames, "treehouse_listing")
	r.at(bo, "GTRFL1100BLOCK1")
	drain(bo)
	r.claim(ada, 1125)
	if got := pick(t, drain(ada), "quarter_claimed"); got["status"] != "settled" || got["lot"] != float64(1125) {
		t.Fatalf("Ada buys 1125 Pasha's Place Treehouses: %v", got)
	}
	if c := site.claims[len(site.claims)-1]; c.Street != "GTRPP1100BLOCK1" || c.Lot != 1125 || c.ID != 7 {
		t.Fatalf("the site is asked for the street's lot: %+v", c)
	}
	f := pick(t, drain(bo), "treehouse_listing")
	if sold := spotsOf(t, f["sold"]); len(sold) != 1 || sold[0] != (treehouseSpot{Street: "GTRPP1100BLOCK1", Lot: 1125}) {
		t.Fatalf("sold on every treehouse block: %v", f)
	}
	if owner("GTRPP1100BLOCK1", 1125) != 7 || owner(doon.Street, 1125) != 9 {
		t.Fatalf("two lots 1125, two owners")
	}
	if lot, kind, _ := heldOn("GTRPP1100BLOCK1", 7, 0); lot != 1125 || kind != "treehouse" {
		t.Fatalf("Ada's treehouse: %d %q", lot, kind)
	}

	// Bo, who has had a Doon Way treehouse since before, is refused one on Fairgower Lane and keeps his own.
	r.claim(bo, 1145)
	if got := pick(t, drain(bo), "quarter_claimed"); got["why"] != "have" {
		t.Fatalf("a second treehouse: %v", got)
	}
	if owner(doon.Street, 1125) != 9 || owner("GTRFL1100BLOCK1", 1145) != 0 {
		t.Fatalf("Bo's Doon Way treehouse is untouched")
	}
	if lot, kind, _ := heldOn(doon.Street, 9, 0); lot != 1125 || kind != "treehouse" {
		t.Fatalf("Bo's: %d %q", lot, kind)
	}
}

package main

import (
	"fmt"
	"strings"
	"testing"
)

// Apartments (Austin 2026-11-29): two abandoned towers reopen as apartment quarters, every floor a
// block of eight doors (the game's js/quarter.js apartmentQuarter, written to data/quarters.json by
// tools/build-realtime-quarters.mjs). Nothing here names one: a floor is a block like any other. Glitch
// held one home per player across houses and apartments (inc_pols.js pols_canBuy has_other, 31-35);
// since 2026-11-30 (Austin) one Quarter lot and one apartment, one of each kind.

const (
	aptGregarious2 = "GDOBRNDMU2V2Q34" // Gregarious Towers, floor 2
	aptSabudana4   = "GNV6EEAJS2V26B2" // Sabudana Drama Towers, floor 4
)

func TestApartmentFloorsAreDataWithEightDoorsEach(t *testing.T) {
	d := parseQuarterData(quartersJSON)
	floors := 0
	for street, b := range d.Streets {
		if !strings.Contains(b.Label, ", floor ") {
			continue
		}
		floors++
		var n int
		fmt.Sscanf(b.Label[strings.LastIndex(b.Label, " ")+1:], "%d", &n)
		want := []int{10, 20, 30, 40, 60, 70, 80, 90}
		if len(b.Lots) != len(want) {
			t.Fatalf("%s %q: eight doors, got %v", street, b.Label, b.Lots)
		}
		for i, slot := range want {
			if b.Lots[i] != n*100+slot {
				t.Fatalf("%s %q: door %d is %d, want %d (generate_pol_label 'apartment': y##)", street, b.Label, i, b.Lots[i], n*100+slot)
			}
		}
	}
	if floors != 11 {
		t.Fatalf("Sabudana Drama Towers' four floors, Gregarious Towers' four and Egret Taun Towers' three: %d", floors)
	}
	if d.Streets[aptGregarious2].Label != "Gregarious Towers, floor 2" || d.Streets[aptSabudana4].Label != "Sabudana Drama Towers, floor 4" {
		t.Fatalf("labels: %q %q", d.Streets[aptGregarious2].Label, d.Streets[aptSabudana4].Label)
	}
	for _, wantBog := range []struct{ tsid, label, parent string }{
		{"GQF0100000001", "Froughtful Villa Apartments", "GTJ103U2KJK1BLG"},
		{"GQF0200000001", "Amerran Villa Apartments", "GTJ11HQLJUV1R15"},
		{"GQF0300000001", "Oulanka Villa Apartments", "GIF10O20NQU1B2P"},
		{"GQF0400000001", "Coci Villa Apartments", "GA9QOQAL96A2L2K"},
	} {
		bog, ok := d.Streets[wantBog.tsid]
		if !ok || bog.Kind != "apartment" || bog.Label != wantBog.label || bog.Parent != wantBog.parent || len(bog.Lots) != 10 {
			t.Fatalf("%s in data/quarters.json: ok=%v %+v", wantBog.label, ok, bog)
		}
	}
}

// One of each kind (Austin 2026-11-30): a player may hold one Quarter lot and one apartment at once.
// A second of the same kind is refused here (has_other, the kind named) without asking the site, and
// giving one up never touches the other.
func TestOneOfEachKindALotAndAnApartment(t *testing.T) {
	site := newFakeQuarterSite()
	r := newQuarterRig(t, site)
	ada := r.connect(7, "Ada")
	owner := r.hub.provided["quarter.owner"].(func(string, int) int64)
	if parseQuarterData(quartersJSON).Streets[aptGregarious2].Kind != "apartment" || parseQuarterData(quartersJSON).Streets[quarterBlock].Kind != "lot" {
		t.Fatalf("data/quarters.json names each block's kind")
	}

	r.at(ada, quarterBlock)
	drain(ada)
	r.claim(ada, 1105)
	if got := pick(t, drain(ada), "quarter_claimed"); got["status"] != "settled" {
		t.Fatalf("Ada has 1105: %v", got)
	}
	r.at(ada, aptGregarious2)
	if st := pick(t, drain(ada), "quarter_lots"); st["street"] != aptGregarious2 || len(st["lots"].([]any)) != 0 {
		t.Fatalf("an apartment floor has its own table: %v", st)
	}
	r.claim(ada, 240)
	if got := pick(t, drain(ada), "quarter_claimed"); got["status"] != "settled" || got["lot"] != float64(240) {
		t.Fatalf("a lot and an apartment: one of each: %v", got)
	}
	r.claim(ada, 230)
	if got := pick(t, drain(ada), "quarter_claimed"); got["why"] != "have" || got["text"] != quarterTextHaveApartment {
		t.Fatalf("a second apartment is refused, naming the apartment: %v", got)
	}
	r.claim(ada, 250)
	if got := pick(t, drain(ada), "quarter_claimed"); got["why"] != "lot" {
		t.Fatalf("250 is the lift's slot, no door: %v", got)
	}
	r.at(ada, quarterBlock2)
	drain(ada)
	r.claim(ada, 1215)
	if got := pick(t, drain(ada), "quarter_claimed"); got["why"] != "have" || got["text"] != quarterTextHave {
		t.Fatalf("a second Quarter lot is refused, naming the lot: %v", got)
	}

	// Away from both, a give-up that names no kind is refused: which one?
	r.at(ada, quarterOther)
	drain(ada)
	r.do(ada, map[string]any{"t": "quarter_release"})
	r.settle()
	if got := pick(t, drain(ada), "quarter_released"); got["why"] != "which" || got["text"] != quarterTextWhich {
		t.Fatalf("two homes and no kind: %v", got)
	}
	// Giving up the apartment by name keeps the lot.
	r.do(ada, map[string]any{"t": "quarter_release", "kind": "apartment"})
	r.settle()
	if got := pick(t, drain(ada), "quarter_released"); got["status"] != "settled" || got["lot"] != float64(240) {
		t.Fatalf("the apartment given up: %v", got)
	}
	if owner(aptGregarious2, 240) != 0 || owner(quarterBlock, 1105) != 7 {
		t.Fatalf("the lot stays: %d %d", owner(aptGregarious2, 240), owner(quarterBlock, 1105))
	}
	if c := site.frees[len(site.frees)-1]; c.Kind != "apartment" || c.Street != aptGregarious2 || c.Lot != 240 {
		t.Fatalf("the site is told which: %+v", c)
	}
	// An apartment again, then the lot given up from its own block (no kind: the block names it).
	r.at(ada, aptSabudana4)
	drain(ada)
	r.claim(ada, 410)
	if got := pick(t, drain(ada), "quarter_claimed"); got["status"] != "settled" {
		t.Fatalf("another apartment once the first is gone: %v", got)
	}
	r.at(ada, quarterBlock)
	drain(ada)
	r.do(ada, map[string]any{"t": "quarter_release"})
	r.settle()
	if got := pick(t, drain(ada), "quarter_released"); got["status"] != "settled" || got["lot"] != float64(1105) {
		t.Fatalf("the lot given up from its block: %v", got)
	}
	if owner(quarterBlock, 1105) != 0 || owner(aptSabudana4, 410) != 7 {
		t.Fatalf("the apartment stays: %d %d", owner(quarterBlock, 1105), owner(aptSabudana4, 410))
	}
	// A kind not held.
	r.do(ada, map[string]any{"t": "quarter_release", "kind": "lot"})
	r.settle()
	if got := pick(t, drain(ada), "quarter_released"); got["why"] != "none" {
		t.Fatalf("no lot to give up: %v", got)
	}
	// With only one home, a give-up from anywhere gives up that one.
	r.at(ada, quarterOther)
	drain(ada)
	r.do(ada, map[string]any{"t": "quarter_release"})
	r.settle()
	if got := pick(t, drain(ada), "quarter_released"); got["status"] != "settled" || got["lot"] != float64(410) {
		t.Fatalf("the only home: %v", got)
	}
}

// The site's table may hold multiple holdings of any kind for a player (I502): all reach the blocks and byOwner.
func TestTheTableKeepsMultipleHoldingsPerPlayer(t *testing.T) {
	site := newFakeQuarterSite()
	site.rows[quarterBlock+"#1105"] = quarterRow{Street: quarterBlock, Lot: 1105, Owner: 7, Name: "Ada"}
	site.rows[aptGregarious2+"#240"] = quarterRow{Street: aptGregarious2, Lot: 240, Owner: 7, Name: "Ada"}
	site.rows[quarterBlock+"#1115"] = quarterRow{Street: quarterBlock, Lot: 1115, Owner: 7, Name: "Ada"} // a second lot (bonus slot): kept!
	r := newQuarterRig(t, site)
	owner := r.hub.provided["quarter.owner"].(func(string, int) int64)
	if owner(quarterBlock, 1105) != 7 || owner(aptGregarious2, 240) != 7 || owner(quarterBlock, 1115) != 7 {
		t.Fatalf("all holdings kept: %d %d %d", owner(quarterBlock, 1105), owner(aptGregarious2, 240), owner(quarterBlock, 1115))
	}
	if len(r.m.holdingsOf(7, quarterKindLot)) != 2 || len(r.m.holdingsOf(7, "")) != 3 {
		t.Fatalf("byOwner tracks all holdings: %+v", r.m.holdingsOf(7, ""))
	}
}

// Two players at one For Sale door at once: the first claim the site weighs holds it; the other is
// refused as taken, and the site is asked once.
func TestTwoPlayersAtOneApartmentDoor(t *testing.T) {
	r := newQuarterRig(t, nil)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.at(ada, aptSabudana4)
	r.at(bo, aptSabudana4)
	drain(ada)
	drain(bo)
	r.do(ada, map[string]any{"t": "quarter_claim", "lot": 460})
	r.do(bo, map[string]any{"t": "quarter_claim", "lot": 460})
	if got := pick(t, drain(bo), "quarter_claimed"); got["why"] != "taken" {
		t.Fatalf("Bo is refused while Ada's claim is weighed: %v", got)
	}
	r.settle()
	frames := drain(ada)
	if got := pick(t, frames, "quarter_claimed"); got["status"] != "settled" || got["lot"] != float64(460) {
		t.Fatalf("Ada's claim settles: %v", got)
	}
	if o := quarterOwners(t, pick(t, drain(bo), "quarter_lots")); o[460] != 7 {
		t.Fatalf("everyone on the floor hears the owner: %v", o)
	}
	if len(r.site.claims) != 1 {
		t.Fatalf("the site was asked once: %d", len(r.site.claims))
	}
}

// Austin 2026-12-12: Sabudana Drama Towers' floor 1 is kept for a coffee shop. data/quarters.json carries `soon` on
// that floor and on the 3100 treehouse block (the game's js/quarter.js apartmentQuarter soon: [1]); its eight doors stay, so the floor is
// still a block of eight. Every claim there is refused "closed" with the soon words, before the site is asked,
// while the other floors sell as before. A release is never refused: a holder there (nobody on live) gives it up.
func TestAFloorKeptForSomethingNewSellsNothing(t *testing.T) {
	const aptSabudana1 = "GNV6EBBIS2V2JB8"
	soonStreets := map[string]bool{
		aptSabudana1:      true, // Sabudana Drama Towers, floor 1 (coffee shop)
		"GTRPP3100BLOCK1": true, // Pasha's Place Treehouses, the tall 3100 block: open to visit, sells none yet (W584)
	}
	d := parseQuarterData(quartersJSON)
	for street, b := range d.Streets {
		if b.Soon != soonStreets[street] {
			t.Fatalf("%s %q: soon %v (expected %v)", street, b.Label, b.Soon, soonStreets[street])
		}
	}
	if b := d.Streets[aptSabudana1]; b.Label != "Sabudana Drama Towers, floor 1" || b.Kind != "apartment" || len(b.Lots) != 8 {
		t.Fatalf("floor 1 keeps its eight doors: %+v", b)
	}
	site := newFakeQuarterSite()
	r := newQuarterRig(t, site)
	ada := r.connect(7, "Ada")
	r.at(ada, aptSabudana1)
	drain(ada)
	for _, lot := range d.Streets[aptSabudana1].Lots {
		r.claim(ada, lot)
		got := pick(t, drain(ada), "quarter_claimed")
		if got["status"] != "refused" || got["why"] != "closed" || got["text"] != "This floor is not for sale. Something new is coming soon." {
			t.Fatalf("a claim on floor 1's %d: %v", lot, got)
		}
	}
	if len(site.claims) != 0 {
		t.Fatalf("the site is not asked: %+v", site.claims)
	}
	// Floor 4 next door sells as before.
	r.at(ada, aptSabudana4)
	drain(ada)
	r.claim(ada, 430)
	if got := pick(t, drain(ada), "quarter_claimed"); got["status"] != "settled" || got["lot"] != float64(430) {
		t.Fatalf("floor 4 still sells: %v", got)
	}

	// Someone holding a door there (a row the site sends) can still give it up.
	site2 := newFakeQuarterSite()
	site2.rows[aptSabudana1+"#110"] = quarterRow{Street: aptSabudana1, Lot: 110, Owner: 9, Name: "Bo"}
	r2 := newQuarterRig(t, site2)
	bo := r2.connect(9, "Bo")
	r2.at(bo, aptSabudana1)
	drain(bo)
	r2.do(bo, map[string]any{"t": "quarter_release", "kind": "apartment"})
	r2.settle()
	if got := pick(t, drain(bo), "quarter_released"); got["status"] != "settled" || got["lot"] != float64(110) {
		t.Fatalf("a holder on floor 1 gives it up: %v", got)
	}
}

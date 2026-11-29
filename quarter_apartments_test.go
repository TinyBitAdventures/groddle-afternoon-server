package main

import (
	"fmt"
	"strings"
	"testing"
)

// Apartments (Austin 2026-11-29): two abandoned towers reopen as apartment quarters, every floor a
// block of eight doors (the game's js/quarter.js apartmentQuarter, written to data/quarters.json by
// tools/build-realtime-quarters.mjs). Nothing here names one: a floor is a block like any other, and
// one home per player holds across quarter lots and apartments together (inc_pols.js pols_canBuy
// has_other, 31-35: a house or an apartment).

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
	if floors != 7 {
		t.Fatalf("Sabudana Drama Towers' four floors and Gregarious Towers' three: %d", floors)
	}
	if d.Streets[aptGregarious2].Label != "Gregarious Towers, floor 2" || d.Streets[aptSabudana4].Label != "Sabudana Drama Towers, floor 4" {
		t.Fatalf("labels: %q %q", d.Streets[aptGregarious2].Label, d.Streets[aptSabudana4].Label)
	}
}

func TestOneHomeAcrossQuarterLotsAndApartments(t *testing.T) {
	site := newFakeQuarterSite()
	r := newQuarterRig(t, site)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	owner := r.hub.provided["quarter.owner"].(func(string, int) int64)

	// A lot, then an apartment: refused here, without asking the site.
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
	asked := len(site.claims)
	r.claim(ada, 240)
	if got := pick(t, drain(ada), "quarter_claimed"); got["why"] != "have" || got["text"] != quarterTextHave {
		t.Fatalf("an apartment after a lot is refused (has_other): %v", got)
	}
	if len(site.claims) != asked {
		t.Fatalf("refused here without asking the site")
	}
	// A door the floor does not have.
	r.claim(ada, 250)
	if got := pick(t, drain(ada), "quarter_claimed"); got["why"] != "lot" {
		t.Fatalf("250 is the lift's slot, no door: %v", got)
	}

	// An apartment, then a lot.
	r.at(bo, aptGregarious2)
	drain(bo)
	r.claim(bo, 240)
	if got := pick(t, drain(bo), "quarter_claimed"); got["status"] != "settled" || got["lot"] != float64(240) {
		t.Fatalf("Bo has 240 Gregarious Towers: %v", got)
	}
	r.at(bo, quarterBlock)
	drain(bo)
	r.claim(bo, 1115)
	if got := pick(t, drain(bo), "quarter_claimed"); got["why"] != "have" {
		t.Fatalf("a lot after an apartment is refused (has_other): %v", got)
	}
	if owner(aptGregarious2, 240) != 9 || owner(quarterBlock, 1105) != 7 || owner(quarterBlock, 1115) != 0 {
		t.Fatalf("one home each: %d %d %d", owner(aptGregarious2, 240), owner(quarterBlock, 1105), owner(quarterBlock, 1115))
	}
	// Given up from the quarter block, the apartment goes back on sale; then the lot is Bo's.
	r.do(bo, map[string]any{"t": "quarter_release"})
	r.settle()
	if got := pick(t, drain(bo), "quarter_released"); got["status"] != "settled" || got["lot"] != float64(240) {
		t.Fatalf("Bo's 240 given up: %v", got)
	}
	r.claim(bo, 1115)
	if got := pick(t, drain(bo), "quarter_claimed"); got["status"] != "settled" {
		t.Fatalf("then a lot: %v", got)
	}
	// Sabudana Drama Towers' 410 and Gregarious Towers' floors are other streets: the same number on
	// two towers is two homes.
	cy := r.connect(11, "Cy")
	r.at(cy, aptSabudana4)
	drain(cy)
	r.claim(cy, 410)
	if got := pick(t, drain(cy), "quarter_claimed"); got["status"] != "settled" {
		t.Fatalf("Cy has 410 Sabudana Drama Towers: %v", got)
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

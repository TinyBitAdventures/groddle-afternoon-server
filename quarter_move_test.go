package main

import "testing"

// Moving house (Austin 2026-12-21): the home changes address in one step and is never given up.

func quarterMove(r *quarterRig, cl *Client, lot int, from string, fromLot int) {
	r.do(cl, map[string]any{"t": "quarter_move", "lot": lot, "fromStreet": from, "fromLot": fromLot})
	r.settle()
}

func TestAMoveSwapsTheAddressAndNeverGivesTheApartmentUp(t *testing.T) {
	site := newFakeQuarterSite()
	site.price = 1500
	site.purses[7] = 5000
	gone := []int64{}
	r := newQuarterRigWith(t, site, func(r *quarterRig) {
		r.hub.provided["homes.apartmentGone"] = func(owner int64, _ int, _ bool) { gone = append(gone, owner) }
	})
	owner := r.hub.provided["quarter.owner"].(func(string, int) int64)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.at(ada, aptGregarious2)
	r.at(bo, aptGregarious2)
	r.claim(ada, 210)
	drain(ada)
	drain(bo)

	quarterMove(r, ada, 220, aptGregarious2, 210)
	got := pick(t, drain(ada), "quarter_moved")
	if got["status"] != "settled" || got["lot"] != float64(220) || got["fromLot"] != float64(210) || got["street"] != aptGregarious2 || got["fromStreet"] != aptGregarious2 || got["currants"] != float64(1300) {
		t.Fatalf("the move: %v", got)
	}
	if got["oid"] == nil {
		t.Fatalf("a settled move is owed until the page saves it: %v", got)
	}
	if owner(aptGregarious2, 210) != 0 || owner(aptGregarious2, 220) != 7 || site.purses[7] != 2200 {
		t.Fatalf("210 free, 220 Ada's: %d %d purse %d", owner(aptGregarious2, 210), owner(aptGregarious2, 220), site.purses[7])
	}
	if len(gone) != 0 || len(site.frees) != 0 {
		t.Fatalf("nobody is walked out and no key is taken back: gone %v frees %v", gone, site.frees)
	}
	if rows := quarterOwners(t, pick(t, drain(bo), "quarter_lots")); rows[220] != 7 || rows[210] != 0 {
		t.Fatalf("everyone on the floor hears it: %v", rows)
	}
}

func TestAMoveIsRefusedWithoutAskingTheSite(t *testing.T) {
	site := newFakeQuarterSite()
	r := newQuarterRig(t, site)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.at(ada, quarterBlock)
	r.at(bo, quarterBlock)
	r.claim(ada, 1105)
	r.claim(bo, 1115)
	drain(ada)
	for _, c := range []struct {
		lot     int
		from    string
		fromLot int
		why     string
	}{
		{1115, quarterBlock, 1105, "taken"}, // Bo's
		{1105, quarterBlock, 1105, "taken"}, // the same place
		{1125, quarterBlock, 1115, "none"},  // out of Bo's home
		{1125, quarterBlock, 1135, "none"},  // out of nobody's
		{1125, "GNOSUCHSTREET1", 1, "none"}, // out of nowhere
		{9999, quarterBlock, 1105, "lot"},   // to no lot of this block
	} {
		quarterMove(r, ada, c.lot, c.from, c.fromLot)
		if got := pick(t, drain(ada), "quarter_moved"); got["status"] != "refused" || got["why"] != c.why || got["text"] == "" {
			t.Fatalf("%+v: %v", c, got)
		}
	}
	if len(site.moves) != 0 {
		t.Fatalf("the site was asked: %v", site.moves)
	}
}

func TestAMoveWaitsItsTurnAndHoldsTheLotItAsksFor(t *testing.T) {
	r := newQuarterRig(t, nil)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.at(ada, quarterBlock)
	r.at(bo, quarterBlock)
	r.claim(ada, 1105)
	drain(ada)
	drain(bo)
	r.do(ada, map[string]any{"t": "quarter_move", "lot": 1125, "fromStreet": quarterBlock, "fromLot": 1105})
	// While the site weighs it: no second op of hers, and nobody else gets the lot.
	r.do(ada, map[string]any{"t": "quarter_release", "kind": "lot"})
	if got := pick(t, drain(ada), "quarter_released"); got["why"] != "busy" {
		t.Fatalf("a give-up during a move: %v", got)
	}
	r.do(bo, map[string]any{"t": "quarter_claim", "lot": 1125})
	if got := pick(t, drain(bo), "quarter_claimed"); got["why"] != "taken" {
		t.Fatalf("a claim on the lot she is moving to: %v", got)
	}
	r.settle()
	if got := pick(t, drain(ada), "quarter_moved"); got["status"] != "settled" {
		t.Fatalf("the move: %v", got)
	}
	// No answer from the site: she keeps the home she has.
	r.site.silent = true
	quarterMove(r, ada, 1135, quarterBlock, 1125)
	if got := pick(t, drain(ada), "quarter_moved"); got["status"] != "refused" || got["why"] != "off" {
		t.Fatalf("a silent site: %v", got)
	}
	if h := r.m.holdingsOf(7, quarterKindLot); len(h) != 1 || h[0].Lot != 1125 {
		t.Fatalf("still at 1125: %+v", h)
	}
}

package main

import "testing"

// Red-team 12-19: a worn tool given to another player arrived repaired. stack() keeps the giver's "r"
// (only capped at the class's points), and the ledger keeps counts only; the site now settles each
// tool's points from the giver's stored save (LedgerGift::heldWear) and answers them, and both games
// hear the site's points, never the giver's higher claim.

func wearPts(n int) *int { return &n }

func pointsOf(t *testing.T, v any) any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("not an item: %v", v)
	}
	return m["r"]
}

func TestGiftToolArrivesWithTheSitesWearNotTheClaim(t *testing.T) {
	r := newGiftRig(t)
	ada, bo := r.together()
	// Ada's pick has 3 points left; her game claims it is new.
	r.site.answer = giftAnswer{Status: "settled", Level: 4, Items: []tradeItem{{C: "pick", N: 1, R: wearPts(3)}}}
	r.do(ada, map[string]any{"t": "gift_give", "to": 9, "item": map[string]any{"c": "pick", "n": 1, "r": 100}})
	r.settle()
	if got := only(t, drain(bo), "gift_got"); pointsOf(t, got["item"]) != float64(3) {
		t.Fatalf("Bo's pick keeps Ada's real wear: %v", got)
	}
	if g := only(t, drain(ada), "gift_given"); pointsOf(t, g["item"]) != float64(3) {
		t.Fatalf("Ada hears the same: %v", g)
	}
	// With no "r" (a new one to the receiver's game), the site's points still win.
	r.site.answer = giftAnswer{Status: "settled", Level: 4, Items: []tradeItem{{C: "pick", N: 1, R: wearPts(5)}}}
	r.do(ada, map[string]any{"t": "gift_give", "to": 9, "item": map[string]any{"c": "pick", "n": 1}})
	r.settle()
	if got := only(t, drain(bo), "gift_got"); pointsOf(t, got["item"]) != float64(5) {
		t.Fatalf("a pick given with no points is not new: %v", got)
	}
}

func TestGiftBagToolsArriveWithTheSitesWear(t *testing.T) {
	r := newGiftRig(t)
	ada, bo := r.together()
	r.site.answer = giftAnswer{Status: "settled", Level: 4, Items: []tradeItem{
		{C: "bag_bigger_green", N: 1}, {C: "pick", N: 1, R: wearPts(2)}, {C: "cherry", N: 5}, {C: "pick", N: 1, R: wearPts(100)},
	}}
	r.do(ada, bagGive("g1", map[string]any{"c": "pick", "n": 1, "r": 100}, map[string]any{"c": "cherry", "n": 5}, map[string]any{"c": "pick", "n": 1, "r": 100}))
	r.settle()
	got := only(t, drain(bo), "gift_got")
	bag := got["bag"].([]any)
	if pointsOf(t, bag[0]) != float64(2) || pointsOf(t, bag[2]) != float64(100) || pointsOf(t, bag[1]) != nil {
		t.Fatalf("each slot's tool keeps the giver's real wear: %v", bag)
	}
}

func TestSiteWearOnlyEverLowers(t *testing.T) {
	gave := []tradeItem{{C: "pick", N: 1, R: wearPts(10)}, {C: "hoe", N: 1}}
	if w := siteWear(gave, []tradeItem{{C: "pick", N: 1, R: wearPts(50)}, {C: "hoe", N: 1}}); w == nil || *w[0].R != 10 || w[1].R != nil {
		t.Fatalf("a higher site value never raises the claim: %+v", w)
	}
	if w := siteWear(gave, []tradeItem{{C: "pick", N: 1}}); w != nil {
		t.Fatalf("a list that does not line up is ignored: %+v", w)
	}
	if w := siteWear(gave, []tradeItem{{C: "hoe", N: 1}, {C: "pick", N: 1}}); w != nil {
		t.Fatalf("classes out of order are ignored: %+v", w)
	}
	if w := siteWear(gave, nil); w != nil {
		t.Fatalf("an older site's answer (no items) changes nothing: %+v", w)
	}
	if *gave[0].R != 10 {
		t.Fatal("the asked goods are not changed in place")
	}
}

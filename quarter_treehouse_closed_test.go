package main

import "testing"

// Austin 2026-12-09 ("Fairgower Lane can start closed, then be unlocked after a street project (like live)"):
// Fairgower Lane (GCR103UREMK11MT) is street project 43, closed in a fresh world until it is built. Its treehouse
// block is closed with it: the listing offers none of its lots and a claim there is refused with the road words,
// before the site is asked. Once the project is built (projects.locked false) it sells as before.
func TestAClosedParentStreetClosesItsTreehouseBlock(t *testing.T) {
	const fl, fairgower = "GTRFL1100BLOCK1", "GCR103UREMK11MT"
	b := parseQuarterData(quartersJSON).Streets[fl]
	if b.Parent != fairgower || b.ParentLabel != "Fairgower Lane" || b.QuarterLabel != "Fairgower Lane Treehouses" {
		t.Fatalf("the block knows its parent street: %+v", b)
	}
	site := newFakeQuarterSite()
	closed := true
	r := newQuarterRigWith(t, site, func(r *quarterRig) { r.now = treehouseNow(treehouseDay) })
	r.hub.provided["projects.locked"] = func(street string) bool { return closed && street == fairgower }

	_, listed, _ := r.m.listing()
	if len(listed) != 35 || hasSpot(listed, fl, 1125) || !hasSpot(listed, "GTRPP1100BLOCK1", 1125) {
		t.Fatalf("no Fairgower lot while the road is closed: %d %v", len(listed), listed)
	}
	ada := r.connect(7, "Ada")
	r.at(ada, fl)
	drain(ada)
	r.claim(ada, 1125)
	got := pick(t, drain(ada), "quarter_claimed")
	want := "The road to Fairgower Lane is still under construction, so Fairgower Lane Treehouses are not open yet. They open when the road is built."
	if got["status"] != "refused" || got["why"] != "closed" || got["text"] != want {
		t.Fatalf("a claim on the closed block: %v", got)
	}
	if len(site.claims) != 0 {
		t.Fatalf("the site is not asked: %+v", site.claims)
	}

	// Job 43 built: every lot is listed again and the claim goes to the site.
	closed = false
	if _, listed, _ = r.m.listing(); len(listed) != 42 || !hasSpot(listed, fl, 1125) {
		t.Fatalf("every lot once built: %d", len(listed))
	}
	r.claim(ada, 1125)
	if got := pick(t, drain(ada), "quarter_claimed"); got["status"] != "settled" {
		t.Fatalf("bought once the road is built: %v", got)
	}
}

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
	if len(listed) != 84 || hasSpot(listed, fl, 1125) || !hasSpot(listed, "GTRPP1100BLOCK1", 1125) {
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
	if _, listed, _ = r.m.listing(); len(listed) != 91 || !hasSpot(listed, fl, 1125) {
		t.Fatalf("every lot once built: %d", len(listed))
	}
	r.claim(ada, 1125)
	if got := pick(t, drain(ada), "quarter_claimed"); got["status"] != "settled" {
		t.Fatalf("bought once the road is built: %v", got)
	}
}

// Austin 2027-01-01: Pasha's Place's 3100 block is open to walk round, its treehouses not for sale yet: a claim there is
// refused here, never asked of the site, and a lot of the block beside it still sells.
func TestTheTallTreehouseBlockSellsNoneYet(t *testing.T) {
	site := newFakeQuarterSite()
	r, _ := newTreehouseRig(t, site)
	ada := r.connect(7, "Ada")
	r.at(ada, "GTRPP3100BLOCK1")
	drain(ada)
	r.claim(ada, 3134)
	if f := pick(t, drain(ada), "quarter_claimed"); f["status"] != "refused" || f["why"] != "closed" || f["text"] != quarterTextSoonStreet || len(site.claims) != 0 {
		t.Fatalf("none for sale yet: %v, the site was asked %d times", f, len(site.claims))
	}
	r.at(ada, "GTRPP1200BLOCK1")
	drain(ada)
	r.claim(ada, 1235)
	if f := pick(t, drain(ada), "quarter_claimed"); f["status"] != "settled" {
		t.Fatalf("the 1200 block sells: %v", f)
	}
}

// Austin 2026-12-09: the Quarters keep the same rule (one closedBlock): Mien Evoke is street project 300 and Isalan
// Interval 284 (both built on live). While its parent street is closed a Quarter's block refuses a claim with the
// road words, before the site is asked; once built it sells as before. A Quarter with no project parent never closes.
func TestAClosedParentStreetClosesItsQuarterBlocks(t *testing.T) {
	cases := []struct{ block, parent, parentLabel, quarterLabel string }{
		{quarterBortola, "GHVLCNLR783251B", "Mien Evoke", "Mien Evoke Quarter"},
		{quarterAlakol, "GCR137T2HK123RR", "Isalan Interval", "Isalan Interval Quarter"},
		{quarterAlakol2, "GCR137T2HK123RR", "Isalan Interval", "Isalan Interval Quarter"},
	}
	for _, c := range cases {
		t.Run(c.block, func(t *testing.T) {
			b := parseQuarterData(quartersJSON).Streets[c.block]
			if b.Parent != c.parent || b.ParentLabel != c.parentLabel || b.QuarterLabel != c.quarterLabel {
				t.Fatalf("the block knows its parent street: %+v", b)
			}
			site := newFakeQuarterSite()
			closed := true
			r := newQuarterRigWith(t, site, nil)
			r.hub.provided["projects.locked"] = func(street string) bool { return closed && street == c.parent }
			lot := b.Lots[0]
			ada := r.connect(7, "Ada")
			r.at(ada, c.block)
			drain(ada)
			r.claim(ada, lot)
			got := pick(t, drain(ada), "quarter_claimed")
			want := "The road to " + c.parentLabel + " is still under construction, so " + c.quarterLabel + " is not open yet. It opens when the road is built."
			if got["status"] != "refused" || got["why"] != "closed" || got["text"] != want {
				t.Fatalf("a claim on the closed block: %v", got)
			}
			if len(site.claims) != 0 {
				t.Fatalf("the site is not asked: %+v", site.claims)
			}
			// Another Quarter's block, its parent not a closed project, sells while this one is closed.
			r.at(ada, quarterBlock)
			drain(ada)
			r.claim(ada, 1105)
			if got := pick(t, drain(ada), "quarter_claimed"); got["status"] != "settled" {
				t.Fatalf("Marylpole Mount Quarter stays open: %v", got)
			}
		})
	}
	// Built: the claim goes to the site.
	site := newFakeQuarterSite()
	closed := false
	r := newQuarterRigWith(t, site, nil)
	r.hub.provided["projects.locked"] = func(street string) bool { return closed }
	ada := r.connect(7, "Ada")
	r.at(ada, quarterBortola)
	drain(ada)
	r.claim(ada, 1105)
	if got := pick(t, drain(ada), "quarter_claimed"); got["status"] != "settled" {
		t.Fatalf("bought once the road is built: %v", got)
	}
}

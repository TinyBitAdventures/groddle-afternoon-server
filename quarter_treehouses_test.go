package main

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

// Treehouses (Austin 2026-12-06): Doon Way Treehouses' blocks are a third kind of home, bought from
// today's listing only. The game lane writes their blocks into data/quarters.json; these tests build
// their own (treehouseFixture), as the game's tools/build-realtime-quarters.mjs writes them.

// treehouseFixture is Doon Way Treehouses: GTRDW<x><y>00BLOCK1 for x 1..3, y 1..8, seven lots each
// numbered <x><y>05 .. <x><y>65.
func treehouseFixture() quarterData {
	d := quarterData{Streets: map[string]quarterBlockData{}}
	for x := 1; x <= 3; x++ {
		for y := 1; y <= 8; y++ {
			lots := []int{}
			for i := 0; i < 7; i++ {
				lots = append(lots, x*1000+y*100+5+i*10)
			}
			d.Streets[fmt.Sprintf("GTRDW%d%d00BLOCK1", x, y)] = quarterBlockData{
				Label: fmt.Sprintf("Doon Way Treehouses, %d%d00 block", x, y), Kind: "treehouse", Lots: lots}
		}
	}
	return d
}

const (
	treeBlock  = "GTRDW1100BLOCK1"
	treeBlock2 = "GTRDW3800BLOCK1"
)

// treehouseDay is a Groddle day the tests stand in, an hour into it.
const treehouseDay = int64(30000)

func treehouseNow(day int64) time.Time {
	return time.UnixMilli(gameEpochMs + day*gameDayMs + 3_600_000)
}

// newTreehouseRig is the quarter rig with the real blocks and the treehouse fixture, on treehouseDay.
func newTreehouseRig(t *testing.T, site *fakeQuarterSite) (*quarterRig, *[]int64) {
	gone := &[]int64{}
	r := newQuarterRigWith(t, site, func(r *quarterRig) {
		r.now = treehouseNow(treehouseDay)
		for street, b := range treehouseFixture().Streets {
			r.m.data.Streets[street] = b
		}
		r.hub.provided["homes.treehouseGone"] = func(owner int64) { *gone = append(*gone, owner) }
	})
	return r, gone
}

func spotsOf(t *testing.T, v any) []treehouseSpot {
	t.Helper()
	raw, _ := json.Marshal(v)
	var out []treehouseSpot
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("spots: %v", err)
	}
	return out
}

func hasSpot(spots []treehouseSpot, street string, lot int) bool {
	for _, s := range spots {
		if s.Street == street && s.Lot == lot {
			return true
		}
	}
	return false
}

func TestTreehouseListingHashMatchesTheDesignsVectors(t *testing.T) {
	for s, want := range map[string]uint32{
		"":                           2166136261,
		"a":                          3826002220,
		"groddle-online|count|12345": 3094717434,
		"groddle-online|12345|GTRDW1100BLOCK1|1105": 2308024306,
	} {
		if got := treehouseFNV(s); got != want {
			t.Errorf("fnv(%q) = %d, want %d", s, got, want)
		}
	}
	if treehouseCount("groddle-online", 12345) != 3+int(3094717434%6) {
		t.Fatalf("N(12345)")
	}
	if treehouseDayOf(gameEpochMs) != 0 || treehouseDayOf(gameEpochMs-1) != -1 || treehouseDayOf(gameEpochMs+gameDayMs) != 1 {
		t.Fatalf("the Groddle day")
	}
}

func TestTreehouseListingCountsThreeToEightAndIsTheSameEveryTime(t *testing.T) {
	m := &quarter{data: treehouseFixture()}
	spots := m.treehouseSpots()
	if len(spots) != 24*7 {
		t.Fatalf("168 treehouse lots: %d", len(spots))
	}
	free := func(treehouseSpot) (bool, int64) { return false, 0 }
	seen := map[int]bool{}
	for day := int64(0); day < 3000; day++ {
		n := treehouseCount(treehouseSeed, day)
		if n < treehouseListMin || n > treehouseListMax {
			t.Fatalf("day %d lists %d", day, n)
		}
		seen[n] = true
		listed, sold := treehouseListing(treehouseSeed, day, spots, free)
		again, _ := treehouseListing(treehouseSeed, day, treehouseRank("x", 1, spots), free) // the order handed in does not matter
		if len(listed) != n || len(sold) != 0 || fmt.Sprint(listed) != fmt.Sprint(again) {
			t.Fatalf("day %d: %v / %v", day, listed, again)
		}
	}
	if len(seen) != 6 {
		t.Fatalf("every count 3..8 comes up: %v", seen)
	}
	a, _ := treehouseListing("groddle-online", 500, spots, free)
	b, _ := treehouseListing("groddle-solo", 500, spots, free)
	c, _ := treehouseListing("groddle-online", 501, spots, free)
	if fmt.Sprint(a) == fmt.Sprint(b) || fmt.Sprint(a) == fmt.Sprint(c) {
		t.Fatalf("the seed and the day pick: %v %v %v", a, b, c)
	}
}

// A lot sold today keeps its slot as sold (nothing takes its place); one held from before today is not
// eligible, so the next by rank takes the slot.
func TestTreehouseListingSoldTodayKeepsItsSlotAndAnOlderClaimIsNotEligible(t *testing.T) {
	m := &quarter{data: treehouseFixture()}
	spots := m.treehouseSpots()
	day := treehouseDay
	n := treehouseCount(treehouseSeed, day)
	ranked := treehouseRank(treehouseSeed, day, spots)
	free := func(treehouseSpot) (bool, int64) { return false, 0 }
	base, _ := treehouseListing(treehouseSeed, day, spots, free)
	if fmt.Sprint(base) != fmt.Sprint(ranked[:n]) {
		t.Fatalf("the first N by rank: %v", base)
	}
	held := ranked[1]
	listed, sold := treehouseListing(treehouseSeed, day, spots, func(s treehouseSpot) (bool, int64) { return s == held, day })
	if len(sold) != 1 || sold[0] != held || len(listed) != n-1 || hasSpot(listed, held.Street, held.Lot) || hasSpot(listed, ranked[n].Street, ranked[n].Lot) {
		t.Fatalf("sold today stays in its slot: listed %v sold %v", listed, sold)
	}
	listed, sold = treehouseListing(treehouseSeed, day, spots, func(s treehouseSpot) (bool, int64) { return s == held, day - 1 })
	if len(sold) != 0 || len(listed) != n || hasSpot(listed, held.Street, held.Lot) || listed[n-1] != ranked[n] {
		t.Fatalf("held from yesterday: not eligible, the next takes the slot: %v", listed)
	}
}

func TestTreehouseRowsCarryTheirClaimTime(t *testing.T) {
	var r quarterRow
	if err := json.Unmarshal([]byte(`{"street":"GTRDW1100BLOCK1","lot":1105,"owner":7,"name":"Ada","at":1700000000}`), &r); err != nil || r.At != 1_700_000_000 {
		t.Fatalf("at: %+v %v", r, err)
	}
	if treehouseFixture().Streets[treeBlock].Label != "Doon Way Treehouses, 1100 block" || treehouseFixture().Streets[treeBlock2].Lots[6] != 3865 {
		t.Fatalf("the fixture: %+v", treehouseFixture().Streets[treeBlock2])
	}
}

// The listing reaches a player who asks, who joins a treehouse block, and every treehouse block when a
// treehouse is sold; a claim of an unlisted lot is refused here, a listed one goes to the site.
func TestTodaysListingDecidesWhichTreehousesSell(t *testing.T) {
	site := newFakeQuarterSite()
	r, _ := newTreehouseRig(t, site)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	day, listed, _ := r.m.listing()
	if day != treehouseDay || len(listed) != treehouseCount(treehouseSeed, day) {
		t.Fatalf("today's: %d %v", day, listed)
	}

	r.do(ada, map[string]any{"t": "treehouse_listing"})
	got := pick(t, drain(ada), "treehouse_listing")
	ends := gameEpochMs + (treehouseDay+1)*gameDayMs - r.now.UnixMilli()
	if got["day"] != float64(treehouseDay) || got["endsIn"] != float64(ends) || fmt.Sprint(spotsOf(t, got["listed"])) != fmt.Sprint(listed) || len(spotsOf(t, got["sold"])) != 0 {
		t.Fatalf("asked: %v", got)
	}

	// Joining a treehouse block: its lots and today's listing. A Quarter block: no listing.
	r.at(bo, quarterBlock)
	if f := of(drain(bo), "treehouse_listing"); len(f) != 0 {
		t.Fatalf("a Quarter block has no listing: %v", f)
	}
	r.at(bo, treeBlock2)
	frames := drain(bo)
	pick(t, frames, "quarter_lots")
	if f := pick(t, frames, "treehouse_listing"); fmt.Sprint(spotsOf(t, f["listed"])) != fmt.Sprint(listed) {
		t.Fatalf("on joining a treehouse block: %v", f)
	}

	// An unlisted treehouse is refused here, the site never asked.
	var unlisted treehouseSpot
	for _, s := range r.m.treehouseSpots() {
		if !hasSpot(listed, s.Street, s.Lot) {
			unlisted = s
			break
		}
	}
	r.at(ada, unlisted.Street)
	drain(ada)
	r.claim(ada, unlisted.Lot)
	if got := pick(t, drain(ada), "quarter_claimed"); got["status"] != "refused" || got["why"] != "unlisted" || got["text"] != "That treehouse isn't for sale today." {
		t.Fatalf("unlisted: %v", got)
	}
	if len(site.claims) != 0 {
		t.Fatalf("refused without asking the site")
	}
	if quarterText("unlisted") != quarterTextUnlisted {
		t.Fatalf("the site's unlisted reads the same")
	}

	// A listed one goes to the site; every treehouse block hears it sold, and it keeps its slot.
	buy := listed[0]
	r.at(ada, buy.Street)
	drain(ada)
	drain(bo)
	r.claim(ada, buy.Lot)
	if got := pick(t, drain(ada), "quarter_claimed"); got["status"] != "settled" || got["lot"] != float64(buy.Lot) {
		t.Fatalf("a listed treehouse: %v", got)
	}
	if c := site.claims[len(site.claims)-1]; c.Street != buy.Street || c.Lot != buy.Lot || c.ID != 7 {
		t.Fatalf("the site is asked: %+v", c)
	}
	f := pick(t, drain(bo), "treehouse_listing")
	nowListed, nowSold := spotsOf(t, f["listed"]), spotsOf(t, f["sold"])
	if len(nowSold) != 1 || nowSold[0] != buy || hasSpot(nowListed, buy.Street, buy.Lot) || len(nowListed) != len(listed)-1 {
		t.Fatalf("sold for everyone, in its slot: %v", f)
	}
	for _, s := range nowListed {
		if !hasSpot(listed, s.Street, s.Lot) {
			t.Fatalf("nothing new enters in a sold lot's place: %v", s)
		}
	}
	// Sold is sold: another claim of it is taken (judged first), then a sold one is not for sale anyway.
	cy := r.connect(11, "Cy")
	r.at(cy, buy.Street)
	drain(cy)
	r.claim(cy, buy.Lot)
	if got := pick(t, drain(cy), "quarter_claimed"); got["why"] != "taken" {
		t.Fatalf("Ada's: %v", got)
	}

	// The next day it is an older claim: not eligible, and a lot the site table holds since then is kept.
	r.now = treehouseNow(treehouseDay + 1)
	_, listed2, sold2 := r.m.listing()
	if hasSpot(listed2, buy.Street, buy.Lot) || hasSpot(sold2, buy.Street, buy.Lot) || len(listed2) != treehouseCount(treehouseSeed, treehouseDay+1) {
		t.Fatalf("yesterday's sale is off today's listing: %v %v", listed2, sold2)
	}
}

// A treehouse the site says was claimed before today never lists; one claimed today lists as sold.
func TestTheSitesClaimTimeDecidesSoldToday(t *testing.T) {
	m := &quarter{data: treehouseFixture()}
	ranked := treehouseRank(treehouseSeed, treehouseDay, m.treehouseSpots())
	old, today := ranked[0], ranked[1]
	site := newFakeQuarterSite()
	dayStart := (gameEpochMs + treehouseDay*gameDayMs) / 1000
	site.rows[old.Street+"#"+fmt.Sprint(old.Lot)] = quarterRow{Street: old.Street, Lot: old.Lot, Owner: 9, Name: "Bo", At: dayStart - 60}
	site.rows[today.Street+"#"+fmt.Sprint(today.Lot)] = quarterRow{Street: today.Street, Lot: today.Lot, Owner: 11, Name: "Cy", At: dayStart + 60}
	r, _ := newTreehouseRig(t, site)
	_, listed, sold := r.m.listing()
	if hasSpot(listed, old.Street, old.Lot) || hasSpot(sold, old.Street, old.Lot) {
		t.Fatalf("held from before today: not eligible: %v %v", listed, sold)
	}
	if len(sold) != 1 || sold[0] != today || len(listed)+len(sold) != treehouseCount(treehouseSeed, treehouseDay) {
		t.Fatalf("claimed today: sold, in its slot: %v %v", listed, sold)
	}
	// A row the load sends without its time is from before today.
	site2 := newFakeQuarterSite()
	site2.rows[today.Street+"#"+fmt.Sprint(today.Lot)] = quarterRow{Street: today.Street, Lot: today.Lot, Owner: 11, Name: "Cy"}
	r2, _ := newTreehouseRig(t, site2)
	if _, l, s := r2.m.listing(); hasSpot(l, today.Street, today.Lot) || hasSpot(s, today.Street, today.Lot) {
		t.Fatalf("no time at the load: older: %v %v", l, s)
	}
}

// One of each kind: a Quarter lot, an apartment and a treehouse. A second treehouse is refused naming
// the treehouse; a give-up naming none with several held asks which; giving the treehouse up walks its
// visitors out (homes.treehouseGone) and leaves the rest.
func TestATreehouseIsAThirdKindOfHome(t *testing.T) {
	site := newFakeQuarterSite()
	r, gone := newTreehouseRig(t, site)
	ada := r.connect(7, "Ada")
	owner := r.hub.provided["quarter.owner"].(func(string, int) int64)
	heldOn := r.hub.provided["quarter.heldOn"].(func(string, int64) (int, string))
	_, listed, _ := r.m.listing()

	r.at(ada, quarterBlock)
	r.claim(ada, 1105)
	r.at(ada, aptGregarious2)
	r.claim(ada, 240)
	r.at(ada, listed[0].Street)
	drain(ada)
	r.claim(ada, listed[0].Lot)
	if got := pick(t, drain(ada), "quarter_claimed"); got["status"] != "settled" {
		t.Fatalf("a lot, an apartment and a treehouse: %v", got)
	}
	if owner(quarterBlock, 1105) != 7 || owner(aptGregarious2, 240) != 7 || owner(listed[0].Street, listed[0].Lot) != 7 {
		t.Fatalf("all three held")
	}
	for street, want := range map[string]string{quarterBlock: "lot", aptGregarious2: "apartment", listed[0].Street: "treehouse", quarterBlock2: ""} {
		if lot, kind := heldOn(street, 7); kind != want || (want != "") != (lot > 0) {
			t.Fatalf("heldOn(%s) = %d %q, want %q", street, lot, kind, want)
		}
	}
	asked := len(site.claims)
	r.at(ada, listed[1].Street)
	drain(ada)
	r.claim(ada, listed[1].Lot)
	if got := pick(t, drain(ada), "quarter_claimed"); got["why"] != "have" || got["text"] != "This location is for sale. You already own a treehouse, which you'll need to sell before you can buy a new one." {
		t.Fatalf("a second treehouse: %v", got)
	}
	if len(site.claims) != asked {
		t.Fatalf("refused here")
	}

	r.at(ada, quarterOther)
	drain(ada)
	r.do(ada, map[string]any{"t": "quarter_release"})
	r.settle()
	if got := pick(t, drain(ada), "quarter_released"); got["why"] != "which" || got["text"] != "Say which home to give up: your Quarter lot, your apartment or your treehouse." {
		t.Fatalf("which: %v", got)
	}
	r.do(ada, map[string]any{"t": "quarter_release", "kind": "treehouse"})
	r.settle()
	if got := pick(t, drain(ada), "quarter_released"); got["status"] != "settled" || got["lot"] != float64(listed[0].Lot) {
		t.Fatalf("the treehouse given up: %v", got)
	}
	if c := site.frees[len(site.frees)-1]; c.Kind != "treehouse" || c.Street != listed[0].Street {
		t.Fatalf("the site is told which: %+v", c)
	}
	if len(*gone) != 1 || (*gone)[0] != 7 {
		t.Fatalf("homes.treehouseGone: %v", *gone)
	}
	if owner(quarterBlock, 1105) != 7 || owner(aptGregarious2, 240) != 7 || owner(listed[0].Street, listed[0].Lot) != 0 {
		t.Fatalf("the others stay")
	}
	r.do(ada, map[string]any{"t": "quarter_release", "kind": "treehouse"})
	r.settle()
	if got := pick(t, drain(ada), "quarter_released"); got["why"] != "none" || got["text"] != "You don't have a treehouse." {
		t.Fatalf("no treehouse: %v", got)
	}
	// Giving the apartment up calls no treehouseGone.
	r.do(ada, map[string]any{"t": "quarter_release", "kind": "apartment"})
	r.settle()
	if len(*gone) != 1 {
		t.Fatalf("only the treehouse's: %v", *gone)
	}
	// Sold back mid-day, it may enter the listing again at its rank.
	if _, l, _ := r.m.listing(); !hasSpot(l, listed[0].Street, listed[0].Lot) {
		t.Fatalf("back on today's listing: %v", l)
	}
}

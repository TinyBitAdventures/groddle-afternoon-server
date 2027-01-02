package main

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

// Treehouses (Austin 2026-12-06): Doon Way Treehouses' blocks are a third kind of home; every lot nobody
// holds is for sale (Austin 2026-12-07: no daily limit). The game lane writes their blocks into
// data/quarters.json; these tests build their own (treehouseFixture), as the game's
// tools/build-realtime-quarters.mjs writes them.

// treehouseFixture is Doon Way Treehouses (Austin 2026-12-06: one block; 2026-12-07: "Maybe 2 more blocks of 7
// each?"; 2026-12-30: a fourth): GTRDW1100BLOCK1 (1105 .. 1165) through GTRDW1400BLOCK1 (1405 .. 1465).
func treehouseFixture() quarterData {
	streets := map[string]quarterBlockData{}
	for _, n := range []int{1100, 1200, 1300, 1400} {
		lots := []int{}
		for j := 0; j < 7; j++ {
			lots = append(lots, n+5+10*j)
		}
		streets[fmt.Sprintf("GTRDW%dBLOCK1", n)] = quarterBlockData{Label: fmt.Sprintf("Doon Way Treehouses, %d block", n), Kind: "treehouse", Lots: lots}
	}
	return quarterData{Streets: streets}
}

const (
	treeBlock  = "GTRDW1100BLOCK1"
	treeBlock2 = "GTRDW1200BLOCK1"
)

// treehouseDay is a Groddle day the tests stand in, an hour into it.
const treehouseDay = int64(30000)

func treehouseNow(day int64) time.Time {
	return time.UnixMilli(gameEpochMs + day*gameDayMs + 3_600_000)
}

func newTreehouseRig(t *testing.T, site *fakeQuarterSite) (*quarterRig, *[]int64) {
	gone := &[]int64{}
	r := newQuarterRigWith(t, site, func(r *quarterRig) {
		r.now = treehouseNow(treehouseDay)
		for street, b := range treehouseFixture().Streets {
			r.m.data.Streets[street] = b
		}
		r.hub.provided["homes.treehouseGone"] = func(owner int64, _ int, _ bool) { *gone = append(*gone, owner) }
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
		"":  2166136261,
		"a": 3826002220,
		"groddle-online|12345|GTRDW1100BLOCK1|1105": 2308024306,
	} {
		if got := treehouseFNV(s); got != want {
			t.Errorf("fnv(%q) = %d, want %d", s, got, want)
		}
	}
	if treehouseDayOf(gameEpochMs) != 0 || treehouseDayOf(gameEpochMs-1) != -1 || treehouseDayOf(gameEpochMs+gameDayMs) != 1 {
		t.Fatalf("the Groddle day")
	}
}

// The game's tests/treehouse.test.js LISTING_VECTOR, word for word: the four blocks' 28 lots, 1125 bought on
// day 40000, 1215 the day before.
const (
	treehouseVectorListed = "GTRDW1100BLOCK1#1105,GTRDW1100BLOCK1#1115,GTRDW1100BLOCK1#1135,GTRDW1100BLOCK1#1145,GTRDW1100BLOCK1#1155,GTRDW1100BLOCK1#1165,GTRDW1200BLOCK1#1205,GTRDW1200BLOCK1#1225,GTRDW1200BLOCK1#1235,GTRDW1200BLOCK1#1245,GTRDW1200BLOCK1#1255,GTRDW1200BLOCK1#1265,GTRDW1300BLOCK1#1305,GTRDW1300BLOCK1#1315,GTRDW1300BLOCK1#1325,GTRDW1300BLOCK1#1335,GTRDW1300BLOCK1#1345,GTRDW1300BLOCK1#1355,GTRDW1300BLOCK1#1365,GTRDW1400BLOCK1#1405,GTRDW1400BLOCK1#1415,GTRDW1400BLOCK1#1425,GTRDW1400BLOCK1#1435,GTRDW1400BLOCK1#1445,GTRDW1400BLOCK1#1455,GTRDW1400BLOCK1#1465"
	treehouseVectorSold   = "GTRDW1100BLOCK1#1125"
)

func spotWords(spots []treehouseSpot) string {
	out := ""
	for i, s := range spots {
		if i > 0 {
			out += ","
		}
		out += fmt.Sprintf("%s#%d", s.Street, s.Lot)
	}
	return out
}

func TestTreehouseListingMatchesTheGamesVector(t *testing.T) {
	m := &quarter{data: treehouseFixture()}
	held := map[treehouseSpot]int64{{Street: treeBlock, Lot: 1125}: 40000, {Street: treeBlock2, Lot: 1215}: 39999}
	listed, sold := treehouseListing(40000, m.treehouseSpots(), func(s treehouseSpot) (bool, int64) {
		on, ok := held[s]
		return ok, on
	})
	if spotWords(listed) != treehouseVectorListed || spotWords(sold) != treehouseVectorSold {
		t.Fatalf("listed %s\nsold %s", spotWords(listed), spotWords(sold))
	}
}

// Every free lot, every day, in every block; the order handed in does not matter.
func TestTreehouseListingIsEveryFreeLotEveryDay(t *testing.T) {
	m := &quarter{data: treehouseFixture()}
	spots := m.treehouseSpots()
	if len(spots) != 28 {
		t.Fatalf("four blocks of seven: %d", len(spots))
	}
	free := func(treehouseSpot) (bool, int64) { return false, 0 }
	first, _ := treehouseListing(0, spots, free)
	rev := append([]treehouseSpot(nil), spots...)
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	for day := int64(0); day < 300; day++ {
		listed, sold := treehouseListing(day, rev, free)
		if len(listed) != 28 || len(sold) != 0 || spotWords(listed) != spotWords(first) {
			t.Fatalf("day %d: %v", day, listed)
		}
	}
	// A lot sold today shows as sold; one held from before is in neither.
	held := spots[3]
	listed, sold := treehouseListing(treehouseDay, spots, func(s treehouseSpot) (bool, int64) { return s == held, treehouseDay })
	if len(sold) != 1 || sold[0] != held || len(listed) != 27 || hasSpot(listed, held.Street, held.Lot) {
		t.Fatalf("sold today: %v %v", listed, sold)
	}
	listed, sold = treehouseListing(treehouseDay, spots, func(s treehouseSpot) (bool, int64) { return s == held, treehouseDay - 1 })
	if len(sold) != 0 || len(listed) != 27 || hasSpot(listed, held.Street, held.Lot) {
		t.Fatalf("held from yesterday: %v %v", listed, sold)
	}
}

func TestTreehouseRowsCarryTheirClaimTime(t *testing.T) {
	var r quarterRow
	if err := json.Unmarshal([]byte(`{"street":"GTRDW1100BLOCK1","lot":1105,"owner":7,"name":"Ada","at":1700000000}`), &r); err != nil || r.At != 1_700_000_000 {
		t.Fatalf("at: %+v %v", r, err)
	}
	if treehouseFixture().Streets[treeBlock].Label != "Doon Way Treehouses, 1100 block" || treehouseFixture().Streets[treeBlock].Lots[6] != 1165 {
		t.Fatalf("the fixture: %+v", treehouseFixture().Streets[treeBlock])
	}
}

// The listing reaches a player who asks, who joins a treehouse block, and every treehouse block when a
// treehouse is sold. Every free lot is for sale: a claim goes to the site as any lot's (no "unlisted").
func TestEveryFreeTreehouseSellsInEveryBlock(t *testing.T) {
	site := newFakeQuarterSite()
	r, _ := newTreehouseRig(t, site)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	day, listed, _ := r.m.listing()
	// The embedded data adds the four later quarters (lane treeq + Vuos Bosca), Doon Way & Tii Street with four blocks and Pasha's Place & Vuos Bosca with two: thirteen blocks of seven, and Pasha's Place's tall block of twelve (I1649), which sells none yet (Soon, Austin 2027-01-01).
	if day != treehouseDay || len(listed) != 91 {
		t.Fatalf("every lot: %d %v", day, listed)
	}

	r.do(ada, map[string]any{"t": "treehouse_listing"})
	got := pick(t, drain(ada), "treehouse_listing")
	ends := gameEpochMs + (treehouseDay+1)*gameDayMs - r.now.UnixMilli()
	if got["day"] != float64(treehouseDay) || got["endsIn"] != float64(ends) || fmt.Sprint(spotsOf(t, got["listed"])) != fmt.Sprint(listed) || len(spotsOf(t, got["sold"])) != 0 {
		t.Fatalf("asked: %v", got)
	}

	// Joining a treehouse block: its lots and the listing. A Quarter block: no listing.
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

	// A lot of the 1200 block goes to the site; every treehouse block hears it sold.
	buy := treehouseSpot{Street: treeBlock2, Lot: 1235}
	r.at(ada, buy.Street)
	drain(ada)
	drain(bo)
	r.claim(ada, buy.Lot)
	if got := pick(t, drain(ada), "quarter_claimed"); got["status"] != "settled" || got["lot"] != float64(buy.Lot) {
		t.Fatalf("a free treehouse: %v", got)
	}
	if c := site.claims[len(site.claims)-1]; c.Street != buy.Street || c.Lot != buy.Lot || c.ID != 7 {
		t.Fatalf("the site is asked: %+v", c)
	}
	f := pick(t, drain(bo), "treehouse_listing")
	nowListed, nowSold := spotsOf(t, f["listed"]), spotsOf(t, f["sold"])
	if len(nowSold) != 1 || nowSold[0] != buy || hasSpot(nowListed, buy.Street, buy.Lot) || len(nowListed) != 90 {
		t.Fatalf("sold for everyone: %v", f)
	}
	// Sold is sold: another claim of it is taken.
	cy := r.connect(11, "Cy")
	r.at(cy, buy.Street)
	drain(cy)
	r.claim(cy, buy.Lot)
	if got := pick(t, drain(cy), "quarter_claimed"); got["why"] != "taken" {
		t.Fatalf("Ada's: %v", got)
	}
	// Cy buys in the 1300 block (another block, the same one-of-each rule).
	r.at(cy, "GTRDW1300BLOCK1")
	drain(cy)
	r.claim(cy, 1365)
	if got := pick(t, drain(cy), "quarter_claimed"); got["status"] != "settled" {
		t.Fatalf("the 1300 block: %v", got)
	}

	// The next day Ada's is an older claim: in neither list.
	r.now = treehouseNow(treehouseDay + 1)
	_, listed2, sold2 := r.m.listing()
	if hasSpot(listed2, buy.Street, buy.Lot) || hasSpot(sold2, buy.Street, buy.Lot) || len(listed2) != 89 || len(sold2) != 0 {
		t.Fatalf("yesterday's sales: %v %v", listed2, sold2)
	}
}

// A treehouse the site says was claimed before today is in neither list; one claimed today lists as sold.
func TestTheSitesClaimTimeDecidesSoldToday(t *testing.T) {
	old, today := treehouseSpot{Street: treeBlock, Lot: 1105}, treehouseSpot{Street: treeBlock2, Lot: 1205}
	site := newFakeQuarterSite()
	dayStart := (gameEpochMs + treehouseDay*gameDayMs) / 1000
	site.rows[old.Street+"#"+fmt.Sprint(old.Lot)] = quarterRow{Street: old.Street, Lot: old.Lot, Owner: 9, Name: "Bo", At: dayStart - 60}
	site.rows[today.Street+"#"+fmt.Sprint(today.Lot)] = quarterRow{Street: today.Street, Lot: today.Lot, Owner: 11, Name: "Cy", At: dayStart + 60}
	r, _ := newTreehouseRig(t, site)
	_, listed, sold := r.m.listing()
	if hasSpot(listed, old.Street, old.Lot) || hasSpot(sold, old.Street, old.Lot) {
		t.Fatalf("held from before today: in neither: %v %v", listed, sold)
	}
	if len(sold) != 1 || sold[0] != today || len(listed) != 89 {
		t.Fatalf("claimed today: sold: %v %v", listed, sold)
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
	heldOn := r.hub.provided["quarter.heldOn"].(func(string, int64, int) (int, string, int))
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
		if lot, kind, _ := heldOn(street, 7, 0); kind != want || (want != "") != (lot > 0) {
			t.Fatalf("heldOn(%s) = %d %q, want %q", street, lot, kind, want)
		}
	}
	r.at(ada, listed[1].Street)
	drain(ada)
	r.claim(ada, listed[1].Lot)
	if got := pick(t, drain(ada), "quarter_claimed"); got["why"] != "have" || got["text"] != "This location is for sale. You already own a treehouse, which you'll need to sell before you can buy a new one." {
		t.Fatalf("a second treehouse: %v", got)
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

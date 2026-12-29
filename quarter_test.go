package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeQuarterSite stands in for the site's groddle/v1/ledger/quarter routes: one row per lot,
// one lot per player (groddle_quarter_lots' keys), and a player with no home street refused.
type fakeQuarterSite struct {
	mu      sync.Mutex
	rows    map[string]quarterRow // "street#lot"
	names   map[int64]string
	noHome  map[int64]bool
	claims  []quarterCall
	frees   []quarterCall
	moves   []quarterCall
	loads   int
	silent  bool
	loadErr error
	// The site's ledger (2026-11-30): a lot costs price, a purse short of it is refused "currants"
	// with the site's words, and a release pays 80% back. price 0: free, as before.
	price     int
	purses    map[int64]int
	paid      map[int64]int
	paidByKey map[string]int
	bonus     map[int64]int // I502: extra bonus abode slots unlocked per player
	rooms     bool          // R99: the site gives each apartment and treehouse a room (false: an older site)
}

func newFakeQuarterSite() *fakeQuarterSite {
	return &fakeQuarterSite{rows: map[string]quarterRow{}, names: map[int64]string{7: "Ada", 9: "Bo", 11: "Cy"}, noHome: map[int64]bool{}, purses: map[int64]int{}, paid: map[int64]int{}, paidByKey: map[string]int{}, bonus: map[int64]int{}}
}

func (f *fakeQuarterSite) table() []quarterRow {
	out := []quarterRow{}
	for _, r := range f.rows {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Lot < out[j].Lot })
	return out
}

// freeRoom is the smallest room number id has free for kind (0 from an older site; Quarter lots start at 0, model homes at 1).
func (f *fakeQuarterSite) freeRoom(id int64, kind string) int {
	if !f.rooms {
		return 0
	}
	used := map[int]bool{}
	for _, r := range f.rows {
		if r.Owner == id && fakeKind(r.Street) == kind {
			used[r.Room] = true
		}
	}
	n := 0
	if kind != quarterKindLot {
		if k := homeKindOf(kind); k != nil {
			n = k.FirstRoom // a model home's is 1
		}
	}
	for used[n] {
		n++
	}
	return n
}

func (f *fakeQuarterSite) quarterClaim(c quarterCall) quarterAnswer {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.claims = append(f.claims, c)
	if f.silent {
		return quarterAnswer{}
	}
	key := fmt.Sprintf("%s#%d", c.Street, c.Lot)
	if r, ok := f.rows[key]; ok {
		if r.Owner == c.ID {
			return quarterAnswer{Status: "settled", Lot: c.Lot, Lots: f.table()}
		}
		return quarterAnswer{Status: "refused", Why: "taken", Lots: f.table()}
	}
	// Base 1+1+1 (house, apartment, treehouse) plus hard-earned bonus slots (I502, simplified 2026-12-27):
	// everyone starts with 1 house (their home street, placed on 0 or 1 Quarter lot). Each estate and each
	// extra Quarter lot past the first adds another house and consumes 1 bonus slot.
	lotRows, modelRows := 0, 0
	counts := map[string]int{}
	for _, r := range f.rows {
		if r.Owner == c.ID {
			k := fakeKind(r.Street)
			switch k {
			case quarterKindLot:
				lotRows++
			case quarterKindModel:
				modelRows++
			default:
				counts[k]++
			}
		}
	}
	houses := lotRows
	if houses < 1 {
		houses = 1
	}
	counts[quarterKindLot] = houses + modelRows
	wantKind := fakeKind(c.Street)
	bonusUsed := 0
	for _, n := range counts {
		if n > 1 {
			bonusUsed += n - 1
		}
	}
	bonusRemaining := f.bonus[c.ID] - bonusUsed
	needsBonus := wantKind == quarterKindModel ||
		(wantKind == quarterKindLot && lotRows > 0) ||
		(wantKind != quarterKindLot && counts[wantKind] > 0)
	if needsBonus && bonusRemaining <= 0 {
		return quarterAnswer{Status: "refused", Why: "have", Lots: f.table()}
	}
	if f.price > 0 && f.purses[c.ID] < f.price {
		return quarterAnswer{Status: "refused", Why: "currants", Text: "Not enough currants!", Lots: f.table()}
	}
	if f.noHome[c.ID] {
		return quarterAnswer{Status: "refused", Why: "no_home", Lots: f.table()}
	}
	f.rows[key] = quarterRow{Street: c.Street, Lot: c.Lot, Owner: c.ID, Name: f.names[c.ID], Room: f.freeRoom(c.ID, wantKind)}
	if f.price > 0 {
		f.purses[c.ID] -= f.price
		f.paid[c.ID] = f.price
		f.paidByKey[key] = f.price
	}
	a := quarterAnswer{Status: "settled", Lot: c.Lot, Currants: f.price, Lots: f.table()}
	if f.rooms {
		room := f.rows[key].Room
		a.Room = &room
	}
	return a
}

func (f *fakeQuarterSite) quarterRelease(c quarterCall) quarterAnswer {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.frees = append(f.frees, c)
	if f.silent {
		return quarterAnswer{}
	}
	if c.Street != "" && c.Lot > 0 {
		key := fmt.Sprintf("%s#%d", c.Street, c.Lot)
		if r, ok := f.rows[key]; ok && r.Owner == c.ID {
			delete(f.rows, key)
			p := f.paidByKey[key]
			delete(f.paidByKey, key)
			if p == 0 {
				p = f.paid[c.ID]
				delete(f.paid, c.ID)
			}
			back := p * 4 / 5
			f.purses[c.ID] += back
			return quarterAnswer{Status: "settled", Street: r.Street, Lot: r.Lot, Currants: back, Lots: f.table()}
		}
		return quarterAnswer{Status: "refused", Why: "none", Lots: f.table()}
	}
	for k, r := range f.rows {
		// The kind the server names (it always names one now), else the street it gives up.
		want := c.Kind
		if want == "" && c.Street != "" {
			want = fakeKind(c.Street)
		}
		if r.Owner == c.ID && (want == "" || fakeKind(r.Street) == want) {
			delete(f.rows, k)
			p := f.paidByKey[k]
			delete(f.paidByKey, k)
			if p == 0 {
				p = f.paid[c.ID]
				delete(f.paid, c.ID)
			}
			back := p * 4 / 5
			f.purses[c.ID] += back
			return quarterAnswer{Status: "settled", Street: r.Street, Lot: r.Lot, Currants: back, Lots: f.table()}
		}
	}
	return quarterAnswer{Status: "refused", Why: "none", Lots: f.table()}
}

// quarterMove swaps the address of the caller's row: the price and 1,000 for the move, less 80% of what the old one cost.
func (f *fakeQuarterSite) quarterMove(c quarterCall) quarterAnswer {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.moves = append(f.moves, c)
	if f.silent {
		return quarterAnswer{}
	}
	from, to := fmt.Sprintf("%s#%d", c.FromStreet, c.FromLot), fmt.Sprintf("%s#%d", c.Street, c.Lot)
	r, ok := f.rows[from]
	if !ok || r.Owner != c.ID {
		return quarterAnswer{Status: "refused", Why: "none", Lots: f.table()}
	}
	if _, held := f.rows[to]; held {
		return quarterAnswer{Status: "refused", Why: "taken", Lots: f.table()}
	}
	if fakeKind(c.Street) != fakeKind(c.FromStreet) {
		return quarterAnswer{Status: "refused", Why: "shape", Text: "Different rooms.", Lots: f.table()}
	}
	cost := f.price + 1000 - f.paidByKey[from]*4/5
	delete(f.rows, from)
	delete(f.paidByKey, from)
	f.rows[to] = quarterRow{Street: c.Street, Lot: c.Lot, Owner: c.ID, Name: r.Name, At: r.At, Room: r.Room}
	f.paidByKey[to] = f.price
	f.purses[c.ID] -= cost
	return quarterAnswer{Status: "settled", Street: c.Street, Lot: c.Lot, Currants: cost, Lots: f.table()}
}

// fakeKind is a street's kind as the site reads it from the game's street JSON (quarter.style).
func fakeKind(street string) string {
	if k := treehouseFixture().Streets[street].Kind; k != "" {
		return k
	}
	if k := modelFixture().Streets[street].Kind; k != "" {
		return k
	}
	// Lane treeq: the embedded data's own kind (Pasha's Place, Fairgower Lane and Tii Street Treehouses are treehouses).
	if k := parseQuarterData(quartersJSON).Streets[street].Kind; k != "" {
		return k
	}
	return "lot"
}

func (f *fakeQuarterSite) quarterLoad() ([]quarterRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.loads++
	if f.loadErr != nil {
		return nil, f.loadErr
	}
	return f.table(), nil
}

type quarterRig struct {
	t       *testing.T
	hub     *Hub
	m       *quarter
	site    *fakeQuarterSite
	now     time.Time
	timers  []*rigTimer
	pending []func()
}

const (
	quarterBlock   = "GQRMM1100BLOCK1"
	quarterBlock2  = "GQRMM1200BLOCK1" // the second block (Austin 2026-11-27)
	quarterOther   = "GLI32HBOUTD1GQV" // Marylpole Mount, the parent street
	quarterBortola = "GQRME1100BLOCK1" // Mien Evoke Quarter, 1100 block, in Bortola (Austin 2026-11-28)
	quarterAlakol  = "GQRII1100BLOCK1" // Isalan Interval Quarter, 1100 block, in Alakol (Austin 2026-12-04)
	quarterAlakol2 = "GQRII1200BLOCK1" // Isalan Interval Quarter, 1200 block (Austin 2026-12-07)
	quarterAlakol3 = "GQRII1300BLOCK1" // Isalan Interval Quarter, 1300 block (Austin 2026-12-08)
)

func newQuarterRig(t *testing.T, site *fakeQuarterSite) *quarterRig {
	return newQuarterRigWith(t, site, nil)
}

// newQuarterRigWith is newQuarterRig with setup run on the module before it loads (its data, its clock).
func newQuarterRigWith(t *testing.T, site *fakeQuarterSite, setup func(r *quarterRig)) *quarterRig {
	if site == nil {
		site = newFakeQuarterSite()
	}
	r := &quarterRig{t: t, now: time.Unix(1_700_000_000, 0), site: site}
	saved := modules
	modules = []moduleFactory{func(h *Hub) Module { r.m = newQuarter(h).(*quarter); return r.m }}
	r.hub = NewHub(func() time.Time { return r.now })
	modules = saved
	r.hub.afterFunc = func(d time.Duration, fn func()) func() bool {
		tm := &rigTimer{d: d, fn: fn}
		r.timers = append(r.timers, tm)
		return func() bool { was := !tm.stopped; tm.stopped = true; return was }
	}
	r.m.site = r.site
	r.m.spawn = func(fn func()) { r.pending = append(r.pending, fn) }
	n := 0
	r.m.newID = func() string { n++; return fmt.Sprintf("%016x", n) }
	if setup != nil {
		setup(r)
	}
	r.m.load()
	r.settle()
	return r
}

func (r *quarterRig) connect(id int64, name string) *Client {
	cl := r.hub.Connect(Claims{Sub: id, Name: name})
	drain(cl)
	return cl
}

func (r *quarterRig) do(cl *Client, msg map[string]any) {
	r.now = r.now.Add(3 * time.Second)
	b, _ := json.Marshal(msg)
	r.hub.Handle(cl, b)
}

func (r *quarterRig) at(cl *Client, street string) {
	r.do(cl, map[string]any{"t": "join", "street": street, "x": 100, "y": -100})
}

func (r *quarterRig) settle() {
	for len(r.pending) > 0 {
		fn := r.pending[0]
		r.pending = r.pending[1:]
		fn()
	}
	for _, tm := range append([]*rigTimer{}, r.timers...) {
		if tm.d == 0 && !tm.stopped {
			tm.stopped = true
			tm.fn()
		}
	}
}

func (r *quarterRig) claim(cl *Client, lot int) {
	r.do(cl, map[string]any{"t": "quarter_claim", "lot": lot})
	r.settle()
}

func quarterOwners(t *testing.T, msg map[string]any) map[int]float64 {
	t.Helper()
	out := map[int]float64{}
	for _, row := range msg["lots"].([]any) {
		m := row.(map[string]any)
		out[int(m["lot"].(float64))] = m["owner"].(map[string]any)["id"].(float64)
	}
	return out
}

func TestTheQuarterDataNamesTheBlockAndItsTenLots(t *testing.T) {
	d := parseQuarterData(quartersJSON)
	b, ok := d.Streets[quarterBlock]
	if !ok || b.Label != "Marylpole Mount Quarter, 1100 block" {
		t.Fatalf("the first block (generate_label '<Name> Quarter, <x><y>00 block'): %+v", d)
	}
	if len(b.Lots) != 10 || b.Lots[0] != 1105 || b.Lots[9] != 1195 {
		t.Fatalf("ten lots 1105..1195: %v", b.Lots)
	}
}

func TestTheQuarterDataNamesTheSecondBlockAndItsOwnLots(t *testing.T) {
	d := parseQuarterData(quartersJSON)
	b, ok := d.Streets[quarterBlock2]
	if !ok || b.Label != "Marylpole Mount Quarter, 1200 block" {
		t.Fatalf("the 1200 block: %+v", d)
	}
	if len(b.Lots) != 10 || b.Lots[0] != 1205 || b.Lots[9] != 1295 {
		t.Fatalf("ten lots 1205..1295: %v", b.Lots)
	}
	// No number on two blocks of one quarter (<x><y>##); two quarters both have an 1100 block.
	seen := map[string]string{}
	for street, blk := range d.Streets {
		quarter := strings.SplitN(blk.Label, ",", 2)[0]
		for _, lot := range blk.Lots {
			key := fmt.Sprintf("%s#%d", quarter, lot)
			if other, dup := seen[key]; dup {
				t.Fatalf("lot %d on %s and %s", lot, other, street)
			}
			seen[key] = street
		}
	}
}

// A second quarter (Mien Evoke Quarter, Bortola) is data only: its block and lots come from
// data/quarters.json, and its 1105 is not Marylpole Mount Quarter's 1105. One lot per player across
// every block of every quarter (pols_canBuy has_other): holding 1105 on one refuses 1105 on the other.
func TestASecondQuarterIsDataAndOneLotHoldsAcrossQuarters(t *testing.T) {
	d := parseQuarterData(quartersJSON)
	b, ok := d.Streets[quarterBortola]
	if !ok || b.Label != "Mien Evoke Quarter, 1100 block" || len(b.Lots) != 10 || b.Lots[0] != 1105 || b.Lots[9] != 1195 {
		t.Fatalf("Mien Evoke Quarter's 1100 block, lots 1105..1195: %+v", b)
	}
	site := newFakeQuarterSite()
	r := newQuarterRig(t, site)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.at(ada, quarterBlock)
	drain(ada)
	r.claim(ada, 1105)
	if got := pick(t, drain(ada), "quarter_claimed"); got["status"] != "settled" {
		t.Fatalf("Ada has 1105 on Marylpole Mount Quarter: %v", got)
	}
	r.at(ada, quarterBortola)
	if st := pick(t, drain(ada), "quarter_lots"); st["street"] != quarterBortola || len(st["lots"].([]any)) != 0 {
		t.Fatalf("Mien Evoke Quarter's block has its own table: %v", st)
	}
	r.claim(ada, 1105)
	if got := pick(t, drain(ada), "quarter_claimed"); got["why"] != "have" {
		t.Fatalf("the same number on another quarter is another lot, and Ada has one (has_other): %v", got)
	}
	// Bo claims Mien Evoke Quarter's 1105 while Ada holds Marylpole Mount Quarter's.
	r.at(bo, quarterBortola)
	drain(bo)
	r.claim(bo, 1105)
	frames := drain(bo)
	if got := pick(t, frames, "quarter_claimed"); got["status"] != "settled" {
		t.Fatalf("Bo has 1105 on Mien Evoke Quarter: %v", got)
	}
	owner := r.hub.provided["quarter.owner"].(func(string, int) int64)
	if owner(quarterBlock, 1105) != 7 || owner(quarterBortola, 1105) != 9 {
		t.Fatalf("two lots numbered 1105, one owner each: %d %d", owner(quarterBlock, 1105), owner(quarterBortola, 1105))
	}
	// Ada gives hers up from Mien Evoke Quarter's block; Marylpole Mount Quarter's 1105 goes back on sale, Bo's stays.
	r.do(ada, map[string]any{"t": "quarter_release"})
	r.settle()
	if got := pick(t, drain(ada), "quarter_released"); got["status"] != "settled" || got["lot"] != float64(1105) {
		t.Fatalf("Ada's 1105 given up: %v", got)
	}
	if owner(quarterBlock, 1105) != 0 || owner(quarterBortola, 1105) != 9 {
		t.Fatalf("only Ada's lot went back on sale: %d %d", owner(quarterBlock, 1105), owner(quarterBortola, 1105))
	}
}

// Isalan Interval Quarter (Alakol, Austin 2026-12-04) is data too: its seven lots, numbered by their
// place along the block as the Alakol houses players kept (4422, 4479, 5208, 5491), take claims, a
// number its block lacks is refused, and a lot held on another quarter refuses one here (has_other).
func TestTheAlakolQuarterTakesClaimsOnItsSevenLots(t *testing.T) {
	d := parseQuarterData(quartersJSON)
	b, ok := d.Streets[quarterAlakol]
	want := []int{1108, 1122, 1134, 1151, 1164, 1179, 1191}
	if !ok || b.Label != "Isalan Interval Quarter, 1100 block" || len(b.Lots) != len(want) {
		t.Fatalf("Isalan Interval Quarter's 1100 block, seven lots: %+v", b)
	}
	for i, lot := range want {
		if b.Lots[i] != lot {
			t.Fatalf("lot %d is %d, want %d", i, b.Lots[i], lot)
		}
	}
	site := newFakeQuarterSite()
	r := newQuarterRig(t, site)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.at(ada, quarterAlakol)
	drain(ada)
	r.claim(ada, 1105)
	if got := pick(t, drain(ada), "quarter_claimed"); got["why"] != "lot" {
		t.Fatalf("no 1105 on Isalan Interval Quarter: %v", got)
	}
	r.claim(ada, 1151)
	if got := pick(t, drain(ada), "quarter_claimed"); got["status"] != "settled" {
		t.Fatalf("Ada has 1151 Isalan Interval Quarter: %v", got)
	}
	owner := r.hub.provided["quarter.owner"].(func(string, int) int64)
	if owner(quarterAlakol, 1151) != 7 {
		t.Fatalf("1151's owner: %d", owner(quarterAlakol, 1151))
	}
	r.at(bo, quarterBortola)
	drain(bo)
	r.claim(bo, 1105)
	if got := pick(t, drain(bo), "quarter_claimed"); got["status"] != "settled" {
		t.Fatalf("Bo has 1105 Mien Evoke Quarter: %v", got)
	}
	r.at(bo, quarterAlakol)
	drain(bo)
	r.claim(bo, 1122)
	if got := pick(t, drain(bo), "quarter_claimed"); got["why"] != "have" {
		t.Fatalf("Bo's lot on Mien Evoke Quarter refuses one here: %v", got)
	}
}

// One lot per player across every block (inc_pols.js pols_canBuy has_other): a lot on the 1100
// block refuses a claim on the 1200 block, here and without asking the site; giving it up works
// from either block; a lot the site was given directly (Austin's 1205) reaches this table with the
// next answer, and with the load a restart makes.
func TestOneLotAcrossBlocks(t *testing.T) {
	site := newFakeQuarterSite()
	r := newQuarterRig(t, site)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.at(ada, quarterBlock)
	drain(ada)
	r.claim(ada, 1105)
	if got := pick(t, drain(ada), "quarter_claimed"); got["status"] != "settled" {
		t.Fatalf("Ada has 1105: %v", got)
	}
	r.at(ada, quarterBlock2)
	if st := pick(t, drain(ada), "quarter_lots"); st["street"] != quarterBlock2 || len(st["lots"].([]any)) != 0 {
		t.Fatalf("the 1200 block has its own table: %v", st)
	}
	r.claim(ada, 1215)
	if got := pick(t, drain(ada), "quarter_claimed"); got["why"] != "have" || got["text"] != quarterTextHave {
		t.Fatalf("a second lot on another block is refused (has_other): %v", got)
	}
	// A lot from the 1100 block asked for on the 1200 block is no lot there.
	r.claim(ada, 1135)
	if got := pick(t, drain(ada), "quarter_claimed"); got["why"] != "lot" {
		t.Fatalf("1135 is not on the 1200 block: %v", got)
	}
	// Given up from the other block, then claimed here.
	r.do(ada, map[string]any{"t": "quarter_release"})
	r.settle()
	if got := pick(t, drain(ada), "quarter_released"); got["status"] != "settled" || got["lot"] != float64(1105) {
		t.Fatalf("1105 given up from the 1200 block: %v", got)
	}
	r.claim(ada, 1215)
	if got := pick(t, drain(ada), "quarter_claimed"); got["status"] != "settled" || got["lot"] != float64(1215) {
		t.Fatalf("then 1215 is Ada's: %v", got)
	}

	// The site is given 1205 for Cy directly (a row written there): Bo's claim of it is refused by
	// the site, and its table reaches the block.
	site.rows[quarterBlock2+"#1205"] = quarterRow{Street: quarterBlock2, Lot: 1205, Owner: 11, Name: "Cy"}
	r.at(bo, quarterBlock2)
	drain(bo)
	r.claim(bo, 1205)
	frames := drain(bo)
	if got := pick(t, frames, "quarter_claimed"); got["status"] != "refused" || got["why"] != "taken" {
		t.Fatalf("the site's row holds: %v", got)
	}
	if o := quarterOwners(t, pick(t, frames, "quarter_lots")); o[1205] != 11 || o[1215] != 7 {
		t.Fatalf("both lots on the block: %v", o)
	}
	// A server that starts after the row was written has it from the load.
	r2 := newQuarterRig(t, site)
	if r2.hub.provided["quarter.owner"].(func(string, int) int64)(quarterBlock2, 1205) != 11 {
		t.Fatalf("a restart loads the row")
	}
}

func TestAClaimIsEveryonesAndASecondLotOrAHeldLotIsRefused(t *testing.T) {
	r := newQuarterRig(t, nil)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.at(ada, quarterBlock)
	r.at(bo, quarterBlock)
	if st := pick(t, drain(bo), "quarter_lots"); len(st["lots"].([]any)) != 0 {
		t.Fatalf("all for sale at first: %v", st)
	}
	drain(ada)

	r.claim(ada, 1105)
	got := pick(t, drain(ada), "quarter_claimed")
	if got["status"] != "settled" || got["lot"] != float64(1105) {
		t.Fatalf("Ada has 1105: %v", got)
	}
	if o := quarterOwners(t, pick(t, drain(bo), "quarter_lots")); o[1105] != 7 {
		t.Fatalf("Bo sees Ada's lot at once: %v", o)
	}

	// Bo asks for Ada's lot: refused here, the site never asked.
	asked := len(r.site.claims)
	r.claim(bo, 1105)
	if got := pick(t, drain(bo), "quarter_claimed"); got["status"] != "refused" || got["why"] != "taken" || got["text"] != quarterTextTaken {
		t.Fatalf("a held lot is refused: %v", got)
	}
	if len(r.site.claims) != asked {
		t.Fatalf("taken lot refused here without asking the site: %d", len(r.site.claims))
	}
	// Ada asks for a second: site authoritatively refuses has_other when bonus slots == 0.
	r.claim(ada, 1115)
	if got := pick(t, drain(ada), "quarter_claimed"); got["why"] != "have" || got["text"] != quarterTextHave {
		t.Fatalf("one lot per player without bonus slots (inc_pols.js has_other): %v", got)
	}
	if r.hub.provided["quarter.owner"].(func(string, int) int64)(quarterBlock, 1105) != 7 {
		t.Fatalf("the table holds Ada's lot")
	}
}

func TestTheSiteIsTheTruthWhenTheTableHereIsBehind(t *testing.T) {
	site := newFakeQuarterSite()
	r := newQuarterRig(t, site)
	bo := r.connect(9, "Bo")
	r.at(bo, quarterBlock)
	drain(bo)
	// Cy claimed 1125 on another server's watch: the site has it, this table does not.
	site.rows[quarterBlock+"#1125"] = quarterRow{Street: quarterBlock, Lot: 1125, Owner: 11, Name: "Cy"}
	r.claim(bo, 1125)
	frames := drain(bo)
	if got := pick(t, frames, "quarter_claimed"); got["status"] != "refused" || got["why"] != "taken" {
		t.Fatalf("the site refuses: %v", got)
	}
	if o := quarterOwners(t, pick(t, frames, "quarter_lots")); o[1125] != 11 {
		t.Fatalf("and its table reaches the block: %v", o)
	}
}

func TestGivingALotUpPutsItBackOnSale(t *testing.T) {
	r := newQuarterRig(t, nil)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.at(ada, quarterBlock)
	r.at(bo, quarterOther)
	r.claim(ada, 1135)
	drain(ada)
	// Bo, away on Marylpole Mount, hears nothing of the block.
	if frames := of(drain(bo), "quarter_lots"); len(frames) != 0 {
		t.Fatalf("only the block hears: %v", frames)
	}
	// Ada gives it up from anywhere.
	r.at(ada, quarterOther)
	drain(ada)
	r.do(ada, map[string]any{"t": "quarter_release"})
	r.settle()
	if got := pick(t, drain(ada), "quarter_released"); got["status"] != "settled" || got["lot"] != float64(1135) {
		t.Fatalf("given up: %v", got)
	}
	r.at(bo, quarterBlock)
	if st := pick(t, drain(bo), "quarter_lots"); len(st["lots"].([]any)) != 0 {
		t.Fatalf("for sale again: %v", st)
	}
	r.claim(bo, 1135)
	if got := pick(t, drain(bo), "quarter_claimed"); got["status"] != "settled" {
		t.Fatalf("Bo may claim it now: %v", got)
	}
	// Nothing to give up.
	r.do(ada, map[string]any{"t": "quarter_release"})
	r.settle()
	if got := pick(t, drain(ada), "quarter_released"); got["why"] != "none" {
		t.Fatalf("no lot: %v", got)
	}
}

func TestAClaimNeedsTheBlockALotAndAnAnswer(t *testing.T) {
	site := newFakeQuarterSite()
	site.noHome[11] = true
	r := newQuarterRig(t, site)
	ada, cy := r.connect(7, "Ada"), r.connect(11, "Cy")
	r.at(ada, quarterOther)
	r.claim(ada, 1105)
	if got := pick(t, drain(ada), "quarter_claimed"); got["why"] != "lot" {
		t.Fatalf("only on the block: %v", got)
	}
	r.at(ada, quarterBlock)
	r.claim(ada, 1100)
	if got := pick(t, drain(ada), "quarter_claimed"); got["why"] != "lot" {
		t.Fatalf("a lot the block has: %v", got)
	}
	r.at(cy, quarterBlock)
	r.claim(cy, 1145)
	if got := pick(t, drain(cy), "quarter_claimed"); got["why"] != "no_home" || got["text"] != quarterTextHome {
		t.Fatalf("the site's no_home: %v", got)
	}
	site.silent = true
	r.claim(ada, 1145)
	if got := pick(t, drain(ada), "quarter_claimed"); got["why"] != "off" {
		t.Fatalf("no answer is off: %v", got)
	}
	if len(r.m.asking) != 0 || len(r.m.claiming) != 0 {
		t.Fatalf("nothing left waiting: %v %v", r.m.asking, r.m.claiming)
	}
}

func TestALotTheSiteIsWeighingIsTakenForEveryoneElse(t *testing.T) {
	r := newQuarterRig(t, nil)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.at(ada, quarterBlock)
	r.at(bo, quarterBlock)
	drain(ada)
	drain(bo)
	r.do(ada, map[string]any{"t": "quarter_claim", "lot": 1155})
	r.do(bo, map[string]any{"t": "quarter_claim", "lot": 1155})
	if got := pick(t, drain(bo), "quarter_claimed"); got["why"] != "taken" {
		t.Fatalf("Bo is refused while Ada's claim is weighed: %v", got)
	}
	r.do(ada, map[string]any{"t": "quarter_claim", "lot": 1165})
	if got := pick(t, drain(ada), "quarter_claimed"); got["why"] != "busy" {
		t.Fatalf("one at a time: %v", got)
	}
	r.settle()
	if got := pick(t, drain(ada), "quarter_claimed"); got["status"] != "settled" || got["lot"] != float64(1155) {
		t.Fatalf("Ada's first claim settles: %v", got)
	}
	if len(r.site.claims) != 1 {
		t.Fatalf("the site was asked once: %d", len(r.site.claims))
	}
}

func TestQuarterLoadsAgainAfterAFailureAndSurvivesARestart(t *testing.T) {
	site := newFakeQuarterSite()
	site.loadErr = fmt.Errorf("down")
	r := newQuarterRig(t, site)
	if r.m.loaded {
		t.Fatalf("not loaded while the site is down")
	}
	ada := r.connect(7, "Ada")
	r.at(ada, quarterBlock)
	r.claim(ada, 1105)
	if got := pick(t, drain(ada), "quarter_claimed"); got["why"] != "off" {
		t.Fatalf("claims wait for the load: %v", got)
	}
	site.loadErr = nil
	for _, tm := range r.timers {
		if tm.d == quarterLoadRetry && !tm.stopped {
			tm.stopped = true
			tm.fn()
		}
	}
	r.settle()
	if !r.m.loaded {
		t.Fatalf("loaded on the retry")
	}
	r.claim(ada, 1105)
	drain(ada)
	r2 := newQuarterRig(t, site)
	if r2.hub.provided["quarter.owner"].(func(string, int) int64)(quarterBlock, 1105) != 7 {
		t.Fatalf("a restart loads Ada's lot from the site")
	}
}

// Prices (Austin 2026-11-30): the site decides the price, the purse and the refund; this module only
// passes its refusal ("currants", in the site's words) and the currants each op moved to the player,
// and asks the site whatever the purse (it keeps none). A refused claim leaves the lot for sale.
func TestTheSitesPriceAndRefundReachThePlayer(t *testing.T) {
	site := newFakeQuarterSite()
	site.price = 4000
	site.purses[7] = 3999
	site.purses[9] = 10000
	r := newQuarterRig(t, site)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.at(ada, quarterBlock)
	r.at(bo, quarterBlock)
	drain(ada)
	drain(bo)
	r.claim(ada, 1105)
	got := pick(t, drain(ada), "quarter_claimed")
	if got["status"] != "refused" || got["why"] != "currants" || got["text"] != "Not enough currants!" {
		t.Fatalf("one currant short: the site's refusal in its words: %v", got)
	}
	if _, has := got["currants"]; has {
		t.Fatalf("a refusal moves no currants: %v", got)
	}
	if len(site.claims) != 1 {
		t.Fatalf("the purse is the site's: asked it (%d)", len(site.claims))
	}
	owner := r.hub.provided["quarter.owner"].(func(string, int) int64)
	if owner(quarterBlock, 1105) != 0 {
		t.Fatalf("still for sale")
	}
	r.claim(bo, 1105)
	got = pick(t, drain(bo), "quarter_claimed")
	if got["status"] != "settled" || got["currants"] != float64(4000) || got["op"] == "" {
		t.Fatalf("Bo bought 1105: the currants and the op reach him: %v", got)
	}
	r.do(bo, map[string]any{"t": "quarter_release"})
	r.settle()
	got = pick(t, drain(bo), "quarter_released")
	if got["status"] != "settled" || got["currants"] != float64(3200) {
		t.Fatalf("selling it back: 80%% of 4,000: %v", got)
	}
	if quarterText("currants") != quarterTextCurrants || quarterTextCurrants != "Not enough currants!" {
		t.Fatalf("inc_pols.js:83")
	}
}

// Isalan Interval Quarter's 1200 block (Austin 2026-12-07: "Let's open a second block for Isalan Interval
// Quarter."; "Isalan's 1200 block: add 7 more lots") is one more entry in the data: its seven lots, numbered by their place along the block as the
// 1100's are, take claims; a lot held on the 1100 block refuses one here without asking the site
// (pols_canBuy has_other, one lot across every block).
func TestTheAlakolQuarters1200BlockTakesClaimsOnItsSevenLots(t *testing.T) {
	d := parseQuarterData(quartersJSON)
	b, ok := d.Streets[quarterAlakol2]
	want := []int{1210, 1223, 1235, 1252, 1265, 1277, 1290}
	if !ok || b.Label != "Isalan Interval Quarter, 1200 block" || b.Kind != "lot" || len(b.Lots) != len(want) {
		t.Fatalf("Isalan Interval Quarter's 1200 block, seven lots: %+v", b)
	}
	for i, lot := range want {
		if b.Lots[i] != lot {
			t.Fatalf("lot %d is %d, want %d", i, b.Lots[i], lot)
		}
	}
	site := newFakeQuarterSite()
	r := newQuarterRig(t, site)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.at(ada, quarterAlakol2)
	drain(ada)
	r.claim(ada, 1151)
	if got := pick(t, drain(ada), "quarter_claimed"); got["why"] != "lot" {
		t.Fatalf("1151 is the 1100 block's, not the 1200's: %v", got)
	}
	r.claim(ada, 1235)
	if got := pick(t, drain(ada), "quarter_claimed"); got["status"] != "settled" {
		t.Fatalf("Ada has 1235 Isalan Interval Quarter: %v", got)
	}
	owner := r.hub.provided["quarter.owner"].(func(string, int) int64)
	if owner(quarterAlakol2, 1235) != 7 || owner(quarterAlakol, 1235) != 0 {
		t.Fatalf("1235's owner: %d", owner(quarterAlakol2, 1235))
	}
	r.at(bo, quarterAlakol)
	drain(bo)
	r.claim(bo, 1151)
	if got := pick(t, drain(bo), "quarter_claimed"); got["status"] != "settled" {
		t.Fatalf("Bo has 1151 on the 1100 block: %v", got)
	}
	r.at(bo, quarterAlakol2)
	drain(bo)
	r.claim(bo, 1290)
	if got := pick(t, drain(bo), "quarter_claimed"); got["why"] != "have" {
		t.Fatalf("Bo's lot on the 1100 block refuses one on the 1200: %v", got)
	}
}

// Isalan Interval Quarter's 1300 block (Austin 2026-12-08: "Yes I'd like another block added to Isalan
// Interval Quarter for the next release (7 new properties).") is one more entry in the data: its seven lots,
// numbered by their place along the block as the other blocks' are, take claims; a lot held on the 1100 or
// 1200 block refuses one here without asking the site (pols_canBuy has_other, one lot across every block).
func TestTheAlakolQuarters1300BlockTakesClaimsOnItsSevenLots(t *testing.T) {
	d := parseQuarterData(quartersJSON)
	b, ok := d.Streets[quarterAlakol3]
	want := []int{1310, 1323, 1335, 1352, 1365, 1377, 1390}
	if !ok || b.Label != "Isalan Interval Quarter, 1300 block" || b.Kind != "lot" || len(b.Lots) != len(want) {
		t.Fatalf("Isalan Interval Quarter's 1300 block, seven lots: %+v", b)
	}
	for i, lot := range want {
		if b.Lots[i] != lot {
			t.Fatalf("lot %d is %d, want %d", i, b.Lots[i], lot)
		}
	}
	// The 1100 and 1200 blocks keep their lots.
	if b1, b2 := d.Streets[quarterAlakol], d.Streets[quarterAlakol2]; len(b1.Lots) != 7 || len(b2.Lots) != 7 || b2.Lots[0] != 1210 {
		t.Fatalf("the other blocks: %+v %+v", b1, b2)
	}
	site := newFakeQuarterSite()
	r := newQuarterRig(t, site)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.at(ada, quarterAlakol3)
	drain(ada)
	r.claim(ada, 1235)
	if got := pick(t, drain(ada), "quarter_claimed"); got["why"] != "lot" {
		t.Fatalf("1235 is the 1200 block's, not the 1300's: %v", got)
	}
	r.claim(ada, 1335)
	if got := pick(t, drain(ada), "quarter_claimed"); got["status"] != "settled" {
		t.Fatalf("Ada has 1335 Isalan Interval Quarter: %v", got)
	}
	owner := r.hub.provided["quarter.owner"].(func(string, int) int64)
	if owner(quarterAlakol3, 1335) != 7 || owner(quarterAlakol2, 1335) != 0 {
		t.Fatalf("1335's owner: %d", owner(quarterAlakol3, 1335))
	}
	r.at(bo, quarterAlakol2)
	drain(bo)
	r.claim(bo, 1252)
	if got := pick(t, drain(bo), "quarter_claimed"); got["status"] != "settled" {
		t.Fatalf("Bo has 1252 on the 1200 block: %v", got)
	}
	r.at(bo, quarterAlakol3)
	drain(bo)
	r.claim(bo, 1390)
	if got := pick(t, drain(bo), "quarter_claimed"); got["why"] != "have" {
		t.Fatalf("Bo's lot on the 1200 block refuses one on the 1300: %v", got)
	}
}

// I502: when the site authorizes bonus abode slots, quarter.go allows claiming multiple lots/apartments
// of the same kind, indexes all of them in byOwner, refuses ambiguous release without street+lot ("which"),
// releases by exact (street, lot), and only triggers apartmentGone when the player's last apartment leaves.
func TestMultiAbodeBonusSlotsAndExactRelease(t *testing.T) {
	site := newFakeQuarterSite()
	site.bonus[7] = 1
	gone := []int64{}
	r := newQuarterRigWith(t, site, func(r *quarterRig) {
		r.hub.provided["homes.apartmentGone"] = func(owner int64, _ int, _ bool) { gone = append(gone, owner) }
	})
	ada := r.connect(7, "Ada")
	owner := r.hub.provided["quarter.owner"].(func(string, int) int64)

	r.at(ada, aptGregarious2)
	drain(ada)
	r.claim(ada, 210)
	if got := pick(t, drain(ada), "quarter_claimed"); got["status"] != "settled" {
		t.Fatalf("first apartment: %v", got)
	}
	// With +1 bonus slot, Ada claims a 2nd apartment on the same floor.
	r.claim(ada, 220)
	if got := pick(t, drain(ada), "quarter_claimed"); got["status"] != "settled" || got["lot"] != float64(220) {
		t.Fatalf("second apartment with +1 bonus slot: %v", got)
	}
	if owner(aptGregarious2, 210) != 7 || owner(aptGregarious2, 220) != 7 {
		t.Fatalf("both apartments owned by Ada: %d %d", owner(aptGregarious2, 210), owner(aptGregarious2, 220))
	}
	if got := r.m.holdingsOf(7, quarterKindApartment); len(got) != 2 {
		t.Fatalf("byOwner tracks both apartments: %+v", got)
	}
	// A 3rd apartment exceeds the +1 bonus slot: site refuses "have".
	r.claim(ada, 230)
	if got := pick(t, drain(ada), "quarter_claimed"); got["status"] != "refused" || got["why"] != "have" || got["text"] != quarterTextHaveApartment {
		t.Fatalf("third apartment refused: %v", got)
	}
	// Base Quarter lot slot is still free even though bonus slot is used by 2nd apartment!
	r.at(ada, quarterBlock)
	drain(ada)
	r.claim(ada, 1105)
	if got := pick(t, drain(ada), "quarter_claimed"); got["status"] != "settled" {
		t.Fatalf("base Quarter lot still free: %v", got)
	}

	// Releasing apartment without specifying street+lot while holding 2 apartments is refused "which".
	r.do(ada, map[string]any{"t": "quarter_release", "kind": "apartment"})
	r.settle()
	if got := pick(t, drain(ada), "quarter_released"); got["status"] != "refused" || got["why"] != "which" {
		t.Fatalf("ambiguous release refused which: %v", got)
	}

	// Releasing exact (street, lot) 220 frees only 220 and keeps 210 (no apartmentGone yet!).
	r.do(ada, map[string]any{"t": "quarter_release", "kind": "apartment", "street": aptGregarious2, "lot": 220})
	r.settle()
	if got := pick(t, drain(ada), "quarter_released"); got["status"] != "settled" || got["lot"] != float64(220) {
		t.Fatalf("exact release of 220: %v", got)
	}
	if owner(aptGregarious2, 220) != 0 || owner(aptGregarious2, 210) != 7 || len(gone) != 0 {
		t.Fatalf("only 220 released, 210 kept, apartmentGone not fired yet: 220=%d 210=%d gone=%v", owner(aptGregarious2, 220), owner(aptGregarious2, 210), gone)
	}

	// Releasing remaining apartment 210 fires apartmentGone.
	r.do(ada, map[string]any{"t": "quarter_release", "kind": "apartment"})
	r.settle()
	if got := pick(t, drain(ada), "quarter_released"); got["status"] != "settled" || got["lot"] != float64(210) {
		t.Fatalf("release remaining apartment 210: %v", got)
	}
	if len(gone) != 1 || gone[0] != 7 {
		t.Fatalf("apartmentGone fired once last apartment released: %v", gone)
	}
}

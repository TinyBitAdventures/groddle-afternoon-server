package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeDropSite stands in for the site's groddle/v1/ledger/drop routes.
type fakeDropSite struct {
	drops  []dropCall
	placed []dropCall // G605: stacks the street made
	takes  []string
	eats   []string
	ground []dropRow
	err    error
	answer dropAnswer       // for drops
	took   map[string]bool  // stacks the site has given to someone
	silent bool             // no answer at all
	lose   bool             // a part settles at the site but its answer never comes back
	count  map[string]int   // a stack's count at the site, once a part was asked of it
	parts  map[string]int64 // <op>-t<from> -> who took that part
	asked  []string         // G1224: places whose stacks were asked for
	merges bool             // a drop or move naming a like stack joins it (LedgerDrop joins), counts in `held`
	held   map[string]int   // with merges: each stack's count at the site
	moves  []moveCall
	shifts []shiftCall // G1327: each shift asked (drops_shift.go)
	lost   int         // G1327: this many shift answers settle at the site but never come back
	// G1327: the shift op that last moved each row
	shiftedBy map[string]string
	// Lane roofkeep: each carry asked, the op that last carried each row, and how many answers get lost
	carries   []carryCall
	carriedBy map[string]string
	carryLost int
	// #891: each Write on asked, and the answer to give (none: settled with the words)
	writes      []dropWriteCall
	writeAnswer dropAnswer
	// #964: each wear asked, and the answer to give (none: settled at the asked points)
	wears      []dropWearCall
	wearAnswer dropAnswer
	box        []tradeItem // what a wrapped Gift Box taken holds
}

// dropWear is LedgerDrop::wear (#964): the points as asked, unless the site refuses.
func (f *fakeDropSite) dropWear(c dropWearCall) dropAnswer {
	f.wears = append(f.wears, c)
	if f.silent {
		return dropAnswer{}
	}
	if f.wearAnswer.Status != "" {
		return f.wearAnswer
	}
	r := c.R
	return dropAnswer{Status: "settled", R: &r}
}

// dropShift is LedgerDrop::shiftStacks on the rows in ground: every one on those streets at x >= from moves
// by dx, once per op (asked again, it answers as recorded).
func (f *fakeDropSite) dropShift(c shiftCall) dropAnswer {
	f.shifts = append(f.shifts, c)
	if f.silent {
		return dropAnswer{}
	}
	if f.shiftedBy == nil {
		f.shiftedBy = map[string]string{}
	}
	on := map[string]bool{}
	for _, s := range c.Streets {
		on[s] = true
	}
	seen := false
	for _, op := range f.shiftedBy {
		seen = seen || op == c.Op
	}
	for i := range f.ground {
		row := &f.ground[i]
		if !seen && on[row.Street] && row.X >= float64(c.From) {
			row.X += float64(c.Dx)
			f.shiftedBy[row.ID] = c.Op
		}
	}
	if f.lost > 0 {
		f.lost--
		return dropAnswer{}
	}
	moved := []shiftedRow{}
	for _, row := range f.ground {
		if on[row.Street] && f.shiftedBy[row.ID] == c.Op {
			moved = append(moved, shiftedRow{ID: row.ID, X: int(row.X)})
		}
	}
	return dropAnswer{Status: "settled", Moved: moved}
}

// dropCarry is LedgerDrop::carryStacks on the rows in ground: each named row still on the ground on the
// carry's street goes where it is sent, once per op (asked again, it answers as recorded).
func (f *fakeDropSite) dropCarry(c carryCall) dropAnswer {
	f.carries = append(f.carries, c)
	if f.silent {
		return dropAnswer{}
	}
	if f.carriedBy == nil {
		f.carriedBy = map[string]string{}
	}
	seen := false
	for _, op := range f.carriedBy {
		seen = seen || op == c.Op
	}
	if !seen {
		for _, mv := range c.Moves {
			for i := range f.ground {
				row := &f.ground[i]
				if row.ID == mv.Drop && row.Street == c.Street {
					row.Street, row.X, row.Y = mv.Street, float64(mv.X), float64(mv.Y)
					f.carriedBy[row.ID] = c.Op
				}
			}
		}
	}
	if f.carryLost > 0 {
		f.carryLost--
		return dropAnswer{}
	}
	out := []carriedRow{}
	for _, row := range f.ground {
		if f.carriedBy[row.ID] == c.Op {
			out = append(out, carriedRow{ID: row.ID, Street: row.Street, X: int(row.X), Y: int(row.Y)})
		}
	}
	return dropAnswer{Status: "settled", Carried: out}
}

// fakePileCap is LedgerDrop::pileCap for a stack this server names: a pile at home holds dropPileMax of
// any class (the site reads pts and tag from its own table; this server never names a stack of a tool or a
// tagged class, and tells the pile as "max").
func fakePileCap(max int) int {
	return min(max, dropPileMax)
}

func (f *fakeDropSite) drop(c dropCall) dropAnswer {
	f.drops = append(f.drops, c)
	if f.silent {
		return dropAnswer{}
	}
	if !f.merges {
		return f.answer
	}
	if f.held == nil {
		f.held = map[string]int{}
	}
	joined := 0
	if c.Into != "" {
		joined = min(c.Item.N, fakePileCap(c.Max)-f.held[c.Into])
	}
	rest := c.Item.N - joined
	f.held[c.Op] = rest
	if joined <= 0 {
		return dropAnswer{Status: "settled"}
	}
	f.held[c.Into] += joined
	in := f.held[c.Into]
	return dropAnswer{Status: "settled", Into: c.Into, Joined: joined, In: &in, N: &rest}
}

func (f *fakeDropSite) dropMove(c moveCall) dropAnswer {
	f.moves = append(f.moves, c)
	if f.silent {
		return dropAnswer{}
	}
	if f.held == nil {
		f.held = map[string]int{}
	}
	n := f.held[c.Drop]
	joined := 0
	if c.Into != "" {
		joined = min(n, fakePileCap(c.Max)-f.held[c.Into])
	}
	left := n - joined
	f.held[c.Drop] = left
	x, y := c.X, c.Y
	out := dropAnswer{Status: "settled", N: &left, X: &x, Y: &y}
	if joined > 0 {
		f.held[c.Into] += joined
		in := f.held[c.Into]
		out.Into, out.Joined, out.In = c.Into, joined, &in
	}
	return out
}

func (f *fakeDropSite) dropTake(op string, id int64, why string, n, from int) dropAnswer {
	if n > 0 {
		return f.dropTakePart(op, id, n, from)
	}
	f.takes = append(f.takes, fmt.Sprintf("%s:%d:%s", op, id, why))
	if f.silent {
		return dropAnswer{}
	}
	if f.took[op] {
		return dropAnswer{Status: "refused", Why: "gone"}
	}
	f.took[op] = true
	return dropAnswer{Status: "settled", Op: op + "-t", Box: f.box}
}

// dropTakePart is LedgerDrop::takePart: each part recorded once as <op>-t<from>.
func (f *fakeDropSite) dropTakePart(op string, id int64, n, from int) dropAnswer {
	f.takes = append(f.takes, fmt.Sprintf("%s:%d:pickup:%d/%d", op, id, n, from))
	if f.silent {
		return dropAnswer{}
	}
	if f.count == nil {
		f.count, f.parts = map[string]int{}, map[string]int64{}
	}
	if _, ok := f.count[op]; !ok {
		f.count[op] = from
	}
	left := f.count[op]
	credit := fmt.Sprintf("%s-t%d", op, from)
	if who, ok := f.parts[credit]; ok {
		if who == id {
			return dropAnswer{Status: "settled", Op: credit, N: &left}
		}
		return dropAnswer{Status: "refused", Why: "stale", N: &left}
	}
	if f.took[op] {
		return dropAnswer{Status: "refused", Why: "gone"}
	}
	if left != from {
		return dropAnswer{Status: "refused", Why: "stale", N: &left}
	}
	left -= n
	f.count[op], f.parts[credit] = left, id
	if f.lose {
		return dropAnswer{}
	}
	return dropAnswer{Status: "settled", Op: credit, N: &left}
}

func (f *fakeDropSite) dropsOnGround() ([]dropRow, error) { return f.ground, f.err }

func (f *fakeDropSite) dropsOnStreet(street string) ([]dropRow, error) {
	f.asked = append(f.asked, street)
	out := []dropRow{}
	for _, r := range f.ground {
		if r.Street == street {
			out = append(out, r)
		}
	}
	return out, f.err
}

func (f *fakeDropSite) dropPlace(c dropCall) dropAnswer {
	f.placed = append(f.placed, c)
	if f.silent {
		return dropAnswer{}
	}
	return dropAnswer{Status: "settled"}
}

// dropWrite is LedgerDrop::write (#891): the note's words as the site keeps them, unless the site refuses.
func (f *fakeDropSite) dropWrite(c dropWriteCall) dropAnswer {
	f.writes = append(f.writes, c)
	if f.silent {
		return dropAnswer{}
	}
	if f.writeAnswer.Status != "" {
		return f.writeAnswer
	}
	t, _ := json.Marshal(map[string]any{"title": c.Title, "body": c.Body, "author": map[string]any{"id": c.ID, "name": "Writer"}})
	return dropAnswer{Status: "settled", T: t}
}

func (f *fakeDropSite) dropEat(op string, from int) dropAnswer {
	f.eats = append(f.eats, fmt.Sprintf("%s:%d", op, from))
	if f.silent {
		return dropAnswer{}
	}
	if f.took[op] {
		return dropAnswer{Status: "refused", Why: "gone"}
	}
	n := from - 1
	return dropAnswer{Status: "settled", N: &n}
}

type dropRig struct {
	t       *testing.T
	hub     *Hub
	m       *drops
	site    *fakeDropSite
	now     time.Time
	timers  []*rigTimer
	pending []func()
}

const dropStreet = "LA5101HF7F429V"

func newDropRig(t *testing.T) *dropRig {
	r := &dropRig{t: t, now: time.Unix(1_700_000_000, 0), site: &fakeDropSite{answer: dropAnswer{Status: "settled"}, took: map[string]bool{}}}
	saved := modules
	modules = []moduleFactory{func(h *Hub) Module { r.m = newDrops(h).(*drops); return r.m }}
	r.hub = NewHub(func() time.Time { return r.now })
	modules = saved
	r.hub.afterFunc = func(d time.Duration, fn func()) func() bool {
		tm := &rigTimer{d: d, fn: fn}
		r.timers = append(r.timers, tm)
		return func() bool { was := !tm.stopped; tm.stopped = true; return was }
	}
	r.m.site = r.site
	r.m.loaded = true
	r.m.spawn = func(fn func()) { r.pending = append(r.pending, fn) }
	n := 0
	r.m.newID = func() string { n++; return fmt.Sprintf("%016x", n) }
	return r
}

func (r *dropRig) connect(id int64, name string) *Client {
	cl := r.hub.Connect(Claims{Sub: id, Name: name})
	drain(cl)
	return cl
}

func (r *dropRig) do(cl *Client, msg map[string]any) {
	r.now = r.now.Add(time.Second)
	b, _ := json.Marshal(msg)
	r.hub.Handle(cl, b)
}

func (r *dropRig) at(cl *Client, street string, x, y float64) {
	r.do(cl, map[string]any{"t": "join", "street": street, "x": x, "y": y})
}

func (r *dropRig) move(cl *Client, x, y float64) {
	r.do(cl, map[string]any{"t": "move", "x": x, "y": y})
}

func (r *dropRig) settle() {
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

// fire runs every live timer of duration d once.
func (r *dropRig) fire(d time.Duration) int {
	n := 0
	for _, tm := range append([]*rigTimer{}, r.timers...) {
		if tm.d == d && !tm.stopped {
			tm.stopped = true
			tm.fn()
			n++
		}
	}
	return n
}

// trio puts Ada (7), Bo (9) and Cy (11) on one street, Ada at x 1000.
func (r *dropRig) trio() (ada, bo, cy *Client) {
	ada, bo, cy = r.connect(7, "Ada"), r.connect(9, "Bo"), r.connect(11, "Cy")
	r.at(ada, dropStreet, 1000, -100)
	r.at(bo, dropStreet, 1300, -100)
	r.at(cy, dropStreet, 1400, -100)
	drain(ada)
	drain(bo)
	drain(cy)
	return
}

// dropApples: Ada drops 3 apples at her feet and the site agrees.
func (r *dropRig) dropApples(ada *Client) string {
	r.do(ada, map[string]any{"t": "ground_drop", "ref": "d1", "item": map[string]any{"c": "apple", "n": 3}, "x": 1050, "y": -120})
	r.settle()
	return r.site.drops[len(r.site.drops)-1].Op
}

func TestADropSettlesAtTheSiteAndEveryoneOnTheStreetSeesIt(t *testing.T) {
	r := newDropRig(t)
	ada, bo, cy := r.trio()
	r.do(ada, map[string]any{"t": "ground_drop", "ref": "d1", "item": map[string]any{"c": "apple", "n": 3}, "x": 1050, "y": -120})
	if got := append(drain(ada), drain(bo)...); len(got) != 0 {
		t.Fatalf("nothing until the site answers: %v", got)
	}
	r.settle()
	if len(r.site.drops) != 1 {
		t.Fatalf("one call: %v", r.site.drops)
	}
	c := r.site.drops[0]
	if c.Op != "drop-0000000000000001" || c.ID != 7 || c.Street != dropStreet || c.X != 1050 || c.Y != -120 || c.Item.C != "apple" || c.Item.N != 3 {
		t.Fatalf("the call: %+v", c)
	}
	var mine map[string]any
	for _, f := range drain(ada) {
		if f["t"] == "ground_dropped" {
			mine = f
		}
	}
	if mine == nil || mine["status"] != "settled" || mine["op"] != c.Op || mine["ref"] != "d1" || mine["stack"].(map[string]any)["id"] != c.Op {
		t.Fatalf("Ada is told: %v", mine)
	}
	for _, cl := range []*Client{bo, cy} {
		f := only(t, drain(cl), "ground_added")
		s := f["stack"].(map[string]any)
		if s["id"] != c.Op || s["c"] != "apple" || s["n"] != float64(3) || s["by"].(map[string]any)["name"] != "Ada" {
			t.Fatalf("the street sees: %v", f)
		}
	}
	// Someone arriving later sees it lying there.
	dee := r.connect(13, "Dee")
	r.at(dee, dropStreet, 0, 0)
	st := pick(t, drain(dee), "ground_state")
	if list := st["stacks"].([]any); len(list) != 1 || list[0].(map[string]any)["id"] != c.Op {
		t.Fatalf("Dee sees: %v", st)
	}
	if n := r.hub.ProvidedLocked("drops.count").(func(string) int)(dropStreet); n != 1 {
		t.Fatalf("drops.count: %d", n)
	}
}

func TestADropFarFromTheDropperLandsAtTheirFeet(t *testing.T) {
	r := newDropRig(t)
	ada, _, _ := r.trio()
	r.do(ada, map[string]any{"t": "ground_drop", "item": map[string]any{"c": "apple", "n": 1}, "x": 5000, "y": -120})
	r.settle()
	if c := r.site.drops[0]; c.X != 1000 || c.Y != -120 {
		t.Fatalf("takeable.js 166-167: x %d y %d", c.X, c.Y)
	}
}

func TestDropsFollowTheRulesForWhatIsShared(t *testing.T) {
	r := newDropRig(t)
	ada, _, _ := r.trio()
	cases := []struct {
		item map[string]any
		why  string
		text string
	}{
		{map[string]any{"c": "greeter_twig", "n": 1}, "soulbound", "This item is locked to you and can't be dropped."},
		{map[string]any{"c": "admin_widget", "n": 1}, "type", dropTextCant},
		{map[string]any{"c": "apple", "n": 0}, "count", dropTextShort},
		{map[string]any{"c": "apple", "n": 101}, "count", dropTextShort},
	}
	for _, c := range cases {
		r.do(ada, map[string]any{"t": "ground_drop", "item": c.item})
		f := only(t, drain(ada), "ground_dropped")
		if f["status"] != "refused" || f["why"] != c.why || f["text"] != c.text {
			t.Fatalf("%v: %v", c.item, f)
		}
	}
	// A private place keeps each player's drops their own: a party space, a race, a name that is no home.
	// (A house and a Tower floor are shared since G1190: TestAHousesAndATowerFloorsDropsAreShared.)
	r.at(ada, "PARTY_7", 0, 0)
	st := pick(t, drain(ada), "ground_state")
	if len(st["stacks"].([]any)) != 0 {
		t.Fatalf("a party space shows no shared stacks: %v", st)
	}
	for _, street := range []string{"TOWER_7_10", "HOUSE_07", "PARTY_3", "RACE_ab12", "HOME_7_x", "HOME_0", "XHOME_7"} {
		r.at(ada, street, 0, 0)
		drain(ada)
		r.do(ada, map[string]any{"t": "ground_drop", "item": map[string]any{"c": "apple", "n": 1}})
		if f := only(t, drain(ada), "ground_dropped"); f["why"] != "private" {
			t.Fatalf("on %s: %v", street, f)
		}
	}
	if len(r.site.drops) != 0 {
		t.Fatalf("the site was never asked: %v", r.site.drops)
	}
}

func TestOneDropAtATimeAndAFullStreet(t *testing.T) {
	r := newDropRig(t)
	ada, _, _ := r.trio()
	r.do(ada, map[string]any{"t": "ground_drop", "item": map[string]any{"c": "apple", "n": 1}})
	r.do(ada, map[string]any{"t": "ground_drop", "item": map[string]any{"c": "apple", "n": 1}})
	if f := only(t, drain(ada), "ground_dropped"); f["why"] != "busy" {
		t.Fatalf("a second drop while the first is weighed: %v", f)
	}
	r.settle()
	drain(ada)
	for i := 1; i < dropStreetMax; i++ {
		r.do(ada, map[string]any{"t": "ground_drop", "item": map[string]any{"c": "apple", "n": 1}})
		r.settle()
		drain(ada)
	}
	drain(ada)
	r.do(ada, map[string]any{"t": "ground_drop", "item": map[string]any{"c": "apple", "n": 1}})
	if f := only(t, drain(ada), "ground_dropped"); f["why"] != "full" {
		t.Fatalf("a full street: %v", f)
	}
}

func TestTheDropperGuardsTheirStackUntilTheyWalkAway(t *testing.T) {
	r := newDropRig(t)
	ada, bo, cy := r.trio()
	op := r.dropApples(ada)
	drain(ada)
	drain(bo)
	drain(cy)
	// Ada stands 50 px from it: Bo may not (takeable.js 36-39).
	r.do(bo, map[string]any{"t": "ground_pickup", "id": op})
	if f := only(t, drain(bo), "ground_taken"); f["status"] != "refused" || f["why"] != "locked" || f["text"] != "You are not allowed to pick this up." {
		t.Fatalf("Bo near Ada's stack: %v", f)
	}
	// She walks away; then she comes back, but the mark is gone for good (41-42).
	r.move(ada, 2000, -100)
	drain(bo)
	drain(cy)
	r.do(bo, map[string]any{"t": "ground_pickup", "id": op})
	if len(r.pending) != 1 {
		t.Fatalf("Bo's pickup goes to the site")
	}
	// Cy asks while the site weighs Bo's.
	r.do(cy, map[string]any{"t": "ground_pickup", "id": op})
	if f := only(t, drain(cy), "ground_taken"); f["why"] != "busy" {
		t.Fatalf("Cy while Bo's is weighed: %v", f)
	}
	r.settle()
	if r.site.takes[0] != op+":9:pickup" {
		t.Fatalf("the take: %v", r.site.takes)
	}
	var got map[string]any
	for _, f := range drain(bo) {
		if f["t"] == "ground_taken" {
			got = f
		}
	}
	if got["status"] != "settled" || got["op"] != op+"-t" || got["item"].(map[string]any)["c"] != "apple" || got["item"].(map[string]any)["n"] != float64(3) {
		t.Fatalf("Bo is told: %v", got)
	}
	g := only(t, drain(cy), "ground_gone")
	if g["id"] != op || g["by"].(map[string]any)["name"] != "Bo" || g["why"] != "picked" {
		t.Fatalf("the street hears: %v", g)
	}
	r.do(cy, map[string]any{"t": "ground_pickup", "id": op})
	if f := only(t, drain(cy), "ground_taken"); f["why"] != "gone" || f["text"] != pickTextGone {
		t.Fatalf("too late: %v", f)
	}
}

func TestTheDropperMayAlwaysPickTheirOwnBackUp(t *testing.T) {
	r := newDropRig(t)
	ada, _, _ := r.trio()
	op := r.dropApples(ada)
	drain(ada)
	r.do(ada, map[string]any{"t": "ground_pickup", "id": op})
	r.settle()
	if r.site.takes[0] != op+":7:pickup" {
		t.Fatalf("the take: %v", r.site.takes)
	}
}

func TestAPickerFarAwayIsToldToGetCloser(t *testing.T) {
	r := newDropRig(t)
	ada, bo, _ := r.trio()
	op := r.dropApples(ada)
	r.move(ada, 3000, -100)
	r.move(bo, 2000, -100)
	drain(bo)
	r.do(bo, map[string]any{"t": "ground_pickup", "id": op})
	f := only(t, drain(bo), "ground_taken")
	if f["why"] != "far" || f["text"] != "Oops. The Apple got too far away for you to pick up. Get closer and then try again." {
		t.Fatalf("main.js:2978: %v", f)
	}
	// Another street cannot pick it up at all.
	cy := r.connect(11, "Cy")
	r.at(cy, "LIF102FDNU11314", 1000, -100)
	drain(cy)
	r.do(cy, map[string]any{"t": "ground_pickup", "id": op})
	if f := only(t, drain(cy), "ground_taken"); f["why"] != "gone" {
		t.Fatalf("from another street: %v", f)
	}
}

func TestTheSiteSaysTheStackIsGoneAndTheStreetForgetsIt(t *testing.T) {
	r := newDropRig(t)
	ada, bo, _ := r.trio()
	op := r.dropApples(ada)
	r.move(ada, 3000, -100)
	r.site.took[op] = true // taken at the site already (a server that crashed mid-pickup)
	drain(bo)
	r.do(bo, map[string]any{"t": "ground_pickup", "id": op})
	r.settle()
	frames := drain(bo)
	var taken, gone map[string]any
	for _, f := range frames {
		switch f["t"] {
		case "ground_taken":
			taken = f
		case "ground_gone":
			gone = f
		}
	}
	if taken["status"] != "refused" || taken["text"] != pickTextGone || gone == nil || gone["by"] != nil {
		t.Fatalf("Bo hears: %v", frames)
	}
	if len(r.m.stacks) != 0 {
		t.Fatalf("forgotten: %v", r.m.stacks)
	}
}

func TestNoAnswerFromTheSiteMovesNothing(t *testing.T) {
	r := newDropRig(t)
	ada, bo, _ := r.trio()
	r.site.silent = true
	r.do(ada, map[string]any{"t": "ground_drop", "item": map[string]any{"c": "apple", "n": 1}})
	r.settle()
	if f := only(t, drain(ada), "ground_dropped"); f["status"] != "refused" || f["why"] != "off" {
		t.Fatalf("no answer: %v", f)
	}
	if got := drain(bo); len(got) != 0 || len(r.m.stacks) != 0 {
		t.Fatalf("nothing on the ground: %v %v", got, r.m.stacks)
	}
}

func TestTheStacksOnTheGroundComeFromTheSiteAfterARestart(t *testing.T) {
	r := newDropRig(t)
	ada := r.connect(7, "Ada")
	r.at(ada, dropStreet, 0, 0)
	drain(ada)
	r.m.loaded = false
	r.site.err = fmt.Errorf("down")
	r.do(ada, map[string]any{"t": "ground_drop", "item": map[string]any{"c": "apple", "n": 1}})
	if f := only(t, drain(ada), "ground_dropped"); f["why"] != "off" {
		t.Fatalf("not loaded yet: %v", f)
	}
	r.settle()
	if r.m.loaded {
		t.Fatalf("still not loaded")
	}
	r.site.err = nil
	r.site.ground = []dropRow{
		{ID: "drop-00000000000000aa", By: 9, Name: "Bo", Street: dropStreet, X: 10, Y: -20, C: "cherry", N: 5, At: r.now.Unix() - 60},
		{ID: "drop-00000000000000bb", By: 9, Name: "Bo", Street: "PARTY_9", X: 10, Y: -20, C: "cherry", N: 5, At: r.now.Unix()},
		{ID: "not-a-drop", By: 9, Street: dropStreet, C: "cherry", N: 5},
	}
	if r.fire(dropLoadRetry) != 1 {
		t.Fatalf("the load is tried again")
	}
	r.settle()
	if !r.m.loaded || len(r.m.stacks) != 1 {
		t.Fatalf("loaded: %v", r.m.stacks)
	}
	st := pick(t, drain(ada), "ground_state")
	if list := st["stacks"].([]any); len(list) != 1 || list[0].(map[string]any)["by"].(map[string]any)["name"] != "Bo" {
		t.Fatalf("Ada sees what lay there: %v", st)
	}
}

func TestAStackNobodyPicksUpGoesHomeToItsDropper(t *testing.T) {
	r := newDropRig(t)
	ada, bo, _ := r.trio()
	op := r.dropApples(ada)
	drain(ada)
	drain(bo)
	if r.fire(dropSweepEvery) != 1 || len(r.site.takes) != 0 {
		t.Fatalf("a fresh stack stays: %v", r.site.takes)
	}
	r.now = r.now.Add(dropKeep)
	if r.fire(dropSweepEvery) != 1 {
		t.Fatalf("the sweep runs again")
	}
	r.settle()
	if len(r.site.takes) != 1 || r.site.takes[0] != op+":7:return" {
		t.Fatalf("returned: %v", r.site.takes)
	}
	var back map[string]any
	for _, f := range drain(ada) {
		if f["t"] == "ground_back" {
			back = f
		}
	}
	if back == nil || back["op"] != op+"-t" || back["item"].(map[string]any)["n"] != float64(3) {
		t.Fatalf("Ada hears: %v", back)
	}
	if g := only(t, drain(bo), "ground_gone"); g["why"] != "returned" {
		t.Fatalf("the street hears: %v", g)
	}
	if strings.Contains(fmt.Sprint(r.m.stacks), op) {
		t.Fatalf("gone from the ground")
	}
}

// dropTen: Ada drops 10 apples and walks off, so the others may pick them up.
func (r *dropRig) dropTen(ada *Client) string {
	r.do(ada, map[string]any{"t": "ground_drop", "ref": "d1", "item": map[string]any{"c": "apple", "n": 10}, "x": 1050, "y": -120})
	r.settle()
	r.move(ada, 3000, -100)
	return r.site.drops[len(r.site.drops)-1].Op
}

func TestPickUpHowManyTakesAPartAndTheRestStaysForEveryone(t *testing.T) {
	r := newDropRig(t)
	ada, bo, cy := r.trio()
	op := r.dropTen(ada)
	drain(ada)
	drain(bo)
	drain(cy)
	r.do(bo, map[string]any{"t": "ground_pickup", "id": op, "n": 0})
	if f := only(t, drain(bo), "ground_taken"); f["why"] != "bad" || len(r.site.takes) != 0 {
		t.Fatalf("none is not a count: %v", f)
	}
	// Bo asks for 4 of the 10 (main.js 3227-3240: the stack splits, the rest stays down).
	r.do(bo, map[string]any{"t": "ground_pickup", "id": op, "n": 4})
	// Cy asks while the site weighs Bo's part: one at a time on a stack.
	r.do(cy, map[string]any{"t": "ground_pickup", "id": op, "n": 2})
	if f := only(t, drain(cy), "ground_taken"); f["why"] != "busy" {
		t.Fatalf("Cy while Bo's part is weighed: %v", f)
	}
	r.settle()
	if len(r.site.takes) != 1 || r.site.takes[0] != op+":9:pickup:4/10" {
		t.Fatalf("the part asked of the site: %v", r.site.takes)
	}
	var got, left map[string]any
	for _, f := range drain(bo) {
		switch f["t"] {
		case "ground_taken":
			got = f
		case "ground_left":
			left = f
		}
	}
	if got["status"] != "settled" || got["op"] != op+"-t10" || got["item"].(map[string]any)["c"] != "apple" || got["item"].(map[string]any)["n"] != float64(4) {
		t.Fatalf("Bo is told: %v", got)
	}
	if left == nil || left["n"] != float64(6) {
		t.Fatalf("Bo sees what is left too: %v", left)
	}
	for _, cl := range []*Client{ada, cy} {
		f := only(t, drain(cl), "ground_left")
		if f["id"] != op || f["n"] != float64(6) || f["street"] != dropStreet || f["by"].(map[string]any)["name"] != "Bo" {
			t.Fatalf("the street hears the new count: %v", f)
		}
	}
	if s := r.m.stacks[op]; s == nil || s.N != 6 {
		t.Fatalf("the stack holds 6: %+v", s)
	}
	// Someone arriving sees 6 lying there.
	dee := r.connect(13, "Dee")
	r.at(dee, dropStreet, 0, 0)
	if st := pick(t, drain(dee), "ground_state"); st["stacks"].([]any)[0].(map[string]any)["n"] != float64(6) {
		t.Fatalf("Dee sees: %v", st)
	}
	// Cy asks for more than lies there: the whole stack, as before (<id>-t).
	r.do(cy, map[string]any{"t": "ground_pickup", "id": op, "n": 9})
	r.settle()
	if r.site.takes[1] != op+":11:pickup" {
		t.Fatalf("the rest goes whole: %v", r.site.takes)
	}
	if g := pick(t, drain(bo), "ground_gone"); g["by"].(map[string]any)["name"] != "Cy" {
		t.Fatalf("the street hears it is gone: %v", g)
	}
}

func TestAPartWaitsForAPiggysBite(t *testing.T) {
	r := newDropRig(t)
	ada, bo, _ := r.trio()
	op := r.dropTen(ada)
	drain(bo)
	r.m.stacks[op].eating = true
	r.do(bo, map[string]any{"t": "ground_pickup", "id": op, "n": 3})
	if f := only(t, drain(bo), "ground_taken"); f["why"] != "busy" || len(r.site.takes) != 0 {
		t.Fatalf("a part names its count, so it waits: %v", f)
	}
}

func TestAPartOfACountNoLongerThereIsRefusedAndTheStreetIsCorrected(t *testing.T) {
	r := newDropRig(t)
	ada, bo, cy := r.trio()
	op := r.dropTen(ada)
	// At the site the stack already holds 5 (a part this server never heard the answer to).
	r.site.count = map[string]int{op: 5}
	r.site.parts = map[string]int64{op + "-t10": 11}
	drain(bo)
	drain(cy)
	r.do(bo, map[string]any{"t": "ground_pickup", "id": op, "n": 4})
	r.settle()
	var got, left map[string]any
	for _, f := range drain(bo) {
		switch f["t"] {
		case "ground_taken":
			got = f
		case "ground_left":
			left = f
		}
	}
	if got["status"] != "refused" || got["why"] != "stale" || got["text"] != pickTextStale || got["item"] != nil {
		t.Fatalf("Bo is told to look again: %v", got)
	}
	if left == nil || left["n"] != float64(5) || left["by"] != nil {
		t.Fatalf("the count is corrected: %v", left)
	}
	if f := only(t, drain(cy), "ground_left"); f["n"] != float64(5) {
		t.Fatalf("for the whole street: %v", f)
	}
	// Asked again, from the count there is: 4 of 5, one left.
	r.do(bo, map[string]any{"t": "ground_pickup", "id": op, "n": 4})
	r.settle()
	if last := r.site.takes[len(r.site.takes)-1]; last != op+":9:pickup:4/5" || r.site.count[op] != 1 || r.m.stacks[op].N != 1 {
		t.Fatalf("the second ask: %v, site %d", r.site.takes, r.site.count[op])
	}
}

func TestALostAnswerAskedAgainTakesNothingMore(t *testing.T) {
	r := newDropRig(t)
	ada, bo, _ := r.trio()
	op := r.dropTen(ada)
	drain(bo)
	// The site settles Bo's 4 but the answer is lost: Bo hears it did not work, the stack still shows 10.
	r.site.lose = true
	r.do(bo, map[string]any{"t": "ground_pickup", "id": op, "n": 4})
	r.settle()
	if f := pick(t, drain(bo), "ground_taken"); f["status"] != "refused" || f["why"] != "off" {
		t.Fatalf("no answer: %v", f)
	}
	if r.m.stacks[op].N != 10 || r.site.count[op] != 6 {
		t.Fatalf("server %d, site %d", r.m.stacks[op].N, r.site.count[op])
	}
	// Bo asks again for 4: the same part (<op>-t10) answers as recorded; nothing more moves.
	r.site.lose = false
	r.do(bo, map[string]any{"t": "ground_pickup", "id": op, "n": 4})
	r.settle()
	got := pick(t, drain(bo), "ground_taken")
	if got["status"] != "settled" || got["op"] != op+"-t10" {
		t.Fatalf("as recorded: %v", got)
	}
	if r.site.count[op] != 6 || r.m.stacks[op].N != 6 {
		t.Fatalf("no double take: site %d, server %d", r.site.count[op], r.m.stacks[op].N)
	}
}

func TestHTTPLedgerSendsAPartTheSameOnEveryTry(t *testing.T) {
	secret := []byte(strings.Repeat("s", 40))
	var mu sync.Mutex
	var bodies []string
	seen := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		mu.Lock()
		bodies = append(bodies, string(body))
		seen++
		n := seen
		mu.Unlock()
		if n == 1 {
			w.WriteHeader(502) // a hiccup: tried again with the same ask
			return
		}
		w.Write([]byte(`{"status":"settled","op":"drop-00000000000000aa-t10","item":{"c":"apple","n":4},"n":6}`))
	}))
	defer srv.Close()
	l := &httpLedger{base: srv.URL, secret: secret, client: srv.Client(), now: time.Now, pause: func(time.Duration) {}}
	a := l.dropTake("drop-00000000000000aa", 9, "pickup", 4, 10)
	if a.Status != "settled" || a.Op != "drop-00000000000000aa-t10" || a.N == nil || *a.N != 6 || a.Item.N != 4 {
		t.Fatalf("the answer: %+v", a)
	}
	if len(bodies) != 2 || bodies[0] != bodies[1] || bodies[0] != `{"from":10,"id":9,"n":4,"op":"drop-00000000000000aa","why":"pickup"}` {
		t.Fatalf("the same body each try: %v", bodies)
	}
	// The whole stack names no count, as before.
	bodies = nil
	l.dropTake("drop-00000000000000aa", 9, "pickup", 0, 0)
	if len(bodies) != 1 || bodies[0] != `{"id":9,"op":"drop-00000000000000aa","why":"pickup"}` {
		t.Fatalf("a whole take: %v", bodies)
	}
}

func TestAnOlderSiteThatTookTheWholeStackEmptiesTheStreet(t *testing.T) {
	r := newDropRig(t)
	ada, bo, cy := r.trio()
	op := r.dropTen(ada)
	drain(bo)
	drain(cy)
	old := &oldDropSite{r.site}
	r.m.site = old
	r.do(bo, map[string]any{"t": "ground_pickup", "id": op, "n": 4})
	r.settle()
	if g := only(t, drain(cy), "ground_gone"); g["by"].(map[string]any)["name"] != "Bo" || r.m.stacks[op] != nil {
		t.Fatalf("the stack went whole: %v", g)
	}
}

// oldDropSite answers a part as a site from before G560 did: the whole stack under <op>-t.
type oldDropSite struct{ *fakeDropSite }

func (o *oldDropSite) dropTake(op string, id int64, why string, n, from int) dropAnswer {
	return o.fakeDropSite.dropTake(op, id, why, 0, 0)
}

// pick is the one frame of a kind among others (a join's street list comes first).
func pick(t *testing.T, frames []map[string]any, kind string) map[string]any {
	t.Helper()
	var out []map[string]any
	for _, f := range frames {
		if f["t"] == kind {
			out = append(out, f)
		}
	}
	if len(out) != 1 {
		t.Fatalf("want one %s, got %v", kind, frames)
	}
	return out[0]
}

// G605: a stack the street makes (a Plop, a Piglet) is placed under the player whose act made it:
// the site records it, everyone on the street sees it, that player's 100 px guard holds it first,
// and its words (a Plop's seeds) are checked and kept.
func TestTheStreetPlacesAStackUnderThePlayerWhoseActMadeIt(t *testing.T) {
	r := newDropRig(t)
	ada, bo, _ := r.trio()
	place := r.m.place
	if !place(dropStreet, 7, "Ada", 1020, -100, tradeItem{C: "plop", N: 1, T: json.RawMessage(`{"seed":"seed_potato","n":40,"x":1}`)}) {
		t.Fatal("the place was not asked")
	}
	r.settle()
	if len(r.site.placed) != 1 || r.site.placed[0].ID != 7 || r.site.placed[0].Item.C != "plop" || string(r.site.placed[0].Item.T) != `{"seed":"seed_potato","n":7}` {
		t.Fatalf("the site was asked %+v", r.site.placed)
	}
	if len(r.site.drops) != 0 {
		t.Fatal("a placed stack is no drop from anyone's ledger")
	}
	added := only(t, drain(bo), "ground_added")
	stack := added["stack"].(map[string]any)
	if stack["c"] != "plop" || stack["by"].(map[string]any)["id"] != float64(7) {
		t.Fatalf("Bo sees %v", stack)
	}
	drain(ada)
	r.do(bo, map[string]any{"t": "ground_pickup", "id": stack["id"]})
	if f := only(t, drain(bo), "ground_taken"); f["why"] != "locked" {
		t.Fatalf("Bo near Ada's Plop: %v", f)
	}
	// Not shared: a private place, or a class the ledger does not carry.
	if place("HOME_7", 7, "Ada", 0, 0, tradeItem{C: "plop", N: 1}) || place(dropStreet, 7, "Ada", 0, 0, tradeItem{C: "nonsense", N: 1}) {
		t.Fatal("placed where nothing is shared")
	}
}

// Report #173: a home street is shared between its owner and its visitors, with the public street's rules.
func TestAHomeStreetsDropsAreSharedBetweenOwnerAndVisitors(t *testing.T) {
	r := newDropRig(t)
	ada, bo, cy := r.connect(7, "Ada"), r.connect(9, "Bo"), r.connect(11, "Cy")
	// Ada's home street: her game and Bo's draw the house at x 640; all stand to its right.
	r.at(ada, "HOME_7", 1000, 870)
	r.at(bo, "HOME_7", 1040, 870)
	r.at(cy, "HOME_7", 1700, 870)
	for _, cl := range []*Client{ada, bo, cy} {
		if st := pick(t, drain(cl), "ground_state"); st["street"] != "HOME_7" || len(st["stacks"].([]any)) != 0 {
			t.Fatalf("an empty home street: %v", st)
		}
	}
	// Bo, a visitor, drops a Musicblock at his feet.
	r.do(bo, map[string]any{"t": "ground_drop", "ref": "d1", "item": map[string]any{"c": "musicblock_d_green_01", "n": 1}, "x": 1100, "y": 850, "ox": 640})
	r.settle()
	if len(r.site.drops) != 1 {
		t.Fatalf("the site is asked once: %v", r.site.drops)
	}
	c := r.site.drops[0]
	if c.ID != 9 || c.Street != "HOME-7" || c.X != 460 || c.Y != 850 || c.Item.C != "musicblock_d_green_01" {
		t.Fatalf("the site hears the home street its way, x from the house: %+v", c)
	}
	if f := pick(t, drain(bo), "ground_dropped"); f["status"] != "settled" || f["op"] != c.Op {
		t.Fatalf("Bo is told: %v", f)
	}
	for _, cl := range []*Client{ada, cy} {
		s := only(t, drain(cl), "ground_added")["stack"].(map[string]any)
		if s["id"] != c.Op || s["x"] != float64(460) || s["by"].(map[string]any)["name"] != "Bo" {
			t.Fatalf("the owner and the other visitor see it: %v", s)
		}
	}
	if n := r.hub.ProvidedLocked("drops.count").(func(string) int)("HOME_7"); n != 1 {
		t.Fatalf("drops.count: %d", n)
	}
	// Bo still stands by it: the owner is refused, as anyone is on a public street.
	r.do(ada, map[string]any{"t": "ground_pickup", "id": c.Op, "ox": 640})
	if f := only(t, drain(ada), "ground_taken"); f["why"] != "locked" || f["text"] != pickTextLocked {
		t.Fatalf("the dropper's guard holds on a home street: %v", f)
	}
	r.move(cy, 1500, 870)
	r.do(cy, map[string]any{"t": "ground_pickup", "id": c.Op, "ox": 640})
	if f := only(t, drain(cy), "ground_taken"); f["why"] != "locked" {
		t.Fatalf("Cy is refused too while Bo guards it: %v", f)
	}
	// Bo walks away; the owner picks it up, and the site puts it in her ledger.
	r.move(bo, 1400, 870)
	r.do(ada, map[string]any{"t": "ground_pickup", "id": c.Op, "ox": 640})
	r.settle()
	if len(r.site.takes) != 1 || r.site.takes[0] != c.Op+":7:pickup" {
		t.Fatalf("one take, the owner's: %v", r.site.takes)
	}
	if f := pick(t, drain(ada), "ground_taken"); f["status"] != "settled" || f["item"].(map[string]any)["c"] != "musicblock_d_green_01" {
		t.Fatalf("the owner has it: %v", f)
	}
	if g := pick(t, drain(bo), "ground_gone"); g["id"] != c.Op || g["why"] != "picked" {
		t.Fatalf("the street hears: %v", g)
	}
	// A second pickup finds nothing: the first one won.
	r.do(cy, map[string]any{"t": "ground_pickup", "id": c.Op, "ox": 640})
	if f := pick(t, drain(cy), "ground_taken"); f["why"] != "gone" {
		t.Fatalf("gone for the next: %v", f)
	}
	if len(r.site.takes) != 1 {
		t.Fatalf("the site was not asked again: %v", r.site.takes)
	}
}

// A home street's stacks come back from the site after a restart, on the street players join.
func TestAHomeStreetsStacksComeBackAfterARestart(t *testing.T) {
	r := newDropRig(t)
	r.m.loaded = false
	r.site.ground = []dropRow{
		{ID: "drop-00000000000000aa", By: 9, Name: "Bo", Street: "HOME-7", X: -300, Y: 850, C: "cherry", N: 5, At: r.now.Unix() - 60},
		{ID: "drop-00000000000000bb", By: 9, Name: "Bo", Street: "HOUSE-7", X: 10, Y: 600, C: "cherry", N: 5, At: r.now.Unix()},
	}
	r.m.load()
	r.settle()
	ada := r.connect(7, "Ada")
	r.at(ada, "HOME_7", 400, 870)
	st := pick(t, drain(ada), "ground_state")
	list := st["stacks"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["id"] != "drop-00000000000000aa" || list[0].(map[string]any)["x"] != float64(-300) {
		t.Fatalf("the owner sees the visitor's stack where it lay: %v", st)
	}
	// The picker's x is read from the house too: at 400 with the house at 640 she is 60 px from it.
	r.do(ada, map[string]any{"t": "ground_pickup", "id": "drop-00000000000000aa", "n": 2, "ox": 640})
	r.settle()
	if len(r.site.takes) != 1 || r.site.takes[0] != "drop-00000000000000aa:7:pickup:2/5" {
		t.Fatalf("a part of it: %v", r.site.takes)
	}
}

// The owner's own stacks stay on their own home street; a visitor's go home after dropKeep.
func TestOnlyAVisitorsStackGoesHomeFromAHomeStreet(t *testing.T) {
	r := newDropRig(t)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.at(ada, "HOME_7", 1000, 870)
	r.at(bo, "HOME_7", 1300, 870)
	r.do(ada, map[string]any{"t": "ground_drop", "item": map[string]any{"c": "apple", "n": 3}, "x": 1010, "y": 850, "ox": 640})
	r.settle()
	r.do(bo, map[string]any{"t": "ground_drop", "item": map[string]any{"c": "apple", "n": 2}, "x": 1310, "y": 850, "ox": 640})
	r.settle()
	own, theirs := r.site.drops[0].Op, r.site.drops[1].Op
	drain(ada)
	drain(bo)
	r.now = r.now.Add(dropKeep)
	if r.fire(dropSweepEvery) != 1 {
		t.Fatalf("the sweep runs")
	}
	r.settle()
	if len(r.site.takes) != 1 || r.site.takes[0] != theirs+":9:return" {
		t.Fatalf("only the visitor's stack went home: %v", r.site.takes)
	}
	if r.m.stacks[own] == nil || r.m.stacks[theirs] != nil {
		t.Fatalf("the owner's stays: %v", r.m.stacks)
	}
	if f := pick(t, drain(bo), "ground_back"); f["id"] != theirs {
		t.Fatalf("Bo hears: %v", f)
	}
}

// An origin is a home street's only.
func TestAPublicStreetIgnoresAnOrigin(t *testing.T) {
	r := newDropRig(t)
	ada, bo, _ := r.trio()
	r.do(ada, map[string]any{"t": "ground_drop", "item": map[string]any{"c": "apple", "n": 3}, "x": 1050, "y": -120, "ox": 5000})
	r.settle()
	if c := r.site.drops[0]; c.X != 1050 || c.Street != dropStreet {
		t.Fatalf("the stack lies where it was put: %+v", c)
	}
	drain(bo)
	r.move(bo, 9000, -100)
	r.do(bo, map[string]any{"t": "ground_pickup", "id": r.site.drops[0].Op, "ox": 8000})
	if f := only(t, drain(bo), "ground_taken"); f["why"] != "far" {
		t.Fatalf("an origin does not bring a far picker closer: %v", f)
	}
}

// G1190: the house (with its back yard) and the Tower's floors are shared as the home street is:
// the site hears HOUSE-<owner> and TOWER-<owner>-<floor>, the house keeps x from its left end, a
// Tower floor its own x, and the dropper's 100 px guard holds for the owner and a key-holder alike.
func TestAHousesAndATowerFloorsDropsAreShared(t *testing.T) {
	r := newDropRig(t)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	// Ada's house: both games draw its left end at x 750 (a back yard of five segments).
	r.at(ada, "HOUSE_7", 900, 600)
	r.at(bo, "HOUSE_7", 960, 600)
	for _, cl := range []*Client{ada, bo} {
		if st := pick(t, drain(cl), "ground_state"); st["street"] != "HOUSE_7" {
			t.Fatalf("the house's stacks are listed: %v", st)
		}
	}
	r.do(ada, map[string]any{"t": "ground_drop", "ref": "d1", "item": map[string]any{"c": "musicblock_d_green_01", "n": 1}, "x": 920, "y": 600, "ox": 750})
	r.settle()
	if len(r.site.drops) != 1 {
		t.Fatalf("the site is asked once: %v", r.site.drops)
	}
	c := r.site.drops[0]
	if c.ID != 7 || c.Street != "HOUSE-7" || c.X != 170 || c.Y != 600 {
		t.Fatalf("the site hears the house its way, x from the house: %+v", c)
	}
	drain(ada)
	if s := only(t, drain(bo), "ground_added")["stack"].(map[string]any); s["id"] != c.Op || s["x"] != float64(170) {
		t.Fatalf("the visitor sees the owner's drop: %v", s)
	}
	// Ada stands by it: Bo (a key-holder is no owner, takeable.js 33-44) is refused.
	r.do(bo, map[string]any{"t": "ground_pickup", "id": c.Op, "ox": 750})
	if f := only(t, drain(bo), "ground_taken"); f["why"] != "locked" || f["text"] != pickTextLocked {
		t.Fatalf("the owner's guard holds in the house: %v", f)
	}
	// She walks across the room: the floor stack is anyone's (takeable.js 41-42).
	r.move(ada, 1400, 600)
	r.do(bo, map[string]any{"t": "ground_pickup", "id": c.Op, "ox": 750})
	r.settle()
	if len(r.site.takes) != 1 || r.site.takes[0] != c.Op+":9:pickup" {
		t.Fatalf("the visitor took it: %v", r.site.takes)
	}

	// A Tower floor: its own x (an origin is ignored), its own name at the site.
	r.at(ada, "TOWER_7_2", 500, 600)
	r.at(bo, "TOWER_7_2", 1500, 600)
	drain(ada)
	drain(bo)
	r.do(bo, map[string]any{"t": "ground_drop", "item": map[string]any{"c": "apple", "n": 2}, "x": 1510, "y": 600, "ox": 900})
	r.settle()
	if c := r.site.drops[1]; c.ID != 9 || c.Street != "TOWER-7-2" || c.X != 1510 {
		t.Fatalf("the site hears the Tower floor its way: %+v", c)
	}
	if s := pick(t, drain(ada), "ground_added")["stack"].(map[string]any); s["x"] != float64(1510) {
		t.Fatalf("the owner sees the visitor's drop on her floor: %v", s)
	}
}

// R5 (G1313): an upper floor of the house is the house: a drop there is everyone's on that floor
// (the site hears HOUSE-<owner>-<floor>, x the floor's own), and joining it lists its stacks.
func TestAnUpperHouseFloorsDropsAreShared(t *testing.T) {
	r := newDropRig(t)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.at(ada, "HOUSE_7_1", 500, 600)
	r.at(bo, "HOUSE_7_1", 1500, 600)
	for _, cl := range []*Client{ada, bo} {
		if st := pick(t, drain(cl), "ground_state"); st["street"] != "HOUSE_7_1" {
			t.Fatalf("the floor's stacks are listed: %v", st)
		}
	}
	r.do(bo, map[string]any{"t": "ground_drop", "item": map[string]any{"c": "apple", "n": 2}, "x": 1510, "y": 600, "ox": 900})
	r.settle()
	if len(r.site.drops) != 1 {
		t.Fatalf("the site is asked: %v", r.site.drops)
	}
	c := r.site.drops[0]
	if c.ID != 9 || c.Street != "HOUSE-7-1" || c.X != 1510 {
		t.Fatalf("the site hears the second floor its way, x its own: %+v", c)
	}
	if s := pick(t, drain(ada), "ground_added")["stack"].(map[string]any); s["id"] != c.Op || s["x"] != float64(1510) {
		t.Fatalf("the owner sees the visitor's drop on her second floor: %v", s)
	}
	drain(bo)
	r.move(bo, 3000, 600)
	r.move(ada, 1400, 600)
	r.do(ada, map[string]any{"t": "ground_pickup", "id": c.Op})
	r.settle()
	if len(r.site.takes) != 1 || r.site.takes[0] != c.Op+":7:pickup" {
		t.Fatalf("the owner picks up the visitor's drop: %v", r.site.takes)
	}
}

// The site's names come back as the places players join, and nothing else is a home.
func TestHomePlacesAsTheSiteKeepsThem(t *testing.T) {
	for street, site := range map[string]string{"HOME_7": "HOME-7", "HOUSE_7": "HOUSE-7", "HOUSE_7_1": "HOUSE-7-1", "HOUSE_12_2": "HOUSE-12-2", "TOWER_7_0": "TOWER-7-0", "TOWER_12_8": "TOWER-12-8", dropStreet: dropStreet} {
		if got := dropSiteStreet(street); got != site {
			t.Fatalf("%s goes to the site as %s, not %s", street, got, site)
		}
		if back := dropStreetFromSite(site); back != street {
			t.Fatalf("%s comes back as %s, not %s", site, back, street)
		}
		if !dropShared(street) {
			t.Fatalf("%s is shared", street)
		}
	}
	for _, s := range []string{"HOUSE_07", "HOUSE_", "HOUSE_7_0", "HOUSE_7_3", "TOWER_7", "TOWER_7_10", "TOWER_0_1", "PARTY_7", "RACE_7", "HOME_7_x"} {
		if dropShared(s) || dropHomeOwner(s) != 0 {
			t.Fatalf("%s is no home place", s)
		}
	}
	for _, s := range []string{"HOUSE-07", "HOUSE-7-3", "HOUSE-7-0", "TOWER-7-10", "TOWER-7", "PARTY-7"} {
		if dropStreetFromSite(s) != s {
			t.Fatalf("%s is left as the site names it", s)
		}
	}
	if dropOrigin("TOWER_7_1", ptrFloat(640)) != 0 || dropOrigin("HOUSE_7", ptrFloat(640)) != 640 || dropOrigin("HOUSE_7_1", ptrFloat(640)) != 0 {
		t.Fatal("the house keeps x from its left end, an upper floor and a Tower floor their own")
	}
}

// The owner's own stacks in the house stay past dropKeep; a visitor's go home; old rows load.
func TestTheOwnersHouseStacksStayAndAVisitorsGoHome(t *testing.T) {
	r := newDropRig(t)
	r.m.loaded = false
	r.site.ground = []dropRow{
		{ID: "drop-00000000000000aa", By: 7, Name: "Ada", Street: "HOUSE-7", X: 10, Y: 600, C: "apple", N: 3, At: r.now.Unix()},
		{ID: "drop-00000000000000bb", By: 9, Name: "Bo", Street: "HOUSE-7", X: 40, Y: 600, C: "apple", N: 2, At: r.now.Unix()},
		{ID: "drop-00000000000000cc", By: 7, Name: "Ada", Street: "TOWER-7-0", X: 500, Y: 600, C: "apple", N: 1, At: r.now.Unix()},
	}
	r.m.load()
	r.settle()
	ada := r.connect(7, "Ada")
	r.at(ada, "HOUSE_7", 900, 600)
	if st := pick(t, drain(ada), "ground_state"); len(st["stacks"].([]any)) != 2 {
		t.Fatalf("both house stacks are back: %v", st)
	}
	r.now = r.now.Add(dropKeep)
	r.fire(dropSweepEvery)
	r.settle()
	if len(r.site.takes) != 1 || r.site.takes[0] != "drop-00000000000000bb:9:return" {
		t.Fatalf("only the visitor's stack went home: %v", r.site.takes)
	}
	if r.m.stacks["drop-00000000000000aa"] == nil || r.m.stacks["drop-00000000000000cc"] == nil {
		t.Fatal("the owner's stay in the house and on the Tower floor")
	}
}

func ptrFloat(v float64) *float64 { return &v }

// G1224 (Austin 2026-11-24, "no limit on house and Tower floors, as Glitch"): a house or a Tower
// floor never fills; a street and a home street keep dropStreetMax.
func TestAHouseAndATowerFloorNeverFill(t *testing.T) {
	for street, want := range map[string]bool{"HOUSE_7": true, "TOWER_7_2": true, "HOME_7": false, "LA5PPFP86NF2FOS": false, "HOUSE_07": false} {
		if got := dropIndoors(street); got != want {
			t.Fatalf("%s indoors: %v", street, got)
		}
	}
	r := newDropRig(t)
	ada := r.connect(7, "Ada")
	r.at(ada, "HOUSE_7", 900, 600)
	r.settle()
	drain(ada)
	for i := 0; i < dropStreetMax+5; i++ {
		r.do(ada, map[string]any{"t": "ground_drop", "item": map[string]any{"c": "apple", "n": 1}, "ox": 750})
		r.settle()
		for _, f := range drain(ada) {
			if f["t"] == "ground_dropped" && f["status"] != "settled" {
				t.Fatalf("drop %d in a house: %v", i+1, f)
			}
		}
	}
	if n := len(r.site.drops); n != dropStreetMax+5 || r.m.dropFull("HOUSE_7") {
		t.Fatalf("the house took %d drops", n)
	}
}

// G1224: a save's old floor drops are moved to the shared floor on the owner's load, after this server
// loaded the ground: joining the house asks the site for its stacks (once a minute) and shows the new ones.
func TestJoiningAHouseFindsStacksTheSiteMovedThere(t *testing.T) {
	r := newDropRig(t)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.at(bo, "HOUSE_7", 1500, 600)
	r.settle()
	drain(bo)
	r.site.ground = []dropRow{
		{ID: "drop-00000000000000a1", Street: "HOUSE-7", C: "apple", N: 5, X: 300, Y: 620, By: 7, Name: "Ada", At: 1_690_000_000},
		{ID: "drop-00000000000000a2", Street: "HOUSE-8", C: "apple", N: 1, X: 1, Y: 1, By: 8, Name: "Cy", At: 1_690_000_000},
	}
	r.now = r.now.Add(2 * time.Minute)
	r.at(ada, "HOUSE_7", 900, 600)
	r.settle()
	if len(r.site.asked) != 2 || r.site.asked[1] != "HOUSE-7" {
		t.Fatalf("the site is asked for the house: %v", r.site.asked)
	}
	got := 0
	for _, f := range drain(bo) {
		if f["t"] == "ground_added" && f["stack"].(map[string]any)["id"] == "drop-00000000000000a1" {
			got++
		}
	}
	if got != 1 || r.m.stacks["drop-00000000000000a2"] != nil {
		t.Fatalf("the house's moved stack is shown once, and only the house's: %d", got)
	}
	// Again within the minute: not asked; after it, asked, and nothing is shown twice.
	r.at(bo, "HOUSE_7", 1400, 600)
	r.settle()
	if len(r.site.asked) != 2 {
		t.Fatalf("asked again within the minute: %v", r.site.asked)
	}
	r.now = r.now.Add(2 * time.Minute)
	drain(bo)
	r.at(bo, "HOUSE_7", 1300, 600)
	r.settle()
	for _, f := range drain(bo) {
		if f["t"] == "ground_added" {
			t.Fatalf("shown twice: %v", f)
		}
	}
}

// G1224 live check: the owner who loads (and so moves their old floor drops) within a minute of being in the
// house still sees them at once: the owner's own join always asks the site.
func TestTheOwnersJoinAlwaysAsksForMovedStacks(t *testing.T) {
	r := newDropRig(t)
	ada := r.connect(7, "Ada")
	r.at(ada, "HOUSE_7", 900, 600)
	r.settle()
	drain(ada)
	r.site.ground = []dropRow{{ID: "drop-00000000000000b1", Street: "HOUSE-7", C: "apple", N: 3, X: 300, Y: 620, By: 7, Name: "Ada", At: 1_690_000_000}}
	r.now = r.now.Add(20 * time.Second)
	r.at(ada, "HOUSE_7", 950, 600)
	r.settle()
	if len(r.site.asked) != 2 {
		t.Fatalf("the owner's join within the minute asks again: %v", r.site.asked)
	}
	if f := pick(t, drain(ada), "ground_added"); f["stack"].(map[string]any)["id"] != "drop-00000000000000b1" {
		t.Fatalf("the moved stack shows at once: %v", f)
	}
	bo := r.connect(9, "Bo")
	r.at(bo, "HOUSE_7", 1500, 600)
	r.settle()
	if len(r.site.asked) != 2 {
		t.Fatalf("a visitor within the minute does not ask again: %v", r.site.asked)
	}
}

// #1136 (Austin 2026-12-10: "Make attic stacks owner-only, like furniture") + R78:
// a shared stack in a house's attic (HOUSE_<owner> or HOUSE_<owner>_<floor>, house-relative x >= 0,
// y in [0, 188)) is refused to visitors ("locked"), allowed to the owner, and every other street id
// and non-attic coordinate (room floor, furniture, ceiling float, back yard, roof, home street,
// Tower floors, public streets) keeps normal pickup.
func TestAtticStacksAreOwnerOnly(t *testing.T) {
	r := newDropRig(t)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	ox := 750.0
	add := func(id, street string, x, y float64) {
		r.m.addRow(dropRow{ID: id, Street: street, C: "apple", N: 3, X: x, Y: y, By: 7, Name: "Ada", At: r.now.Unix()})
	}

	// Ground floor attic (y 153, inside house x >= 0): visitor refused, owner allowed.
	add("drop-000000000000aa01", "HOUSE_7", 300, 153)
	r.at(bo, "HOUSE_7", ox+300, 220)
	drain(bo)
	r.do(bo, map[string]any{"t": "ground_pickup", "id": "drop-000000000000aa01", "ox": ox})
	r.settle()
	got := pick(t, drain(bo), "ground_taken")
	if got["status"] != "refused" || got["why"] != "locked" || got["text"] != pickTextLocked {
		t.Fatalf("visitor attic pickup: got %v", got)
	}
	if len(r.site.takes) != 0 {
		t.Fatalf("refused attic pickup must not touch site ledger: %v", r.site.takes)
	}

	// Owner can pick up from their own attic (even from afar).
	r.at(ada, "HOUSE_7", ox+300, 620)
	drain(ada)
	r.do(ada, map[string]any{"t": "ground_pickup", "id": "drop-000000000000aa01", "ox": ox})
	r.settle()
	if got := pick(t, drain(ada), "ground_taken"); got["status"] != "settled" {
		t.Fatalf("owner attic pickup: got %v", got)
	}

	// Upper floor attic (HOUSE_7_1, HOUSE_7_2): visitor refused, owner allowed.
	for i, st := range []string{"HOUSE_7_1", "HOUSE_7_2"} {
		id := fmt.Sprintf("drop-000000000000aa1%d", i)
		add(id, st, 300, 153)
		r.at(bo, st, 300, 220)
		drain(bo)
		r.do(bo, map[string]any{"t": "ground_pickup", "id": id})
		r.settle()
		if got := pick(t, drain(bo), "ground_taken"); got["status"] != "refused" || got["why"] != "locked" {
			t.Fatalf("visitor attic pickup on %s: got %v", st, got)
		}
		r.at(ada, st, 300, 620)
		drain(ada)
		r.do(ada, map[string]any{"t": "ground_pickup", "id": id})
		r.settle()
		if got := pick(t, drain(ada), "ground_taken"); got["status"] != "settled" {
			t.Fatalf("owner attic pickup on %s: got %v", st, got)
		}
	}

	// R78: every non-attic coordinate and every other street id the game produces stays pickable by visitors
	// (Ada is away so her 100 px dropper guard does not apply).
	r.at(ada, dropStreet, 900, 620)
	drain(ada)
	cases := []struct {
		label  string
		street string
		sx, sy float64 // stack coords (house-relative for HOME_7 / HOUSE_7)
		ox     float64
		bx, by float64 // visitor world coords
	}{
		{"house room floor", "HOUSE_7", 300, 620, ox, ox + 300, 620},
		{"house furniture/ceiling height", "HOUSE_7", 300, 207, ox, ox + 300, 320},
		{"house ceiling float", "HOUSE_7", 300, 197, ox, ox + 300, 320},
		{"house back yard ground", "HOUSE_7", -200, 680, ox, ox - 200, 680},
		{"house back yard air at attic y", "HOUSE_7", -200, 153, ox, ox - 200, 250},
		{"house plain roof", "HOUSE_7", 300, -16, ox, ox + 300, -16},
		{"house roof top", "HOUSE_7", 300, -66, ox, ox + 300, -66},
		{"upper floor room", "HOUSE_7_1", 300, 620, 0, 300, 620},
		{"top floor room", "HOUSE_7_2", 300, 620, 0, 300, 620},
		{"home street at attic y", "HOME_7", 300, 153, ox, ox + 300, 200},
		{"home street ground", "HOME_7", 300, 620, ox, ox + 300, 620},
		{"tower ground at attic y", "TOWER_7_0", 300, 153, 0, 300, 200},
		{"tower top floor at attic y", "TOWER_7_9", 300, 153, 0, 300, 200},
		{"public street at attic y", dropStreet, 300, 153, 0, 300, 200},
	}
	for i, tc := range cases {
		id := fmt.Sprintf("drop-000000000000bb%02d", i)
		add(id, tc.street, tc.sx, tc.sy)
		r.at(bo, tc.street, tc.bx, tc.by)
		drain(bo)
		msg := map[string]any{"t": "ground_pickup", "id": id}
		if tc.ox != 0 {
			msg["ox"] = tc.ox
		}
		r.do(bo, msg)
		r.settle()
		if got := pick(t, drain(bo), "ground_taken"); got["status"] != "settled" {
			t.Fatalf("%s (%s %.0f,%.0f): expected settled, got %v", tc.label, tc.street, tc.sx, tc.sy, got)
		}
	}

	// R78: non-shared street ids (homes RH_HOME_*, apartments, treehouses, halls, instances) never match the attic rule.
	for _, st := range []string{"RH_HOME_EXT", "RH_HOME_INT", "RH_HOME_APT", "RH_HOME_TREE", "APT_7", "TREE_7", "HALL_7", "PARTY_7", "QI_ROOM"} {
		if houseAtticStack(st, 300, 153) {
			t.Fatalf("non-house street %s must not match houseAtticStack", st)
		}
	}
}

// I357 (Austin Option B): Nudgery III (nudgery_3, Steward) mid-air item placement in owned homes
// only, with strict anti-abuse guardrails: owned home scope, explicit opt-in, 40-stack cap per
// room/street, room/attic/reach bounds, site skill refusal, and persistence across reload.
func TestNudgeryFloatDropOwnHomeAllowedAndNonHomeRefused(t *testing.T) {
	// Own home street, house floors, and tower floor accept explicit float: true.
	for _, tc := range []struct {
		street string
		ox     float64
		px, py float64
		dx, dy float64
	}{
		{"HOME_7", 640, 1000, 720, 1000, 620},
		{"HOUSE_7", 640, 1000, 500, 1000, 440},
		{"HOUSE_7_1", 0, 500, 500, 500, 430},
		{"HOUSE_7_2", 0, 500, 500, 500, 430},
		{"TOWER_7_0", 0, 500, 500, 500, 430},
	} {
		r := newDropRig(t)
		ada := r.connect(7, "Ada")
		r.at(ada, tc.street, tc.px, tc.py)
		drain(ada)
		msg := map[string]any{"t": "ground_drop", "ref": "f1", "item": map[string]any{"c": "apple", "n": 1}, "x": tc.dx, "y": tc.dy, "float": true}
		if tc.ox != 0 {
			msg["ox"] = tc.ox
		}
		r.do(ada, msg)
		r.settle()
		got := pick(t, drain(ada), "ground_dropped")
		if got["status"] != "settled" {
			t.Fatalf("%s: expected settled, got %v", tc.street, got)
		}
		stack, ok := got["stack"].(map[string]any)
		if !ok || stack["float"] != true || stack["y"] != tc.dy {
			t.Fatalf("%s: expected float:true at y=%.0f, got %v", tc.street, tc.dy, got["stack"])
		}
		if len(r.site.drops) != 1 || !r.site.drops[0].Float || r.site.drops[0].Y != int(tc.dy) {
			t.Fatalf("%s: expected site dropCall with Float:true y=%.0f, got %+v", tc.street, tc.dy, r.site.drops)
		}
	}

	// Public streets, other players' homes, group halls, and quest/party rooms strictly refuse float: true.
	for _, street := range []string{
		dropStreet,
		"HOME_9",
		"HOUSE_9",
		"HOUSE_9_1",
		"TOWER_9_0",
		"APT_9",
		"TREE_9",
		"HALL_7",
		"HALLCLUB_5",
		"HALLLIB_5",
		"PARTY_AB12",
		"QI_ROOM",
	} {
		r := newDropRig(t)
		ada := r.connect(7, "Ada")
		r.at(ada, street, 500, 500)
		drain(ada)
		r.do(ada, map[string]any{"t": "ground_drop", "ref": "fbad", "item": map[string]any{"c": "apple", "n": 1}, "x": 500, "y": 440, "float": true})
		r.settle()
		got := pick(t, drain(ada), "ground_dropped")
		if got["status"] != "refused" || got["why"] != "float_place" || got["text"] != dropTextFloatPlace {
			t.Fatalf("%s: expected float_place refusal, got %v", street, got)
		}
		if len(r.site.drops) != 0 {
			t.Fatalf("%s: refused float drop must not call site ledger", street)
		}
	}

	// The owner's own apartment, treehouse and model home too, whichever room: shared floors since 2026-12-26
	// (drops_rooms_test.go), so a stack set in mid-air there goes to the site as in the house.
	for _, street := range []string{"APT_7", "TREE_7", "APT_7_1", "MODEL_7_2"} {
		if dropFloatHomeOwner(street) != 7 {
			t.Fatalf("%s: expected dropFloatHomeOwner=7, got %d", street, dropFloatHomeOwner(street))
		}
		r := newDropRig(t)
		ada := r.connect(7, "Ada")
		r.at(ada, street, 500, 500)
		drain(ada)
		r.do(ada, map[string]any{"t": "ground_drop", "ref": "fown", "item": map[string]any{"c": "apple", "n": 1}, "x": 500, "y": 440, "float": true})
		r.settle()
		got := pick(t, drain(ada), "ground_dropped")
		if got["status"] != "settled" || len(r.site.drops) != 1 || !r.site.drops[0].Float {
			t.Fatalf("%s: %v %+v", street, got, r.site.drops)
		}
	}
}

func TestNudgeryFloatDropCapAndBoundsEnforced(t *testing.T) {
	r := newDropRig(t)
	ada := r.connect(7, "Ada")
	ox := 640.0
	r.at(ada, "HOUSE_7", ox+400, 500)
	drain(ada)

	// Physics-exempt (obey_physics false) cubimals do NOT count toward the 40 Nudgery float cap.
	for i := 0; i < 5; i++ {
		r.m.addRow(dropRow{ID: fmt.Sprintf("drop-000000000000cc%02d", i), Street: "HOUSE_7", C: "npc_cubimal_fox", N: 1, X: 300, Y: 350, Float: true, By: 7, Name: "Ada", At: r.now.Unix()})
	}
	// 39 existing floated apples + 1 more = 40 allowed; 41st refused with float_cap.
	for i := 0; i < dropNudgeryFloatMax-1; i++ {
		r.m.addRow(dropRow{ID: fmt.Sprintf("drop-000000000000aa%02d", i), Street: "HOUSE_7", C: "apple", N: 1, X: 300, Y: 350, Float: true, By: 7, Name: "Ada", At: r.now.Unix()})
	}
	// Non-floated apples on the floor do not count toward the float cap either.
	for i := 0; i < 10; i++ {
		r.m.addRow(dropRow{ID: fmt.Sprintf("drop-000000000000bb%02d", i), Street: "HOUSE_7", C: "apple", N: 1, X: 300, Y: 620, Float: false, By: 7, Name: "Ada", At: r.now.Unix()})
	}

	// 40th floated apple succeeds and does NOT merge into existing floated/floor stacks.
	r.do(ada, map[string]any{"t": "ground_drop", "ref": "f40", "item": map[string]any{"c": "apple", "n": 1}, "x": ox + 400, "y": 460, "ox": ox, "float": true})
	r.settle()
	if got := pick(t, drain(ada), "ground_dropped"); got["status"] != "settled" {
		t.Fatalf("40th floated drop should succeed, got %v", got)
	}
	if len(r.site.drops) != 1 || r.site.drops[0].Into != "" {
		t.Fatalf("floated drop must not merge into an existing stack: %+v", r.site.drops)
	}

	// 41st floated apple is refused with float_cap without touching the site ledger.
	r.do(ada, map[string]any{"t": "ground_drop", "ref": "f41", "item": map[string]any{"c": "apple", "n": 1}, "x": ox + 400, "y": 460, "ox": ox, "float": true})
	r.settle()
	if got := pick(t, drain(ada), "ground_dropped"); got["status"] != "refused" || got["why"] != "float_cap" || got["text"] != dropTextFloatCap {
		t.Fatalf("41st floated drop should be refused with float_cap, got %v", got)
	}
	if len(r.site.drops) != 1 {
		t.Fatalf("capped float drop must not hit site ledger, got %d drops", len(r.site.drops))
	}

	// Standard non-float drop still works even when the float cap is full.
	r.do(ada, map[string]any{"t": "ground_drop", "ref": "std1", "item": map[string]any{"c": "apple", "n": 1}, "x": ox + 400, "y": 620, "ox": ox})
	r.settle()
	if got := pick(t, drain(ada), "ground_dropped"); got["status"] != "settled" {
		t.Fatalf("standard drop should succeed even at float cap, got %v", got)
	}

	// Bounds checks on a fresh room: attic band, out-of-reach, missing coords, extreme coords all refused.
	r2 := newDropRig(t)
	ada2 := r2.connect(7, "Ada")
	r2.at(ada2, "HOUSE_7", ox+400, 500)
	drain(ada2)
	for _, bc := range []struct {
		name string
		msg  map[string]any
	}{
		{"too far horizontally (> dropFloatNear)", map[string]any{"t": "ground_drop", "ref": "b1", "item": map[string]any{"c": "apple", "n": 1}, "x": ox + 600, "y": 480, "ox": ox, "float": true}},
		{"too high above feet (> dropFloatNear)", map[string]any{"t": "ground_drop", "ref": "b2", "item": map[string]any{"c": "apple", "n": 1}, "x": ox + 400, "y": 300, "ox": ox, "float": true}},
		{"too far below feet (> dropFloatNear)", map[string]any{"t": "ground_drop", "ref": "b3", "item": map[string]any{"c": "apple", "n": 1}, "x": ox + 400, "y": 700, "ox": ox, "float": true}},
		{"missing coordinates", map[string]any{"t": "ground_drop", "ref": "b4", "item": map[string]any{"c": "apple", "n": 1}, "ox": ox, "float": true}},
		{"extreme x out of bounds", map[string]any{"t": "ground_drop", "ref": "b5", "item": map[string]any{"c": "apple", "n": 1}, "x": 50000.0, "y": 480, "ox": ox, "float": true}},
	} {
		r2.do(ada2, bc.msg)
		r2.settle()
		got := pick(t, drain(ada2), "ground_dropped")
		if got["status"] != "refused" || got["why"] != "float_bounds" {
			t.Fatalf("%s: expected float_bounds refusal, got %v", bc.name, got)
		}
	}
	// Inside the attic band (house-relative x >= 0, y in [0, 188)): refused even when standing at y=160!
	r2.at(ada2, "HOUSE_7", ox+300, 160)
	drain(ada2)
	r2.do(ada2, map[string]any{"t": "ground_drop", "ref": "battic", "item": map[string]any{"c": "apple", "n": 1}, "x": ox + 300, "y": 140, "ox": ox, "float": true})
	r2.settle()
	if got := pick(t, drain(ada2), "ground_dropped"); got["status"] != "refused" || got["why"] != "float_bounds" {
		t.Fatalf("attic float drop should be refused with float_bounds, got %v", got)
	}
	if len(r2.site.drops) != 0 {
		t.Fatalf("refused bounds float drops must not hit site ledger, got %d", len(r2.site.drops))
	}
}

func TestNudgeryFloatDropReloadAndSkillRefusal(t *testing.T) {
	// Persistence across server reload: dropsOnGround returns a floated stack with Float: true and its y.
	r := newDropRig(t)
	r.m.loaded = false
	r.site.ground = []dropRow{
		{ID: "drop-000000000000f001", By: 7, Name: "Ada", Street: "HOUSE-7", X: 320, Y: 380, Float: true, C: "apple", N: 2, At: r.now.Unix()},
		{ID: "drop-000000000000f002", By: 7, Name: "Ada", Street: "HOUSE-7", X: 400, Y: 620, Float: false, C: "apple", N: 1, At: r.now.Unix()},
	}
	r.m.load()
	r.settle()

	ada := r.connect(7, "Ada")
	r.at(ada, "HOUSE_7", 960, 620)
	state := pick(t, drain(ada), "ground_state")
	stacks, _ := state["stacks"].([]any)
	if len(stacks) != 2 {
		t.Fatalf("expected 2 reloaded stacks, got %v", stacks)
	}
	first := stacks[0].(map[string]any)
	second := stacks[1].(map[string]any)
	if first["id"] != "drop-000000000000f001" || first["y"] != 380.0 || first["float"] != true {
		t.Fatalf("reloaded floated stack lost y or float flag: %v", first)
	}
	if second["id"] != "drop-000000000000f002" || second["float"] != nil {
		t.Fatalf("reloaded normal stack should not have float:true: %v", second)
	}

	// Site-authoritative nudgery_3 skill refusal is cleanly forwarded and creates no stack.
	r.site.answer = dropAnswer{Status: "refused", Why: "float_skill", Text: dropTextFloatSkill}
	r.at(ada, "HOUSE_7", 960, 500)
	drain(ada)
	r.do(ada, map[string]any{"t": "ground_drop", "ref": "fskill", "item": map[string]any{"c": "apple", "n": 1}, "x": 960, "y": 460, "ox": 640, "float": true})
	r.settle()
	got := pick(t, drain(ada), "ground_dropped")
	if got["status"] != "refused" || got["why"] != "float_skill" || got["text"] != dropTextFloatSkill {
		t.Fatalf("expected float_skill refusal, got %v", got)
	}
	if r.m.nudgeryFloatCount("HOUSE_7") != 1 {
		t.Fatalf("refused drop must not increase float count, got %d", r.m.nudgeryFloatCount("HOUSE_7"))
	}
}

// #2037 (Austin Option A): Group Hall Rooms (HALLCLUB_<job>) share drops for members and Open House
// visitors, keep tabletop (x, y) coordinates within verb reach, translate HALLCLUB_<job> <-> HALLCLUB-<job>
// for LedgerDrop, and return stacks to droppers when a hall is released via homeGone.
func TestGroupHallRoomSharedDropsAndTabletopPlacement(t *testing.T) {
	if !dropShared("HALLCLUB_692") || dropShared("HALLLIB_692") {
		t.Fatalf("dropShared HALLCLUB_692=%v HALLLIB_692=%v", dropShared("HALLCLUB_692"), dropShared("HALLLIB_692"))
	}
	if got := dropSiteStreet("HALLCLUB_692"); got != "HALLCLUB-692" {
		t.Fatalf("dropSiteStreet: got %q", got)
	}
	if got := dropStreetFromSite("HALLCLUB-692"); got != "HALLCLUB_692" {
		t.Fatalf("dropStreetFromSite: got %q", got)
	}

	r := newDropRig(t)
	ada := r.connect(7, "Ada")
	bo := r.connect(8, "Bo")
	r.at(ada, "HALLCLUB_692", 300, 620)
	r.at(bo, "HALLCLUB_692", 750, 620)
	drain(ada)
	drain(bo)

	// Ada drops food on a Hall Table 400 px away (within 800 px verb reach) at tabletop height y=536.
	r.do(ada, map[string]any{"t": "ground_drop", "ref": "tbl1", "item": map[string]any{"c": "apple", "n": 3}, "x": 700.0, "y": 536.0})
	r.settle()
	got := pick(t, drain(ada), "ground_dropped")
	if got["status"] != "settled" {
		t.Fatalf("HALLCLUB_692 drop refused: %v", got)
	}
	if len(r.site.drops) != 1 || r.site.drops[0].Street != "HALLCLUB-692" || r.site.drops[0].X != 700 || r.site.drops[0].Y != 536 {
		t.Fatalf("site drop call mismatch: %+v", r.site.drops)
	}
	added := pick(t, drain(bo), "ground_added")
	stack, _ := added["stack"].(map[string]any)
	if stack["x"] != 700.0 || stack["y"] != 536.0 || stack["c"] != "apple" {
		t.Fatalf("Bo saw wrong tabletop stack: %v", added)
	}

	// Bo (not Ada, and Ada is >100 px away) picks up from the table live.
	id, _ := stack["id"].(string)
	r.do(bo, map[string]any{"t": "ground_pickup", "id": id, "n": 1})
	r.settle()
	taken := pick(t, drain(bo), "ground_taken")
	if taken["status"] != "settled" {
		t.Fatalf("Bo pickup from Hall Table refused: %v", taken)
	}

	// Releasing the hall returns the remaining stack on HALLCLUB_692 back to Ada.
	r.m.homeGone("HALLCLUB_692")
	r.settle()
	back := pick(t, drain(ada), "ground_back")
	if back["id"] != id {
		t.Fatalf("expected ground_back for %s on hall release, got %v", id, back)
	}
}

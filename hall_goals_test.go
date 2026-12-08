package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"
)

// Group hall goals (hall_goals.go): the Giant's Request and the mystery seed.

const (
	hgJob   = "692"
	hgHall  = "GA51318ODPB2UF7"
	hgLot   = "GLI32N0F1UD114O"
	hgGroup = int64(12)
	hgAda   = int64(1)
	hgBo    = int64(2)
	hgCy    = int64(3) // not a member
)

type fakeHallSpender struct {
	mu       sync.Mutex
	spends   []string
	refunds  []string
	status   string
	gaveLast tradeGoods
}

func (f *fakeHallSpender) spend(op string, id int64, gave tradeGoods, why string) ledgerAnswer {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.spends = append(f.spends, op+"|"+why)
	f.gaveLast = gave
	return ledgerAnswer{Status: f.status}
}

func (f *fakeHallSpender) refundSpend(op string, id int64) ledgerAnswer {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refunds = append(f.refunds, op)
	return ledgerAnswer{Status: "void"}
}

type hallGoalsRig struct {
	t      *testing.T
	hub    *Hub
	g      *hallGoals
	p      *projects
	ch     *channels
	lists  map[int64]map[int64]bool
	now    time.Time
	timers []*rigTimer
	spend  *fakeHallSpender
	puts   []string
	items  map[int64][]tradeItem
}

func hallGoalsOnFor(t testing.TB) {
	t.Helper()
	was := hallGoalsOn
	hallGoalsOn = true
	t.Cleanup(func() { hallGoalsOn = was })
}

func newHallGoalsRig(t *testing.T, path string) *hallGoalsRig {
	hallFeaturesFor(t)
	r := &hallGoalsRig{t: t, now: time.Unix(1_700_000_000, 0), spend: &fakeHallSpender{status: "settled"}, items: map[int64][]tradeItem{},
		lists: map[int64]map[int64]bool{hgAda: {hgGroup: true}, hgBo: {hgGroup: true}}}
	savedFile := hallGoalsFileForTest
	hallGoalsFileForTest = path
	defer func() { hallGoalsFileForTest = savedFile }()
	saved := modules
	modules = []moduleFactory{
		func(h *Hub) Module {
			var table projTable
			if err := json.Unmarshal(projectsJSON, &table); err != nil {
				t.Fatal(err)
			}
			r.p = newProjectsWith(h, table, "")
			r.p.spawn = func(fn func()) { fn() }
			return r.p
		},
		func(h *Hub) Module { r.ch = newChannels(h).(*channels); return r.ch },
		func(h *Hub) Module {
			r.g = newHallGoals(h).(*hallGoals)
			r.g.spender = r.spend
			r.g.spawn = func(fn func()) { fn() }
			return r.g
		},
	}
	r.hub = NewHub(func() time.Time { return r.now })
	modules = saved
	r.hub.afterFunc = func(d time.Duration, fn func()) func() bool {
		tm := &rigTimer{d: d, fn: fn}
		r.timers = append(r.timers, tm)
		return func() bool { was := !tm.stopped; tm.stopped = true; return was }
	}
	r.hub.mu.Lock()
	r.hub.provided["channels.inGroup"] = func(id, group int64) bool { return r.lists[id][group] }
	r.hub.provided["credits.put"] = func(id string, user int64, why string, got tradeGoods) bool {
		r.puts = append(r.puts, id+"|"+why)
		r.items[user] = append(r.items[user], got.Items...)
		return true
	}
	r.p.st.Jobs[hgJob] = &projRow{Hall: &projHall{Owned: true, Group: hallGroup{ID: hgGroup, Name: "Ada Pals"}}}
	r.hub.mu.Unlock()
	return r
}

// settle runs the answers waiting (h.After(0)) and the timers now due.
func (r *hallGoalsRig) settle() {
	for i := 0; i < 10; i++ {
		fired := false
		for _, tm := range append([]*rigTimer{}, r.timers...) {
			if tm.d == 0 && !tm.stopped {
				tm.stopped = true
				tm.fn()
				fired = true
			}
		}
		if !fired {
			return
		}
	}
}

func (r *hallGoalsRig) do(cl *Client, msg map[string]any) {
	b, _ := json.Marshal(msg)
	r.hub.Handle(cl, b)
}

func (r *hallGoalsRig) at(id int64, name, street string) *Client {
	cl := r.hub.Connect(Claims{Sub: id, Name: name})
	r.do(cl, map[string]any{"t": "join", "street": street})
	drain(cl)
	return cl
}

func (r *hallGoalsRig) history(room string) []chanLine {
	r.hub.mu.Lock()
	defer r.hub.mu.Unlock()
	if rm := r.ch.rooms[room]; rm != nil {
		return append([]chanLine{}, rm.history...)
	}
	return nil
}

func (r *hallGoalsRig) goals(cl *Client) map[string]any {
	r.do(cl, map[string]any{"t": "hall_goals_sync", "group": hgGroup})
	r.settle()
	got := kinds(drain(cl), "hall_goals")
	if len(got) == 0 {
		r.t.Fatalf("no hall_goals for %s", cl.Name())
	}
	return got[len(got)-1]
}

// setReq makes the week's request one from the table (the pick is by the week; tests choose).
func (r *hallGoalsRig) setReq(id string, target int64) {
	r.hub.mu.Lock()
	defer r.hub.mu.Unlock()
	g := r.g.groups[hgGroup]
	wk, _, _ := r.g.week(r.now.UnixMilli())
	g.Req = &hallReq{Week: wk, ID: id, Giant: r.g.byID[id].Giant, Target: target, By: map[string]*hallHelper{}}
}

func said(msgs []map[string]any) []map[string]any { return kinds(msgs, "hall_goal_said") }

func TestHallGoalsOnByDefaultAndOff(t *testing.T) {
	hallFeaturesFor(t)
	if !hallGoalsOn && os.Getenv("GRODDLE_HALL_GOALS") != "0" {
		t.Fatal("the hall goals are on unless GRODDLE_HALL_GOALS=0")
	}
	was := hallGoalsOn
	hallGoalsOn = false
	t.Cleanup(func() { hallGoalsOn = was })
	r := newHallGoalsRig(t, "")
	ada := r.at(hgAda, "Ada", hgHall)
	if got := r.goals(ada); got["on"] != false {
		t.Fatalf("off: %v", got)
	}
	if code, _ := hallGoalsService(r.hub, []byte(`{"group":12}`)); code != http.StatusNotFound {
		t.Fatalf("the site's call while off: %d", code)
	}
}

func TestHallGoalsWeekAndPickMatchTheGame(t *testing.T) {
	r := newHallGoalsRig(t, "")
	// public/js/hall-goals.js gameWeek and pickRequest for the same inputs (node, 2026-12-08).
	for _, c := range []struct{ at, n, start, end int64 }{
		{1_700_000_000_000, 3992, 1699938000000, 1700053200000},
		{1_765_000_000_000, 4555, 1764997200000, 1765112400000},
		{1242982805000, 38, 1242939600000, 1243069200000}, // the year's turn: a nine-day week
	} {
		n, start, end := r.g.week(c.at)
		if n != c.n || start != c.start || end != c.end {
			t.Fatalf("week(%d) = %d %d %d, want %d %d %d", c.at, n, start, end, c.n, c.start, c.end)
		}
	}
	if a, b := hallGoalHash("giant:12:5"), hallGoalHash("req:12:5"); a != 3268307486 || b != 1103335437 {
		t.Fatalf("hash: %d %d", a, b)
	}
	for _, c := range []struct {
		group, week       int64
		chosen, giant, id string
	}{{12, 5, "", "humbaba", "humbaba_meat"}, {12, 6, "", "grendaline", "grendaline_water"}, {7, 100, "", "friendly", "friendly_beer"}, {12, 5, "zille", "zille", "zille_dig"}} {
		d, giant := r.g.pick(c.group, c.week, c.chosen)
		if giant != c.giant || d.ID != c.id {
			t.Fatalf("pick(%d, %d, %q) = %s %s", c.group, c.week, c.chosen, giant, d.ID)
		}
	}
	if len(r.g.t.Pool) < 15 || len(r.g.t.Pool) > 20 {
		t.Fatalf("the pool holds %d requests", len(r.g.t.Pool))
	}
	for _, d := range r.g.t.Pool {
		if (d.Act == "") == (d.Give == "") || d.Per <= 0 || len(d.Items) == 0 {
			t.Fatalf("request %s: one act or give, a share, items", d.ID)
		}
	}
}

func TestHallGoalsTwoMembersFulfilAnActRequestAndBothAreRewarded(t *testing.T) {
	hallGoalsOnFor(t)
	r := newHallGoalsRig(t, "")
	ada := r.at(hgAda, "Ada", hgHall)
	bo := r.at(hgBo, "Bo", hgLot)
	cy := r.at(hgCy, "Cy", hgLot)
	st := r.goals(ada)
	if st["on"] != true || st["job"] != hgJob || st["req"] == nil {
		t.Fatalf("Ada's goals: %v", st)
	}
	r.goals(bo)
	r.setReq("zille_mine", 10)
	// A non-member is refused.
	r.do(cy, map[string]any{"t": "hall_req_add", "group": hgGroup, "act": "mine", "n": 1})
	if s := said(drain(cy)); len(s) != 1 || s[0]["why"] != "member" {
		t.Fatalf("Cy: %v", s)
	}
	// The wrong act counts nothing.
	r.do(ada, map[string]any{"t": "hall_req_add", "group": hgGroup, "act": "harvest", "n": 1})
	if s := said(drain(ada)); len(s) != 1 || s[0]["why"] != "not_that" {
		t.Fatalf("wrong act: %v", s)
	}
	r.do(ada, map[string]any{"t": "hall_req_add", "group": hgGroup, "act": "mine", "n": 6})
	msgs := drain(ada)
	if s := said(msgs); len(s) != 1 || s[0]["ok"] != true || s[0]["n"].(float64) != 6 {
		t.Fatalf("Ada mines: %v", s)
	}
	// Bo, who watches too, hears the progress.
	if got := kinds(drain(bo), "hall_goals"); len(got) != 1 || got[0]["req"].(map[string]any)["total"].(float64) != 6 {
		t.Fatalf("Bo hears: %v", got)
	}
	r.do(bo, map[string]any{"t": "hall_req_add", "group": hgGroup, "act": "mine", "n": 4})
	bm, am := drain(bo), drain(ada)
	for name, m := range map[string][]map[string]any{"Ada": am, "Bo": bm} {
		rw := kinds(m, "hall_goal_reward")
		if len(rw) != 1 || rw[0]["kind"] != "request" || rw[0]["giant"] != "zille" || rw[0]["favor"].(float64) != 25 || rw[0]["mood"].(float64) != 30 {
			t.Fatalf("%s's reward: %v", name, rw)
		}
	}
	if len(r.puts) != 2 || len(r.items[hgAda]) != 1 || r.items[hgAda][0].C != "grade_aa_earth_block" || len(r.items[hgBo]) != 1 {
		t.Fatalf("items by mail: %v %v", r.puts, r.items)
	}
	st = r.goals(ada)
	req := st["req"].(map[string]any)
	if st["fulfilled"].(float64) != 1 || req["done"].(float64) <= 0 || len(req["by"].([]any)) != 2 {
		t.Fatalf("fulfilled: %v", st)
	}
	if h := r.history("group:12"); len(h) == 0 || h[len(h)-1].Text != "This week's Giant's Request is fulfilled. Thank you, everyone who helped!" {
		t.Fatalf("group chat: %+v", h)
	}
	// Done: nothing more counts; the reward comes again on a sync until acked.
	r.do(ada, map[string]any{"t": "hall_req_add", "group": hgGroup, "act": "mine", "n": 1})
	if s := said(drain(ada)); len(s) != 1 || s[0]["why"] != "done" {
		t.Fatalf("after: %v", s)
	}
	r.do(ada, map[string]any{"t": "hall_goals_sync", "group": hgGroup})
	rw := kinds(drain(ada), "hall_goal_reward")
	if len(rw) != 1 {
		t.Fatalf("owed again: %v", rw)
	}
	r.do(ada, map[string]any{"t": "hall_goal_ack", "id": rw[0]["id"]})
	r.do(ada, map[string]any{"t": "hall_goals_sync", "group": hgGroup})
	if rw := kinds(drain(ada), "hall_goal_reward"); len(rw) != 0 {
		t.Fatalf("acked, still owed: %v", rw)
	}
	// The next week brings a new request; the count stays.
	r.now = r.now.Add(40 * time.Hour)
	st = r.goals(ada)
	if st["fulfilled"].(float64) != 1 || st["req"].(map[string]any)["done"].(float64) != 0 {
		t.Fatalf("next week: %v", st)
	}
}

func TestHallGoalsPaceAndGiveThroughTheLedger(t *testing.T) {
	hallGoalsOnFor(t)
	r := newHallGoalsRig(t, "")
	ada := r.at(hgAda, "Ada", hgHall)
	r.goals(ada)
	r.setReq("zille_mine", 1000)
	total := 0.0
	for i := 0; i < 5; i++ {
		r.do(ada, map[string]any{"t": "hall_req_add", "group": hgGroup, "act": "mine", "n": 50})
		for _, s := range said(drain(ada)) {
			total += s["n"].(float64)
		}
	}
	if total != 60 {
		t.Fatalf("paced: %v counted, want the burst 60", total)
	}
	r.now = r.now.Add(5 * time.Minute)
	r.do(ada, map[string]any{"t": "hall_req_add", "group": hgGroup, "act": "mine", "n": 50})
	if s := said(drain(ada)); s[0]["n"].(float64) != 30 {
		t.Fatalf("five minutes later: %v", s)
	}

	r.setReq("alph_planks", 20)
	op := "hreq-00000000000000a1"
	r.do(ada, map[string]any{"t": "hall_req_give", "group": hgGroup, "op": op, "class": "plank", "n": 8})
	r.settle()
	if s := said(drain(ada)); len(s) != 1 || s[0]["ok"] != true || r.spend.spends[0] != op+"|hall_request" || r.spend.gaveLast.Items[0].N != 8 {
		t.Fatalf("give: %v %v", s, r.spend.spends)
	}
	// The same spend id never counts twice; a wrong class is refused before the ledger.
	r.do(ada, map[string]any{"t": "hall_req_give", "group": hgGroup, "op": op, "class": "plank", "n": 8})
	r.do(ada, map[string]any{"t": "hall_req_give", "group": hgGroup, "op": "hreq-00000000000000a2", "class": "cherry", "n": 8})
	r.settle()
	if s := said(drain(ada)); len(s) != 2 || s[0]["why"] != "already" || s[1]["why"] != "not_that" || len(r.spend.spends) != 1 {
		t.Fatalf("again, wrong: %v", s)
	}
	// The ledger refuses (not that many): nothing counts. No answer: it is given back.
	r.spend.status = "refused"
	r.do(ada, map[string]any{"t": "hall_req_give", "group": hgGroup, "op": "hreq-00000000000000a3", "class": "plank", "n": 5})
	r.settle()
	r.spend.status = ""
	r.do(ada, map[string]any{"t": "hall_req_give", "group": hgGroup, "op": "hreq-00000000000000a4", "class": "plank", "n": 5})
	r.settle()
	s := said(drain(ada))
	if len(s) != 2 || s[0]["why"] != "short" || s[1]["why"] != "later" || len(r.spend.refunds) != 1 || r.spend.refunds[0] != "hreq-00000000000000a4" {
		t.Fatalf("refused, no answer: %v %v", s, r.spend.refunds)
	}
	if st := r.goals(ada); st["req"].(map[string]any)["total"].(float64) != 8 {
		t.Fatalf("total: %v", st["req"])
	}
}

func TestHallGoalsMysterySeedGrowsWithTwoMembersAndSharesTheHarvest(t *testing.T) {
	hallGoalsOnFor(t)
	r := newHallGoalsRig(t, "")
	ada := r.at(hgAda, "Ada", hgHall)
	bo := r.at(hgBo, "Bo", hgHall)
	r.goals(ada)
	r.goals(bo) // two active members: each stage needs two of them
	plant := map[string]any{"t": "hall_seed_plant", "group": hgGroup}
	r.do(ada, plant)
	if s := said(drain(ada)); s[0]["why"] != "garden" {
		t.Fatalf("no garden yet: %v", s)
	}
	r.hub.mu.Lock()
	r.p.st.Jobs["hall692-garden"] = &projRow{Done: r.now.UnixMilli()}
	r.hub.mu.Unlock()
	r.do(ada, plant)
	if s := said(drain(ada)); s[0]["ok"] != true {
		t.Fatalf("plant: %v", s)
	}
	drain(bo)
	st := r.goals(ada)
	seed := st["seed"].(map[string]any)
	if seed["stage"].(float64) != 0 || seed["kind"] != nil || st["canPlant"] != false || st["plantedWeek"] != true {
		t.Fatalf("planted (kind a mystery): %v", st)
	}
	tend := func(cl *Client, verb string) map[string]any {
		r.do(cl, map[string]any{"t": "hall_seed_tend", "group": hgGroup, "verb": verb})
		s := said(drain(cl))
		if len(s) != 1 {
			t.Fatalf("tend %s: %v", verb, s)
		}
		return s[0]
	}
	for stage := 0; stage < 4; stage++ {
		tend(ada, "water")
		tend(ada, "fertilize")
		if s := tend(ada, "water"); s["why"] != "tended" {
			t.Fatalf("Ada twice: %v", s)
		}
		tend(ada, "sing")
		// One member did it all: it waits for a second.
		r.now = r.now.Add(21 * time.Hour)
		if st := r.goals(ada); st["seed"].(map[string]any)["stage"].(float64) != float64(stage) {
			t.Fatalf("stage %d grew with one tender: %v", stage, st["seed"])
		}
		if s := tend(bo, "sing"); s["ok"] != true {
			t.Fatalf("Bo sings: %v", s)
		}
		if st := r.goals(ada); st["seed"].(map[string]any)["stage"].(float64) != float64(stage+1) {
			t.Fatalf("stage %d did not grow: %v", stage, st["seed"])
		}
		drain(bo)
	}
	st = r.goals(ada)
	seed = st["seed"].(map[string]any)
	if seed["kind"] == nil || seed["kind"] == "" {
		t.Fatalf("ready: the kind shows: %v", seed)
	}
	if s := tend(ada, "water"); s["why"] != "ready" {
		t.Fatalf("no tending once ready: %v", s)
	}
	// Off the hall street nobody harvests.
	r.do(bo, map[string]any{"t": "join", "street": hgLot})
	drain(bo)
	r.do(bo, map[string]any{"t": "hall_seed_harvest", "group": hgGroup})
	if s := said(drain(bo)); s[0]["why"] != "street" {
		t.Fatalf("away: %v", s)
	}
	r.do(ada, map[string]any{"t": "hall_seed_harvest", "group": hgGroup})
	if s := said(drain(ada)); s[0]["ok"] != true {
		t.Fatalf("harvest: %v", s)
	}
	fruit := r.g.t.Seed.Fruit[seed["kind"].(string)]
	// Ada tended 12 times (60, the most), Bo 4 (20 + 32 = 52).
	if a, b := r.items[hgAda], r.items[hgBo]; len(a) != 1 || a[0].C != fruit || a[0].N != 60 || len(b) != 1 || b[0].N != 52 {
		t.Fatalf("shares: %v %v", a, b)
	}
	// It took longer than a game week (32 hours) to grow, so another can go in now; its kind is told.
	st = r.goals(ada)
	if st["seed"] != nil || st["canPlant"] != true || st["lastSeed"].(map[string]any)["kind"] != seed["kind"] {
		t.Fatalf("harvested: %v", st)
	}
	r.do(ada, map[string]any{"t": "hall_seed_harvest", "group": hgGroup})
	if s := said(drain(ada)); s[0]["why"] != "gone" {
		t.Fatalf("harvested twice: %v", s)
	}
	r.do(ada, plant)
	r.do(ada, map[string]any{"t": "hall_seed_harvest", "group": hgGroup})
	r.do(ada, plant)
	if s := said(drain(ada)); len(s) != 3 || s[0]["ok"] != true || s[1]["why"] != "not_yet" || s[2]["why"] != "growing" {
		t.Fatalf("one at a time: %v", s)
	}
}

func TestHallGoalsKeptAcrossARestartAndTheSitesCall(t *testing.T) {
	hallGoalsOnFor(t)
	path := filepath.Join(t.TempDir(), "goals.json")
	r := newHallGoalsRig(t, path)
	ada := r.at(hgAda, "Ada", hgHall)
	r.goals(ada)
	r.setReq("zille_mine", 10)
	r.do(ada, map[string]any{"t": "hall_req_add", "group": hgGroup, "act": "mine", "n": 3})
	drain(ada)
	r.hub.mu.Lock()
	r.g.saveNow()
	r.hub.mu.Unlock()
	flushStateWrites(path)

	r2 := newHallGoalsRig(t, path)
	r2.now = r.now
	code, out := hallGoalsService(r2.hub, []byte(`{"group":12}`))
	b, _ := json.Marshal(out)
	var got map[string]any
	json.Unmarshal(b, &got)
	req, _ := got["req"].(map[string]any)
	if code != http.StatusOK || got["status"] != "ok" || req == nil || req["total"].(float64) != 3 || req["mine"] != nil {
		t.Fatalf("after a restart, the site's call: %d %s", code, b)
	}
	if by := req["by"].([]any); len(by) != 1 || by[0].(map[string]any)["name"] != "Ada" {
		t.Fatalf("who helped: %v", by)
	}
	if code, _ := hallGoalsService(r2.hub, []byte(`{"group":99}`)); code != http.StatusOK {
		t.Fatalf("a group with no hall: %d", code)
	}
	_ = strconv.Itoa
}

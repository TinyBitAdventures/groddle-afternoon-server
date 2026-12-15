package main

import (
	"encoding/json"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// newCapRig builds a projects test rig using production cap defaults (25% cap, 12h window).
func newCapRig(t *testing.T, path string, led *fakeProjectLedger, now time.Time) *projRig {
	t.Helper()
	r := &projRig{t: t, led: led, now: now}
	saved := modules
	modules = []moduleFactory{func(h *Hub) Module {
		var table projTable
		if err := json.Unmarshal(projectsJSON, &table); err != nil {
			t.Fatal(err)
		}
		r.m = newProjectsWith(h, table, path)
		if led != nil {
			r.m.ledger = led
		}
		r.m.spawn = func(fn func()) { fn() }
		r.m.rng = func() float64 { return 0.01 }
		return r.m
	}}
	r.hub = NewHub(func() time.Time { return r.now })
	modules = saved
	r.hub.afterFunc = func(d time.Duration, fn func()) func() bool {
		tm := &rigTimer{d: d, fn: fn}
		r.timers = append(r.timers, tm)
		return func() bool { was := !tm.stopped; tm.stopped = true; return was }
	}
	return r
}

func TestProjectCapProductionDefaultsAndMath(t *testing.T) {
	start := time.Unix(1_700_000_000, 0)
	r := newCapRig(t, "", newFakeProjectLedger(), start)
	if r.m.capFrac != 0.25 || r.m.capWindow != 12*time.Hour {
		t.Fatalf("production defaults: capFrac=%v capWindow=%v, want 0.25 and 12h", r.m.capFrac, r.m.capWindow)
	}
	streetJob := projJob{Kind: "street"}
	cases := []struct {
		need   int64
		active bool
		want   int64
	}{
		{1, false, 0},
		{2, false, 0},
		{3, false, 0},
		{4, true, 1},
		{5, true, 2},
		{6, true, 2},
		{10, true, 3},
		{12, true, 3},
		{20, true, 5},
		{66, true, 17},
		{400, true, 100},
	}
	for _, tc := range cases {
		cMax, cLeft, _, active := r.m.reqCap("j", streetJob, nil, projReq{ID: "r1", Need: tc.need}, 1, start.UnixMilli())
		if active != tc.active || cMax != tc.want || cLeft != tc.want {
			t.Errorf("need=%d: got active=%v cap=%d left=%d, want active=%v cap=%d", tc.need, active, cMax, cLeft, tc.active, tc.want)
		}
	}
	for _, kind := range []string{"restore", "tower", "hall", "hallup"} {
		if _, _, _, active := r.m.reqCap("j", projJob{Kind: kind}, nil, projReq{ID: "r1", Need: 20}, 1, start.UnixMilli()); active {
			t.Errorf("kind %q should not be capped", kind)
		}
	}
	for _, kind := range []string{"street", "upgrade", "season"} {
		if _, _, _, active := r.m.reqCap("j", projJob{Kind: kind}, nil, projReq{ID: "r1", Need: 20}, 1, start.UnixMilli()); !active {
			t.Errorf("kind %q should be capped", kind)
		}
	}
}

func TestProjectCapEnforcesClampsAndRefusesItemsAndCurrants(t *testing.T) {
	led := newFakeProjectLedger()
	led.items[1] = map[string]int64{"ginger": 30}
	led.currants[1] = 500
	led.items[2] = map[string]int64{"ginger": 30}
	start := time.Unix(1_700_000_000, 0)
	r := newCapRig(t, "", led, start)

	a := r.player(1, "Ada", projBoard)
	b := r.player(2, "Bo", projBoard)

	// Initial project_street snapshot includes cap metadata even before any contributions.
	aMsgs := drain(a)
	street := kinds(aMsgs, "project_street")
	if len(street) != 1 {
		t.Fatalf("expected project_street: %v", aMsgs)
	}
	jobRow := street[0]["jobs"].(map[string]any)[projJobID].(map[string]any)
	capMap := jobRow["cap"].(map[string]any)
	capLeftMap := jobRow["capLeft"].(map[string]any)
	if num(capMap["r133"]) != 3 || num(capLeftMap["r133"]) != 3 || num(capMap["r136"]) != 100 || num(capMap["r138"]) != 2 {
		t.Fatalf("initial cap snapshot: cap=%v capLeft=%v", capMap, capLeftMap)
	}
	// project_featured uses reader=0 and must not include per-player cap maps.
	for _, f := range kinds(aMsgs, "project_featured") {
		if row, ok := f["row"].(map[string]any); ok {
			if row["cap"] != nil || row["capLeft"] != nil {
				t.Fatalf("featured row must not leak per-player cap: %v", row)
			}
		}
	}
	drain(b)

	// Ada tries to give 10 ginger (need 10 -> 25% cap is 3): clamped to 3 and held while ledger is silent.
	led.silent = true
	r.do(a, map[string]any{"t": "project_give", "job": projJobID, "req": "r133", "n": 10})
	aRow := lastRow(t, drain(a), projJobID)
	bRow := lastRow(t, drain(b), projJobID)
	if num(aRow["held"].(map[string]any)["r133"]) != 3 {
		t.Fatalf("held clamped to 3: %v", aRow)
	}
	if num(aRow["capLeft"].(map[string]any)["r133"]) != 0 {
		t.Fatalf("Ada capLeft while held should be 0: %v", aRow["capLeft"])
	}
	if num(bRow["capLeft"].(map[string]any)["r133"]) != 3 {
		t.Fatalf("Bo capLeft should stay 3: %v", bRow["capLeft"])
	}

	// Settle the ledger call.
	r.settle()
	led.silent = false
	r.now = r.now.Add(2 * time.Second)
	for _, tm := range r.timers {
		if tm.d > 0 && !tm.stopped {
			tm.stopped = true
			tm.fn()
		}
	}
	r.settle()

	if led.items[1]["ginger"] != 27 {
		t.Fatalf("ledger took 3 ginger, expected 27 left, got %d", led.items[1]["ginger"])
	}
	aMsgs = drain(a)
	aRow = lastRow(t, aMsgs, projJobID)
	if num(aRow["got"].(map[string]any)["r133"]) != 3 || num(aRow["capLeft"].(map[string]any)["r133"]) != 0 {
		t.Fatalf("after settle: %v", aRow)
	}
	wantLiftsAt := float64(r.now.Add(12 * time.Hour).UnixMilli())
	if num(aRow["capLiftsAt"]) != wantLiftsAt {
		t.Fatalf("capLiftsAt=%v, want %v", aRow["capLiftsAt"], wantLiftsAt)
	}
	drain(b)

	// Ada tries to give 1 more ginger: refused with friendly message (no em-dashes or en-dashes).
	r.now = r.now.Add(time.Second)
	r.do(a, map[string]any{"t": "project_give", "job": projJobID, "req": "r133", "n": 1})
	errs := errorsOf(drain(a))
	if len(errs) != 1 || !strings.Contains(errs[0], "reached your share") || !strings.Contains(errs[0], "12 hours") || strings.ContainsAny(errs[0], "—–") {
		t.Fatalf("unexpected cap refusal: %v", errs)
	}

	// Currants (r136, need 400 -> cap 100): partial give of 60 accepted, next give of 80 clamped to 40, then refused.
	r.now = r.now.Add(time.Second)
	r.do(a, map[string]any{"t": "project_give", "job": projJobID, "req": "r136", "currants": 60})
	r.settle()
	aRow = lastRow(t, drain(a), projJobID)
	if num(aRow["got"].(map[string]any)["r136"]) != 60 || num(aRow["capLeft"].(map[string]any)["r136"]) != 40 {
		t.Fatalf("after 60 currants: %v", aRow)
	}
	r.now = r.now.Add(time.Second)
	r.do(a, map[string]any{"t": "project_give", "job": projJobID, "req": "r136", "currants": 80})
	r.settle()
	aRow = lastRow(t, drain(a), projJobID)
	if num(aRow["got"].(map[string]any)["r136"]) != 100 || num(aRow["capLeft"].(map[string]any)["r136"]) != 0 || led.currants[1] != 400 {
		t.Fatalf("80 currants clamped to 40: row=%v currants=%d", aRow, led.currants[1])
	}
	r.now = r.now.Add(time.Second)
	r.do(a, map[string]any{"t": "project_give", "job": projJobID, "req": "r136", "currants": 10})
	r.settle()
	errs = errorsOf(drain(a))
	if len(errs) != 1 || !strings.Contains(errs[0], "reached your share") {
		t.Fatalf("currants refused once at cap: %v", errs)
	}
}

func TestProjectCapWorkUnitsAndMultiPlayerCompletion(t *testing.T) {
	start := time.Unix(1_700_000_000, 0)
	r := newCapRig(t, "", nil, start)
	r.m.trusted = true

	players := []*Client{
		r.player(1, "Ada", projBoard),
		r.player(2, "Bo", projBoard),
		r.player(3, "Cy", projBoard),
		r.player(4, "Dee", projBoard),
	}
	for _, p := range players {
		drain(p)
	}

	// Fill all item & currant requirements across 4 players (each clamped to 25%).
	for _, q := range r.reqs() {
		if q.Type == "work" {
			continue
		}
		for _, p := range players {
			r.now = r.now.Add(time.Second)
			r.do(p, map[string]any{"t": "project_give", "job": projJobID, "req": q.ID, "n": q.Need, "currants": q.Need})
			row := r.m.st.Jobs[projJobID]
			if row != nil && row.Got[q.ID] >= q.Need {
				break
			}
		}
		if got := r.m.st.Jobs[projJobID].Got[q.ID]; got != q.Need {
			t.Fatalf("req %s not filled by 4 players: got %d want %d", q.ID, got, q.Need)
		}
	}
	for _, p := range players {
		drain(p)
	}

	// Work requirement r138 (need 6 -> 25% cap is ceil(1.5) = 2).
	// Ada does 2 units (succeeds), 3rd unit refused by cap.
	for i := 0; i < 2; i++ {
		r.now = r.now.Add(1500 * time.Millisecond)
		r.do(players[0], map[string]any{"t": "project_work", "job": projJobID, "req": "r138"})
	}
	if n := len(kinds(drain(players[0]), "project_worked")); n != 2 {
		t.Fatalf("Ada should complete 2 work units, got %d", n)
	}
	r.now = r.now.Add(1500 * time.Millisecond)
	r.do(players[0], map[string]any{"t": "project_work", "job": projJobID, "req": "r138"})
	errs := errorsOf(drain(players[0]))
	if len(errs) != 1 || !strings.Contains(errs[0], "reached your share") || strings.ContainsAny(errs[0], "—–") {
		t.Fatalf("Ada 3rd work unit should hit cap: %v", errs)
	}

	// Complete all remaining work requirements across players.
	for _, q := range r.reqs() {
		if q.Type != "work" {
			continue
		}
		for _, p := range players {
			for {
				row := r.m.st.Jobs[projJobID]
				if row.Done > 0 || row.Got[q.ID] >= q.Need {
					break
				}
				r.now = r.now.Add(1500 * time.Millisecond)
				r.do(p, map[string]any{"t": "project_work", "job": projJobID, "req": q.ID})
				if len(errorsOf(drain(p))) > 0 {
					break
				}
			}
		}
	}

	if r.m.st.Jobs[projJobID].Done == 0 {
		t.Fatalf("4 players should have finished job 62: got=%v", r.m.st.Jobs[projJobID].Got)
	}
}

func TestProjectCapLiftsAfterTwelveHours(t *testing.T) {
	start := time.Unix(1_700_000_000, 0)
	r := newCapRig(t, "", nil, start)
	r.m.trusted = true
	a := r.player(1, "Ada", projBoard)
	drain(a)

	// Ada hits cap on r133 (3 of 10).
	r.do(a, map[string]any{"t": "project_give", "job": projJobID, "req": "r133", "n": 10})
	if got := r.m.st.Jobs[projJobID].Got["r133"]; got != 3 {
		t.Fatalf("initial clamped give: got %d want 3", got)
	}
	drain(a)

	// 11 hours 59 minutes later: still capped, refusal says 1 minute.
	r.now = start.Add(11*time.Hour + 59*time.Minute)
	r.do(a, map[string]any{"t": "project_give", "job": projJobID, "req": "r133", "n": 7})
	errs := errorsOf(drain(a))
	if len(errs) != 1 || !strings.Contains(errs[0], "1 minute") {
		t.Fatalf("at 11h59m should still be capped (1 minute): %v", errs)
	}

	// At 12 hours: cap lifts automatically!
	r.now = start.Add(12 * time.Hour)
	r.do(a, map[string]any{"t": "project_sync"})
	street := kinds(drain(a), "project_street")
	jobRow := street[0]["jobs"].(map[string]any)[projJobID].(map[string]any)
	if jobRow["cap"] != nil || jobRow["capLeft"] != nil || jobRow["capLiftsAt"] != nil {
		t.Fatalf("after 12h snapshot must omit cap fields: %v", jobRow)
	}

	// Ada finishes the remaining 7 ginger solo so quiet projects never stall.
	r.do(a, map[string]any{"t": "project_give", "job": projJobID, "req": "r133", "n": 7})
	if errs := errorsOf(drain(a)); len(errs) != 0 {
		t.Fatalf("uncapped after 12h: %v", errs)
	}
	if got := r.m.st.Jobs[projJobID].Got["r133"]; got != 10 {
		t.Fatalf("Ada finished r133 after 12h: got %d want 10", got)
	}
}

func TestProjectCapAppliesToAptTowersAndGlitchmasAndResetsPerPhase(t *testing.T) {
	start := time.Unix(1_700_000_000, 0)
	r := newCapRig(t, "", nil, start)
	r.m.trusted = true
	aptTowersStarted(r, "gregarious")

	tw := aptTowers[0] // apt-gregarious: tower restoration (divisor 10, 15% cap): rat2 need=100 (cap 15), rat5 need=6 (cap 1)
	a := r.player(1, "Ada", tw.lobby)
	drain(a)

	// rat2 (need 100 -> 15% cap = 15) clamps Ada's 20 to 15, then refuses.
	r.do(a, map[string]any{"t": "project_give", "job": tw.job, "req": "rat2", "n": 20, "option": "restored"})
	if got := r.m.st.Jobs[tw.job].Got["rat2"]; got != 15 {
		t.Fatalf("Gregarious rat2 clamped to 15, got %d", got)
	}
	drain(a)
	r.now = r.now.Add(time.Second)
	r.do(a, map[string]any{"t": "project_give", "job": tw.job, "req": "rat2", "n": 1, "option": "restored"})
	if errs := errorsOf(drain(a)); len(errs) != 1 || !strings.Contains(errs[0], "reached your share") {
		t.Fatalf("Gregarious rat2 refused at cap: %v", errs)
	}

	// rat5 (need 6 >= 4 -> 15% cap = 1) is in group 2 on Gregarious; unlock earlier group so rat5 is open, then verify 15% cap.
	job := r.m.t.Jobs[tw.job]
	row := r.m.row(tw.job)
	for _, v := range r.m.reqs(job, row) {
		if v.ID != "rat5" && v.G == 1 {
			row.Got[v.ID] = v.Need
		}
	}
	r.now = r.now.Add(time.Second)
	r.do(a, map[string]any{"t": "project_give", "job": tw.job, "req": "rat5", "n": 3, "option": "restored"})
	if got := r.m.st.Jobs[tw.job].Got["rat5"]; got != 1 {
		t.Fatalf("Gregarious rat5 (need 6) clamped to 1 at 15%% cap, got %d (errs %v)", got, errorsOf(drain(a)))
	}

	// Advance Phase 1 -> Phase 2 (8-hour delay): Phase 2 resets ByReq and sets PhaseOpened = Ready.
	row.Got = fullGot(r, job, 0)
	r.m.settleIfComplete(tw.job, 1)
	if row.Phase != 1 || row.ByReq != nil || row.PhaseOpened != row.Ready || row.Ready == 0 {
		t.Fatalf("phase 2 transition: phase=%d byReq=%v phaseOpened=%d ready=%d", row.Phase, row.ByReq, row.PhaseOpened, row.Ready)
	}
	// Move past the 8-hour delay: Phase 2 opens and Ada has a fresh 15% cap.
	r.now = time.UnixMilli(row.Ready).Add(time.Second)
	cls2, _ := r.m.t.class(job, 1)
	var itemReq projReq
	for _, q := range cls2.Reqs {
		if q.Type == "item" && q.Need >= 4 {
			itemReq = q
			break
		}
	}
	if itemReq.ID == "" {
		t.Fatal("expected phase 2 item req with need >= 4")
	}
	drain(a)
	r.do(a, map[string]any{"t": "project_give", "job": tw.job, "req": itemReq.ID, "n": itemReq.Need, "option": "restored"})
	wantCap := max(int64(1), int64(math.Ceil(float64(itemReq.Need)*0.15))) // ceil(need * 0.15)
	if got := row.Got[itemReq.ID]; got != wantCap {
		t.Fatalf("phase 2 fresh cap for %s (need %d): got %d want %d", itemReq.ID, itemReq.Need, got, wantCap)
	}

	// Glitchmas Tree (kind="season"): gx305 (66 bulbs) capped at ceil(66 * 0.25) = 17 per player.
	savedTree, savedDate := glitchmasTreeForTest, seasonDateForTest
	glitchmasTreeForTest, seasonDateForTest = true, ""
	defer func() { glitchmasTreeForTest, seasonDateForTest = savedTree, savedDate }()

	tr := newCapRig(t, "", nil, pacific(2026, time.December, 15, 12, 0))
	tr.m.trusted = true
	ta := tr.player(1, "Ada", treeStreet)
	tb := tr.player(2, "Bo", treeStreet)
	tc := tr.player(3, "Cy", treeStreet)
	td := tr.player(4, "Dee", treeStreet)
	const treeID = "xmas-tree-2026"
	tRow := tr.m.row(treeID)
	tRow.Phase = 2
	tRow.PhaseOpened = tr.m.ms()
	drain(ta)
	tr.do(ta, map[string]any{"t": "project_give", "job": treeID, "req": "gx305", "n": 66})
	if got := tRow.Got["gx305"]; got != 17 {
		t.Fatalf("Glitchmas bulbs clamped to 17, got %d", got)
	}
	tr.now = tr.now.Add(time.Second)
	tr.do(ta, map[string]any{"t": "project_give", "job": treeID, "req": "gx305", "n": 1})
	if errs := errorsOf(drain(ta)); len(errs) != 1 || !strings.Contains(errs[0], "reached your share") {
		t.Fatalf("Glitchmas 18th bulb refused: %v", errs)
	}
	for _, p := range []*Client{tb, tc, td} {
		tr.now = tr.now.Add(time.Second)
		tr.do(p, map[string]any{"t": "project_give", "job": treeID, "req": "gx305", "n": 66})
	}
	if got := tRow.Got["gx305"]; got != 66 {
		t.Fatalf("4 players finished all 66 Glitchmas bulbs, got %d", got)
	}
}

func TestProjectCapDoesNotApplyToPersonalHomeProjects(t *testing.T) {
	saved := homesSecretForTest
	homesSecretForTest = []byte("test-home-secret")
	defer func() { homesSecretForTest = saved }()

	start := time.Unix(1_700_000_000, 0)
	r := newCapRig(t, "", nil, start)
	r.m.trusted = true

	// Personal home restoration (kind="restore") and personal Tower floor (kind="tower"): both uncapped!
	const homeStreet = "HOME_7"
	const restoreID = "h7-c-1"
	var bigReq projReq
	for proto, rest := range r.m.t.Restorations {
		j := projJob{Kind: "restore", Street: homeStreet, Offer: []string{homeStreet}, Phases: rest.Phases, Divisor: 1, Owner: 7, Proto: proto, Yard: "street"}
		for _, v := range r.m.reqs(j, nil) {
			if v.open && v.Type == "item" && v.Need >= 4 {
				r.m.st.Homes[restoreID] = &j
				bigReq = v.projReq
				break
			}
		}
		if bigReq.ID != "" {
			break
		}
	}
	if bigReq.ID == "" {
		t.Fatal("no open restoration item requirement with need >= 4 found")
	}

	owner := r.player(7, "Owner", homeStreet)
	streetMsgs := kinds(drain(owner), "project_street")
	homeRow := streetMsgs[0]["jobs"].(map[string]any)[restoreID].(map[string]any)
	if homeRow["cap"] != nil || homeRow["capLeft"] != nil {
		t.Fatalf("home restoration must not expose cap: %v", homeRow)
	}
	r.do(owner, map[string]any{"t": "project_give", "job": restoreID, "req": bigReq.ID, "n": bigReq.Need})
	if got := r.m.st.Jobs[restoreID].Got[bigReq.ID]; got != bigReq.Need {
		t.Fatalf("home restoration must be uncapped: got %d want %d (errs %v)", got, bigReq.Need, errorsOf(drain(owner)))
	}

	// Personal Tower floor (kind="tower"): uncapped!
	const towerStreet = "TOWER_7_2"
	const towerID = "t7-3"
	towerJob := projJob{
		Kind:    "tower",
		Street:  towerStreet,
		Offer:   []string{towerStreet},
		Phases:  []projPhaseDef{{C: "job_tower_floor_3"}},
		Divisor: 1,
		Owner:   7,
	}
	tCls, ok := r.m.t.class(towerJob, 0)
	if !ok {
		t.Fatal("expected job_tower_floor_3/1 in table")
	}
	r.m.st.Homes[towerID] = &towerJob
	var towerReq projReq
	for _, q := range tCls.Reqs {
		if q.Type == "item" && q.Need >= 4 {
			towerReq = q
			break
		}
	}
	if towerReq.ID == "" {
		t.Fatal("expected tower floor item req with need >= 4")
	}
	owner2 := r.player(7, "Owner", towerStreet)
	drain(owner2)
	r.now = r.now.Add(time.Second)
	r.do(owner2, map[string]any{"t": "project_give", "job": towerID, "req": towerReq.ID, "n": towerReq.Need})
	if got := r.m.st.Jobs[towerID].Got[towerReq.ID]; got != towerReq.Need {
		t.Fatalf("personal tower floor must be uncapped: got %d want %d (errs %v)", got, towerReq.Need, errorsOf(drain(owner2)))
	}
}

func TestProjectCapPersistsAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	start := time.Unix(1_700_000_000, 0)
	r := newCapRig(t, path, nil, start)
	r.m.trusted = true
	a := r.player(1, "Ada", projBoard)
	drain(a)

	r.do(a, map[string]any{"t": "project_give", "job": projJobID, "req": "r133", "n": 10})
	if got := r.m.st.Jobs[projJobID].Got["r133"]; got != 3 {
		t.Fatalf("got %d want 3", got)
	}

	// Restart 2 hours later: cap must still hold (10 hours left).
	r2 := newCapRig(t, path, nil, start.Add(2*time.Hour))
	r2.m.trusted = true
	a2 := r2.player(1, "Ada", projBoard)
	drain(a2)
	r2.do(a2, map[string]any{"t": "project_give", "job": projJobID, "req": "r133", "n": 1})
	errs := errorsOf(drain(a2))
	if len(errs) != 1 || !strings.Contains(errs[0], "10 hours") {
		t.Fatalf("after restart at +2h should still be capped (10 hours): %v", errs)
	}

	// Advance 10 more hours (12h since original PhaseOpened): cap lifts.
	r2.now = start.Add(12 * time.Hour)
	r2.do(a2, map[string]any{"t": "project_give", "job": projJobID, "req": "r133", "n": 7})
	if got := r2.m.st.Jobs[projJobID].Got["r133"]; got != 10 {
		t.Fatalf("after 12h total should finish r133: got %d", got)
	}
}

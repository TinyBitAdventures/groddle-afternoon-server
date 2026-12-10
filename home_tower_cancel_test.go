package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Cancelling a Tower floor (ours, Austin 2026-12-05: "for convenience sake I'd like to let folks
// cancel"): what was put in goes back to whoever gave it, through the ledger; work does not.

func refundsTo(msgs []map[string]any) []map[string]any { return kinds(msgs, "project_refund") }

func TestTowerFloorCancelGivesBackToEachGiver(t *testing.T) {
	led := newFakeProjectLedger()
	led.items[9] = map[string]int64{"beam": 4}
	led.items[11] = map[string]int64{"metal_post": 3}
	led.items[7] = map[string]int64{"wall_segment": 5}
	r := newHomeProjRig(t, "", led, time.Unix(1_700_000_000, 0))
	owner := r.player(7, "Ada", "TOWER_7_2")
	bo := r.player(9, "Bo", "TOWER_7_2")
	cy := r.player(11, "Cy", "TOWER_7_2")
	r.do(owner, map[string]any{"t": "project_home", "token": towerToken(7, 7, towerJob, 3, nil, r.now)})
	r.do(owner, map[string]any{"t": "project_give", "job": towerJob, "req": "r1706", "n": 5})
	r.settle()
	r.now = r.now.Add(time.Second)
	r.do(bo, map[string]any{"t": "project_give", "job": towerJob, "req": "r1710", "n": 4})
	r.settle()
	r.now = r.now.Add(time.Second)
	r.do(cy, map[string]any{"t": "project_give", "job": towerJob, "req": "r1711", "n": 3})
	r.settle()
	if led.items[9]["beam"] != 0 || led.items[11]["metal_post"] != 0 || led.items[7]["wall_segment"] != 0 {
		t.Fatalf("gives not taken: %v", led.items)
	}
	drain(owner)
	drain(bo)
	drain(cy)

	// Only the owner may cancel.
	r.do(bo, map[string]any{"t": "project_home_drop", "job": towerJob})
	if e := kinds(drain(bo), "error"); len(e) != 1 || e[0]["message"] != projectTextNotYours || r.m.st.Homes[towerJob] == nil {
		t.Fatalf("a visitor cancelled: %v", e)
	}

	r.do(owner, map[string]any{"t": "project_home_drop", "job": towerJob})
	r.settle()
	if r.m.st.Homes[towerJob] != nil || r.m.st.Jobs[towerJob] != nil {
		t.Fatal("the floor is still there")
	}
	if led.items[9]["beam"] != 4 || led.items[11]["metal_post"] != 3 || led.items[7]["wall_segment"] != 5 {
		t.Fatalf("ledgers after the cancel: %v", led.items)
	}
	om := drain(owner)
	cancelled := kinds(om, "home_tower_cancelled")
	if len(cancelled) != 1 || cancelled[0]["job"] != towerJob || cancelled[0]["floor"].(float64) != 3 || !strings.HasPrefix(cancelled[0]["id"].(string), homeCancelPre) {
		t.Fatalf("home_tower_cancelled: %v", cancelled)
	}
	check := func(who string, msgs []map[string]any, cls string, n float64) string {
		rf := refundsTo(msgs)
		if len(rf) != 1 || rf[0]["job"] != towerJob || rf[0]["items"].(map[string]any)[cls] != n || len(rf[0]["items"].(map[string]any)) != 1 {
			t.Fatalf("%s's refund: %v", who, rf)
		}
		id := rf[0]["id"].(string)
		if !strings.HasPrefix(id, refundPre) || !projIDOK(id) {
			t.Fatalf("%s's refund id %q", who, id)
		}
		return id
	}
	adaID := check("Ada", om, "wall_segment", 5)
	bm := drain(bo)
	boID := check("Bo", bm, "beam", 4)
	check("Cy", drain(cy), "metal_post", 3)
	if adaID == boID {
		t.Fatal("two refunds share an id")
	}
	// Everyone on the floor sees it go.
	gone := false
	for _, m := range kinds(bm, "project_state") {
		if m["job"] == towerJob && m["gone"] == true {
			gone = true
		}
	}
	if !gone {
		t.Fatalf("Bo was not told the floor went: %v", bm)
	}

	// A second cancel (another tab, a reload) gives nothing back again.
	calls := len(led.calls)
	r.do(owner, map[string]any{"t": "project_home_drop", "job": towerJob})
	r.settle()
	if len(led.calls) != calls || len(refundsTo(drain(owner))) != 0 || led.items[7]["wall_segment"] != 5 {
		t.Fatalf("a second cancel refunded again: calls %d -> %d", calls, len(led.calls))
	}

	// A token from the owner's save before it stored the cancel opens nothing (and gives nothing twice).
	r.do(bo, map[string]any{"t": "project_home", "token": towerToken(9, 7, towerJob, 3, map[string]int64{"r1706": 5}, r.now)})
	if r.m.st.Homes[towerJob] != nil {
		t.Fatal("an old token reopened the cancelled floor")
	}
	if st := kinds(drain(bo), "project_state"); len(st) != 1 || st[0]["gone"] != true {
		t.Fatalf("old token answer: %v", st)
	}
	// Once the owner's game has the cancel (acked), the same floor can be started afresh.
	r.do(owner, map[string]any{"t": "project_ack", "id": cancelled[0]["id"]})
	r.do(owner, map[string]any{"t": "project_home", "token": towerToken(7, 7, towerJob, 3, nil, r.now)})
	if r.m.st.Homes[towerJob] == nil || len(r.m.st.Jobs[towerJob].Got) != 0 {
		t.Fatalf("restarted floor: %+v", r.m.st.Jobs[towerJob])
	}
	if _, ok := r.m.st.TowerCancels[towerJob]; ok {
		t.Fatal("the cancel is still remembered after its ack")
	}
}

func TestTowerFloorCancelRefusedWhenBuiltOrCounting(t *testing.T) {
	led := newFakeProjectLedger()
	led.items[9] = map[string]int64{"beam": 4}
	r := newHomeProjRig(t, "", led, time.Unix(1_700_000_000, 0))
	owner := r.player(7, "Ada", "TOWER_7_2")
	bo := r.player(9, "Bo", "TOWER_7_2")
	r.do(owner, map[string]any{"t": "project_home", "token": towerToken(7, 7, towerJob, 3, nil, r.now)})
	// A give still with the ledger: the cancel waits for it.
	led.silent = true
	r.do(bo, map[string]any{"t": "project_give", "job": towerJob, "req": "r1710", "n": 4})
	r.settle()
	drain(owner)
	r.do(owner, map[string]any{"t": "project_home_drop", "job": towerJob})
	if e := kinds(drain(owner), "error"); len(e) != 1 || e[0]["message"] != projectTextTowerBusy || r.m.st.Homes[towerJob] == nil {
		t.Fatalf("cancel with a give counting: %v", e)
	}
	led.silent = false
	r.m.gaveAnswer(r.m.st.Gives[firstGive(r)], led.project(firstGive(r), 9, tradeGoods{Items: []tradeItem{{C: "beam", N: 4}}}, tradeGoods{Items: []tradeItem{}}))
	// Built: refused, nothing given back.
	row := r.m.st.Jobs[towerJob]
	for id, n := range floor3All() {
		row.Got[id] = n
	}
	row.Got["r1714"] = 24
	r.now = r.now.Add(1500 * time.Millisecond)
	r.do(owner, map[string]any{"t": "project_work", "job": towerJob, "req": "r1714"})
	r.settle()
	if row.Done == 0 {
		t.Fatal("not built")
	}
	drain(owner)
	calls := len(led.calls)
	r.do(owner, map[string]any{"t": "project_home_drop", "job": towerJob})
	r.settle()
	if e := kinds(drain(owner), "error"); len(e) != 1 || e[0]["message"] != projectTextTowerBuilt {
		t.Fatalf("cancel after it was built: %v", e)
	}
	for _, id := range led.calls[calls:] {
		if strings.HasPrefix(id, refundPre) {
			t.Fatalf("a built floor refunded: %v", led.calls[calls:])
		}
	}
}

func firstGive(r *projRig) string {
	for id := range r.m.st.Gives {
		return id
	}
	return ""
}

func TestTowerFloorCancelOlderFloors(t *testing.T) {
	led := newFakeProjectLedger()
	r := newHomeProjRig(t, "", led, time.Unix(1_700_000_000, 0))
	owner := r.player(7, "Ada", "TOWER_7_2")
	r.do(owner, map[string]any{"t": "project_home", "token": towerToken(7, 7, towerJob, 3, nil, r.now)})
	// A floor from before the record where two contributors have equal unrecorded cost across two
	// different 1500-cost stacks (10 earth blocks vs 1 girder): whose they were cannot be told.
	row := r.m.st.Jobs[towerJob]
	row.Recorded = false
	row.Got = map[string]int64{"r1707": 10, "r1708": 1}
	row.Per = []projPhaseRec{{Mine: []projContrib{{ID: 7, Name: "Ada", Cost: 1500}, {ID: 9, Name: "Bo", Cost: 1500}}}}
	drain(owner)
	r.do(owner, map[string]any{"t": "project_home_drop", "job": towerJob})
	if e := kinds(drain(owner), "error"); len(e) != 1 || e[0]["message"] != projectTextTowerLegacy || r.m.st.Homes[towerJob] == nil {
		t.Fatalf("ambiguous older floor: %v", e)
	}
	// The owner alone: it is all theirs.
	row.Got = map[string]int64{"r1710": 4}
	row.Per = []projPhaseRec{{Mine: []projContrib{{ID: 7, Name: "Ada", Cost: 3200}}}}
	r.do(owner, map[string]any{"t": "project_home_drop", "job": towerJob})
	r.settle()
	if led.items[7]["beam"] != 4 || r.m.st.Homes[towerJob] != nil {
		t.Fatalf("older floor, the owner's alone: %v", led.items)
	}
}

func TestTowerFloorCancelSurvivesARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	led := newFakeProjectLedger()
	led.items[7] = map[string]int64{"grade_aa_earth_block": 12}
	r := newHomeProjRig(t, path, led, time.Unix(1_700_000_000, 0))
	owner := r.player(7, "Ada", "TOWER_7_2")
	r.do(owner, map[string]any{"t": "project_home", "token": towerToken(7, 7, towerJob, 3, nil, r.now)})
	r.do(owner, map[string]any{"t": "project_give", "job": towerJob, "req": "r1707", "n": 12})
	r.settle()
	led.silent = true
	r.do(owner, map[string]any{"t": "project_home_drop", "job": towerJob})
	r.settle()
	// The ledger has not answered: after a restart the credit and the remembered cancel are still there.
	led2 := newFakeProjectLedger()
	r2 := newHomeProjRig(t, path, led2, r.now)
	if len(r2.m.st.Credits) != 1 || r2.m.st.TowerCancels[towerJob] == "" || r2.m.st.Homes[towerJob] != nil {
		t.Fatalf("after restart: credits %d cancels %v", len(r2.m.st.Credits), r2.m.st.TowerCancels)
	}
	owner2 := r2.player(7, "Ada", "TOWER_7_2")
	r2.do(owner2, map[string]any{"t": "project_sync"})
	r2.settle()
	if led2.items[7]["grade_aa_earth_block"] != 12 {
		t.Fatalf("refund after restart: %v", led2.items)
	}
	_ = owner2
}

// A floor's start from the owner's save is its progress; a cancel gives back only what was given
// to the shared floor, once, however often the floor is started and cancelled.
func TestTowerFloorCancelGivesBackOnlyWhatWasGiven(t *testing.T) {
	led := newFakeProjectLedger()
	led.items[7] = map[string]int64{"wall_segment": 2}
	r := newHomeProjRig(t, "", led, time.Unix(1_700_000_000, 0))
	owner := r.player(7, "Ada", "TOWER_7_2")
	start := map[string]int64{"r1706": 6, "r1707": 40, "r1713": 53}
	r.do(owner, map[string]any{"t": "project_home", "token": towerToken(7, 7, towerJob, 3, start, r.now)})
	if got := r.m.st.Jobs[towerJob].Got; got["r1706"] != 6 || got["r1707"] != 40 {
		t.Fatalf("the start is not the floor's progress: %v", got)
	}
	r.do(owner, map[string]any{"t": "project_give", "job": towerJob, "req": "r1706", "n": 2})
	r.settle()
	if led.items[7]["wall_segment"] != 0 {
		t.Fatalf("give not taken: %v", led.items)
	}
	drain(owner)
	for round := 0; round < 3; round++ {
		r.do(owner, map[string]any{"t": "project_home_drop", "job": towerJob})
		r.settle()
		om := drain(owner)
		want := int64(0)
		if round == 0 {
			want = 2
			rf := refundsTo(om)
			if len(rf) != 1 || len(rf[0]["items"].(map[string]any)) != 1 || rf[0]["items"].(map[string]any)["wall_segment"] != float64(2) {
				t.Fatalf("refund: %v", rf)
			}
		} else if rf := refundsTo(om); len(rf) != 0 {
			t.Fatalf("round %d refunded the start: %v", round, rf)
		}
		if led.items[7]["wall_segment"] != want || len(led.items[7]) > 1 || led.currants[7] != 0 {
			t.Fatalf("round %d ledger: %v currants %d", round, led.items[7], led.currants[7])
		}
		cancelled := kinds(om, "home_tower_cancelled")
		if len(cancelled) != 1 {
			t.Fatalf("round %d: %v", round, om)
		}
		r.do(owner, map[string]any{"t": "project_ack", "id": cancelled[0]["id"]})
		r.now = r.now.Add(time.Second)
		r.do(owner, map[string]any{"t": "project_home", "token": towerToken(7, 7, towerJob, 3, start, r.now)})
		drain(owner)
		led.items[7]["wall_segment"] = 0
	}
}

// Austin 2026-12-07 ("legacy = once"): a floor started before gives were recorded refunds its
// owner's start the old way at its one cancel; the floor is marked then, so it never does again,
// a restart included.
func TestTowerFloorLegacyStartRefundsOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	led := newFakeProjectLedger()
	r := newHomeProjRig(t, path, led, time.Unix(1_700_000_000, 0))
	owner := r.player(7, "Ada", "TOWER_7_2")
	start := map[string]int64{"r1706": 6}
	legacyToken := func() string {
		return signBuddy(homesTestSecret, map[string]any{"k": "home_tower", "sub": 7, "o": 7, "job": towerJob, "floor": 3, "got": start, "lgot": start, "iat": r.now.Unix(), "exp": r.now.Add(30 * time.Minute).Unix()})
	}
	cancel := func(rr *projRig) []map[string]any {
		rr.do(owner, map[string]any{"t": "project_home_drop", "job": towerJob})
		rr.settle()
		om := drain(owner)
		if c := kinds(om, "home_tower_cancelled"); len(c) == 1 {
			rr.do(owner, map[string]any{"t": "project_ack", "id": c[0]["id"]})
		} else {
			t.Fatalf("not cancelled: %v", om)
		}
		rr.now = rr.now.Add(time.Second)
		return refundsTo(om)
	}
	r.do(owner, map[string]any{"t": "project_home", "token": legacyToken()})
	drain(owner)
	if row := r.m.st.Jobs[towerJob]; row.Recorded || row.Gave[7]["wall_segment"] != 6 {
		t.Fatalf("a floor from before: recorded %v gave %v", row.Recorded, row.Gave)
	}
	if rf := cancel(r); len(rf) != 1 || rf[0]["items"].(map[string]any)["wall_segment"] != float64(6) || led.items[7]["wall_segment"] != 6 {
		t.Fatalf("the old way, once: %v ledger %v", rf, led.items[7])
	}
	if r.m.st.TowerLegacy[towerJob] == 0 {
		t.Fatal("not marked")
	}
	// The same floor started again from the same word, after a restart: the new rules.
	r2 := newHomeProjRig(t, path, led, r.now)
	owner = r2.player(7, "Ada", "TOWER_7_2")
	r2.do(owner, map[string]any{"t": "project_home", "token": legacyToken()})
	drain(owner)
	if row := r2.m.st.Jobs[towerJob]; !row.Recorded || len(row.Gave) != 0 {
		t.Fatalf("again after its one cancel: recorded %v gave %v", row.Recorded, row.Gave)
	}
	if rf := cancel(r2); len(rf) != 0 || led.items[7]["wall_segment"] != 6 {
		t.Fatalf("refunded twice: %v ledger %v", rf, led.items[7])
	}
	// A row kept from before (the old towerJob noted the start as given), not yet marked: its cancel
	// refunds it and marks it.
	r2.m.st.TowerLegacy = map[string]int64{}
	r2.do(owner, map[string]any{"t": "project_home", "token": towerToken(7, 7, towerJob, 3, start, r2.now)})
	drain(owner)
	row := r2.m.st.Jobs[towerJob]
	row.Recorded = false
	row.noteGave(7, "wall_segment", 6)
	if rf := cancel(r2); len(rf) != 1 || led.items[7]["wall_segment"] != 12 || r2.m.st.TowerLegacy[towerJob] == 0 {
		t.Fatalf("a row from before, unmarked: %v ledger %v", rf, led.items[7])
	}
}

// #1135: a floor started before gives were recorded. The owner's 18 blocks, 2 girders and 24 snails
// are in Gave; a friend's General Building Permit (cost 500, the friend's whole Per entry) is in
// Got but not in Gave. Cancelling returns the owner's items to the owner and the permit to the friend.
func TestReport1135LegacyFloorFriendPermitCancels(t *testing.T) {
	led := newFakeProjectLedger()
	r := newHomeProjRig(t, "", led, time.Unix(1_700_000_000, 0))
	owner := r.player(7, "Ada", "TOWER_7_2")
	bo := r.player(9, "Bo", "TOWER_7_2")
	r.do(owner, map[string]any{"t": "project_home", "token": towerToken(7, 7, towerJob, 3, nil, r.now)})
	row := r.m.st.Jobs[towerJob]
	row.Recorded = false
	row.Got = map[string]int64{"r1707": 18, "r1708": 2, "r1712": 24, "r1807": 1}
	row.Gave = map[int64]map[string]int64{7: {"girder": 2, "grade_aa_earth_block": 18, "snail": 24}}
	row.Per = []projPhaseRec{{Mine: []projContrib{{ID: 9, Name: "Bo", Cost: 500}, {ID: 7, Name: "Ada", Cost: 5940}}}}
	drain(owner)
	drain(bo)
	r.do(owner, map[string]any{"t": "project_home_drop", "job": towerJob})
	r.settle()
	om := drain(owner)
	if e := kinds(om, "error"); len(e) > 0 {
		t.Fatalf("refused: %v (floor still there: %v)", e[0]["message"], r.m.st.Homes[towerJob] != nil)
	}
	if r.m.st.Homes[towerJob] != nil || r.m.st.Jobs[towerJob] != nil {
		t.Fatal("the floor is still there")
	}
	if r.m.st.TowerLegacy[towerJob] == 0 {
		t.Fatal("legacy cancel not marked")
	}
	if led.items[7]["grade_aa_earth_block"] != 18 || led.items[7]["girder"] != 2 || led.items[7]["snail"] != 24 || led.items[9]["general_building_permit"] != 1 {
		t.Fatalf("refunds: %v", led.items)
	}
	if rf := refundsTo(drain(bo)); len(rf) != 1 || rf[0]["items"].(map[string]any)["general_building_permit"] != float64(1) {
		t.Fatalf("friend refund message: %v", rf)
	}
}

func TestTowerFloorLegacyAttributionCases(t *testing.T) {
	cases := []struct {
		name      string
		got       map[string]int64
		gave      map[int64]map[string]int64
		per       []projContrib
		wantOK    bool
		wantItems map[int64]map[string]int64
	}{
		{
			name:      "friend_alone_unrecorded",
			got:       map[string]int64{"r1710": 4},
			per:       []projContrib{{ID: 9, Name: "Bo", Cost: 3200}},
			wantOK:    true,
			wantItems: map[int64]map[string]int64{9: {"beam": 4}},
		},
		{
			name:      "owner_solo_plus_friend_recorded",
			got:       map[string]int64{"r1707": 10, "r1710": 4},
			gave:      map[int64]map[string]int64{9: {"beam": 4}},
			per:       []projContrib{{ID: 9, Name: "Bo", Cost: 3200}},
			wantOK:    true,
			wantItems: map[int64]map[string]int64{7: {"grade_aa_earth_block": 10}, 9: {"beam": 4}},
		},
		{
			name:      "owner_solo_plus_friend_permit_unique",
			got:       map[string]int64{"r1710": 2, "r1807": 1},
			per:       []projContrib{{ID: 9, Name: "Bo", Cost: 500}},
			wantOK:    true,
			wantItems: map[int64]map[string]int64{7: {"beam": 2}, 9: {"general_building_permit": 1}},
		},
		{
			name:      "friend_permit_plus_owner_work_unique",
			got:       map[string]int64{"r1807": 1, "r1709": 10},
			per:       []projContrib{{ID: 9, Name: "Bo", Cost: 500}, {ID: 7, Name: "Ada", Cost: 230}},
			wantOK:    true,
			wantItems: map[int64]map[string]int64{9: {"general_building_permit": 1}},
		},
		{
			name:      "friend_only_worked_owner_permit_solo",
			got:       map[string]int64{"r1807": 1, "r1709": 10},
			per:       []projContrib{{ID: 9, Name: "Bo", Cost: 230}},
			wantOK:    true,
			wantItems: map[int64]map[string]int64{7: {"general_building_permit": 1}},
		},
		{
			name:   "ambiguous_snails_vs_work",
			got:    map[string]int64{"r1712": 23, "r1709": 10},
			per:    []projContrib{{ID: 7, Name: "Ada", Cost: 230}, {ID: 9, Name: "Bo", Cost: 230}},
			wantOK: false,
		},
		{
			name:      "two_friends_and_owner_unique",
			got:       map[string]int64{"r1807": 1, "r1710": 1, "r1708": 1},
			per:       []projContrib{{ID: 9, Name: "Bo", Cost: 500}, {ID: 11, Name: "Cy", Cost: 800}, {ID: 7, Name: "Ada", Cost: 1500}},
			wantOK:    true,
			wantItems: map[int64]map[string]int64{7: {"girder": 1}, 9: {"general_building_permit": 1}, 11: {"beam": 1}},
		},
		{
			name:   "two_friends_ambiguous",
			got:    map[string]int64{"r1707": 10, "r1708": 1},
			per:    []projContrib{{ID: 9, Name: "Bo", Cost: 1500}, {ID: 11, Name: "Cy", Cost: 1500}},
			wantOK: false,
		},
		{
			name:   "mismatched_per_exceeds_floor",
			got:    map[string]int64{"r1807": 1},
			per:    []projContrib{{ID: 9, Name: "Bo", Cost: 900}},
			wantOK: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			led := newFakeProjectLedger()
			r := newHomeProjRig(t, "", led, time.Unix(1_700_000_000, 0))
			owner := r.player(7, "Ada", "TOWER_7_2")
			r.do(owner, map[string]any{"t": "project_home", "token": towerToken(7, 7, towerJob, 3, nil, r.now)})
			row := r.m.st.Jobs[towerJob]
			row.Recorded = false
			row.Got = tc.got
			row.Gave = tc.gave
			row.Per = []projPhaseRec{{Mine: tc.per}}
			drain(owner)
			r.do(owner, map[string]any{"t": "project_home_drop", "job": towerJob})
			r.settle()
			errs := kinds(drain(owner), "error")
			if !tc.wantOK {
				if len(errs) != 1 || errs[0]["message"] != projectTextTowerLegacy || r.m.st.Homes[towerJob] == nil {
					t.Fatalf("expected legacy refusal, got errs=%v home=%v", errs, r.m.st.Homes[towerJob] != nil)
				}
				return
			}
			if len(errs) != 0 || r.m.st.Homes[towerJob] != nil {
				t.Fatalf("unexpected refusal: errs=%v home=%v", errs, r.m.st.Homes[towerJob] != nil)
			}
			if len(led.items) != len(tc.wantItems) {
				t.Fatalf("refunded players: got %v, want %v", led.items, tc.wantItems)
			}
			for pid, want := range tc.wantItems {
				got := led.items[pid]
				if len(got) != len(want) {
					t.Fatalf("player %d: got %v, want %v", pid, got, want)
				}
				for k, n := range want {
					if got[k] != n {
						t.Fatalf("player %d item %s: got %d, want %d", pid, k, got[k], n)
					}
				}
			}
		})
	}
}

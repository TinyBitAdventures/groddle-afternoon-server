package main

import (
	"path/filepath"
	"testing"
	"time"
)

// I555 (Austin Option A): adaptive per-member contribution cap by active group size + 1.25x scaled
// totals over #1548 (2.5x original, e.g. 120 Beers at 12 active members) with 12-hour lift safety
// valve and backward compatibility for already-rolled requests on disk.

func TestHallGoalsCapAdaptiveTiersI555(t *testing.T) {
	hallGoalsOnFor(t)

	// Verify exact adaptive percentages and integer ceiling math (including target=70 where
	// float64(70)*0.40 = 28.000000000000004 must still yield 28, not 29).
	cases := []struct {
		active   int
		wantPct  int64
		capOn100 int64 // 0 means uncapped
		capOn70  int64
	}{
		{active: 1, wantPct: 0, capOn100: 0, capOn70: 0},
		{active: 2, wantPct: 65, capOn100: 65, capOn70: 46},
		{active: 3, wantPct: 50, capOn100: 50, capOn70: 35},
		{active: 4, wantPct: 40, capOn100: 40, capOn70: 28},
		{active: 5, wantPct: 30, capOn100: 30, capOn70: 21},
		{active: 6, wantPct: 30, capOn100: 30, capOn70: 21},
		{active: 7, wantPct: 30, capOn100: 30, capOn70: 21},
		{active: 8, wantPct: 25, capOn100: 25, capOn70: 18},
		{active: 10, wantPct: 25, capOn100: 25, capOn70: 18},
		{active: 12, wantPct: 25, capOn100: 25, capOn70: 18},
	}

	for _, tc := range cases {
		if got := hallGoalsCapPercent(int64(tc.active)); got != tc.wantPct {
			t.Fatalf("active=%d: hallGoalsCapPercent = %d, want %d", tc.active, got, tc.wantPct)
		}

		r := newHallGoalsRig(t, "")
		hgCapStart(r)
		ada := r.at(hgAda, "Ada", hgHall)
		r.goals(ada)
		hgSeedActive(r, tc.active)

		for _, pair := range []struct {
			target  int64
			wantCap int64
		}{{100, tc.capOn100}, {70, tc.capOn70}} {
			r.setReq("alph_planks", pair.target)
			req := hgReq(r.goals(ada))
			if pair.wantCap == 0 {
				if req["cap"] != nil || req["capLeft"] != nil || req["capLiftsAt"] != nil {
					t.Fatalf("active=%d target=%d: expected uncapped, got %v", tc.active, pair.target, req)
				}
				continue
			}
			if gotCap, ok := req["cap"].(float64); !ok || int64(gotCap) != pair.wantCap {
				t.Fatalf("active=%d target=%d: cap = %v, want %d", tc.active, pair.target, req["cap"], pair.wantCap)
			}
			if gotLeft, ok := req["capLeft"].(float64); !ok || int64(gotLeft) != pair.wantCap {
				t.Fatalf("active=%d target=%d: capLeft = %v, want %d", tc.active, pair.target, req["capLeft"], pair.wantCap)
			}
		}
	}
}

func TestHallGoalsSoloHallCanFinishWithoutWaitingI555(t *testing.T) {
	hallGoalsOnFor(t)
	r := newHallGoalsRig(t, "")
	hgCapStart(r)
	ada := r.at(hgAda, "Ada", hgHall)
	r.goals(ada) // only 1 active member
	r.setReq("friendly_beer", 20)

	// Solo member gives the full 20 right away inside the first 12 hours — never blocked!
	r.do(ada, map[string]any{"t": "hall_req_give", "group": hgGroup, "op": "hreq-00000000000055a1", "class": "beer", "n": 20})
	r.settle()
	s := said(drain(ada))
	if len(s) != 1 || s[0]["ok"] != true || s[0]["n"].(float64) != 20 || s[0]["capped"] != nil {
		t.Fatalf("solo hall give: %v", s)
	}
	req := hgReq(r.goals(ada))
	if req["total"].(float64) != 20 || req["done"].(float64) <= 0 {
		t.Fatalf("solo hall should finish immediately: %v", req)
	}
}

func TestHallGoalsTwoMemberGroupCutsPartialAndFinishesTogetherI555(t *testing.T) {
	hallGoalsOnFor(t)
	r := newHallGoalsRig(t, "")
	hgCapStart(r)
	ada := r.at(hgAda, "Ada", hgHall)
	bo := r.at(hgBo, "Bo", hgLot)
	r.goals(ada)
	r.goals(bo) // 2 active members -> 65% cap
	r.setReq("friendly_beer", 40) // cap = ceil(40 * 0.65) = 26

	// Ada tries to give all 40: cut cleanly to 26.
	r.do(ada, map[string]any{"t": "hall_req_give", "group": hgGroup, "op": "hreq-00000000000055b1", "class": "beer", "n": 40})
	r.settle()
	s := said(drain(ada))
	if len(s) != 1 || s[0]["ok"] != true || s[0]["n"].(float64) != 26 || s[0]["capped"] != true {
		t.Fatalf("Ada cut to 65%% share (26): %v", s)
	}
	// Ada cannot give more while capped.
	r.do(ada, map[string]any{"t": "hall_req_give", "group": hgGroup, "op": "hreq-00000000000055b2", "class": "beer", "n": 1})
	r.settle()
	if s := said(drain(ada)); len(s) != 1 || s[0]["why"] != "cap" {
		t.Fatalf("Ada past 65%% share: %v", s)
	}
	// Bo gives the remaining 14 (well within Bo's 26 cap) and finishes the project right away!
	r.do(bo, map[string]any{"t": "hall_req_give", "group": hgGroup, "op": "hreq-00000000000055b3", "class": "beer", "n": 14})
	r.settle()
	if s := said(drain(bo)); len(s) != 1 || s[0]["ok"] != true || s[0]["n"].(float64) != 14 {
		t.Fatalf("Bo finishes: %v", s)
	}
	req := hgReq(r.goals(ada))
	if req["total"].(float64) != 40 || req["done"].(float64) <= 0 {
		t.Fatalf("two-member group finished: %v", req)
	}
}

func TestHallGoalsTotalsAndBackwardCompatI555(t *testing.T) {
	hallGoalsOnFor(t)
	path := filepath.Join(t.TempDir(), "goals-i555.json")
	r := newHallGoalsRig(t, path)
	start := hgCapStart(r)
	ada := r.at(hgAda, "Ada", hgHall)
	r.goals(ada)

	// Verify scaled totals in the embedded table: friendly_beer per=10 -> 20 (min 2) to 120 (max 12).
	beer, ok := r.g.byID["friendly_beer"]
	if !ok || beer.Per != 10 {
		t.Fatalf("friendly_beer per = %+v, want 10", beer)
	}
	if got := r.g.target(beer, 1); got != 20 {
		t.Fatalf("friendly_beer target(1) = %d, want 20", got)
	}
	if got := r.g.target(beer, 12); got != 120 {
		t.Fatalf("friendly_beer target(12) = %d, want 120", got)
	}

	// Simulate an already-rolled in-progress goal from before I555 (e.g. target=48, total=12) persisted on disk.
	hgSeedActive(r, 4) // 4 active -> 40% cap
	r.setReq("friendly_beer", 48)
	r.do(ada, map[string]any{"t": "hall_req_give", "group": hgGroup, "op": "hreq-00000000000055c1", "class": "beer", "n": 12})
	r.settle()
	drain(ada)
	r.hub.mu.Lock()
	r.g.saveNow()
	r.hub.mu.Unlock()
	flushStateWrites(path)

	// Reload: persisted target=48 and total=12 remain intact, adaptive 40% cap = ceil(48*0.40) = 20, capLeft = 8.
	r2 := newHallGoalsRig(t, path)
	r2.now = r.now
	ada2 := r2.at(hgAda, "Ada", hgHall)
	req := hgReq(r2.goals(ada2))
	if req["target"].(float64) != 48 || req["total"].(float64) != 12 || req["cap"].(float64) != 20 || req["capLeft"].(float64) != 8 {
		t.Fatalf("reloaded in-progress goal: %v", req)
	}

	// 12-hour lift safety valve still lifts the adaptive cap so a stalled group can always finish.
	r2.now = time.UnixMilli(start + 12*time.Hour.Milliseconds())
	r2.do(ada2, map[string]any{"t": "hall_req_give", "group": hgGroup, "op": "hreq-00000000000055c2", "class": "beer", "n": 36})
	r2.settle()
	if s := said(drain(ada2)); len(s) != 1 || s[0]["ok"] != true || s[0]["n"].(float64) != 36 {
		t.Fatalf("after 12h lift: %v", s)
	}
	if req := hgReq(r2.goals(ada2)); req["done"].(float64) <= 0 || req["total"].(float64) != 48 {
		t.Fatalf("finished after 12h lift: %v", req)
	}
}

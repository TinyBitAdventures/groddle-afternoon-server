package main

import (
	"path/filepath"
	"testing"
	"time"
)

// A reward for something that ended while its player was away: the ledger has it at once, and the page is told
// at their next visit however late, over restarts, until it says it has saved it. (The site's side: its
// Ledger::pending waits too, the game's tests/ledger-owed-waits.test.js.)
func TestAFeatRewardWaitsForAPlayerWhoIsAwayAMonth(t *testing.T) {
	start := featRunStart(t, featTableForTest(t), "tottlys_toys")
	led := newFakeFeatLedger()
	path := filepath.Join(t.TempDir(), "feats.json")
	r := newFeatRig(t, path, led, start.Add(time.Hour), nil)
	a, b := r.player(1, "Ada"), r.player(2, "Bo")
	for i := 0; i < 3; i++ {
		r.add(a, "tottlys_toys", 10)
		r.now = r.now.Add(30 * time.Second)
	}
	r.hub.Disconnect(a)
	r.now = start.Add(25 * time.Hour)
	r.do(b, map[string]any{"t": "feat_sync"})
	r.fire(0)
	if led.currants[1] != 170 {
		t.Fatalf("credited while away: %v", led.currants)
	}
	for _, days := range []int{3, 30} {
		again := newFeatRig(t, path, led, r.now.Add(time.Duration(days)*24*time.Hour), nil)
		rw := kinds(drain(again.player(1, "Ada")), "feat_reward")
		if len(rw) != 1 || num(rw[0]["rewards"].(map[string]any)["currants"]) != 170 {
			t.Fatalf("%d days later: %v", days, rw)
		}
	}
	if len(led.calls) != 1 {
		t.Fatalf("one credit: %v", led.calls)
	}
}

func TestAProjectRewardWaitsForAPlayerWhoIsAwayAMonth(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	now := time.Unix(1_800_000_000, 0)
	r := newProjRig(t, path, newFakeProjectLedger(), now)
	id := "job-r-street-7-1-abc-1"
	r.m.owe(1, id, map[string]any{"t": "project_reward", "id": id, "job": "street-7"})
	r.m.save()
	for _, days := range []int{3, 30} {
		again := newProjRig(t, path, newFakeProjectLedger(), now.Add(time.Duration(days)*24*time.Hour))
		a := again.player(1, "Ada", "GTEST")
		if rw := kinds(drain(a), "project_reward"); len(rw) != 1 || rw[0]["id"] != id {
			t.Fatalf("%d days later: %v", days, rw)
		}
	}
}

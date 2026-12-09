package main

import (
	"encoding/json"
	"testing"
	"time"
)

// #1120: a player who put into a Feat on an earlier run (Feats come round every 11 days) counts on this
// run and was told nothing: feat_first goes once ever (inc_feats.js 53-84, where each Feat ran once).
// Now the first count of each run brings feat_run_first with the vog_text's remaining, and no badge again.
func TestFeatRunFirstTellsAReturningContributorOncePerRun(t *testing.T) {
	table := featTableForTest(t)
	start := featRunStart(t, table, "animal_love")
	r := newFeatRig(t, "", newFakeFeatLedger(), start.Add(10*time.Minute), nil)
	// Ada put into animal_love on its last run; Bo never has.
	r.m.st.Ever[1] = []string{"animal_love"}
	r.m.st.Rewarded[1] = []string{"animal_love"}
	a := r.player(1, "Ada")
	b := r.player(2, "Bo")
	drain(a)
	drain(b)
	add := func(cl *Client, n int64) []map[string]any {
		raw, _ := json.Marshal(map[string]any{"t": "feat_add", "feat": "animal_love", "n": n})
		r.hub.Handle(cl, raw)
		return drain(cl)
	}

	msgs := add(a, 3)
	rf := kinds(msgs, "feat_run_first")
	if len(rf) != 1 || rf[0]["feat"] != "animal_love" || num(rf[0]["run"]) != num(kinds(msgs, "feat_counted")[0]["run"]) || num(rf[0]["remaining"]) != 147 {
		t.Fatalf("Ada's first count this run is told, with what is left to the goal (150 - 3): %v", msgs)
	}
	r.do(a, map[string]any{"t": "feat_sync"})
	if f := kinds(drain(a), "feat_first"); len(f) != 0 {
		t.Fatalf("no badge again: feat_first stays once ever: %v", f)
	}
	r.now = r.now.Add(time.Minute)
	if again := kinds(add(a, 1), "feat_run_first"); len(again) != 0 {
		t.Fatalf("once a run: %v", again)
	}

	// A first contribution ever is feat_first's (the badges and the line), not feat_run_first's.
	msgs = add(b, 2)
	if len(kinds(msgs, "feat_run_first")) != 0 {
		t.Fatalf("Bo's first ever: feat_first says it: %v", msgs)
	}
	r.do(b, map[string]any{"t": "feat_sync"})
	if f := kinds(drain(b), "feat_first"); len(f) != 1 {
		t.Fatalf("Bo's feat_first: %v", f)
	}

}

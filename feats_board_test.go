package main

import (
	"fmt"
	"testing"
	"time"
)

// #1526: everyone who contributed to a Feat, in place order, to the player who asks (feat_board), for
// today's Feat and the one that ended last; feat_state and feat_progress stay the top five.
func TestFeatBoardListsEveryContributorInPlaceOrder(t *testing.T) {
	table := featTableForTest(t)
	start := featRunStart(t, table, "animal_love")
	r := newFeatRig(t, "", newFakeFeatLedger(), start.Add(10*time.Minute), nil)
	players := []*Client{}
	for i := int64(1); i <= 8; i++ {
		players = append(players, r.player(i, fmt.Sprintf("P%d", i)))
	}
	// P1 adds 1, P2 2, ... P8 8 (each its own burst: 8 is under animal_love's burst of 10).
	for i, cl := range players {
		drain(cl)
		r.add(cl, "animal_love", int64(i+1))
	}
	a := players[0]
	drain(a)
	r.do(a, map[string]any{"t": "feat_board"})
	b := kinds(drain(a), "feat_board")
	if len(b) != 1 || b[0]["which"] != "run" || b[0]["feat"] != "animal_love" || num(b[0]["count"]) != 8 || b[0]["partial"] != nil {
		t.Fatalf("today's board: %v", b)
	}
	rows := b[0]["rows"].([]any)
	if len(rows) != 8 {
		t.Fatalf("all eight, not five: %v", rows)
	}
	first, lastRow := rows[0].(map[string]any), rows[7].(map[string]any)
	if first["name"] != "P8" || num(first["n"]) != 8 || lastRow["name"] != "P1" || num(lastRow["n"]) != 1 {
		t.Fatalf("most first: %v", rows)
	}
	// Asked again at once: dropped (one a second); a second later, answered.
	r.do(a, map[string]any{"t": "feat_board"})
	if len(kinds(drain(a), "feat_board")) != 0 {
		t.Fatal("one board a second")
	}
	r.now = r.now.Add(1100 * time.Millisecond)
	r.do(a, map[string]any{"t": "feat_board"})
	if len(kinds(drain(a), "feat_board")) != 1 {
		t.Fatal("a second later it answers")
	}
	// Only the asker hears it; progress stays the top five.
	r.fire(2 * time.Second)
	for _, p := range kinds(drain(players[1]), "feat_progress") {
		if len(p["top"].([]any)) != 5 {
			t.Fatalf("progress carries five: %v", p["top"])
		}
	}
	if len(kinds(drain(players[1]), "feat_board")) != 0 {
		t.Fatal("nobody else hears a board")
	}

	// The day ends: the whole list is kept for "last", but feat_state's last carries only the top five.
	r.now = start.Add(24*time.Hour + time.Minute)
	r.fire(48 * time.Hour)
	if got := len(r.m.st.Last.All); got != 8 {
		t.Fatalf("the ended Feat keeps all eight: %d", got)
	}
	drain(a)
	r.do(a, map[string]any{"t": "feat_sync"})
	st := kinds(drain(a), "feat_state")
	if len(st) != 1 {
		t.Fatalf("a feat_state: %v", st)
	}
	if l := st[0]["last"].(map[string]any); l["all"] != nil || len(l["top"].([]any)) != 5 {
		t.Fatalf("feat_state's last is the top five only: %v", l)
	}
	r.now = r.now.Add(1100 * time.Millisecond)
	r.do(a, map[string]any{"t": "feat_board", "which": "last"})
	lb := kinds(drain(a), "feat_board")
	if len(lb) != 1 || lb[0]["which"] != "last" || lb[0]["feat"] != "animal_love" || len(lb[0]["rows"].([]any)) != 8 || lb[0]["partial"] != nil {
		t.Fatalf("yesterday's whole board: %v", lb)
	}
	// A Feat that ended before the list was kept: the top five, marked partial.
	r.m.st.Last.All = nil
	r.now = r.now.Add(1100 * time.Millisecond)
	r.do(a, map[string]any{"t": "feat_board", "which": "last"})
	pb := kinds(drain(a), "feat_board")
	if len(pb) != 1 || len(pb[0]["rows"].([]any)) != 5 || pb[0]["partial"] != true {
		t.Fatalf("an older Feat: its top five, partial: %v", pb)
	}
}

package main

import (
	"testing"
	"time"
)

// The game's Map pin on Groddle Forest Junction and the Calendar's Glitchmas line come from the tree's row.
// Online the row reached only players on the Junction (project_street, project_state to the board's
// street), so a player saw neither until they had been there once. Now every sync carries it and every
// change goes to everyone online, wherever they stand.
func TestTreeRowReachesPlayersOnEveryStreet(t *testing.T) {
	r := newTreeRig(t, pacific(2026, time.December, 11, 23, 0), 20)
	const id = "xmas-tree-2026"
	far := r.player(1, "Ada", projBoard) // another street (job 62's board)
	drain(far)
	if !r.fire(time.Hour) {
		t.Fatal("a timer wakes the module at midnight Pacific")
	}
	if r.m.st.Seasons[id] == nil {
		t.Fatal("this year's tree is set out at the opening")
	}
	if row := lastRow(t, drain(far), id); row == nil {
		t.Fatal("a player on another street hears the tree set out")
	}
	// A player who connects after the opening, anywhere: the sync carries the tree's row.
	b := r.player(2, "Bo", projBoard)
	msgs := drain(b)
	row := lastRow(t, msgs, id)
	if int(num(row["phase"])) != 0 {
		t.Fatalf("the tree's row on a sync from another street: %v", row)
	}
	for _, m := range kinds(msgs, "project_street") {
		if m["jobs"].(map[string]any)[id] != nil {
			t.Fatalf("not on that street's own board: %v", m)
		}
	}
	// On the Junction itself it comes once, in project_street, as before.
	c := r.player(3, "Cy", treeStreet)
	jm := drain(c)
	street := kinds(jm, "project_street")
	if len(street) != 1 || street[0]["jobs"].(map[string]any)[id] == nil {
		t.Fatalf("the tree's board on a join to the Junction: %v", street)
	}
	for _, m := range kinds(jm, "project_state") {
		if m["job"] == id {
			t.Fatalf("no second copy on the Junction: %v", m)
		}
	}
	// A change on the Junction reaches the far players too, each with their own share.
	r.led.items[3] = map[string]int64{"plank": 5}
	r.now = r.now.Add(time.Second)
	r.do(c, map[string]any{"t": "project_give", "job": id, "req": "gx101", "n": 1})
	r.settle()
	if errs := errorsOf(drain(c)); len(errs) != 0 {
		t.Fatalf("a plank for the tree: %v", errs)
	}
	for _, p := range []*Client{far, b} {
		row := lastRow(t, drain(p), id)
		if num(row["got"].(map[string]any)["gx101"]) != 1 {
			t.Fatalf("the plank reaches a player on another street: %v", row)
		}
	}
}

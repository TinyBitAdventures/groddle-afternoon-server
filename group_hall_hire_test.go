package main

import (
	"testing"
	"time"
)

// Austin 2026-12-08: Hire a hand for halls online (ours, inventions hall-hire-online). Two players: the claimer's group and an outsider.
func TestHallHireAHandBetweenTwoPlayers(t *testing.T) {
	r, _, a, b := hallClaimed(t, "")
	// Bucket 1's work (r1024: 2 units at base cost 14) is shut until its items are in.
	r.led.currants[2] = 1000
	r.now = r.now.Add(time.Second)
	r.do(b, map[string]any{"t": "project_hire", "job": hallJob, "req": "r1024", "max": 28})
	if got := errorsOf(drain(b)); len(got) != 1 || got[0] != projectTextEarlier || r.led.currants[2] != 1000 {
		t.Fatalf("not open yet: %v %d", got, r.led.currants[2])
	}
	r.giveBucket("1", a, b)
	drain(a)
	drain(b)
	q := reqOf(r, "r1024")
	cost := q.Need * q.Cost
	// The price Bea saw was lower: nothing moves.
	r.now = r.now.Add(time.Second)
	r.do(b, map[string]any{"t": "project_hire", "job": hallJob, "req": "r1024", "max": cost - 1})
	if got := errorsOf(drain(b)); len(got) != 1 || got[0] != projectTextHirePrice || r.led.currants[2] != 1000 {
		t.Fatalf("price: %v", got)
	}
	// Ada does one unit herself; Bea (an outsider) hires the one left, at its base cost.
	r.now = r.now.Add(2 * time.Second)
	r.do(a, map[string]any{"t": "project_work", "job": hallJob, "req": "r1024"})
	drain(a)
	r.now = r.now.Add(time.Second)
	r.do(b, map[string]any{"t": "project_hire", "job": hallJob, "req": "r1024", "max": cost})
	r.settle()
	msgs := drain(b)
	given := kinds(msgs, "project_given")
	if len(given) != 1 || given[0]["hire"] != true || num(given[0]["units"]) != 1 || num(given[0]["currants"]) != float64(q.Cost) || r.led.currants[2] != 1000-q.Cost {
		t.Fatalf("hired: %v (ledger %d)", msgs, r.led.currants[2])
	}
	row := r.m.st.Jobs[hallJob]
	if row.Got["r1024"] != q.Need || len(row.held) != 0 {
		t.Fatalf("the units counted: %v held %v", row.Got, row.held)
	}
	if row.Gave[2]["$"] != q.Cost {
		t.Fatalf("Bea's hire is hers to get back: %v", row.Gave)
	}
	// Ada's board sees the work done, and Bea's share.
	seen := lastRow(t, drain(a), hallJob)
	if num(seen["got"].(map[string]any)["r1024"]) != float64(q.Need) {
		t.Fatalf("Ada sees it: %v", seen["got"])
	}
	// Nothing left to hire there; and a player who can't pay is refused cleanly.
	r.now = r.now.Add(time.Second)
	r.do(b, map[string]any{"t": "project_hire", "job": hallJob, "req": "r1024", "max": cost})
	if got := errorsOf(drain(b)); len(got) != 1 || got[0] != projectTextWorkDone {
		t.Fatalf("done: %v", got)
	}
	q2 := reqOf(r, "r1025")
	r.led.currants[1] = 1
	r.now = r.now.Add(time.Second)
	r.do(a, map[string]any{"t": "project_hire", "job": hallJob, "req": "r1025", "max": q2.Need * q2.Cost})
	r.settle()
	msgs = drain(a)
	if got := errorsOf(msgs); len(got) != 1 || got[0] != projectTextHireCurrants(q2.Need*q2.Cost) {
		t.Fatalf("can't pay: %v", got)
	}
	if row.Got["r1025"] != 0 || len(row.held) != 0 || r.led.currants[1] != 1 {
		t.Fatalf("nothing moved: %v %v %d", row.Got, row.held, r.led.currants[1])
	}
	// A street project is not a hall: no hire there.
	c := r.player(3, "Cy", projBoard)
	r.do(c, map[string]any{"t": "project_hire", "job": projJobID, "req": "r1", "max": 99})
	if got := errorsOf(drain(c)); len(got) != 1 || (got[0] != projectTextNoHire && got[0] != projectTextNoWork) {
		t.Fatalf("not a hall: %v", got)
	}
}

// Hire works in the hall's second phase too (no clock there), and pays nothing once the phase is over.
func TestHallHireInTheSecondPhase(t *testing.T) {
	r, _, a, b := hallClaimed(t, "")
	r.fill(a, hallJob)
	if r.m.st.Jobs[hallJob].Phase != 1 {
		t.Fatal("phase 1 done")
	}
	if r.m.st.Jobs[hallJob].Gave != nil {
		t.Fatalf("what goes back is the current phase's: %v", r.m.st.Jobs[hallJob].Gave)
	}
	r.led.currants[2] = 5000
	r.now = r.now.Add(10 * time.Second)
	r.do(b, map[string]any{"t": "project_hire", "job": hallJob, "req": "r814", "max": 99999})
	if got := errorsOf(drain(b)); len(got) != 1 || got[0] != projectTextDelayed {
		t.Fatalf("the phase waits its 300 s: %v", got)
	}
	r.now = r.now.Add(301 * time.Second)
	r.giveBucket("1", a)
	q := reqOf(r, "r814")
	r.now = r.now.Add(time.Second)
	r.do(b, map[string]any{"t": "project_hire", "job": hallJob, "req": "r814", "max": q.Need * q.Cost})
	r.settle()
	if got := kinds(drain(b), "project_given"); len(got) != 1 || r.led.currants[2] != 5000-q.Need*q.Cost || r.m.st.Jobs[hallJob].Got["r814"] != q.Need {
		t.Fatalf("hired in phase 2: %v %d", got, r.led.currants[2])
	}
}

func reqOf(r *projRig, id string) projReq {
	job := r.m.t.Jobs[hallJob]
	for ph := range job.Phases {
		cls, _ := r.m.t.class(job, ph)
		for _, q := range cls.Reqs {
			if q.ID == id {
				return q
			}
		}
	}
	return projReq{}
}

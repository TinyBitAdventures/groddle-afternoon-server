package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// #962 (Austin 2026-12-04, "close"): the subway streets count as built for every player since
// 2026-11-02, but two of their projects were started before that (Somewhat Sump, job 61; Tallish
// Crest, job 27) and stayed open in the server forever. On load they are closed like
// buildFromStart's roads: the row kept, nothing paid, no street rest, nothing featured; and no
// exempt road's board takes anything (the game already hides it).

func TestExemptStartedProjectsCloseOnLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	saved := `{"jobs":{` +
		`"61":{"phase":0,"got":{"r124":15},"per":[{"mine":[{"id":500,"name":"Ann","cost":919}]}],"started":1700000000000},` +
		`"27":{"phase":0,"got":{"r1":16},"per":[{"mine":[{"id":520,"name":"Bea","cost":95}]}],"started":1700000000000},` +
		`"62":{"phase":0,"got":{"r9":2},"per":[{"mine":[{"id":7,"name":"Cy","cost":12}]}],"started":1700000000000}` +
		`},"rest":{},"gives":{},"credits":{},"owed":{},"seq":1}`
	if err := os.WriteFile(path, []byte(saved), 0o600); err != nil {
		t.Fatal(err)
	}
	start := time.Unix(1_700_000_100, 0)
	r := newProjRig(t, path, newFakeProjectLedger(), start)
	for _, id := range []string{"27", "61"} {
		if !r.m.t.Jobs[id].Exempt {
			t.Fatalf("the table marks %s exempt", id)
		}
	}
	sump := r.m.st.Jobs["61"]
	if sump.Done != start.UnixMilli() || sump.Got["r124"] != 15 || len(sump.Per) != 1 || sump.Per[0].Mine[0].Cost != 919 {
		t.Fatalf("Somewhat Sump closed on load, what was given kept: %+v", sump)
	}
	if crest := r.m.st.Jobs["27"]; crest.Done != start.UnixMilli() || crest.Got["r1"] != 16 {
		t.Fatalf("Tallish Crest closed on load: %+v", crest)
	}
	if slough := r.m.st.Jobs["62"]; slough.Done != 0 {
		t.Fatalf("a road that is not exempt stays open: %+v", slough)
	}
	for id, job := range r.m.t.Jobs {
		if job.Exempt && id != "27" && id != "61" {
			if row := r.m.st.Jobs[id]; row != nil {
				t.Fatalf("an exempt road never started stays absent: %s %+v", id, row)
			}
		}
	}
	if len(r.m.st.Credits) != 0 || len(r.m.st.Owed) != 0 || len(r.m.st.Rest) != 0 {
		t.Fatalf("no rewards and no street rest: %+v %+v %+v", r.m.st.Credits, r.m.st.Owed, r.m.st.Rest)
	}
	if f := r.m.st.Featured; f != nil && (f.Job == "27" || f.Job == "61") {
		t.Fatalf("an exempt road is never featured: %+v", f)
	}
	// Again: nothing changes the second time (the same done time).
	r2 := newProjRig(t, path, newFakeProjectLedger(), start.Add(time.Hour))
	for _, id := range []string{"27", "61"} {
		if got := r2.m.st.Jobs[id].Done; got != start.UnixMilli() {
			t.Fatalf("idempotent: %s done %d, want %d", id, got, start.UnixMilli())
		}
	}
	if left := r2.m.closeExempt(); len(left) != 0 {
		t.Fatalf("nothing left to close: %v", left)
	}
}

func TestExemptRoadBoardTakesNothing(t *testing.T) {
	led := newFakeProjectLedger()
	r := newProjRig(t, "", led, time.Unix(1_700_000_000, 0))
	for _, id := range []string{"27", "61", "488"} { // two started on live, one never started
		job := r.m.t.Jobs[id]
		c := r.player(int64(len(id)+100), "Ada", job.Offer[0])
		drain(c)
		r.do(c, map[string]any{"t": "project_give", "job": id, "req": "r1", "n": 1})
		r.do(c, map[string]any{"t": "project_give", "job": id, "req": "r1", "currants": 10})
		r.do(c, map[string]any{"t": "project_work", "job": id, "req": "r1"})
		r.settle()
		e := kinds(drain(c), "error")
		if len(e) != 3 {
			t.Fatalf("%s: three refusals: %v", id, e)
		}
		for _, m := range e {
			if m["message"] != projectTextDone {
				t.Fatalf("%s: refused as finished: %v", id, m)
			}
		}
		if row := r.m.st.Jobs[id]; row != nil {
			t.Fatalf("%s: no row started: %+v", id, row)
		}
	}
	if len(led.calls) != 0 || len(r.m.st.Gives) != 0 {
		t.Fatalf("nothing asked of the ledger: %v %v", led.calls, r.m.st.Gives)
	}
}

package main

// "Tell me when it opens" (project_bells.go, I469), on the featured project's small world: job 3 (Ex Lane, two
// phases, 60 s apart, its board on GZ) is the one with a phase that opens later.

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

type openMsg struct {
	OID  string `json:"oid"`
	Away bool   `json:"away"`
	Jobs []struct {
		Job    string `json:"job"`
		Phase  int    `json:"phase"`
		Phases int    `json:"phases"`
	} `json:"jobs"`
}

func opens(t *testing.T, cl *Client) []openMsg {
	t.Helper()
	var out []openMsg
	for _, f := range drain(cl) {
		if f["t"] != "project_open" {
			continue
		}
		b, _ := json.Marshal(f)
		var m openMsg
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		out = append(out, m)
	}
	return out
}

// finish puts everything phase 1 of job needs in, by one player (nobody's rewards matter here).
func (r *fpRig) finish(job string) {
	r.hub.mu.Lock()
	defer r.hub.mu.Unlock()
	row := r.m.row(job)
	if row.Started == 0 {
		row.Started = r.m.ms()
	}
	row.Got["r1"] = 10
	r.m.settleIfComplete(job, 9)
}

func (r *fpRig) bells(player int64) []string {
	r.hub.mu.Lock()
	defer r.hub.mu.Unlock()
	return r.m.bellsOf(player)
}

// ring runs the bell's own timer (as the hub does, its lock held), the clock moved to when it is set for.
func (r *fpRig) ring(after time.Duration) {
	r.now = r.now.Add(after)
	r.hub.mu.Lock()
	defer r.hub.mu.Unlock()
	r.m.bellAt, r.m.bellOff = 0, nil
	r.m.bellsCheck()
}

func TestBellStartsOffAndHelpingDoesNotTurnItOn(t *testing.T) {
	r := newFpRig(t, "")
	ada := r.player(1, "Ada", "GZ")
	r.do(ada, map[string]any{"t": "project_give", "job": "3", "req": "r1", "n": 3})
	if got := r.bells(1); len(got) != 0 {
		t.Fatalf("bells %v, want none", got)
	}
	r.do(ada, map[string]any{"t": "project_sync"})
	var world map[string]any
	for _, f := range drain(ada) {
		if f["t"] == "project_world" {
			world = f
		}
	}
	if b, ok := world["bells"].([]any); !ok || len(b) != 0 || world["bellMax"] != float64(projectBellMax) {
		t.Fatalf("project_world bells %v max %v", world["bells"], world["bellMax"])
	}
}

func TestBellRingsOnceForAnOnlinePlayerByTheServersClock(t *testing.T) {
	r := newFpRig(t, "")
	ada := r.player(1, "Ada", "GY")
	r.do(ada, map[string]any{"t": "project_bell", "job": "3", "on": true})
	if got := r.bells(1); !reflect.DeepEqual(got, []string{"3"}) {
		t.Fatalf("bells %v", got)
	}
	r.finish("3")
	if got := opens(t, ada); len(got) != 0 {
		t.Fatalf("told while the phase still waits: %+v", got)
	}
	if want := r.now.UnixMilli() + 60_000; r.m.bellAt != want {
		t.Fatalf("timer for %d, want the phase's own Ready %d", r.m.bellAt, want)
	}
	r.ring(59 * time.Second) // early: nothing
	if got := opens(t, ada); len(got) != 0 {
		t.Fatalf("told early: %+v", got)
	}
	r.ring(time.Second)
	got := opens(t, ada)
	if len(got) != 1 || got[0].Away || len(got[0].Jobs) != 1 || got[0].Jobs[0].Job != "3" || got[0].Jobs[0].Phase != 1 || got[0].Jobs[0].Phases != 2 {
		t.Fatalf("opened: %+v", got)
	}
	r.ring(time.Hour)
	r.do(ada, map[string]any{"t": "owed_ack", "id": got[0].OID})
	r.do(ada, map[string]any{"t": "project_sync"})
	if again := opens(t, ada); len(again) != 0 {
		t.Fatalf("told twice: %+v", again)
	}
	// That was its last phase: nothing is left to open, so the bell went off by itself.
	if b := r.bells(1); len(b) != 0 {
		t.Fatalf("bells after the last phase opened: %v", b)
	}
}

func TestBellHeldForAPlayerWhoWasAwayInOneMessage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	r := newFpRig(t, path)
	r.hub.mu.Lock()
	j := r.m.t.Jobs["2"] // a second project with a later phase
	j.Phases = append(j.Phases, projPhaseDef{C: "c1", Delay: 30})
	r.m.t.Jobs["2"] = j
	r.hub.mu.Unlock()
	ada := r.player(1, "Ada", "GY")
	r.do(ada, map[string]any{"t": "project_bell", "job": "2", "on": true})
	r.do(ada, map[string]any{"t": "project_bell", "job": "3", "on": true})
	r.hub.Disconnect(ada)
	r.finish("2")
	r.finish("3")
	r.ring(30 * time.Second)
	r.ring(30 * time.Second)
	r.hub.mu.Lock()
	rung := len(r.m.st.Bells[1].Rung)
	r.hub.mu.Unlock()
	if rung != 2 {
		t.Fatalf("%d kept for the player who is away, want 2", rung)
	}
	back := r.player(1, "Ada", "GY")
	got := opens(t, back)
	if len(got) != 1 || !got[0].Away || len(got[0].Jobs) != 2 {
		t.Fatalf("at sign in: %+v", got)
	}
	r.do(back, map[string]any{"t": "owed_ack", "id": got[0].OID})
	r.do(back, map[string]any{"t": "project_sync"})
	if again := opens(t, back); len(again) != 0 {
		t.Fatalf("told twice: %+v", again)
	}
}

func TestBellNewsThatIsOverIsNotTold(t *testing.T) {
	r := newFpRig(t, "")
	ada := r.player(1, "Ada", "GY")
	r.do(ada, map[string]any{"t": "project_bell", "job": "3", "on": true})
	r.hub.Disconnect(ada)
	r.finish("3")
	r.ring(time.Minute)
	r.finish("3") // the last phase: Ex Lane is built before Ada is back
	back := r.player(1, "Ada", "GY")
	if got := opens(t, back); len(got) != 0 {
		t.Fatalf("told of a finished project: %+v", got)
	}
	if len(r.m.st.Bells) != 0 {
		t.Fatalf("bells kept for a finished project: %+v", r.m.st.Bells)
	}
}

func TestBellSurvivesARestartAndRingsWhatOpenedMeanwhile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	r := newFpRig(t, path)
	ada := r.player(1, "Ada", "GY")
	r.do(ada, map[string]any{"t": "project_bell", "job": "3", "on": true})
	r.finish("3")
	r.hub.mu.Lock()
	r.m.flushSave()
	r.hub.mu.Unlock()
	flushStateWrites(path)
	again := newFpRig(t, path) // its phase opened? not yet: the new server waits for it
	if got := again.bells(1); !reflect.DeepEqual(got, []string{"3"}) {
		t.Fatalf("bells after a restart: %v", got)
	}
	if again.m.bellAt != again.now.UnixMilli()+60_000 {
		t.Fatalf("no timer after a restart: %d", again.m.bellAt)
	}
	again.ring(time.Minute)
	if got := opens(t, again.player(1, "Ada", "GY")); len(got) != 1 {
		t.Fatalf("after a restart: %+v", got)
	}
}

func TestBellRefusals(t *testing.T) {
	r := newFpRig(t, "")
	ada := r.player(1, "Ada", "GY")
	why := func(job string, on bool) string {
		r.now = r.now.Add(time.Second)
		r.do(ada, map[string]any{"t": "project_bell", "job": job, "on": on})
		out := "?"
		for _, f := range drain(ada) {
			if f["t"] == "project_bells" {
				out = fmt.Sprint(f["why"])
			}
		}
		return out
	}
	// One phase (2, 7), an exempt road (4), one built from the start (5), a hall nobody claimed (8), none at all.
	for _, job := range []string{"2", "7", "4", "5", "8", "999"} {
		if got := why(job, true); got != "none" {
			t.Errorf("job %s: %q, want none", job, got)
		}
	}
	if got := why("3", true); got != "" {
		t.Errorf("job 3: %q", got)
	}
	if got := why("3", false); got != "" || len(r.bells(1)) != 0 {
		t.Errorf("off: %q, bells %v", got, r.bells(1))
	}
	// The cap.
	r.hub.mu.Lock()
	for i := 0; i <= projectBellMax; i++ {
		r.m.t.Jobs[fmt.Sprintf("c%d", i)] = r.m.t.Jobs["3"]
	}
	r.hub.mu.Unlock()
	for i := 0; i < projectBellMax; i++ {
		if got := why(fmt.Sprintf("c%d", i), true); got != "" {
			t.Fatalf("bell %d: %q", i, got)
		}
	}
	if got := why(fmt.Sprintf("c%d", projectBellMax), true); got != "full" || len(r.bells(1)) != projectBellMax {
		t.Fatalf("past the cap: %q, %d bells", got, len(r.bells(1)))
	}
}

func TestBellOnARestingStreet(t *testing.T) {
	r := newFpRig(t, "")
	ada := r.player(1, "Ada", "GZ")
	r.finish("2") // Bee Road, built from GY: GY rests for 30 minutes
	r.do(ada, map[string]any{"t": "project_bell", "job": "7", "on": true})
	if got := r.bells(1); !reflect.DeepEqual(got, []string{"7"}) {
		t.Fatalf("a one phase upgrade on a resting street: %v", got)
	}
	r.ring(30 * time.Minute)
	if got := opens(t, ada); len(got) != 1 || got[0].Jobs[0].Job != "7" {
		t.Fatalf("after the rest: %+v", got)
	}
}

func TestBellCardComesWithMineAndANewCleanupRunDropsIt(t *testing.T) {
	r := newFpRig(t, "")
	ada := r.player(1, "Ada", "GY")
	r.do(ada, map[string]any{"t": "project_bell", "job": "3", "on": true})
	drain(ada)
	r.do(ada, map[string]any{"t": "project_sync", "mine": true})
	var mine map[string]any
	for _, f := range drain(ada) {
		if f["t"] == "project_mine" {
			mine, _ = f["jobs"].(map[string]any)
		}
	}
	if mine["3"] == nil {
		t.Fatalf("project_mine has no card for the bell: %v", mine)
	}
	r.hub.mu.Lock()
	r.m.bellsDrop("3")
	r.hub.mu.Unlock()
	if got := r.bells(1); len(got) != 0 {
		t.Fatalf("bells after a new run: %v", got)
	}
}

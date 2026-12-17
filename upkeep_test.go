package main

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Lane upkeep (Austin 2026-12-17): a cleanup each morning (upkeep.go; the game's js/upkeep.js). Saturday a
// restored tower in turn, Sunday to Friday a street; the featured project for everyone; nothing new while the
// featured project is unfinished; sized and capped as a tower restoration's stage.

// upkeepWorld is the live world of 2026-12-17: every street project built, Gregarious Towers restored, nothing featured.
func upkeepWorld(t *testing.T, path string, at time.Time) *projRig {
	r := newProjRig(t, path, newFakeProjectLedger(), at)
	r.m.ledger = nil
	r.m.trusted = true
	r.m.feat.dev = true
	r.m.capFrac = projectCapFraction
	for id, j := range r.m.t.Jobs {
		if (j.Kind == "street" || j.Kind == "upgrade") && j.Tower == "" {
			r.m.row(id).Done = 1
		}
	}
	r.m.st.Towers = map[string]int64{"gregarious": 1}
	r.m.row("apt-gregarious").Done = 1
	r.m.st.Featured = nil
	return r
}

// eastern is a time on the US Eastern clock.
func eastern(y int, mo time.Month, d, h, mi int) time.Time {
	return time.Date(y, mo, d, h, mi, 0, 0, upkeepZone)
}

func (r *projRig) wakeAt(at time.Time) {
	r.now = at
	r.hub.mu.Lock()
	defer r.hub.mu.Unlock()
	r.m.upkeepWake()
}

func (r *projRig) finishFeatured(cl *Client) {
	r.t.Helper()
	f := r.m.st.Featured
	if f == nil {
		r.t.Fatal("nothing featured to finish")
	}
	for i := 0; i < 5; i++ {
		row := r.m.st.Jobs[f.Job]
		if row != nil && row.Done > 0 {
			return
		}
		if row != nil && row.Ready > r.now.UnixMilli() {
			r.now = time.UnixMilli(row.Ready + 1000)
		}
		r.hub.mu.Lock() // straight to the handler: the hub's message limit would drop a long run of these
		r.m.featuredDev(cl, []byte(`{"finish":true}`))
		r.hub.mu.Unlock()
	}
	if row := r.m.st.Jobs[f.Job]; row == nil || row.Done == 0 {
		r.t.Fatalf("%s did not finish: %+v (%v, featuredOK %v)", f.Job, row, drain(cl), r.m.featuredOK(f.Job))
	}
}

func TestUpkeepJobsAreInTheTableAndIdle(t *testing.T) {
	r := upkeepWorld(t, "", eastern(2026, 12, 16, 8, 0))
	towers, streets := r.m.upkeepJobs("tower"), r.m.upkeepJobs("street")
	if len(towers) != 2 || len(streets) != 24 {
		t.Fatalf("cleanups: %d towers, %d streets", len(towers), len(streets))
	}
	for _, id := range append(towers, streets...) {
		if len(id) > 16 {
			t.Fatalf("%s is longer than a message carries", id)
		}
		j := r.m.t.Jobs[id]
		if j.Divisor != 10 || j.Label == "" || len(j.Offer) == 0 {
			t.Fatalf("%s: %+v", id, j)
		}
		if !r.m.shut(id, j) || r.m.featuredOK(id) {
			t.Fatalf("%s is not idle before it runs", id)
		}
		// Each stage is a tower restoration stage's size: about seven players fill it before the 15% cap lifts.
		for ph := range j.Phases {
			cls, _ := r.m.t.class(j, ph)
			var cost int64
			for _, q := range cls.Reqs {
				cost += q.Need * q.Cost
			}
			if cost < 2200 || cost > 3000 {
				t.Fatalf("%s stage %d base cost %d, want a tower stage's (about 2,700)", id, ph+1, cost)
			}
		}
		if f := r.m.capFractionFor(j); f != projectTowerCapFraction {
			t.Fatalf("%s capped at %v, want the towers' %v", id, f, projectTowerCapFraction)
		}
	}
	if j := r.m.t.Jobs["clean-gregarious"]; j.Upkeep != "tower" || j.Of != "gregarious" || len(j.Phases) != 3 || j.Phases[1].Delay != 28800 {
		t.Fatalf("the tower cleanup: %+v", j)
	}
	// Idle: offered nowhere, takes nothing.
	ada := r.player(10, "Ada", "GCR3MQK9NPJ191K")
	for _, st := range kinds(drain(ada), "project_street") {
		if st["jobs"].(map[string]any)["clean-s01"] != nil {
			t.Fatalf("an idle cleanup offered: %v", st)
		}
	}
	r.do(ada, map[string]any{"t": "project_give", "job": "clean-s01", "req": "us5", "n": 5})
	if errs := kinds(drain(ada), "error"); len(errs) != 1 || errs[0]["message"] != projectTextNoJob {
		t.Fatalf("a give to an idle cleanup: %v", errs)
	}
}

func TestUpkeepMorningStartsAStreetAsTheFeaturedProject(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	r := upkeepWorld(t, path, eastern(2026, 12, 16, 8, 0)) // a Wednesday
	cy := r.player(20, "Cy", "GOTHER")
	drain(cy)
	r.wakeAt(eastern(2026, 12, 16, 8, 59))
	if r.m.upkeepRunning() != "" {
		t.Fatalf("started before the morning: %s", r.m.upkeepRunning())
	}
	r.wakeAt(eastern(2026, 12, 16, 9, 0))
	id := r.m.upkeepRunning()
	if j := r.m.t.Jobs[id]; j.Upkeep != "street" {
		t.Fatalf("a Wednesday's cleanup is a street's: %q", id)
	}
	if f := r.m.st.Featured; f == nil || f.Job != id || f.By != "upkeep" {
		t.Fatalf("it is the featured project: %+v", f)
	}
	got := drain(cy)
	if up := kinds(got, "upkeep"); len(up) != 1 || up[0]["job"] != id {
		t.Fatalf("everyone told: %v", got)
	}
	if fm := kinds(got, "project_featured"); len(fm) == 0 || fm[len(fm)-1]["job"] != id || fm[len(fm)-1]["kind"] != "upkeep" {
		t.Fatalf("everyone's featured line: %v", fm)
	}
	j := r.m.t.Jobs[id]
	if text := r.m.featuredText(id); text != fmt.Sprintf("Today's cleanup is %s in %s. Help clean it up!", j.Label, j.Hub) {
		t.Fatalf("Global's line: %q", text)
	}
	// Its street's board offers it now, and the hello names it.
	bo := r.player(21, "Bo", j.Street)
	if st := kinds(drain(bo), "project_street"); len(st) != 1 || st[0]["jobs"].(map[string]any)[id] == nil {
		t.Fatalf("its board offers it: %v", st)
	}
	if upkeepOfHub(r.hub) != id {
		t.Fatalf("the hello's upkeep: %q", upkeepOfHub(r.hub))
	}
	// The same morning again starts nothing new; a restart keeps it running.
	r.wakeAt(eastern(2026, 12, 16, 11, 0))
	if r.m.upkeepRunning() != id {
		t.Fatalf("a second start the same day: %s", r.m.upkeepRunning())
	}
	r2 := newProjRig(t, path, newFakeProjectLedger(), eastern(2026, 12, 16, 12, 0))
	if r2.m.upkeepRunning() != id || r2.m.st.Featured == nil || r2.m.st.Featured.Job != id {
		t.Fatalf("after a restart: %q %+v", r2.m.upkeepRunning(), r2.m.st.Featured)
	}
}

func TestUpkeepWaitsWhileTheFeaturedProjectIsUnfinished(t *testing.T) {
	r := upkeepWorld(t, "", eastern(2026, 12, 16, 8, 0))
	ada := r.player(30, "Ada", "GOTHER")
	r.wakeAt(eastern(2026, 12, 16, 9, 0))
	first := r.m.upkeepRunning()
	// Thursday: Wednesday's cleanup is not finished, so nothing new starts.
	r.wakeAt(eastern(2026, 12, 17, 9, 0))
	if r.m.upkeepRunning() != first || !strings.HasPrefix(r.m.upkeep().Note, "waits") {
		t.Fatalf("a new one while the last is unfinished: %q (%s)", r.m.upkeepRunning(), r.m.upkeep().Note)
	}
	// Finished: Global thanks everyone, no street rests, and the featured slot is free.
	r.now = eastern(2026, 12, 17, 10, 0)
	drain(ada)
	r.finishFeatured(ada)
	if r.m.st.Featured != nil {
		t.Fatalf("still featured once clean: %+v", r.m.st.Featured)
	}
	if rest := r.m.st.Rest[r.m.t.Jobs[first].Street]; rest != 0 {
		t.Fatal("a cleanup rested its street")
	}
	if text := r.m.builtText(first); !strings.HasSuffix(text, "is clean again! Thanks to everyone who helped.") {
		t.Fatalf("Global's thanks: %q", text)
	}
	if built := kinds(drain(ada), "project_built"); len(built) == 0 || built[0]["job"] != first {
		t.Fatalf("everyone hears it built: %v", built)
	}
	// Friday: a fresh street (not the one just cleaned: two weeks between).
	r.wakeAt(eastern(2026, 12, 18, 9, 0))
	next := r.m.upkeepRunning()
	if next == "" || next == first || r.m.t.Jobs[next].Upkeep != "street" {
		t.Fatalf("Friday's cleanup: %q after %q", next, first)
	}
	// Some other project featured and unfinished (an administrator's street, a restoration): the morning waits too.
	r.finishFeatured(ada)
	r.m.st.Towers["sabudana"] = 1
	r.m.st.Featured = &projFeatured{Job: "apt-sabudana", By: "admin"}
	r.wakeAt(eastern(2026, 12, 19, 9, 0))
	if r.m.upkeepRunning() != next {
		t.Fatalf("started while Sabudana's restoration was featured: %q", r.m.upkeepRunning())
	}
}

func TestUpkeepSaturdaysAreTheRestoredTowersInTurn(t *testing.T) {
	r := upkeepWorld(t, "", eastern(2026, 12, 19, 8, 0)) // a Saturday
	ada := r.player(40, "Ada", "GOTHER")
	r.wakeAt(eastern(2026, 12, 19, 9, 0))
	if id := r.m.upkeepRunning(); id != "clean-gregarious" {
		t.Fatalf("Saturday with Gregarious restored: %q", id)
	}
	// Its three stages are 8 hours apart, as its restoration's; its board stands on the street and in the lobby.
	if j := r.m.t.Jobs["clean-gregarious"]; fmt.Sprint(j.Offer) != "[GA5134UPLRU29OH GLI32G3NUTD100I]" {
		t.Fatalf("offered on: %v", j.Offer)
	}
	r.finishFeatured(ada)
	// Sabudana restored since: next Saturday is Sabudana's, the one after Gregarious's again.
	r.m.st.Towers["sabudana"] = 1
	r.m.row("apt-sabudana").Done = 1
	r.wakeAt(eastern(2026, 12, 26, 9, 0))
	if id := r.m.upkeepRunning(); id != "clean-sabudana" {
		t.Fatalf("the next Saturday: %q", id)
	}
	r.finishFeatured(ada)
	r.wakeAt(eastern(2027, 1, 2, 9, 0))
	if id := r.m.upkeepRunning(); id != "clean-gregarious" {
		t.Fatalf("the Saturday after: %q", id)
	}
	// A tower not restored is never cleaned, even asked for by name.
	r2 := upkeepWorld(t, "", eastern(2026, 12, 19, 8, 0))
	r2.hub.mu.Lock()
	st := r2.m.upkeepStart("clean-sabudana", "test")
	r2.hub.mu.Unlock()
	if st != "not restored" {
		t.Fatalf("Sabudana cleaned before it was restored: %s", st)
	}
}

func TestUpkeepStreetsDoNotRepeatWithinTwoWeeks(t *testing.T) {
	r := upkeepWorld(t, "", eastern(2026, 12, 20, 8, 0)) // a Sunday
	ada := r.player(50, "Ada", "GOTHER")
	seen := map[string]bool{}
	day := eastern(2026, 12, 20, 9, 0)
	for i := 0; i < 12; i++ { // two weeks of weekdays and Sundays
		if day.Weekday() == time.Saturday {
			day = day.AddDate(0, 0, 1)
		}
		r.wakeAt(day)
		id := r.m.upkeepRunning()
		if seen[id] {
			t.Fatalf("%s cleaned twice in two weeks (day %d)", id, i)
		}
		seen[id] = true
		r.finishFeatured(ada)
		day = day.AddDate(0, 0, 1)
	}
}

func TestUpkeepLateRestartWaitsForTheNextMorning(t *testing.T) {
	r := upkeepWorld(t, "", eastern(2026, 12, 16, 8, 0))
	r.wakeAt(eastern(2026, 12, 16, 16, 0)) // down all morning, back at 4 PM
	if r.m.upkeepRunning() != "" || !strings.HasPrefix(r.m.upkeep().Note, "missed") {
		t.Fatalf("a 4 PM start: %q (%s)", r.m.upkeepRunning(), r.m.upkeep().Note)
	}
	r.wakeAt(eastern(2026, 12, 17, 9, 0))
	if r.m.upkeepRunning() == "" {
		t.Fatal("the next morning started nothing")
	}
	// Paused, the mornings start nothing.
	r2 := upkeepWorld(t, "", eastern(2026, 12, 16, 8, 0))
	r2.m.upkeep().Paused = true
	r2.wakeAt(eastern(2026, 12, 16, 9, 0))
	if r2.m.upkeepRunning() != "" {
		t.Fatal("started while paused")
	}
}

func TestUpkeepAdminCall(t *testing.T) {
	r := upkeepWorld(t, "", eastern(2026, 12, 16, 10, 0))
	r.m.st.Upkeep = &upkeepState{Day: "2026-12-16"} // this morning handled
	code, out := callService(t, adminUpkeep, r.hub, map[string]any{"op": "status"})
	if code != 200 || out["job"] != "" || out["blocked"] != "" {
		t.Fatalf("status: %d %v", code, out)
	}
	if code, _ := callService(t, adminUpkeep, r.hub, map[string]any{"op": "start", "job": "clean-zz"}); code != http.StatusBadRequest {
		t.Fatalf("an unknown cleanup: %d", code)
	}
	code, out = callService(t, adminUpkeep, r.hub, map[string]any{"op": "start", "job": "clean-s05"})
	if code != 200 || out["job"] != "clean-s05" || out["label"] != "Doon Way" {
		t.Fatalf("start: %d %v", code, out)
	}
	// Unfinished, another start is refused unless forced.
	code, out = callService(t, adminUpkeep, r.hub, map[string]any{"op": "start", "job": "clean-s06"})
	if code != http.StatusConflict || out["status"] != "blocked" {
		t.Fatalf("a second start: %d %v", code, out)
	}
	code, out = callService(t, adminUpkeep, r.hub, map[string]any{"op": "start", "job": "clean-s06", "force": true})
	if code != 200 || out["job"] != "clean-s06" || !r.m.shut("clean-s05", r.m.t.Jobs["clean-s05"]) {
		t.Fatalf("a forced start: %d %v", code, out)
	}
	if code, out = callService(t, adminUpkeep, r.hub, map[string]any{"op": "pause"}); code != 200 || out["paused"] != true {
		t.Fatalf("pause: %d %v", code, out)
	}
}

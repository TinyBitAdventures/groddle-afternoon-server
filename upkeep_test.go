package main

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Lane upkeep (Austin 2026-12-17): a cleanup each scheduled morning (upkeep.go; the game's js/upkeep.js). Saturday a
// restored tower in turn, Mon/Wed/Fri/Sun a street, Tue & Thu rest days; the featured project for everyone; nothing
// new while the featured project is unfinished; sized and capped as a tower restoration's stage.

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
			if cls.Pct != 0 || cls.Cut != 10 || cls.MinPct != 3 {
				t.Fatalf("%s stage %d perf rules: pct=%d cut=%d minPct=%d, want 0/10/3", id, ph+1, cls.Pct, cls.Cut, cls.MinPct)
			}
			var cost int64
			for _, q := range cls.Reqs {
				cost += q.Need * q.Cost
			}
			if cost < 2200 || cost > 3200 {
				t.Fatalf("%s stage %d base cost %d, want a tower stage's (about 2,700-3,100)", id, ph+1, cost)
			}
		}
		if f := r.m.capFractionFor(j); f != projectTowerCapFraction {
			t.Fatalf("%s capped at %v, want the towers' %v", id, f, projectTowerCapFraction)
		}
	}
	if j := r.m.t.Jobs["clean-gregarious"]; j.Upkeep != "tower" || j.Of != "gregarious" || len(j.Phases) != 3 || j.Phases[1].Delay != 28800 {
		t.Fatalf("the tower cleanup: %+v", j)
	}
	// Tower phase 3 Fortifying Gruel (up15): need=4 online (>= projectCapMinNeed), capped at 1 per player under 15% tower cap.
	towerJob := r.m.t.Jobs["clean-gregarious"]
	cls3, _ := r.m.t.class(towerJob, 2)
	var gruel projReq
	for _, q := range cls3.Reqs {
		if q.ID == "up15" {
			gruel = q
		}
	}
	if gruel.ID != "up15" || gruel.Need != 4 {
		t.Fatalf("tower phase 3 up15 fortifying_gruel: %+v, want need=4", gruel)
	}
	capMax, _, _, active := r.m.reqCap("clean-gregarious", towerJob, &projRow{Phase: 2}, gruel, 10, r.now.UnixMilli())
	if !active || capMax != 1 {
		t.Fatalf("tower phase 3 up15 cap: active=%v capMax=%d, want active=true capMax=1", active, capMax)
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
	r := upkeepWorld(t, "", eastern(2026, 12, 20, 8, 0)) // Sunday
	ada := r.player(30, "Ada", "GOTHER")
	r.wakeAt(eastern(2026, 12, 20, 9, 0))
	first := r.m.upkeepRunning()
	// Monday: Sunday's cleanup is not finished, so nothing new starts.
	r.wakeAt(eastern(2026, 12, 21, 9, 0))
	if r.m.upkeepRunning() != first || !strings.HasPrefix(r.m.upkeep().Note, "waits") {
		t.Fatalf("a new one while the last is unfinished: %q (%s)", r.m.upkeepRunning(), r.m.upkeep().Note)
	}
	// Finished: Global thanks everyone, no street rests, and the featured slot is free.
	r.now = eastern(2026, 12, 21, 10, 0)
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
	// Wednesday (skipping Tuesday rest day): a fresh street (not the one just cleaned: two weeks between).
	r.wakeAt(eastern(2026, 12, 23, 9, 0))
	next := r.m.upkeepRunning()
	if next == "" || next == first || r.m.t.Jobs[next].Upkeep != "street" {
		t.Fatalf("Wednesday's cleanup: %q after %q", next, first)
	}
	// Some other project featured and unfinished (an administrator's street, a restoration): the morning waits too.
	r.finishFeatured(ada)
	r.m.st.Towers["sabudana"] = 1
	r.m.st.Featured = &projFeatured{Job: "apt-sabudana", By: "admin"}
	r.wakeAt(eastern(2026, 12, 25, 9, 0)) // Friday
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
	for i := 0; i < 8; i++ { // two weeks of Mon/Wed/Fri/Sun street cleanups
		for day.Weekday() == time.Saturday || upkeepRestDay(day.Weekday()) {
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
	r := upkeepWorld(t, "", eastern(2026, 12, 20, 8, 0)) // Sunday
	r.wakeAt(eastern(2026, 12, 20, 16, 0))               // down all morning, back at 4 PM
	if r.m.upkeepRunning() != "" || !strings.HasPrefix(r.m.upkeep().Note, "missed") {
		t.Fatalf("a 4 PM start: %q (%s)", r.m.upkeepRunning(), r.m.upkeep().Note)
	}
	r.wakeAt(eastern(2026, 12, 21, 9, 0)) // Monday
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

func TestUpkeepProjectWorldBuiltIncludesOnlyFinishedActiveCleanup(t *testing.T) {
	r := upkeepWorld(t, "", eastern(2026, 12, 16, 10, 0))
	r.m.st.Upkeep = &upkeepState{Day: "2026-12-16"}
	if code, _ := callService(t, adminUpkeep, r.hub, map[string]any{"op": "start", "job": "clean-s05"}); code != 200 {
		t.Fatalf("start clean-s05: %d", code)
	}
	builtOf := func(cl *Client) map[string]any {
		t.Helper()
		ws := kinds(drain(cl), "project_world")
		if len(ws) == 0 {
			t.Fatal("missing project_world")
		}
		return ws[len(ws)-1]["built"].(map[string]any)
	}
	// Active but unfinished: must not appear in project_world.built.
	ada := r.player(60, "Ada", r.m.t.Jobs["clean-s05"].Street)
	if built := builtOf(ada); built["clean-s05"] != nil {
		t.Fatalf("unfinished cleanup in project_world.built: %v", built["clean-s05"])
	}
	// Finished and still the active/shown cleanup: included so arriving players see it clean before project_street.
	r.finishFeatured(ada)
	drain(ada)
	bo := r.player(61, "Bo", r.m.t.Jobs["clean-s05"].Street)
	if built := builtOf(bo); built["clean-s05"] == nil {
		t.Fatalf("finished active cleanup missing from project_world.built")
	}
	// Once another cleanup starts, the previous (inactive) finished cleanup is omitted from project_world.built.
	if code, _ := callService(t, adminUpkeep, r.hub, map[string]any{"op": "start", "job": "clean-s06"}); code != 200 {
		t.Fatalf("start clean-s06: %d", code)
	}
	drain(bo)
	r.do(bo, map[string]any{"t": "project_sync"})
	if built := builtOf(bo); built["clean-s05"] != nil || built["clean-s06"] != nil {
		t.Fatalf("inactive or unfinished cleanups in project_world.built: s05=%v s06=%v", built["clean-s05"], built["clean-s06"])
	}
	// Finishing clean-s06 puts clean-s06 in project_world.built while keeping clean-s05 out.
	r.finishFeatured(ada)
	drain(bo)
	r.do(bo, map[string]any{"t": "project_sync"})
	if built := builtOf(bo); built["clean-s06"] == nil || built["clean-s05"] != nil {
		t.Fatalf("after clean-s06 finishes: s06=%v s05=%v", built["clean-s06"], built["clean-s05"])
	}
}

func TestUpkeepMorningTimerFiresWithZeroConnections(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	r := upkeepWorld(t, path, eastern(2026, 12, 16, 8, 0)) // Wednesday 8 AM Eastern, 0 connections
	if r.m.upkeepRunning() != "" {
		t.Fatalf("started before 9 AM: %q", r.m.upkeepRunning())
	}
	var armed *rigTimer
	for _, tm := range r.timers {
		if !tm.stopped && tm.d > 0 && tm.d <= time.Hour+2*time.Second {
			armed = tm
			break
		}
	}
	if armed == nil {
		t.Fatalf("morning timer not armed on boot (timers: %d)", len(r.timers))
	}
	// Still 0 connections: advance to 9:00:01 AM Eastern and let the armed boot timer fire.
	r.now = eastern(2026, 12, 16, 9, 0).Add(time.Second)
	armed.stopped = true
	armed.fn()
	id := r.m.upkeepRunning()
	if id == "" || r.m.t.Jobs[id].Upkeep != "street" {
		t.Fatalf("morning timer did not start a street cleanup with 0 connections: %q (note=%q)", id, r.m.upkeep().Note)
	}
	if r.m.st.Featured == nil || r.m.st.Featured.Job != id {
		t.Fatalf("cleanup not featured after timer fire: %+v", r.m.st.Featured)
	}

	// Reboot between 9 AM and 3 PM on the next scheduled day (Friday, skipping Thursday rest day) with 0 connections: cleanup starts on boot, so the very first hello carries it.
	ada := r.player(70, "Ada", "GOTHER")
	r.finishFeatured(ada)
	r.m.save()
	flushStateWrites(path)
	r2 := newProjRig(t, path, newFakeProjectLedger(), eastern(2026, 12, 18, 10, 0)) // Friday 10 AM Eastern
	next := r2.m.upkeepRunning()
	if next == "" || next == id {
		t.Fatalf("reboot at 10 AM did not start Friday's cleanup on boot: %q (prev %q, note=%q)", next, id, r2.m.upkeep().Note)
	}
	bo := r2.hub.Connect(Claims{Sub: 71, Name: "Bo"})
	hellos := kinds(drain(bo), "hello")
	if len(hellos) != 1 || hellos[0]["upkeep"] != next {
		t.Fatalf("first client hello missing upkeep %q: %v", next, hellos)
	}
}

func TestUpkeepForceSwitchMidGiveReturnsLedgerItemsAndProtectsShutRow(t *testing.T) {
	r := upkeepWorld(t, "", eastern(2026, 12, 16, 10, 0))
	r.m.st.Upkeep = &upkeepState{Day: "2026-12-16"}
	r.m.ledger = r.led
	r.m.trusted = false
	if code, _ := callService(t, adminUpkeep, r.hub, map[string]any{"op": "start", "job": "clean-s05"}); code != 200 {
		t.Fatalf("start clean-s05: %d", code)
	}
	firstItemReq := func(jobID string) projReq {
		t.Helper()
		cls, _ := r.m.t.class(r.m.t.Jobs[jobID], 0)
		for _, q := range cls.Reqs {
			if q.Type == "item" {
				return q
			}
		}
		t.Fatalf("no item req on %s", jobID)
		return projReq{}
	}
	req5 := firstItemReq("clean-s05")
	r.led.items[80] = map[string]int64{req5.C: 20}
	ada := r.player(80, "Ada", r.m.t.Jobs["clean-s05"].Offer[0])
	drain(ada)

	// Ada gives 5 items: ledger takes them synchronously in fake spawn, while gaveAnswer waits in r.timers (d==0).
	r.do(ada, map[string]any{"t": "project_give", "job": "clean-s05", "req": req5.ID, "n": 5})
	if r.led.items[80][req5.C] != 15 {
		t.Fatalf("expected ledger to hold 15 while in-flight, got %d", r.led.items[80][req5.C])
	}
	// Admin force-switches to clean-s06 while Ada's give is still in flight.
	if code, _ := callService(t, adminUpkeep, r.hub, map[string]any{"op": "start", "job": "clean-s06", "force": true}); code != 200 {
		t.Fatalf("force start clean-s06: %d", code)
	}
	drain(ada)
	// Deliver gaveAnswer and settle the ledger rollback credit.
	r.settle()
	if row := r.m.st.Jobs["clean-s05"]; row != nil && (row.Got[req5.ID] != 0 || len(row.Per) != 0 || row.Done != 0) {
		t.Fatalf("shut cleanup row was mutated by late give: %+v", row)
	}
	if r.led.items[80][req5.C] != 20 {
		t.Fatalf("in-flight ledger items orphaned: got %d, want 20", r.led.items[80][req5.C])
	}
	if len(r.m.st.Credits) != 0 {
		t.Fatalf("rollback credit not settled: %+v", r.m.st.Credits)
	}
	got := drain(ada)
	if len(kinds(got, "project_given")) != 0 {
		t.Fatalf("shut give should not send project_given: %v", got)
	}
	if errs := kinds(got, "error"); len(errs) != 1 || errs[0]["message"] != projectTextNoJob {
		t.Fatalf("expected refusal %q, got %v", projectTextNoJob, errs)
	}

	// Admin force-restarts the SAME cleanup mid-give: fresh row stays clean and ledger items return too.
	req6 := firstItemReq("clean-s06")
	r.led.items[80][req6.C] = 20
	r.do(ada, map[string]any{"t": "join", "street": r.m.t.Jobs["clean-s06"].Offer[0]})
	r.now = r.now.Add(time.Minute)
	drain(ada)
	r.do(ada, map[string]any{"t": "project_give", "job": "clean-s06", "req": req6.ID, "n": 5})
	if r.led.items[80][req6.C] != 15 {
		t.Fatalf("expected ledger to hold 15 while in-flight on s06, got %d", r.led.items[80][req6.C])
	}
	r.now = r.now.Add(time.Minute)
	if code, _ := callService(t, adminUpkeep, r.hub, map[string]any{"op": "start", "job": "clean-s06", "force": true}); code != 200 {
		t.Fatalf("force restart clean-s06: %d", code)
	}
	drain(ada)
	r.settle()
	if row := r.m.st.Jobs["clean-s06"]; row != nil {
		t.Fatalf("restarted cleanup row was polluted by prior run's give: %+v", row)
	}
	if r.led.items[80][req6.C] != 20 {
		t.Fatalf("restarted cleanup orphaned ledger items: got %d, want 20", r.led.items[80][req6.C])
	}
}

func TestUpkeepRestDaysSkipTueThuAndClearFinishedPrior(t *testing.T) {
	r := upkeepWorld(t, "", eastern(2026, 12, 21, 8, 0)) // Monday
	ada := r.player(90, "Ada", "GOTHER")
	drain(ada)

	// Monday 9 AM ET: starts a street cleanup, players finish it.
	r.wakeAt(eastern(2026, 12, 21, 9, 0))
	mon := r.m.upkeepRunning()
	if mon == "" || r.m.t.Jobs[mon].Upkeep != "street" {
		t.Fatalf("Monday should start a street cleanup: %q", mon)
	}
	// Next scheduled morning after Monday 9 AM is Wednesday 9 AM (skipping Tuesday).
	wantWed := eastern(2026, 12, 23, 9, 0).UnixMilli()
	if got := r.m.upkeepNextMorning(); got != wantWed {
		t.Fatalf("Monday next scheduled morning = %d, want Wednesday %d", got, wantWed)
	}
	r.finishFeatured(ada)
	drain(ada)

	// Tuesday 9 AM ET (rest day): does NOT start a new cleanup, clears finished Monday job, broadcasts upkeep="".
	r.wakeAt(eastern(2026, 12, 22, 9, 0))
	if r.m.upkeepRunning() != "" {
		t.Fatalf("Tuesday should clear finished Monday cleanup, still got %q", r.m.upkeepRunning())
	}
	if r.m.upkeep().Note != "rest day" {
		t.Fatalf("Tuesday note = %q, want \"rest day\"", r.m.upkeep().Note)
	}
	if r.m.st.Featured != nil {
		t.Fatalf("Tuesday should have nothing featured: %+v", r.m.st.Featured)
	}
	if up := kinds(drain(ada), "upkeep"); len(up) != 1 || up[0]["job"] != "" {
		t.Fatalf("Tuesday should broadcast upkeep job=\"\": %v", up)
	}

	// Admin manual start still works on a rest day if wanted.
	code, out := callService(t, adminUpkeep, r.hub, map[string]any{"op": "start", "job": "clean-s05"})
	if code != 200 || out["job"] != "clean-s05" {
		t.Fatalf("admin manual start on Tuesday: %d %v", code, out)
	}
	r.finishFeatured(ada)
	drain(ada)

	// Wednesday 9 AM ET: resumes cleanly with a fresh street cleanup.
	r.wakeAt(eastern(2026, 12, 23, 9, 0))
	wed := r.m.upkeepRunning()
	if wed == "" || wed == mon || wed == "clean-s05" || r.m.t.Jobs[wed].Upkeep != "street" {
		t.Fatalf("Wednesday should resume cleanly with a fresh street: %q", wed)
	}
	// Next scheduled morning after Wednesday 9 AM is Friday 9 AM (skipping Thursday).
	wantFri := eastern(2026, 12, 25, 9, 0).UnixMilli()
	if got := r.m.upkeepNextMorning(); got != wantFri {
		t.Fatalf("Wednesday next scheduled morning = %d, want Friday %d", got, wantFri)
	}

	// Thursday 9 AM ET (rest day) while Wednesday is FINISHED: clears Wednesday's job and broadcasts upkeep="".
	r.finishFeatured(ada)
	drain(ada)
	r.wakeAt(eastern(2026, 12, 24, 9, 0))
	if r.m.upkeepRunning() != "" || r.m.upkeep().Note != "rest day" {
		t.Fatalf("Thursday should clear finished Wednesday cleanup: job=%q note=%q", r.m.upkeepRunning(), r.m.upkeep().Note)
	}
	if up := kinds(drain(ada), "upkeep"); len(up) != 1 || up[0]["job"] != "" {
		t.Fatalf("Thursday should broadcast upkeep job=\"\": %v", up)
	}

	// Friday 9 AM ET: resumes cleanly.
	r.wakeAt(eastern(2026, 12, 25, 9, 0))
	fri := r.m.upkeepRunning()
	if fri == "" || fri == wed || r.m.t.Jobs[fri].Upkeep != "street" {
		t.Fatalf("Friday should resume cleanly with a fresh street: %q", fri)
	}

	// Rest day with an UNFINISHED previous cleanup: does NOT clear u.Job so players can still finish it.
	r2 := upkeepWorld(t, "", eastern(2026, 12, 23, 8, 0)) // Wednesday
	r2.wakeAt(eastern(2026, 12, 23, 9, 0))
	unfinished := r2.m.upkeepRunning()
	r2.wakeAt(eastern(2026, 12, 24, 9, 0)) // Thursday while Wednesday is still unfinished
	if r2.m.upkeepRunning() != unfinished {
		t.Fatalf("Thursday cleared an UNFINISHED cleanup: got %q, want %q", r2.m.upkeepRunning(), unfinished)
	}
}

func TestUpkeepMinimumContributionFloor(t *testing.T) {
	r := upkeepWorld(t, "", eastern(2026, 12, 16, 10, 0))
	r.m.st.Upkeep = &upkeepState{Day: "2026-12-16"}
	r.m.capFrac = 0
	r.m.towerCapFrac = 0
	if code, _ := callService(t, adminUpkeep, r.hub, map[string]any{"op": "start", "job": "clean-s05"}); code != 200 {
		t.Fatalf("start clean-s05: %d", code)
	}
	street := r.m.t.Jobs["clean-s05"].Offer[0]
	// Total online base cost for job_upkeep_street_1/10 is 2,450. 3% floor = 73.5 -> cost >= 74 qualifies.
	driveBy := r.player(101, "DriveBy", street) // 1 earth = cost 3 (0.12%) -> below 3%
	under := r.player(102, "Under", street)     // 24 earth = cost 72 (2.94%) -> below 3%
	helper := r.player(103, "Helper", street)   // 25 earth = cost 75 (3.06%) -> meets 3%
	finisher := r.player(104, "Finisher", street)
	for _, cl := range []*Client{driveBy, under, helper, finisher} {
		drain(cl)
	}

	r.do(driveBy, map[string]any{"t": "project_give", "job": "clean-s05", "req": "us5", "n": 1})
	r.do(under, map[string]any{"t": "project_give", "job": "clean-s05", "req": "us5", "n": 24})
	r.do(helper, map[string]any{"t": "project_give", "job": "clean-s05", "req": "us5", "n": 25})
	r.finishFeatured(finisher)

	rewardOf := func(cl *Client) map[string]any {
		t.Helper()
		msgs := kinds(drain(cl), "project_reward")
		if len(msgs) != 1 {
			t.Fatalf("%s: expected 1 project_reward, got %d (%v)", cl.Name(), len(msgs), msgs)
		}
		return msgs[0]
	}

	rDrive := rewardOf(driveBy)
	if rDrive["winner"] != false || rDrive["top5"] != false {
		t.Fatalf("drive-by 1-earth drop should not win performance rewards: winner=%v top5=%v", rDrive["winner"], rDrive["top5"])
	}
	if p := rDrive["performance"].(map[string]any); p["xp"].(float64) != 0 || len(p["items"].([]any)) != 0 {
		t.Fatalf("drive-by should receive no performance payout: %v", p)
	}

	rUnder := rewardOf(under)
	if rUnder["winner"] != false || rUnder["top5"] != false {
		t.Fatalf("2.94%% contributor should not clear 3%% floor: winner=%v top5=%v", rUnder["winner"], rUnder["top5"])
	}

	rHelper := rewardOf(helper)
	if rHelper["winner"] != true || rHelper["top5"] != true {
		t.Fatalf("3.06%% contributor should qualify for performance rewards: winner=%v top5=%v", rHelper["winner"], rHelper["top5"])
	}
	if p := rHelper["performance"].(map[string]any); p["xp"].(float64) != 100 {
		t.Fatalf("qualifying helper should receive performance XP=100: %v", p)
	}

	rFin := rewardOf(finisher)
	if rFin["winner"] != true || rFin["top5"] != true {
		t.Fatalf("finisher should qualify for performance rewards: winner=%v top5=%v", rFin["winner"], rFin["top5"])
	}
}

func TestUpkeepForceRestartCrashPreservesStaleRunGive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	t0 := eastern(2026, 12, 16, 10, 0)
	r := upkeepWorld(t, path, t0)
	r.m.st.Upkeep = &upkeepState{Day: "2026-12-16"}
	r.m.ledger = r.led
	r.m.trusted = false
	if code, _ := callService(t, adminUpkeep, r.hub, map[string]any{"op": "start", "job": "clean-s06"}); code != 200 {
		t.Fatalf("start clean-s06: %d", code)
	}
	cls, _ := r.m.t.class(r.m.t.Jobs["clean-s06"], 0)
	var itemReq projReq
	for _, q := range cls.Reqs {
		if q.Type == "item" {
			itemReq = q
			break
		}
	}
	if itemReq.ID == "" {
		t.Fatal("no item req on clean-s06")
	}
	r.led.items[85] = map[string]int64{itemReq.C: 20}
	r.led.items[86] = map[string]int64{itemReq.C: 20}
	ada := r.player(85, "Ada", r.m.t.Jobs["clean-s06"].Offer[0])
	bo := r.player(86, "Bo", r.m.t.Jobs["clean-s06"].Offer[0])
	drain(ada)
	drain(bo)

	// Ada starts an in-flight give on Run 1 (ledger deducts 5 synchronously; gaveAnswer stays queued in r.timers).
	r.do(ada, map[string]any{"t": "project_give", "job": "clean-s06", "req": itemReq.ID, "n": 5})
	if r.led.items[85][itemReq.C] != 15 {
		t.Fatalf("expected ledger to hold 15 while in-flight, got %d", r.led.items[85][itemReq.C])
	}
	var staleID string
	for id, g := range r.m.st.Gives {
		if g.Player == 85 {
			staleID = id
		}
	}
	if staleID == "" {
		t.Fatal("missing in-flight give for Ada")
	}

	// Admin force-restarts the SAME cleanup (Run 2) at a later timestamp, AND Bo contributes to Run 2 so
	// st.Jobs["clean-s06"] exists on disk (at Phase 0) before the server crashes!
	r.now = t0.Add(2 * time.Minute)
	if code, _ := callService(t, adminUpkeep, r.hub, map[string]any{"op": "start", "job": "clean-s06", "force": true}); code != 200 {
		t.Fatalf("force restart clean-s06: %d", code)
	}
	// Simulate Run 2 having an active Phase 0 row persisted alongside Ada's stale Run 1 give (including
	// a Phase-1 stale give case too: both must survive load() without adding to Run 2's held).
	r.m.row("clean-s06").Got[itemReq.ID] = 1
	r.m.save()
	flushStateWrites(path)

	// Server crashes (queued gaveAnswer lost) and boots fresh from disk with the same ledger!
	r2 := newProjRig(t, path, r.led, t0.Add(3*time.Minute))
	r2.m.ledger = r.led
	r2.m.trusted = false
	if _, ok := r2.m.st.Gives[staleID]; !ok {
		t.Fatalf("load() dropped stale-run cleanup give %s; player items would be orphaned", staleID)
	}
	if held := r2.m.st.Jobs["clean-s06"].held[itemReq.ID]; held != 0 {
		t.Fatalf("stale-run give polluted Run 2's held count: got %d, want 0", held)
	}

	// When Ada reconnects, connected() re-asks the ledger, staleUpkeep triggers giveBackShut,
	// Run 2's row stays untouched (still Got==1), and Ada's 5 items are refunded to 20!
	ada2 := r2.player(85, "Ada", r2.m.t.Jobs["clean-s06"].Offer[0])
	r2.settle()
	if r.led.items[85][itemReq.C] != 20 {
		t.Fatalf("stale-run give not refunded after crash+restart: got %d, want 20", r.led.items[85][itemReq.C])
	}
	if got := r2.m.st.Jobs["clean-s06"].Got[itemReq.ID]; got != 1 {
		t.Fatalf("Run 2 row mutated by refunded Run 1 give: Got=%d, want 1", got)
	}
	if len(r2.m.st.Gives) != 0 || len(r2.m.st.Credits) != 0 {
		t.Fatalf("unsettled gives/credits left behind: gives=%v credits=%v", r2.m.st.Gives, r2.m.st.Credits)
	}
	if len(kinds(drain(ada2), "project_given")) != 0 {
		t.Fatal("stale-run give should not send project_given")
	}
}

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"testing"
	"time"
)

// Lane apttower (Austin 2026-12-12, "Make restoring the tower a street project"; ours): each apartment
// tower's restoration is a street upgrade in the game's table (js/apartment-tower-restore.js, written by the
// game's tools/build-realtime-projects.mjs), offered on the tower's street and in its lobby. Finished, it is
// world state: every player hears it built with its one option, a later sync says so, and a restart keeps it.
// Dormant until an administrator starts it from the console (apt_towers.go; Austin 2026-12-12, Glitchmas first).

var aptTowers = []struct{ job, street, lobby string }{
	{"apt-gregarious", "GLI32G3NUTD100I", "GA5134UPLRU29OH"},
	{"apt-sabudana", "GHV2SQS7ENA25BL", "GIFI4FP9GRU2CC8"},
}

// aptTowersStarted starts towers in a rig's world, as the console's Start does.
func aptTowersStarted(r *projRig, towers ...string) {
	r.hub.mu.Lock()
	defer r.hub.mu.Unlock()
	for _, tw := range towers {
		if st := r.m.aptTowerStart(tw); st != "ok" {
			r.t.Fatalf("start %s: %s", tw, st)
		}
	}
}

func TestAptTowerRestoresAreInTheTable(t *testing.T) {
	var table projTable
	if err := json.Unmarshal(projectsJSON, &table); err != nil {
		t.Fatal(err)
	}
	for _, tw := range aptTowers {
		job, ok := table.Jobs[tw.job]
		if !ok {
			t.Fatalf("%s missing from data/projects.json", tw.job)
		}
		if job.Kind != "upgrade" || job.Street != tw.street || len(job.Phases) != 3 || len(job.Options) != 1 || job.Options[0] != "restored" {
			t.Fatalf("%s: a three-phase upgrade of %s with the one option: %+v", tw.job, tw.street, job)
		}
		offered := map[string]bool{}
		for _, s := range job.Offer {
			offered[s] = true
		}
		if !offered[tw.street] || !offered[tw.lobby] || len(job.Offer) != 2 {
			t.Fatalf("%s offered on its street and in its lobby: %v", tw.job, job.Offer)
		}
		if job.Tower == "" {
			t.Fatalf("%s names its tower (the switch): %+v", tw.job, job)
		}
		if job.Built || job.Exempt {
			t.Fatalf("%s starts as the ruin: %+v", tw.job, job)
		}
		for i := range job.Phases {
			cls, ok := table.class(job, i)
			if !ok || len(cls.Reqs) != 5 {
				t.Fatalf("%s phase %d: %+v", tw.job, i, cls)
			}
		}
		if job.Phases[1].Delay != 28800 || job.Phases[2].Delay != 28800 {
			t.Fatalf("eight hours between online tower phases: %+v", job.Phases)
		}
	}
	cls, _ := table.class(table.Jobs[aptTowers[0].job], 0)
	need := map[string]int64{}
	for _, q := range cls.Reqs {
		need[q.ID] = q.Need
	}
	// Online tower pacing over divisor 10: 600 units of clearing -> 60, 1,000 planks -> 100, 60 sammiches -> 6.
	if need["rat1"] != 60 || need["rat2"] != 100 || need["rat5"] != 6 {
		t.Fatalf("online tower pacing amounts: %v", need)
	}
}

// Tower restorations use a tighter 15% per-player phase cap (vs 25% on regular street projects),
// auto-lifting after 12 hours, so 7+ players share each phase.
func TestAptTowerPhaseCapIsFifteenPercent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	start := time.Unix(1_700_000_000, 0)
	r := newCapRig(t, path, newFakeProjectLedger(), start)
	r.m.ledger = nil
	r.m.trusted = true
	if r.m.towerCapFrac != 0.15 || r.m.capFrac != 0.25 {
		t.Fatalf("cap defaults: capFrac=%v towerCapFrac=%v, want 0.25 and 0.15", r.m.capFrac, r.m.towerCapFrac)
	}
	aptTowersStarted(r, "sabudana")
	tw := aptTowers[1]
	ada := r.player(1, "Ada", tw.lobby)
	drain(ada)
	// Phase 1 rat2 (plank) needs 100 -> 15% cap = 15 planks per player.
	r.do(ada, map[string]any{"t": "project_give", "job": tw.job, "req": "rat2", "n": 20, "option": "restored"})
	if got := r.m.st.Jobs[tw.job].Got["rat2"]; got != 15 {
		t.Fatalf("15%% cap clamps 20 planks to 15: got %d (msgs: %v)", got, drain(ada))
	}
	drain(ada)
	// Further planks from the same player are refused until the 12h window expires.
	r.now = r.now.Add(time.Second)
	r.do(ada, map[string]any{"t": "project_give", "job": tw.job, "req": "rat2", "n": 1, "option": "restored"})
	errs := kinds(drain(ada), "error")
	if len(errs) != 1 {
		t.Fatalf("expected cap refusal after reaching 15%% share: %v", errs)
	}
	// Another player can contribute their own 15% share.
	bo := r.player(2, "Bo", tw.street)
	drain(bo)
	r.do(bo, map[string]any{"t": "project_give", "job": tw.job, "req": "rat2", "n": 15, "option": "restored"})
	if got := r.m.st.Jobs[tw.job].Got["rat2"]; got != 30 {
		t.Fatalf("second player contributes 15 more planks (30 total): got %d", got)
	}
	// After 12 hours, the cap lifts automatically so a quiet day never stalls.
	r.now = start.Add(12*time.Hour + time.Minute)
	drain(ada)
	r.do(ada, map[string]any{"t": "project_give", "job": tw.job, "req": "rat2", "n": 10, "option": "restored"})
	if got := r.m.st.Jobs[tw.job].Got["rat2"]; got != 40 {
		t.Fatalf("after 12h cap lift, Ada can contribute again (40 total): got %d (msgs: %v)", got, drain(ada))
	}
}

// Dormant (not started): the lobby's and the street's boards have no tower project, a give is refused as
// for no project at all, it is never featured, and the hello says no tower is on.
func TestAptTowerProjectsAreDormantUntilStarted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	r := newProjRig(t, path, newFakeProjectLedger(), time.Unix(1_700_000_000, 0))
	r.m.ledger = nil
	r.m.trusted = true
	for i, tw := range aptTowers {
		for j, where := range []string{tw.lobby, tw.street} {
			cl := r.player(int64(10+2*i+j), "Ada", where)
			for _, st := range kinds(drain(cl), "project_street") {
				if st["jobs"].(map[string]any)[tw.job] != nil {
					t.Fatalf("%s offered on %s while dormant: %v", tw.job, where, st)
				}
			}
			r.do(cl, map[string]any{"t": "project_give", "job": tw.job, "req": "rat2", "n": 5, "option": "restored"})
			errs := kinds(drain(cl), "error")
			if len(errs) != 1 || errs[0]["message"] != projectTextNoJob {
				t.Fatalf("a give to dormant %s: %v", tw.job, errs)
			}
			if got := r.m.st.Jobs[tw.job]; got != nil {
				t.Fatalf("dormant %s took something: %+v", tw.job, got)
			}
		}
		if r.m.featuredOK(tw.job) {
			t.Fatalf("dormant %s may be featured", tw.job)
		}
	}
	st := r.m.aptTowerStatus()["towers"].([]map[string]any)
	if len(st) != 2 || st[0]["state"] != "dormant" || st[1]["state"] != "dormant" {
		t.Fatalf("both dormant: %v", st)
	}
	// Started (Gregarious only): its board, featured, and everyone online told.
	cy := r.player(30, "Cy", "GOTHER")
	ada := r.player(31, "Ada", aptTowers[0].lobby)
	drain(cy)
	drain(ada)
	aptTowersStarted(r, "gregarious")
	for _, cl := range []*Client{cy, ada} {
		got := drain(cl)
		told := kinds(got, "apt_towers")
		if len(told) != 1 || fmt.Sprint(told[0]["on"]) != "[gregarious]" {
			t.Fatalf("everyone told the tower is started: %v", got)
		}
		if cl == ada && len(kinds(got, "project_state")) != 1 {
			t.Fatalf("the lobby's board row sent: %v", got)
		}
	}
	if !r.m.featuredOK(aptTowers[0].job) || r.m.featuredOK(aptTowers[1].job) {
		t.Fatal("started, Gregarious Towers may be featured and Sabudana Drama Towers may not")
	}
	bo := r.player(32, "Bo", aptTowers[0].lobby)
	if street := kinds(drain(bo), "project_street"); len(street) != 1 || street[0]["jobs"].(map[string]any)[aptTowers[0].job] == nil {
		t.Fatalf("the lobby's board has it once started: %v", street)
	}
	r.do(bo, map[string]any{"t": "project_give", "job": aptTowers[0].job, "req": "rat2", "n": 5, "option": "restored"})
	if got := r.m.st.Jobs[aptTowers[0].job]; got == nil || got.Got["rat2"] != 5 {
		t.Fatalf("a give counts once started: %+v %v", got, drain(bo))
	}
	st = r.m.aptTowerStatus()["towers"].([]map[string]any)
	if st[0]["state"] != "running" || st[0]["phase"] != 1 || st[1]["state"] != "dormant" {
		t.Fatalf("Gregarious running phase 1, Sabudana dormant: %v", st)
	}
	// A restart keeps it started.
	r2 := newProjRig(t, path, newFakeProjectLedger(), time.Unix(1_700_003_600, 0))
	if fmt.Sprint(r2.m.aptTowersList()) != "[gregarious]" {
		t.Fatalf("started after a restart: %v", r2.m.aptTowersList())
	}
}

// The console's call: signed by the site only (a player, or an unsigned or forged call, cannot start a
// tower), status and start, and the hello says which towers are started.
func TestAptTowerAdminCall(t *testing.T) {
	url, base := startTeleportServer(t)
	hello := func(id int64) map[string]any {
		p := dial(t, url)
		p.send(map[string]any{"t": "auth", "ticket": altTicket(t, id, 0, "Ada", "")})
		return p.next("hello")
	}
	if got := hello(1)["aptTowers"]; fmt.Sprint(got) != "[]" {
		t.Fatalf("hello aptTowers while dormant: %v", got)
	}
	start := map[string]any{"op": "start", "tower": "gregarious"}
	code, out := siteCall(t, base, "apt_tower", start, "-")
	mustStatus(t, code, out, http.StatusUnauthorized, "refused")
	code, out = siteCall(t, base, "apt_tower", start, "v1.1700000000.00000000deadbeef.0000")
	mustStatus(t, code, out, http.StatusUnauthorized, "refused")
	// A player's socket has no such kind: nothing starts.
	p := dial(t, url)
	p.send(map[string]any{"t": "auth", "ticket": altTicket(t, 2, 0, "Bo", "")})
	p.next("hello")
	p.send(map[string]any{"t": "apt_tower", "op": "start", "tower": "gregarious"})
	pong(t, p, "apt_towers")
	code, out = siteCall(t, base, "apt_tower", map[string]any{"op": "status"}, "")
	mustStatus(t, code, out, http.StatusOK, "ok")
	if tw := out["towers"].([]any); len(tw) != 2 || tw[0].(map[string]any)["state"] != "dormant" {
		t.Fatalf("still dormant after the refused calls: %v", out)
	}
	code, out = siteCall(t, base, "apt_tower", map[string]any{"op": "start", "tower": "hauki"}, "")
	mustStatus(t, code, out, http.StatusBadRequest, "bad")
	code, out = siteCall(t, base, "apt_tower", start, "")
	mustStatus(t, code, out, http.StatusOK, "ok")
	if tw := out["towers"].([]any)[0].(map[string]any); tw["tower"] != "gregarious" || tw["state"] != "running" || tw["phase"].(float64) != 1 {
		t.Fatalf("Gregarious running: %v", out)
	}
	if on := p.next("apt_towers")["on"]; fmt.Sprint(on) != "[gregarious]" {
		t.Fatalf("the player online told: %v", on)
	}
	code, out = siteCall(t, base, "apt_tower", start, "")
	mustStatus(t, code, out, http.StatusOK, "started")
	if got := hello(3)["aptTowers"]; fmt.Sprint(got) != "[gregarious]" {
		t.Fatalf("hello aptTowers once started: %v", got)
	}
}

func TestAptTowerRestoredIsSharedWorldState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	start := time.Unix(1_700_000_000, 0)
	r := newProjRig(t, path, newFakeProjectLedger(), start)
	r.m.ledger = nil
	r.m.trusted = true
	aptTowersStarted(r, "gregarious", "sabudana")
	tw := aptTowers[0]
	job := r.m.t.Jobs[tw.job]
	ada := r.player(1, "Ada", tw.lobby) // in the lobby
	bo := r.player(2, "Bo", tw.street)  // outside on Gregarious Grange
	cy := r.player(3, "Cy", "GOTHER")   // somewhere else
	street := kinds(drain(ada), "project_street")
	if len(street) != 1 || street[0]["jobs"].(map[string]any)[tw.job] == nil {
		t.Fatalf("the lobby's board has the tower's project: %v", street)
	}
	drain(bo)
	drain(cy)
	// A give in the lobby counts for the one project (the same row the street's board shows).
	r.do(ada, map[string]any{"t": "project_give", "job": tw.job, "req": "rat2", "n": 5, "option": "restored"})
	if got := r.m.st.Jobs[tw.job]; got == nil || got.Got["rat2"] != 5 {
		t.Logf("Ada heard: %v", drain(ada))
		t.Fatalf("a give from the lobby counted: %+v", got)
	}
	if row := lastRow(t, drain(bo), tw.job); row["got"].(map[string]any)["rat2"].(float64) != 5 {
		t.Fatalf("the street's board sees the lobby's give: %v", row)
	}
	// The last phase full: it is built, with the restored option, and everyone online hears it.
	last := len(job.Phases) - 1
	row := r.m.row(tw.job)
	row.Phase = last
	row.Per = make([]projPhaseRec, last+1)
	row.Per[last] = projPhaseRec{Mine: []projContrib{{ID: 2, Name: "Bo", Cost: phaseTotal(r, job, last)}}, Votes: map[string]int64{"restored": 1}}
	row.Got = fullGot(r, job, last)
	r.m.settleIfComplete(tw.job, 2)
	for _, cl := range []*Client{ada, bo, cy} {
		built := kinds(drain(cl), "project_built")
		if len(built) != 1 || built[0]["job"] != tw.job || built[0]["option"] != "restored" {
			t.Fatalf("project_built to everyone, restored: %v", built)
		}
	}
	// A later sync (a new player, or a reconnect) hears it in the world.
	dee := r.player(4, "Dee", "GOTHER")
	world := kinds(drain(dee), "project_world")
	b, _ := world[0]["built"].(map[string]any)[tw.job].(map[string]any)
	if len(world) != 1 || b == nil || b["option"] != "restored" {
		t.Fatalf("project_world names the restored tower: %v", world)
	}
	// The other tower is still the ruin.
	if world[0]["built"].(map[string]any)[aptTowers[1].job] != nil {
		t.Fatalf("Sabudana Drama Towers not restored: %v", world)
	}
	// A restart keeps it (the state file).
	r2 := newProjRig(t, path, newFakeProjectLedger(), start.Add(time.Hour))
	eve := r2.player(5, "Eve", "GOTHER")
	world = kinds(drain(eve), "project_world")
	b, _ = world[0]["built"].(map[string]any)[tw.job].(map[string]any)
	if b == nil || b["option"] != "restored" {
		t.Fatalf("restored after a restart: %v", world)
	}
}

// Report (Austin 2026-12-17): Sabudana Drama Towers' restoration was started with every street built and
// nothing featured, and it stayed off the Projects panel: a start only told the board's street. Now a start
// with nothing featured makes the restoration the featured project at once, named by its building; with a
// street project featured, that one keeps its place.
func TestAptTowerStartIsFeaturedWhenNothingElseIs(t *testing.T) {
	r := newProjRig(t, "", newFakeProjectLedger(), time.Unix(1_700_000_000, 0))
	r.m.ledger = nil
	r.m.trusted = true
	// A street project is featured: starting Gregarious Towers leaves it there.
	street := r.m.pickFeatured()
	if street == "" || r.m.st.Featured == nil || r.m.st.Featured.Job != street {
		t.Fatalf("a fresh world features a street project: %q %+v", street, r.m.st.Featured)
	}
	aptTowersStarted(r, "gregarious")
	if r.m.st.Featured.Job != street {
		t.Fatalf("a tower start took the featured place from %s: %+v", street, r.m.st.Featured)
	}
	// Every other project built (as on the live world, 2026-12-17), nothing featured.
	for id := range r.m.t.Jobs {
		if r.m.t.Jobs[id].Tower == "" {
			r.m.row(id).Done = 1
		}
	}
	r.m.row("apt-gregarious").Done = 1
	r.m.st.Featured = nil
	cy := r.player(40, "Cy", "GOTHER")
	drain(cy)
	aptTowersStarted(r, "sabudana")
	if f := r.m.st.Featured; f == nil || f.Job != "apt-sabudana" || f.By != "auto" {
		t.Fatalf("the started restoration is featured: %+v", f)
	}
	got := kinds(drain(cy), "project_featured")
	if len(got) != 1 || got[0]["job"] != "apt-sabudana" {
		t.Fatalf("everyone online told it is featured: %v", got)
	}
	if text := r.m.featuredText("apt-sabudana"); text != "The featured street project is now the restoration of Sabudana Drama Towers in Aranna. Help restore it!" {
		t.Fatalf("Global's line: %q", text)
	}
	if text := r.m.builtText("apt-sabudana"); text != "Sabudana Drama Towers is restored! Thanks to everyone who helped." {
		t.Fatalf("Global's built line: %q", text)
	}
}

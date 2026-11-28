package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Report #780 (Austin 2026-11-28: "an admin pick that can't be reached is replaced by the first
// reachable step on its road"): Mien Evoke (job 300) was featured by an administrator with four
// unbuilt street projects before its board. On a new world it is out of reach, so the console's
// choice features the first project on the road to it, keeping 300 as the goal.
func TestFeaturedAdminChoiceMustBeReachable(t *testing.T) {
	var table projTable
	if err := json.Unmarshal(projectsJSON, &table); err != nil {
		t.Fatal(err)
	}
	h := NewHub(func() time.Time { return time.Unix(1_700_000_000, 0) })
	m := newProjectsWith(h, table, "")
	_, reach := m.openWorldNow()
	if projectReachable(m.t.Jobs["300"], reach) || m.featuredBySubway("300") {
		t.Skip("Mien Evoke (job 300) is reachable on a fresh world; pick another closed Bortola job")
	}
	st := m.setFeatured("300")
	f := m.st.Featured
	if f == nil || f.Job == "300" {
		t.Fatalf("the console featured job 300, whose board no open road reaches (report #780): %+v", f)
	}
	if st != "step" || f.Goal != "300" || f.By != "admin" {
		t.Fatalf("status %q, featured %+v: want a step on the road to 300", st, f)
	}
	if !m.featuredUsable(f) {
		t.Fatalf("the step %s is not reachable itself", f.Job)
	}
	msg := m.featuredMsg()
	goal, _ := msg["goal"].(map[string]any)
	if msg["job"] != f.Job || goal == nil || goal["job"] != "300" || goal["label"] != m.jobLabel(m.t.Jobs["300"]) {
		t.Fatalf("project_featured %v", msg)
	}
	if text := m.featuredText(f.Job, f.Goal); !strings.Contains(text, ", on the way to "+m.jobLabel(m.t.Jobs["300"])) || strings.ContainsAny(text, "—–") {
		t.Fatalf("Global line %q", text)
	}
	// Building the road step by step walks the featured project along it to 300 itself.
	road := m.featuredRoad(m.t.Jobs["300"], m.closedStreets(), reach)
	if len(road) == 0 || road[0] != f.Job {
		t.Fatalf("road %v, featured %s", road, f.Job)
	}
	for i, id := range road {
		if m.st.Featured.Job != id || m.st.Featured.Goal != "300" {
			t.Fatalf("step %d: featured %+v, want %s on the way to 300 (road %v)", i, m.st.Featured, id, road)
		}
		m.row(id).Done = m.ms()
		m.featuredBuilt(id)
	}
	if f := m.st.Featured; f == nil || f.Job != "300" || f.Goal != "" || f.By != "admin" {
		t.Fatalf("after the road was built: %+v, want 300 itself", f)
	}
}

// A small world for the road: S (start) - A, and three unbuilt streets in a row behind A:
// X (job 1, built from A), Y (job 2, built from X), then the goal's board Y offers job 3 (Z).
// Job 4 builds W from A, a second road to Y (job 5 builds Y from W too).
func featuredRoadWorld(t *testing.T) *projects {
	c := openRoadsCase{
		Start: "GS",
		Roads: map[string][]string{
			"GS": {"GA"}, "GA": {"GS", "GX", "GW"},
			"GX": {"GA", "GY"}, "GY": {"GX", "GZ"}, "GZ": {"GY"}, "GW": {"GA"},
		},
		Jobs: map[string]projJob{
			"1": {Kind: "street", Street: "GX", Offer: []string{"GA"}, Connecting: []string{"GA"}, Label: "Ex Lane"},
			"2": {Kind: "street", Street: "GY", Offer: []string{"GX"}, Connecting: []string{"GX"}, Label: "Why Way"},
			"3": {Kind: "street", Street: "GZ", Offer: []string{"GY"}, Connecting: []string{"GY"}, Label: "Zed Row", Hub: "Testwood"},
			"4": {Kind: "street", Street: "GW", Offer: []string{"GA"}, Connecting: []string{"GA"}, Label: "Double Way"},
		},
	}
	return openRoadsWorld(t, c, true)
}

func TestFeaturedAdminStepWalksTheRoad(t *testing.T) {
	m := featuredRoadWorld(t)
	if got := m.featuredRoad(m.t.Jobs["3"], m.closedStreets(), func() map[string]bool { _, r := m.openWorldNow(); return r }()); strings.Join(got, ",") != "1,2" {
		t.Fatalf("road to job 3: %v, want 1,2", got)
	}
	if st := m.setFeatured("3"); st != "step" || m.st.Featured.Job != "1" || m.st.Featured.Goal != "3" {
		t.Fatalf("status %q featured %+v", st, m.st.Featured)
	}
	// Another project built off the road changes nothing.
	m.row("4").Done = m.ms()
	m.featuredBuilt("4")
	if m.st.Featured.Job != "1" {
		t.Fatalf("after job 4: %+v", m.st.Featured)
	}
	m.row("1").Done = m.ms()
	m.featuredBuilt("1")
	if f := m.st.Featured; f.Job != "2" || f.Goal != "3" || f.By != "admin" {
		t.Fatalf("after job 1: %+v, want 2 on the way to 3", f)
	}
	m.row("2").Done = m.ms()
	m.featuredBuilt("2")
	if f := m.st.Featured; f.Job != "3" || f.Goal != "" || f.By != "admin" {
		t.Fatalf("after job 2: %+v, want 3", f)
	}
	// And kept as any choice is, until built; then the rule picks (nothing is left).
	m.row("3").Done = m.ms()
	m.featuredBuilt("3")
	if m.st.Featured != nil {
		t.Fatalf("after job 3: %+v", m.st.Featured)
	}
}

// The goal reached another way (its step's road shortened by a project off the road) is featured
// as soon as players can reach it.
func TestFeaturedAdminGoalReachedAnotherWay(t *testing.T) {
	m := featuredRoadWorld(t)
	m.setFeatured("3")
	// A teleporter from A to Y opens with nothing built: Y (unbuilt) is entered by the free way.
	m.t.Free = map[string][]string{"GA": {"GY"}}
	m.row("4").Done = m.ms()
	m.featuredBuilt("4")
	if f := m.st.Featured; f.Job != "3" || f.Goal != "" {
		t.Fatalf("goal reachable by a free way: %+v, want 3", f)
	}
}

// No road at all: the rule picks, and the console says so with what is featured.
func TestFeaturedAdminNoRoadFallsBackToTheRule(t *testing.T) {
	m := featuredRoadWorld(t)
	m.t.Jobs["9"] = projJob{Kind: "street", Street: "GQ", Offer: []string{"GP"}, Connecting: []string{"GP"}, Phases: []projPhaseDef{{C: "c1"}}, Divisor: 50, Label: "Nowhere"}
	m.h.provided["projects.self"] = m // the console call finds the module as a registered hub would
	m.st.Featured = nil
	auto := m.pickFeatured()
	code, out := callService(t, adminProjectFeatured, m.h, map[string]any{"job": "9"})
	if code != 200 || out["status"] != "auto" || out["job"] != auto || out["by"] != "auto" {
		t.Fatalf("no road: %d %v, want the rule's %s", code, out, auto)
	}
	// The console's answer names the step and the goal.
	code, out = callService(t, adminProjectFeatured, m.h, map[string]any{"job": "3"})
	if code != 200 || out["status"] != "step" || out["job"] != "1" || out["goal"] != "3" || out["by"] != "admin" {
		t.Fatalf("step: %d %v", code, out)
	}
	if code, out := callService(t, adminProjectFeatured, m.h, map[string]any{}); code != 200 || out["job"] != "1" || out["goal"] != "3" {
		t.Fatalf("read: %d %v", code, out)
	}
	// A reachable choice is featured as asked.
	if code, out := callService(t, adminProjectFeatured, m.h, map[string]any{"job": "4"}); code != 200 || out["status"] != "set" || out["job"] != "4" || out["goal"] != nil {
		t.Fatalf("set: %d %v", code, out)
	}
}

// An administrator's choice kept in a state file from before #780, now out of reach, is moved
// onto its road when the server starts (ensureFeatured).
func TestFeaturedAdminChoiceKeptFromBeforeIsMoved(t *testing.T) {
	m := featuredRoadWorld(t)
	m.st.Featured = &projFeatured{Job: "3", By: "admin", Since: 1}
	m.feat.notice = nil // the start's own pick
	if !m.ensureFeatured() || m.st.Featured.Job != "1" || m.st.Featured.Goal != "3" {
		t.Fatalf("%+v", m.st.Featured)
	}
	if len(m.feat.notice) != 1 || !strings.Contains(m.feat.notice[0], "Ex Lane") || !strings.Contains(m.feat.notice[0], "on the way to Zed Row") {
		t.Fatalf("notice %q", m.feat.notice)
	}
}

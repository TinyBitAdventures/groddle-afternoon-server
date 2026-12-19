package main

import (
	"encoding/json"
	"testing"
	"time"
)

// #1568: the loading card's "Led by" on a first visit to an upgraded street. The world list
// (project_world) and project_built carry a finished upgrade's top 3 of its last phase (GSJS
// locations/location.js getLoadingInfo 3201-3229), names and base cost only, so the card has them
// before the street's own project_street row. Austin 2026-12-19, Explainer dec-19-afternoon-check call 4 (A).

const leadUpgrade = "50" // Upgrade Middle Arbor To Level 3: one phase, kind "upgrade"

func TestUpgradeLeadersGoWithTheWorldList(t *testing.T) {
	r := newProjRig(t, "", newFakeProjectLedger(), time.Unix(1_700_000_000, 0))
	if r.m.t.Jobs[leadUpgrade].Kind != "upgrade" {
		t.Fatalf("job %s is an upgrade", leadUpgrade)
	}
	done := r.m.ms() - 3_600_000
	row := r.m.row(leadUpgrade)
	row.Done = done
	row.Per = []projPhaseRec{{Mine: []projContrib{
		{ID: 11, Name: "Di", Cost: 5},
		{ID: 12, Name: "Ada", Cost: 50},
		{ID: 13, Name: "Zed", Cost: 0},
		{ID: 14, Name: "Bo", Cost: 30},
		{ID: 15, Name: "Cy", Cost: 15},
	}}}
	// A finished street job (not an upgrade) and a world-built upgrade with nobody in it: no top.
	street := r.m.row(projJobID)
	street.Done = done
	street.Per = []projPhaseRec{{Mine: []projContrib{{ID: 12, Name: "Ada", Cost: 9}}}}
	empty := r.m.row("16")
	empty.Done = done

	a := r.player(1, "Viewer", "GOTHER")
	world := kinds(drain(a), "project_world")
	if len(world) != 1 {
		t.Fatalf("one project_world: %v", world)
	}
	built := world[0]["built"].(map[string]any)
	up := built[leadUpgrade].(map[string]any)
	top, _ := up["top"].([]any)
	if len(top) != projectLeadSize {
		t.Fatalf("the top 3 of the last phase: %v", up)
	}
	want := []struct {
		name string
		cost float64
	}{{"Ada", 50}, {"Bo", 30}, {"Cy", 15}}
	for i, w := range want {
		c := top[i].(map[string]any)
		if c["name"] != w.name || c["cost"] != w.cost {
			t.Fatalf("leader %d: %v, want %v", i, c, w)
		}
		// Names and counts only: no player id, nothing else.
		if len(c) != 2 {
			t.Fatalf("only name and cost go out: %v", c)
		}
	}
	if num(up["at"]) != float64(done) {
		t.Fatalf("when, as before: %v", up)
	}
	for _, id := range []string{projJobID, "16"} {
		b, ok := built[id].(map[string]any)
		if !ok {
			t.Fatalf("%s is in the world list: %v", id, built)
		}
		if _, has := b["top"]; has {
			t.Fatalf("%s carries no top: %v", id, b)
		}
	}
}

func TestUpgradeLeadersGoWithProjectBuilt(t *testing.T) {
	r := newProjRig(t, "", newFakeProjectLedger(), time.Unix(1_700_000_000, 0))
	r.m.ledger = nil
	r.m.trusted = true
	job := r.m.t.Jobs[leadUpgrade]
	board := job.Offer[0]
	a := r.player(1, "Ada", board)
	c := r.player(3, "Cy", "GOTHER")
	drain(a)
	drain(c)
	row := r.m.row(leadUpgrade)
	row.Started = r.m.ms()
	total := phaseTotal(r, job, 0)
	row.Per = []projPhaseRec{{Mine: []projContrib{{ID: 1, Name: "Ada", Cost: total - total/4}, {ID: 2, Name: "Bo", Cost: total / 4}}}}
	row.Got = fullGot(r, job, 0)
	r.m.settleIfComplete(leadUpgrade, 1)
	built := kinds(drain(c), "project_built")
	if len(built) != 1 || built[0]["job"] != leadUpgrade {
		t.Fatalf("project_built to everyone: %v", built)
	}
	top, _ := built[0]["top"].([]any)
	if len(top) != 2 || top[0].(map[string]any)["name"] != "Ada" || top[1].(map[string]any)["name"] != "Bo" {
		t.Fatalf("the finished upgrade's leaders: %v", built[0])
	}
	if _, has := top[0].(map[string]any)["id"]; has {
		t.Fatalf("no player id: %v", top)
	}
}

func TestUpgradeLeadersOnlyForADoneUpgrade(t *testing.T) {
	up := projJob{Kind: "upgrade"}
	per := []projPhaseRec{{Mine: []projContrib{{ID: 1, Name: "Ada", Cost: 9}}}}
	if upgradeLeaders(up, nil) != nil || upgradeLeaders(up, &projRow{Per: per}) != nil {
		t.Fatal("not done: none")
	}
	if upgradeLeaders(projJob{Kind: "street"}, &projRow{Done: 1, Per: per}) != nil {
		t.Fatal("a street job: none")
	}
	if upgradeLeaders(up, &projRow{Done: 1}) != nil {
		t.Fatal("built from the start: none")
	}
	b, _ := json.Marshal(upgradeLeaders(up, &projRow{Done: 1, Per: per}))
	if string(b) != `[{"name":"Ada","cost":9}]` {
		t.Fatalf("shape: %s", b)
	}
}

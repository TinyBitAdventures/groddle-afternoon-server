package main

import "testing"

// R64 (Austin 2026-12-01, "Owner only, like Glitch"): a rare item on the shared ground comes up only
// for its owner, its dropper (rare_item canPickup, antique_spigot.js 326-334: "This does not belong to
// you!"), even once the dropper has walked away; an ordinary stack still goes to the first to ask.
func TestARareItemOnTheGroundComesUpOnlyForItsDropper(t *testing.T) {
	r := newDropRig(t)
	if !r.m.table.Items["stoot_barfield_pullstring_doll"].Rare || r.m.table.Items["apple"].Rare {
		t.Fatalf("the trade table marks the rare_item classes rare (tools/build-realtime-trade.mjs)")
	}
	ada, bo, _ := r.trio()
	r.do(ada, map[string]any{"t": "ground_drop", "ref": "d1", "item": map[string]any{"c": "stoot_barfield_pullstring_doll", "n": 1}, "x": 1050, "y": -120})
	r.settle()
	op := r.site.drops[len(r.site.drops)-1].Op
	// Ada walks away: the 100 px guard is gone, but the doll is still hers.
	r.move(ada, 2400, -100)
	drain(ada)
	drain(bo)
	r.do(bo, map[string]any{"t": "ground_pickup", "id": op})
	if f := only(t, drain(bo), "ground_taken"); f["status"] != "refused" || f["why"] != "rare" || f["text"] != "This does not belong to you!" {
		t.Fatalf("Bo picks up Ada's doll: %v", f)
	}
	if len(r.pending) != 0 || len(r.site.takes) != 0 {
		t.Fatalf("nothing is asked of the site: %v", r.site.takes)
	}
	// A part of it is refused the same way.
	r.do(bo, map[string]any{"t": "ground_pickup", "id": op, "n": 1})
	if f := only(t, drain(bo), "ground_taken"); f["why"] != "rare" {
		t.Fatalf("Bo asks for one: %v", f)
	}
	// Ada takes it back.
	r.move(ada, 1100, -100)
	drain(ada)
	r.do(ada, map[string]any{"t": "ground_pickup", "id": op})
	r.settle()
	if len(r.site.takes) != 1 || r.site.takes[0] != op+":7:pickup" {
		t.Fatalf("Ada's take: %v", r.site.takes)
	}
}

func TestARareStackLoadedFromTheSiteKeepsItsDropper(t *testing.T) {
	r := newDropRig(t)
	_, bo, _ := r.trio()
	s := r.m.addRow(dropRow{ID: "drop-00000000000000aa", By: 7, Name: "Ada", Street: dropStreet, X: 1250, Y: -120, C: "antique_spigot", N: 1})
	if s == nil {
		t.Fatalf("the row loads")
	}
	s.unlocked = true
	r.do(bo, map[string]any{"t": "ground_pickup", "id": s.ID})
	if f := only(t, drain(bo), "ground_taken"); f["why"] != "rare" {
		t.Fatalf("Bo picks up Ada's Antique Spigot: %v", f)
	}
}

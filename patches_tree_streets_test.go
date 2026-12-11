package main

import (
	"testing"
	"time"
)

// Xhola Mades (Tamila, hub 92): a Bean Tree (tree:0), a Bubble Tree (tree:1) and a Wood Tree (tree:2)
// and no soil of its own (data/objects.json, data/patches.json). Player report #1175: one player saw
// its Bubble Tree, a friend something else.
const xholaMades = "GIFU9C04IE72O8K"

// #1175 (Austin 2026-12-11, "shared Patches everywhere"): a dead street tree's plot is everyone's on
// every street with shared trees, not only the 100 with soil (patches.go adopt returned at once off
// them, so each save kept its own Patch and Seedling).
func TestPatchATreeStreetWithNoSoilSharesTheDeadTreesPlotAndItsSeedling(t *testing.T) {
	r := newPatchRig(t, true)
	if !r.g.w.shared(xholaMades) {
		t.Fatal("Xhola Mades is not shared: a dead tree's plot there is each save's own")
	}
	bubble := sharedWorld.streets[xholaMades]["tree:1"]
	a := r.player(1, "Aaor", xholaMades, bubble.x, bubble.y)
	b := r.player(2, "Crinkle", xholaMades, bubble.x+20, bubble.y)
	r.mod.killTree(xholaMades, r.mod.get(xholaMades, bubble), 0)
	if p := r.live(xholaMades, "tree:1"); p == nil || !p.adopted || p.stage != "dead" || p.dead != "trant_bubble_dead" {
		t.Fatalf("the dead Bubble Tree's plot is %+v", p)
	}
	for _, cl := range []*Client{a, b} {
		fr := r.frames(cl, "patches")
		if len(fr) != 1 || plotOf(t, fr[0], "tree:1")["stage"] != "dead" {
			t.Fatalf("%s heard %v", cl.Name(), fr)
		}
	}
	r.pact(a, 1, "tree:1", "clear", nil)
	r.ok(a)
	r.ledger.give(1, "bean_bubble", 1)
	r.pact(a, 2, "tree:1", "tend", nil)
	r.ok(a)
	r.pact(a, 3, "tree:1", "plant", map[string]any{"bean": "bean_bubble"})
	r.ok(a)
	r.drain(b)
	r.send(b, map[string]any{"t": "patch_sync"})
	p := plotOf(t, r.only(b, "patches"), "tree:1")
	if p["stage"] != "seedling" || p["seedling"].(map[string]any)["planter"] != float64(1) {
		t.Fatalf("Crinkle sees %v, not Aaor's Seedling", p)
	}
}

// A tree that died on the server before its street was shared has no plot there: the first sync
// after the switch adopts it, so everyone sees the one dead tree (and the Patch a Wood Tree left).
func TestPatchATreeThatDiedBeforeTheSwitchIsAdoptedAtTheFirstSync(t *testing.T) {
	r := newPatchRig(t, true)
	bubble := sharedWorld.streets[xholaMades]["tree:1"]
	wood := sharedWorld.streets[xholaMades]["tree:2"]
	for _, s := range []*objSpot{bubble, wood} {
		ob := r.mod.get(xholaMades, s)
		ob.dead = true // as the state file keeps a death from before: no patches.adopt then
	}
	a := r.player(1, "Aaor", xholaMades, bubble.x, bubble.y)
	b := r.player(2, "Crinkle", xholaMades, bubble.x+20, bubble.y)
	r.drain(a)
	r.drain(b)
	r.send(a, map[string]any{"t": "patch_sync"})
	snap := r.only(a, "patches")
	if p := plotOf(t, snap, "tree:1"); p["stage"] != "dead" || p["dead"] != "trant_bubble_dead" {
		t.Fatalf("the dead Bubble Tree's plot is %v", p)
	}
	if p := plotOf(t, snap, "tree:2"); p["stage"] != "dirty" {
		t.Fatalf("the dead Wood Tree's Patch is %v", p)
	}
	if p := snap["plots"].(map[string]any)["tree:0"]; p != nil {
		t.Fatalf("the living Bean Tree has a plot: %v", p)
	}
	if fr := r.frames(b, "patches"); len(fr) != 1 || plotOf(t, fr[0], "tree:1")["stage"] != "dead" {
		t.Fatalf("the others on the street heard %v", fr)
	}
	r.send(a, map[string]any{"t": "patch_sync"})
	if n := len(r.only(a, "patches")["plots"].(map[string]any)); n != 2 {
		t.Fatalf("a second sync has %d plots", n)
	}
}

// The trees round of the hand-over (site PatchPayout.php "round":"trees", the safest default):
// a Seedling or tree a player grew in their own copy of a dead street tree's plot is kept for
// everyone where the shared spot is free; where the street's tree still stands (the save's death
// was its own) or someone planted the shared plot first, it is refunded to its planter.
func TestPatchTheTreesRoundKeepsASeedlingWhereTheSharedSpotIsFree(t *testing.T) {
	defer func() { patchesSeedForTest = "" }()
	now := time.UnixMilli(gameEpochMs + 2000*gameDayMs + 3_600_000).UnixMilli()
	patchesSeedForTest = writeSeed(t,
		// Aaor's Bubble Tree Seedling where the Bubble Tree died on the server too: kept.
		patchSeed{ID: xholaMades + "|tree:1", Street: xholaMades, Key: "tree:1", User: 572, Stage: "seedling", Tree: "trant_bubble", Bean: "bean_bubble",
			PlantedAt: now - 60_000, MinAt: now + 240_000, MaxAt: now + 14_340_000, Petted: 1},
		// A Bean Tree grown where the server's Bean Tree still stands: refunded, the bean and its fruit.
		patchSeed{ID: xholaMades + "|tree:0", Street: xholaMades, Key: "tree:0", User: 573, Stage: "tree", Tree: "trant_bean", Bean: "bean_bean",
			Maturity: 3, Health: 7, Fruit: 4},
		// A Wood Tree Seedling where someone planted the shared Patch first: refunded.
		patchSeed{ID: xholaMades + "|tree:2", Street: xholaMades, Key: "tree:2", User: 574, Stage: "seedling", Tree: "wood_tree", Bean: "bean_wood"},
		// An Egg Plant in a dead tree's plain plot does not fit: refunded.
		patchSeed{ID: "GA9KL58B1D82CDV|tree:0", Street: "GA9KL58B1D82CDV", Key: "tree:0", User: 575, Stage: "seedling", Tree: "trant_egg", Bean: "bean_egg"},
	)
	r := newPatchRig(t, true)
	r.mod.get(xholaMades, sharedWorld.streets[xholaMades]["tree:1"]).dead = true
	r.mod.get(xholaMades, sharedWorld.streets[xholaMades]["tree:2"]).dead = true
	r.mod.get("GA9KL58B1D82CDV", sharedWorld.streets["GA9KL58B1D82CDV"]["tree:0"]).dead = true
	// Someone planted the Wood Tree's shared Patch before the seed landed.
	r.g.adoptDead(xholaMades)
	taken := r.live(xholaMades, "tree:2")
	taken.stage, taken.since = "seedling", now
	taken.seed = &pSeedling{tree: "wood_tree", bean: "bean_wood", plantedAt: now, minAt: now + 300_000, maxAt: now + 14_400_000, planter: 9}
	aaor := r.hub.Connect(Claims{Sub: 572, Name: "Aaor"})
	if got := grantsOf(r, aaor); len(got) != 0 {
		t.Fatalf("the kept Seedling was also refunded %v", got)
	}
	p := r.live(xholaMades, "tree:1")
	if p == nil || !p.adopted || p.stage != "seedling" || p.seed.planter != 572 || p.seed.tree != "trant_bubble" || p.seed.petted != 1 {
		t.Fatalf("Aaor's Seedling is %+v", p)
	}
	if got := grantsOf(r, r.hub.Connect(Claims{Sub: 573, Name: "Bea"})); got["bean_bean"] != 1 || got["bean_plain"] != 4 || len(got) != 2 {
		t.Fatalf("the Bean Tree under a living one refunded %v", got)
	}
	if r.live(xholaMades, "tree:0") != nil {
		t.Fatal("a plot was made under the living Bean Tree")
	}
	if got := grantsOf(r, r.hub.Connect(Claims{Sub: 574, Name: "Wim"})); got["bean_wood"] != 1 || len(got) != 1 {
		t.Fatalf("the taken Wood Tree Patch refunded %v", got)
	}
	if p := r.live(xholaMades, "tree:2"); p.seed == nil || p.seed.planter != 9 {
		t.Fatalf("Cy's Seedling was overwritten: %+v", p)
	}
	if got := grantsOf(r, r.hub.Connect(Claims{Sub: 575, Name: "Eg"})); got["bean_egg"] != 1 {
		t.Fatalf("the Egg Plant refunded %v", got)
	}
}

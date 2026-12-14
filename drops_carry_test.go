package main

import "testing"

// Lane roofkeep: a house style kept, or a floor built, left the shared stacks where the old house had them:
// the game draws each settled onto the house as it stands, so one on a roof that now stands higher showed on
// the ground (or in the attic), and every visitor saw it there. As Glitch's applyUpgrade (items/include/
// furniture.js 15-80) the owner's game now works out where each goes and sends the moves; the site carries
// them all in one transaction, once.

const (
	carryRoof  = "drop-0000000000000ca1" // Ada's, on her house's roof on the home street
	carryAttic = "drop-0000000000000ca2" // Bo's, in Ada's attic (ground floor)
	carryHigh  = "drop-0000000000000ca3" // Ada's, on the ground floor's roof
	carryElse  = "drop-0000000000000ca4" // on Bo's own home street
)

func carryRig(t *testing.T) (*dropRig, *Client, *Client) {
	r := newDropRig(t)
	rows := []dropRow{
		{ID: carryRoof, By: 7, Name: "Ada", Street: "HOME-7", X: 50, Y: 680, C: "apple", N: 3, At: 1},
		{ID: carryAttic, By: 9, Name: "Bo", Street: "HOUSE-7", X: 300, Y: 133, C: "cherry", N: 2, At: 2},
		{ID: carryHigh, By: 7, Name: "Ada", Street: "HOUSE-7", X: 500, Y: -36, C: "apple", N: 1, At: 3},
		{ID: carryElse, By: 9, Name: "Bo", Street: "HOME-9", X: 50, Y: 680, C: "apple", N: 1, At: 4},
	}
	for _, row := range rows {
		r.m.addRow(row)
		r.site.ground = append(r.site.ground, row)
	}
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.at(ada, "HOME_7", 900, 870)
	r.at(bo, "HOME_7", 1200, 870)
	r.settle()
	drain(ada)
	drain(bo)
	return r, ada, bo
}

func TestTheOwnersHouseChangeCarriesTheSharedStacksOnItsRoof(t *testing.T) {
	r, ada, bo := carryRig(t)
	// A visitor cannot move the owner's stacks.
	r.do(bo, map[string]any{"t": "ground_carry", "moves": []any{map[string]any{"id": carryRoof, "x": 860, "y": 520}}, "ox": 810})
	if f := oneOf(t, drain(bo), "ground_carried"); f["status"] != "refused" || f["why"] != "place" {
		t.Fatalf("a visitor's carry: %v", f)
	}
	// Only stacks lying here, each once, to nowhere but here (the home street has no other floor).
	for _, bad := range []map[string]any{
		{"t": "ground_carry", "moves": []any{}},
		{"t": "ground_carry", "moves": []any{map[string]any{"id": carryRoof, "x": 860}}},
		{"t": "ground_carry", "moves": []any{map[string]any{"id": carryRoof, "x": 860, "y": 520}, map[string]any{"id": carryRoof, "x": 870, "y": 520}}},
		{"t": "ground_carry", "moves": []any{map[string]any{"id": carryRoof, "x": 860, "y": 520, "to": "HOUSE_7_1"}}},
	} {
		r.do(ada, bad)
		if f := oneOf(t, drain(ada), "ground_carried"); f["why"] != "bad" {
			t.Fatalf("%v: %v", bad, f)
		}
		r.fire(dropEvery) // the rate bucket
	}
	r.do(ada, map[string]any{"t": "ground_carry", "moves": []any{map[string]any{"id": carryElse, "x": 860, "y": 520}}, "ox": 810})
	if f := oneOf(t, drain(ada), "ground_carried"); f["why"] != "gone" {
		t.Fatalf("a stack on another street: %v", f)
	}
	r.settle()
	if len(r.site.carries) != 0 {
		t.Fatalf("refused carries reached the site: %+v", r.site.carries)
	}

	r.fire(dropEvery)
	r.do(ada, map[string]any{"t": "ground_carry", "moves": []any{map[string]any{"id": carryRoof, "x": 860, "y": 520}}, "ox": 810})
	r.settle()
	if len(r.site.carries) != 1 {
		t.Fatalf("one ask of the site: %+v", r.site.carries)
	}
	c := r.site.carries[0]
	if c.ID != 7 || c.Street != "HOME-7" || len(c.Moves) != 1 || c.Moves[0] != (carryMove{Drop: carryRoof, Street: "HOME-7", X: 50, Y: 520}) {
		t.Fatalf("the carry asked: %+v", c)
	}
	if s := r.m.stacks[carryRoof]; s.Street != "HOME_7" || s.X != 50 || s.Y != 520 {
		t.Fatalf("this server's copy: %+v", s)
	}
	if f := oneOf(t, drain(ada), "ground_carried"); f["status"] != "settled" || f["n"] != float64(1) {
		t.Fatalf("the owner's answer: %v", f)
	}
	// Everyone on the street sees it on the new roof.
	st := oneOf(t, drain(bo), "ground_state")
	for _, s := range st["stacks"].([]any) {
		if s := s.(map[string]any); s["id"] == carryRoof && s["y"] != float64(520) {
			t.Fatalf("Bo sees it at y %v", s["y"])
		}
	}
}

// A floor built over the one-floor house: its roof and attic stacks go up to the new top floor, x from that
// floor's own 0 (no "ox": an upper floor's x is its own), and leave the ground floor for everyone there.
func TestAFloorBuiltCarriesTheRoofAndAtticStacksUpToTheNewTopFloor(t *testing.T) {
	r, ada, bo := carryRig(t)
	r.at(ada, "HOUSE_7", 900, 620)
	r.at(bo, "HOUSE_7", 1200, 620)
	r.settle()
	drain(ada)
	drain(bo)
	// Not to someone else's house.
	r.do(ada, map[string]any{"t": "ground_carry", "moves": []any{map[string]any{"id": carryAttic, "x": 300, "y": 153, "to": "HOUSE_9_1"}}, "ox": 600})
	if f := oneOf(t, drain(ada), "ground_carried"); f["why"] != "bad" {
		t.Fatalf("to another house: %v", f)
	}
	r.fire(dropEvery)
	r.do(ada, map[string]any{"t": "ground_carry", "ox": 600, "moves": []any{
		map[string]any{"id": carryAttic, "x": 300, "y": 153, "to": "HOUSE_7_1"},
		map[string]any{"id": carryHigh, "x": 500, "y": 153, "to": "HOUSE_7_1"},
	}})
	r.settle()
	c := r.site.carries[0]
	if c.Street != "HOUSE-7" || len(c.Moves) != 2 || c.Moves[0] != (carryMove{Drop: carryAttic, Street: "HOUSE-7-1", X: 300, Y: 153}) {
		t.Fatalf("the carry asked: %+v", c)
	}
	for _, id := range []string{carryAttic, carryHigh} {
		if s := r.m.stacks[id]; s.Street != "HOUSE_7_1" || s.Y != 153 {
			t.Fatalf("%s: %+v", id, s)
		}
	}
	if n := len(r.m.byStreet["HOUSE_7"]); n != 0 {
		t.Fatalf("the ground floor still holds %d", n)
	}
	if n := len(r.m.byStreet["HOUSE_7_1"]); n != 2 {
		t.Fatalf("the new floor holds %d", n)
	}
	if st := oneOf(t, drain(bo), "ground_state"); len(st["stacks"].([]any)) != 0 {
		t.Fatalf("Bo still sees them on the ground floor: %v", st)
	}
	// Up there they are seen.
	r.at(bo, "HOUSE_7_1", 300, 620)
	r.settle()
	if st := oneOf(t, drain(bo), "ground_state"); len(st["stacks"].([]any)) != 2 {
		t.Fatalf("upstairs: %v", st)
	}
}

// A lost answer leaves this server's copies as they were and asks again with the same op; the site answers
// as recorded, carrying nothing twice. Meanwhile nothing is dropped there.
func TestACarryWithALostAnswerIsAskedAgainAndCarriesEachStackOnce(t *testing.T) {
	r, ada, _ := carryRig(t)
	r.site.carryLost = 1
	r.do(ada, map[string]any{"t": "ground_carry", "moves": []any{map[string]any{"id": carryRoof, "x": 860, "y": 520}}, "ox": 810})
	r.settle()
	if s := r.m.stacks[carryRoof]; s.Y != 680 {
		t.Fatalf("no answer yet, nothing moved here: %+v", s)
	}
	r.do(ada, map[string]any{"t": "ground_drop", "ref": "d1", "item": map[string]any{"c": "apple", "n": 1}, "x": 900, "y": 870, "ox": 810})
	if f := only(t, drain(ada), "ground_dropped"); f["why"] != "busy" {
		t.Fatalf("a drop while the carry waits: %v", f)
	}
	if n := r.fire(dropLoadRetry); n != 1 {
		t.Fatalf("asked again once: %d", n)
	}
	r.settle()
	if len(r.site.carries) != 2 || r.site.carries[0].Op != r.site.carries[1].Op {
		t.Fatalf("the same op asked again: %+v", r.site.carries)
	}
	if s := r.m.stacks[carryRoof]; s.Y != 520 {
		t.Fatalf("carried once: %+v", s)
	}
	if f := oneOf(t, drain(ada), "ground_carried"); f["status"] != "settled" {
		t.Fatalf("the answer: %v", f)
	}
}

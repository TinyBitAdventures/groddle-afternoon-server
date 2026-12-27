package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	petsBlock  = "GQRMM1100BLOCK1"
	petsBlock2 = "GQRME1100BLOCK1"
)

type petsRig struct {
	hub *Hub
	mod *homePets
	now time.Time
}

// newPetsRig is a hub with only the released-animals module, its clock moved by the test.
func newPetsRig(t *testing.T, path string) *petsRig {
	t.Helper()
	r := &petsRig{now: time.Unix(1_800_000_000, 0)}
	saved, savedPath := modules, petsFileForTest
	petsFileForTest = path
	if path == "" {
		petsFileForTest = "off"
	}
	modules = []moduleFactory{func(h *Hub) Module { m := newHomePets(h); r.mod = m.(*homePets); return m }}
	t.Cleanup(func() { modules, petsFileForTest = saved, savedPath })
	r.hub = NewHub(func() time.Time { return r.now })
	r.hub.afterFunc = func(d time.Duration, fn func()) func() bool { return func() bool { return true } }
	return r
}

func (r *petsRig) tick() { r.now = r.now.Add(time.Second) }

func petRows(rows ...map[string]any) []map[string]any { return rows }

func pig(id string, x float64, name string) map[string]any {
	return map[string]any{"id": id, "class": "npc_piggy", "x": x, "homeX": x, "name": name}
}

func petsOwners(t *testing.T, msg map[string]any) map[float64][]any {
	t.Helper()
	out := map[float64][]any{}
	for _, o := range msg["owners"].([]any) {
		row := o.(map[string]any)
		out[row["id"].(float64)] = row["rows"].([]any)
	}
	return out
}

// The migration: the save's animals sent at every connect are kept once, never doubled, and
// a second identical put changes nothing and tells nobody.
func TestPetsPutIsKeptOnceAndSendingAgainChangesNothing(t *testing.T) {
	r := newPetsRig(t, "")
	ada := joinAt(r.hub, 1, "Ada", "GLI10ELSEWHERE", 100, 900)
	bo := joinAt(r.hub, 2, "Bo", petsBlock, 500, 900)
	frames(bo)
	rows := petRows(pig("a1", 600, "wilbur"), map[string]any{"id": "a2", "class": "npc_chicken", "x": 700, "homeX": 690})
	// From anywhere: the first connect after the update sends the save's animals on each block.
	send(r.hub, ada, map[string]any{"t": "pets_put", "street": petsBlock, "rows": rows})
	if ok := lastOf(t, ada, "pets_put_ok"); ok["n"] != 2.0 || ok["street"] != petsBlock {
		t.Fatalf("ack %v", ok)
	}
	got := petsOwners(t, lastOf(t, bo, "pets"))
	if len(got[1]) != 2 {
		t.Fatalf("Bo on the block sees %v", got)
	}
	// The same set again (a reconnect, a reload): kept as it was, nobody told again.
	r.tick()
	send(r.hub, ada, map[string]any{"t": "pets_put", "street": petsBlock, "rows": rows})
	if ok := lastOf(t, ada, "pets_put_ok"); ok["n"] != 2.0 {
		t.Fatalf("second ack %v", ok)
	}
	noneOf(t, bo, "pets")
	// A doubled row in one frame is one animal.
	r.tick()
	send(r.hub, ada, map[string]any{"t": "pets_put", "street": petsBlock, "rows": petRows(pig("a1", 600, "wilbur"), pig("a1", 600, "wilbur"), pig("a3", 900, ""))})
	kept := r.hub.provided["pets.of"].(func(string, int64) []petRow)(petsBlock, 1)
	if len(kept) != 2 || kept[0].ID != "a1" || kept[1].ID != "a3" {
		t.Fatalf("kept %v", kept)
	}
	// Set free, captured or starved: the next set leaves it out; [] clears.
	r.tick()
	send(r.hub, ada, map[string]any{"t": "pets_put", "street": petsBlock, "rows": []any{}})
	if kept := r.hub.provided["pets.of"].(func(string, int64) []petRow)(petsBlock, 1); len(kept) != 0 {
		t.Fatalf("cleared %v", kept)
	}
	if got := petsOwners(t, lastOf(t, bo, "pets")); len(got) != 0 {
		t.Fatalf("Bo after the clear %v", got)
	}
}

// Only the Quarter's lot blocks: a public street, a home or an apartment hall keeps nothing here.
func TestPetsOnlyOnLotBlocks(t *testing.T) {
	r := newPetsRig(t, "")
	ada := joinAt(r.hub, 1, "Ada", petsBlock, 100, 900)
	frames(ada)
	for _, street := range []string{"GLI10ELSEWHERE", "HOME_1", "GDOBRLULU2V24DS"} {
		r.tick()
		send(r.hub, ada, map[string]any{"t": "pets_put", "street": street, "rows": petRows(pig("a1", 600, ""))})
		noneOf(t, ada, "pets_put_ok")
	}
	// A connect sends every block at once: each is kept.
	send(r.hub, ada, map[string]any{"t": "pets_put", "street": petsBlock2, "rows": petRows(pig("a1", 600, ""))})
	if ok := lastOf(t, ada, "pets_put_ok"); ok["street"] != petsBlock2 {
		t.Fatalf("second block at once %v", ok)
	}
	// The block's other tsid prefix is the same block.
	r.tick()
	send(r.hub, ada, map[string]any{"t": "pets_put", "street": "L" + petsBlock[1:], "rows": petRows(pig("a1", 600, ""))})
	if ok := lastOf(t, ada, "pets_put_ok"); ok["street"] != petsBlock {
		t.Fatalf("L prefix %v", ok)
	}
}

// Bad rows never reach other players: unknown classes and ids, wild spots, names the game's
// naming refuses or with a bad word.
func TestPetsRowsAreCleaned(t *testing.T) {
	rows := cleanPetRows([]petRow{
		{ID: "a1", Class: "npc_piggy", X: 10, HomeX: 10, Name: "wilbur"},
		{ID: "a2", Class: "npc_rook", X: 10},
		{ID: "../x", Class: "npc_piggy", X: 10},
		{ID: "a3", Class: "npc_piggy", X: 1e9},
		{ID: "a4", Class: "npc_chicken", X: 12.6, HomeX: 1e12, Name: "<b>hi</b>"},
		{ID: "a5", Class: "npc_butterfly", X: 5, HomeX: 5, Name: "shit"},
	})
	if len(rows) != 3 || rows[0].Name != "wilbur" || rows[1].ID != "a4" || rows[1].X != 13 || rows[1].HomeX != 13 || rows[1].Name != "" || rows[2].Name != "" {
		t.Fatalf("cleaned %+v", rows)
	}
	var many []petRow
	for i := 0; i < petsPerOwner+5; i++ {
		many = append(many, petRow{ID: "a" + string(rune('0'+i%10)) + string(rune('0'+i/10)), Class: "npc_piggy", X: 1})
	}
	if got := cleanPetRows(many); len(got) != petsPerOwner {
		t.Fatalf("capped to %d", len(got))
	}
}

// Capitalized and G1207-punctuated pet names survive cleaning, broadcast and reload, while HTML,
// control characters, punctuation-only names, overlong names and bad words are blanked.
func TestPetsNamesMatchG1207Rule(t *testing.T) {
	valid := [][2]string{
		{"Sir Oinks", "Sir Oinks"},
		{"Mr. Piggy", "Mr. Piggy"},
		{"O'Malley", "O'Malley"},
		{"O\u2019Malley", "O'Malley"},
		{"El Jalapeno", "El Jalapeno"},
		{"Wil-bur", "Wil-bur"},
		{"  Dr. O\u2019Hare-Smythe  ", "Dr. O'Hare-Smythe"},
		{strings.Repeat("A", petsNameMax), strings.Repeat("A", petsNameMax)},
	}
	for _, tc := range valid {
		got := cleanPetRows([]petRow{{ID: "a1", Class: "npc_piggy", X: 10, HomeX: 10, Name: tc[0]}})
		if len(got) != 1 || got[0].Name != tc[1] {
			t.Errorf("cleanPetRows(%q) = %+v, want name %q", tc[0], got, tc[1])
		}
	}

	rejected := []string{
		"<b>hi</b>",
		"<script>x</script>",
		"Sir\nOinks",
		"Sir\rOinks",
		"Sir\tOinks",
		"Sir\x00Oinks",
		"Sir\x07Oinks",
		"-'.",
		"...",
		"   ",
		strings.Repeat("A", petsNameMax+1),
		"Shit",
		"Mr. Shit",
	}
	for _, bad := range rejected {
		got := cleanPetRows([]petRow{{ID: "a1", Class: "npc_piggy", X: 10, HomeX: 10, Name: bad}})
		if len(got) != 1 || got[0].Name != "" {
			t.Errorf("cleanPetRows(%q) = %+v, want blank name", bad, got)
		}
	}

	// End-to-end on a block: visitors receive capitalized & punctuated names intact.
	r := newPetsRig(t, "")
	ada := joinAt(r.hub, 1, "Ada", petsBlock, 100, 900)
	bo := joinAt(r.hub, 2, "Bo", petsBlock, 300, 900)
	frames(bo)
	send(r.hub, ada, map[string]any{
		"t":      "pets_put",
		"street": petsBlock,
		"rows":   petRows(pig("a1", 600, "Sir Oinks"), pig("a2", 700, "Mr. Piggy"), pig("a3", 800, "O'Malley")),
	})
	seen := petsOwners(t, lastOf(t, bo, "pets"))[1]
	if len(seen) != 3 ||
		seen[0].(map[string]any)["name"] != "Sir Oinks" ||
		seen[1].(map[string]any)["name"] != "Mr. Piggy" ||
		seen[2].(map[string]any)["name"] != "O'Malley" {
		t.Fatalf("visitor saw %v", seen)
	}
}

// Two owners side by side on one block, and a visitor who arrives later: one list, the same for all.
func TestPetsTwoOwnersSideBySideAndALateVisitorSeeTheSame(t *testing.T) {
	r := newPetsRig(t, "")
	ada := joinAt(r.hub, 1, "Ada", petsBlock, 100, 900)
	bo := joinAt(r.hub, 2, "Bo", petsBlock, 300, 900)
	send(r.hub, ada, map[string]any{"t": "pets_put", "street": petsBlock, "rows": petRows(pig("a1", 600, "wilbur"))})
	send(r.hub, bo, map[string]any{"t": "pets_put", "street": petsBlock, "rows": petRows(pig("a1", 2600, ""), map[string]any{"id": "a2", "class": "npc_butterfly", "x": 2700, "homeX": 2700})})
	aSees := petsOwners(t, lastOf(t, ada, "pets"))
	bSees := petsOwners(t, lastOf(t, bo, "pets"))
	cy := joinAt(r.hub, 3, "Cy", petsBlock, 900, 900)
	cSees := petsOwners(t, lastOf(t, cy, "pets"))
	for who, seen := range map[string]map[float64][]any{"Ada": aSees, "Bo": bSees, "Cy": cSees} {
		if len(seen[1]) != 1 || len(seen[2]) != 2 || seen[1][0].(map[string]any)["name"] != "wilbur" || seen[2][0].(map[string]any)["x"] != 2600.0 {
			t.Fatalf("%s sees %v", who, seen)
		}
	}
	// Ada's "a1" and Bo's "a1" are two animals: each owner's ids are their own.
	// Another block shows neither.
	dee := joinAt(r.hub, 4, "Dee", petsBlock2, 900, 900)
	if got := petsOwners(t, lastOf(t, dee, "pets")); len(got) != 0 {
		t.Fatalf("the other block shows %v", got)
	}
}

// A visitor's pet tells the block (other pages play it), never the actor; only a visitor's verbs,
// on an animal of the class that has the verb, by someone on that block.
func TestPetsActTellsTheBlockOnlyForVisitorVerbs(t *testing.T) {
	r := newPetsRig(t, "")
	ada := joinAt(r.hub, 1, "Ada", petsBlock, 100, 900)
	bo := joinAt(r.hub, 2, "Bo", petsBlock, 300, 900)
	cy := joinAt(r.hub, 3, "Cy", petsBlock, 500, 900)
	send(r.hub, ada, map[string]any{"t": "pets_put", "street": petsBlock, "rows": petRows(pig("a1", 600, ""), map[string]any{"id": "a2", "class": "npc_chicken", "x": 700, "homeX": 700})})
	frames(ada)
	frames(bo)
	frames(cy)
	send(r.hub, bo, map[string]any{"t": "pets_act", "owner": 1, "id": "a1", "verb": "pet"})
	acted := lastOf(t, cy, "pets_acted")
	if acted["owner"] != 1.0 || acted["id"] != "a1" || acted["verb"] != "pet" || acted["by"] != 2.0 {
		t.Fatalf("Cy heard %v", acted)
	}
	lastOf(t, ada, "pets_acted")
	noneOf(t, bo, "pets_acted")
	for _, bad := range []map[string]any{
		{"t": "pets_act", "owner": 1, "id": "a1", "verb": "capture"}, // the owner's
		{"t": "pets_act", "owner": 1, "id": "a1", "verb": "rename"},
		{"t": "pets_act", "owner": 1, "id": "a1", "verb": "squeeze"}, // a Piggy has no squeeze
		{"t": "pets_act", "owner": 1, "id": "a9", "verb": "pet"},     // no such animal
	} {
		r.tick()
		send(r.hub, bo, bad)
		noneOf(t, cy, "pets_acted")
	}
	r.tick()
	send(r.hub, bo, map[string]any{"t": "pets_act", "owner": 1, "id": "a2", "verb": "squeeze"})
	lastOf(t, cy, "pets_acted")
	// The owner's own verbs are their game's: nothing to tell.
	r.tick()
	send(r.hub, ada, map[string]any{"t": "pets_act", "owner": 1, "id": "a1", "verb": "pet"})
	noneOf(t, cy, "pets_acted")
	// Off the block: nothing.
	elsewhere := joinAt(r.hub, 5, "Eve", "GLI10ELSEWHERE", 0, 900)
	send(r.hub, elsewhere, map[string]any{"t": "pets_act", "owner": 1, "id": "a1", "verb": "pet"})
	noneOf(t, cy, "pets_acted")
}

// The owner offline: the animals stay on the block, after a restart too (-pets-file).
func TestPetsStayWhileTheOwnerIsOfflineAndAfterARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pets.json")
	r := newPetsRig(t, path)
	ada := joinAt(r.hub, 1, "Ada", petsBlock, 100, 900)
	send(r.hub, ada, map[string]any{"t": "pets_put", "street": petsBlock, "rows": petRows(pig("a1", 600, "wilbur"))})
	r.hub.Disconnect(ada)
	bo := joinAt(r.hub, 2, "Bo", petsBlock, 300, 900)
	if got := petsOwners(t, lastOf(t, bo, "pets")); len(got[1]) != 1 {
		t.Fatalf("Bo with Ada offline sees %v", got)
	}
	if !r.mod.save() {
		t.Fatal("save")
	}
	flushStateWrites(path)
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	r2 := newPetsRig(t, path)
	cy := joinAt(r2.hub, 3, "Cy", petsBlock, 300, 900)
	got := petsOwners(t, lastOf(t, cy, "pets"))
	if len(got[1]) != 1 || got[1][0].(map[string]any)["name"] != "wilbur" {
		t.Fatalf("after a restart Cy sees %v", got)
	}
}

// Isalan Interval Quarter's 1200 block (2026-12-07) is a lot block from the data alone: animals let out
// there are kept for it and seen by everyone on it, and not on the 1100 block next door.
func TestPetsOnTheAlakol1200Block(t *testing.T) {
	const block, next = "GQRII1200BLOCK1", "GQRII1100BLOCK1"
	r := newPetsRig(t, "")
	ada := joinAt(r.hub, 1, "Ada", block, 100, 900)
	bo := joinAt(r.hub, 2, "Bo", block, 300, 900)
	send(r.hub, ada, map[string]any{"t": "pets_put", "street": block, "rows": petRows(pig("a1", 3444, "wilbur"))})
	if ok := lastOf(t, ada, "pets_put_ok"); ok["street"] != block {
		t.Fatalf("kept on the 1200 block: %v", ok)
	}
	if seen := petsOwners(t, lastOf(t, bo, "pets")); len(seen[1]) != 1 || seen[1][0].(map[string]any)["name"] != "wilbur" {
		t.Fatalf("Bo sees %v", seen)
	}
	cy := joinAt(r.hub, 3, "Cy", next, 900, 900)
	if got := petsOwners(t, lastOf(t, cy, "pets")); len(got) != 0 {
		t.Fatalf("the 1100 block shows %v", got)
	}
}

// Isalan Interval Quarter's 1300 block (2026-12-08) is a lot block from the data alone: animals let out
// there are kept for it and seen by everyone on it, and not on the 1200 block next door.
func TestPetsOnTheAlakol1300Block(t *testing.T) {
	const block, next = "GQRII1300BLOCK1", "GQRII1200BLOCK1"
	r := newPetsRig(t, "")
	ada := joinAt(r.hub, 1, "Ada", block, 100, 900)
	bo := joinAt(r.hub, 2, "Bo", block, 300, 900)
	send(r.hub, ada, map[string]any{"t": "pets_put", "street": block, "rows": petRows(pig("a1", 3444, "wilbur"))})
	if ok := lastOf(t, ada, "pets_put_ok"); ok["street"] != block {
		t.Fatalf("kept on the 1300 block: %v", ok)
	}
	if seen := petsOwners(t, lastOf(t, bo, "pets")); len(seen[1]) != 1 || seen[1][0].(map[string]any)["name"] != "wilbur" {
		t.Fatalf("Bo sees %v", seen)
	}
	cy := joinAt(r.hub, 3, "Cy", next, 900, 900)
	if got := petsOwners(t, lastOf(t, cy, "pets")); len(got) != 0 {
		t.Fatalf("the 1200 block shows %v", got)
	}
}

// Report #1320 / I487: unified NFC Unicode rule for Quarter/Treehouse pet names.
func TestPetsAcceptUnifiedUnicodeNamesAndRejectInvalid(t *testing.T) {
	valid := []struct{ in, want string }{
		{"El Jalapeño", "El Jalapeño"},
		{"¡Hola, Señor Piña!", "¡Hola, Señor Piña!"},
		{"¿Qué tal?", "¿Qué tal?"},
		{"Café-au-Lait", "Café-au-Lait"},
		{"Dr. Milkshake", "Dr. Milkshake"},
		{"Mr. O'Malley", "Mr. O'Malley"},
		{"Mr. O\u2019Malley", "Mr. O'Malley"},
		{"  El   Jalapeño  ", "El Jalapeño"},
	}
	for _, tc := range valid {
		got := cleanPetRows([]petRow{{ID: "a1", Class: "npc_piggy", X: 100, HomeX: 100, Name: tc.in}})
		if len(got) != 1 || got[0].Name != tc.want {
			t.Errorf("cleanPetRows(%q) = %+v, want name %q", tc.in, got, tc.want)
		}
	}
	for _, bad := range []string{"¡!?", "-'.", "<b>hi</b>", "Oink \U0001F437", "Sir\nOinks", "Sir\tOinks", "Sir\x00Oinks", strings.Repeat("ñ", 33)} {
		got := cleanPetRows([]petRow{{ID: "a1", Class: "npc_piggy", X: 100, HomeX: 100, Name: bad}})
		if len(got) != 1 || got[0].Name != "" {
			t.Errorf("cleanPetRows(%q) = %+v, want blank name", bad, got)
		}
	}
}

// Which blocks keep released animals: the outside street of a Quarter's lots, of treehouses and of model homes
// (as the lots'); no apartment floor, no block of an unknown kind, and never the inside of a home, whose animals
// are its owner's save's.
func TestPetsBlocksByKind(t *testing.T) {
	d := modelFixture()
	d.Streets["GTESTAPARTMENT"] = quarterBlockData{Kind: "apartment", Lots: []int{110}}
	d.Streets["GTESTTREES"] = quarterBlockData{Kind: "treehouse", Lots: []int{1105}}
	d.Streets["GTESTLOTS"] = quarterBlockData{Kind: "lot", Lots: []int{1105}}
	m := &homePets{blocks: petBlocks(d)}
	for street, want := range map[string]bool{"GTESTLOTS": true, "GTESTTREES": true, modelLarge: true, "GTESTAPARTMENT": false, boatStreet: false,
		"MODEL_7_1": false, "MODEL_7": false, "TREE_7": false, "APT_7": false, "HOUSE_7": false, "HOME_7": false, "GA1": false} {
		if got := m.blockOf(street) != ""; got != want {
			t.Errorf("%s keeps animals: %v, want %v", street, got, want)
		}
	}
	// The shipped blocks keep them where they did: every one but an apartment floor.
	shipped := parseQuarterData(quartersJSON)
	blocks := petBlocks(shipped)
	for street, b := range shipped.Streets {
		if blocks[street[1:]] != (b.Kind != "apartment") {
			t.Errorf("%s (%s) changed", street, b.Kind)
		}
	}
}

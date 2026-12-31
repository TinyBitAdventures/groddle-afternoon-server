package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

const waitingBlock = "GQRMQ1100BLOCK1" // the Bottletree homes off Mucid Memes (I875)

const waitingFile = `{"streets":{
 "GQRMQ1100BLOCK1":{"quarter":{"label":"Mucid Memes Quarter, 1100 block","kind":"apartment","lots":[1108,1121],"parent":"GTJ11TPQUMO197U","waiting":true},"entries":[[2720,872]]},
 "GTJ11TPQUMO197U":{"entries":[[2500,890]]}}}`

// A server started as live is knows nothing of them: no street, no block, no claim, no join.
func TestWaitingHomesAreOffByDefault(t *testing.T) {
	if os.Getenv(waitingHomesEnv) != "" {
		t.Skip(waitingHomesEnv + " is set here")
	}
	if len(waitingHomes) != 0 {
		t.Fatalf("waiting homes with no %s: %v", waitingHomesEnv, waitingHomes)
	}
	for name, raw := range map[string][]byte{"quarters": quartersJSON, "streets": streetsJSON, "entries": entriesJSON, "visitors": visitorsJSON, "projects": projectsJSON} {
		if strings.Contains(string(raw), waitingBlock[1:]) {
			t.Errorf("data/%s.json names %s", name, waitingBlock)
		}
	}
	if streetIndex[waitingBlock] {
		t.Error("the street gate lets players join it")
	}
	if g := (&streetGate{on: true}); g.refusal(&Client{}, waitingBlock) == "" || g.refusal(&Client{}, "L"+waitingBlock[1:]) == "" {
		t.Error("a join there is not refused")
	}
	m := newQuarter(NewHub(time.Now)).(*quarter)
	if _, ok := m.data.Streets[waitingBlock]; ok {
		t.Error("the quarter knows the block")
	}
}

// A build of the server's data run too early still opens nothing.
func TestABlockMarkedWaitingIsDroppedFromTheServersOwnData(t *testing.T) {
	d := parseQuarterData([]byte(`{"streets":{"GQRMQ1100BLOCK1":{"kind":"apartment","lots":[1108],"waiting":true},"GQRMM1100BLOCK1":{"kind":"lot","lots":[1105]}}}`))
	if _, ok := d.Streets[waitingBlock]; ok || len(d.Streets) != 1 {
		t.Fatalf("kept: %v", d.Streets)
	}
}

func TestWaitingHomesFromTheDevelopmentFile(t *testing.T) {
	add, err := parseWaitingHomes([]byte(waitingFile))
	if err != nil {
		t.Fatal(err)
	}
	d := withWaitingBlocks(parseQuarterData(quartersJSON), add)
	if b := d.Streets[waitingBlock]; b.Kind != quarterKindApartment || len(b.Lots) != 2 {
		t.Fatalf("block: %+v", b)
	}
	if _, ok := d.Streets["GTJ11TPQUMO197U"]; ok {
		t.Error("the parent street became a block")
	}
	if petBlocks(d)[waitingBlock[1:]] {
		t.Error("animals are kept outside apartments")
	}
	idx := withWaitingStreets(map[string]bool{}, add)
	if !idx[waitingBlock] || idx["GTJ11TPQUMO197U"] {
		t.Errorf("index: %v", idx)
	}
	e := withWaitingEntries(map[string][][2]float64{"GTJ11TPQUMO197U": {{1, 2}}}, add)
	if len(e["GTJ11TPQUMO197U"]) != 2 || len(e[waitingBlock]) != 1 {
		t.Errorf("entries: %v", e)
	}
	for _, bad := range []string{`nope`, `{"streets":{"x":{}}}`, `{"streets":{"GQRMQ1100BLOCK1":{"quarter":{"kind":"apartment"}}}}`} {
		if _, err := parseWaitingHomes([]byte(bad)); err == nil {
			t.Errorf("taken: %s", bad)
		}
	}
}

// The Lab's own Snowfall Quarter, under construction (the game's js/model-home.js LAB_STREET), and the homes behind its doors:
// for testers alone, with no lot to claim.
func TestTheLabsSnowyStreetIsForTestersAndSellsNothing(t *testing.T) {
	gate := &streetGate{on: true}
	m := newQuarter(NewHub(time.Now)).(*quarter)
	for _, s := range []string{"GM5NOWSTREET001", "GM5NOWHOME00001", "GM5NOWHOME00002", "GM5NOWHOME00003"} {
		if !streetIndex[s] || streetRefused[s] != labHomeClass {
			t.Fatalf("%s: index %v, class %q", s, streetIndex[s], streetRefused[s])
		}
		for _, id := range []string{s, "L" + s[1:]} {
			if why := gate.refusal(&Client{}, id); why != labHomeClass {
				t.Errorf("%s: somebody who is no tester hears %q", id, why)
			}
		}
		if _, ok := m.data.Streets[s]; ok {
			t.Errorf("%s has lots to claim", s)
		}
	}
}

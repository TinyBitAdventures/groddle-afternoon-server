package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// A lot whose owner hides their name: the block hears of the lot, never of the player.
func TestAHiddenLotIsToldByTheLotNotThePlayer(t *testing.T) {
	// The site makes the same number (groddle-afternoon-site src/Quarter.php standIn; the game's
	// tests/hidden-lot-number.test.js holds the two together).
	if n := quarterStandIn("GQRMM1100BLOCK1", 1105); n != 114987441181105 {
		t.Fatalf("stand-in %d", n)
	}
	site := newFakeQuarterSite()
	site.rows["a"] = quarterRow{Street: quarterBlock, Lot: 1105, Owner: 7, Name: ""}
	site.rows["b"] = quarterRow{Street: quarterBlock, Lot: 1115, Owner: 9, Name: "Bo"}
	r := newQuarterRig(t, site)
	cy := r.connect(11, "Cy")
	r.at(cy, quarterBlock)
	row := func(lot int) map[string]any {
		t.Helper()
		for _, x := range r.m.lotsMsg(quarterBlock)["lots"].([]map[string]any) {
			if x["lot"] == lot {
				return x["owner"].(map[string]any)
			}
		}
		t.Fatalf("no lot %d", lot)
		return nil
	}
	if o := row(1105); o["id"] != quarterStandIn(quarterBlock, 1105) || o["hidden"] != true {
		t.Fatalf("a hidden lot: %v", o)
	}
	if o := row(1115); o["id"] != int64(9) || o["name"] != "Bo" || o["hidden"] != nil {
		t.Fatalf("a shown lot: %v", o)
	}
	b, _ := json.Marshal(drain(cy))
	if strings.Contains(string(b), `"id":7`) {
		t.Fatalf("the block was told whose the hidden lot is: %s", b)
	}

	// The owner next door hides too: told at once, and only for the lot's own holder.
	call := func(body string, want int) {
		t.Helper()
		if code, _ := serviceHandlers["quarter_look"](r.hub, []byte(body)); code != want {
			t.Fatalf("%s: %d", body, code)
		}
	}
	call(`{"street":"`+quarterBlock+`","lot":1115,"owner":9,"name":""}`, 200)
	if o := row(1115); o["id"] != quarterStandIn(quarterBlock, 1115) {
		t.Fatalf("hidden now: %v", o)
	}
	b, _ = json.Marshal(drain(cy))
	if !strings.Contains(string(b), "quarter_lots") || strings.Contains(string(b), `"id":9`) {
		t.Fatalf("the block hears it: %s", b)
	}
	call(`{"street":"`+quarterBlock+`","lot":1115,"owner":11,"name":"Cy"}`, 200) // not the holder
	if o := row(1115); o["hidden"] != true {
		t.Fatalf("someone else's word: %v", o)
	}
	call(`{"street":"`+quarterBlock+`","lot":1115,"owner":9,"name":"Bo"}`, 200)
	if o := row(1115); o["name"] != "Bo" {
		t.Fatalf("shown again: %v", o)
	}
	call(`{"street":"`+quarterBlock+`","lot":0,"owner":9}`, 400)
	call(`nonsense`, 400)
	call(`{"street":"GNOWHERE","lot":5,"owner":9}`, 200)
}

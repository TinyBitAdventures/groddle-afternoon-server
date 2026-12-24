package main

import (
	"testing"
	"time"
)

// I447: taking from a hall shop box its stocker gives away goes the way a purchase does, marked free.
func TestHallShopGivesAwayAtTheHallsFront(t *testing.T) {
	hallFeaturesFor(t)
	r := newHallSocialRig(t)
	bo := r.at(hsOther, "Bo", hsAway)
	frame := map[string]any{"t": "hall_sdb_buy", "group": hsGroup, "uid": 2, "op": "hsdb-0123456789abcdef", "count": 1, "price": 0, "free": true}
	r.do(bo, frame)
	if got := kinds(drain(bo), "hall_sdb_bought"); len(got) != 1 || got[0]["why"] != "away" {
		t.Fatalf("away: %v", got)
	}
	r.do(bo, map[string]any{"t": "join", "street": hsLot})
	drain(bo)
	// A take that names a price is neither.
	r.now = r.now.Add(5 * time.Second)
	r.do(bo, map[string]any{"t": "hall_sdb_buy", "group": hsGroup, "uid": 2, "op": "hsdb-1123456789abcdef", "count": 1, "price": 5, "free": true})
	if got := kinds(drain(bo), "hall_sdb_bought"); len(got) != 1 || got[0]["why"] != "bad" || len(r.site.buys) != 0 {
		t.Fatalf("free with a price: %v", got)
	}
	r.site.answer = hallStoreAnswer{Status: "settled", Free: true, Class: "apple", UID: 2, N: 1, Stock: 7, Today: 0, Note: "Bo took 1 Apple from the hall's shop, given away free."}
	r.now = r.now.Add(5 * time.Second)
	r.do(bo, frame)
	r.settle()
	if len(r.site.buys) != 1 || !r.site.buys[0].Free || r.site.buys[0].Price != 0 || r.site.buys[0].Count != 1 {
		t.Fatalf("site: %+v", r.site.buys)
	}
	msgs := drain(bo)
	if got := kinds(msgs, "hall_sdb_bought"); len(got) != 1 || got[0]["status"] != "settled" || got[0]["free"] != true || got[0]["today"].(float64) != 0 || got[0]["stock"].(float64) != 7 {
		t.Fatalf("took: %v", got)
	}
	if got := kinds(msgs, "hall_shop"); len(got) != 1 || got[0]["stock"].(float64) != 7 {
		t.Fatalf("hall_shop: %v", got)
	}
	if h := r.history("group:12"); len(h) != 1 || h[0].Text != "Bo took 1 Apple from the hall's shop, given away free." {
		t.Fatalf("Activity line: %+v", h)
	}
	// An older game's purchase says nothing of free, and the answer to one neither.
	r.site.answer = hallStoreAnswer{Status: "refused", Why: "gone", Text: "not selling"}
	r.now = r.now.Add(5 * time.Second)
	r.do(bo, map[string]any{"t": "hall_sdb_buy", "group": hsGroup, "uid": 2, "op": "hsdb-2123456789abcdef", "count": 1, "price": 0})
	r.settle()
	if len(r.site.buys) != 2 || r.site.buys[1].Free {
		t.Fatalf("an older game's purchase: %+v", r.site.buys)
	}
	if got := kinds(drain(bo), "hall_sdb_bought"); len(got) != 1 || got[0]["status"] != "refused" || got[0]["free"] != nil {
		t.Fatalf("an older game's answer: %v", got)
	}
}

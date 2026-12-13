package main

import (
	"encoding/json"
	"testing"
)

// #1258 (Austin 2026-12-13): the owner's animals in the back yard, the treehouse and the apartment take
// the visitor's verbs the home street's animals take, from whoever stands in that place.
func TestAnimalsInEachHomePlaceTakeTheVisitorsVerbs(t *testing.T) {
	r := newYardRig(t)
	ada, cy, dan := r.connect(7, "Ada"), r.connect(11, "Cy"), r.connect(12, "Dan")
	r.join(ada, home(7))
	r.placePass(cy, 7, "Ada", true, true)
	r.pass(dan, 7, "Ada", false)
	r.join(dan, home(7))
	for _, c := range []*Client{ada, cy, dan} {
		drain(c)
	}
	for _, tc := range []struct{ street, id, away string }{
		{house(7), "b:a3", yardTextAwayHouse},
		{"TREE_7", "t:a3", yardTextAwayTree},
		{"APT_7", "p:a3", yardTextAwayApt},
	} {
		// From the home street, the place's animal is out of reach.
		r.do(dan, map[string]any{"t": "home_yard", "req": 1, "owner": 7, "kind": "animal", "id": tc.id, "verb": "pet"})
		if f := only(t, drain(dan), "home_yard_done"); f["why"] != "away" || f["text"] != tc.away {
			t.Fatalf("%s from the street: %v", tc.id, f)
		}
		r.join(cy, tc.street)
		if cy.Street() != tc.street {
			t.Fatalf("Cy stands in %s: %q", tc.street, cy.Street())
		}
		drain(cy)
		drain(ada)
		n := len(r.site.calls)
		r.site.answer = yardAnswer{Status: "settled", Added: 4, Act: json.RawMessage(`{"id":"yd-0000000000000001","kind":"animal","target":"` + tc.id + `","verb":"pet","took":0,"at":1}`)}
		r.do(cy, map[string]any{"t": "home_yard", "req": 2, "owner": 7, "kind": "animal", "id": tc.id, "verb": "pet"})
		r.settle()
		if len(r.site.calls) != n+1 || r.site.calls[n].ID != tc.id || r.site.calls[n].Visitor != 11 {
			t.Fatalf("the site decides %s: %+v", tc.id, r.site.calls)
		}
		if f := only(t, drain(cy), "home_yard_done"); f["status"] != "settled" {
			t.Fatalf("Cy: %v", f)
		}
		if a := only(t, drain(ada), "home_yard_acted"); a["act"].(map[string]any)["target"] != tc.id {
			t.Fatalf("the owner hears it: %v", a)
		}
		if got := drain(dan); len(got) != 0 {
			t.Fatalf("the street hears nothing of %s: %v", tc.id, got)
		}
		// The place's prefix reaches no other place: the street's animal from in there is away.
		r.do(cy, map[string]any{"t": "home_yard", "req": 3, "owner": 7, "kind": "animal", "id": "a3", "verb": "pet"})
		if f := only(t, drain(cy), "home_yard_done"); f["why"] != "away" {
			t.Fatalf("the street's animal from %s: %v", tc.street, f)
		}
	}
	// Only animals carry the treehouse's and the apartment's prefixes; doubled prefixes are bad.
	for _, c := range []map[string]any{
		{"t": "home_yard", "req": 4, "owner": 7, "kind": "plot", "id": "p:patch:0", "verb": "dig"},
		{"t": "home_yard", "req": 4, "owner": 7, "kind": "rock", "id": "t:rock:0", "verb": "mine"},
		{"t": "home_yard", "req": 4, "owner": 7, "kind": "animal", "id": "p:b:a3", "verb": "pet"},
		{"t": "home_yard", "req": 4, "owner": 7, "kind": "animal", "id": "x:a3", "verb": "pet"},
	} {
		r.do(cy, c)
		if f := only(t, drain(cy), "home_yard_done"); f["why"] != "bad" {
			t.Fatalf("%v: bad, got %v", c, f)
		}
	}
}

// #1258: the owner's yard changing reaches visitors in the treehouse and the apartment too; the house's look does not.
func TestAYardRefreshReachesTheTreehouseAndApartment(t *testing.T) {
	r := newHomeStreetRig(t)
	owner := r.at(7, "Ada", "HOME_7")
	tree := r.at(9, "Bo", "TREE_7")
	apt := r.at(10, "Cy", "APT_7")
	r.do(owner, map[string]any{"t": "home_refresh", "what": "yard"})
	for _, cl := range []*Client{tree, apt} {
		if got := kinds(drain(cl), "home_refresh"); len(got) != 1 || got[0]["what"] != "yard" {
			t.Fatalf("%d: %v", cl.ID(), got)
		}
	}
	r.do(owner, map[string]any{"t": "home_refresh", "what": "poles"})
	for _, cl := range []*Client{tree, apt} {
		if got := kinds(drain(cl), "home_refresh"); len(got) != 0 {
			t.Fatalf("%d heard poles: %v", cl.ID(), got)
		}
	}
}

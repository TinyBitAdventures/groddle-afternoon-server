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
	// Patches stay owner-only in apartments/treehouses; doubled or unknown prefixes are bad (#1820, #1851).
	for _, c := range []map[string]any{
		{"t": "home_yard", "req": 4, "owner": 7, "kind": "plot", "id": "p:patch:0", "verb": "dig"},
		{"t": "home_yard", "req": 4, "owner": 7, "kind": "rock", "id": "p:b:rock:0", "verb": "mine"},
		{"t": "home_yard", "req": 4, "owner": 7, "kind": "animal", "id": "p:b:a3", "verb": "pet"},
		{"t": "home_yard", "req": 4, "owner": 7, "kind": "animal", "id": "x:a3", "verb": "pet"},
	} {
		r.do(cy, c)
		if f := only(t, drain(cy), "home_yard_done"); f["why"] != "bad" {
			t.Fatalf("%v: bad, got %v", c, f)
		}
	}
}

// #1820 (Austin 2026-12-24): the trees in a treehouse's yard take the visitor's verbs the home street's
// trees take, from whoever stands in that treehouse; its Patches stay the owner's to dig, tend and plant.
// W148 (Austin 2026-12-25): an apartment's trees and Patches the same.
func TestATreehousesTreesTakeTheVisitorsVerbs(t *testing.T) {
	placeTreesTakeTheVisitorsVerbs(t, "TREE_7", "t", yardTextAwayTree)
}

func TestAnApartmentsTreesTakeTheVisitorsVerbs(t *testing.T) {
	placeTreesTakeTheVisitorsVerbs(t, "APT_7", "p", yardTextAwayApt)
}

func placeTreesTakeTheVisitorsVerbs(t *testing.T, street, p, awayText string) {
	r := newYardRig(t)
	ada, cy, dan := r.connect(7, "Ada"), r.connect(11, "Cy"), r.connect(12, "Dan")
	r.join(ada, street)
	r.placePass(cy, 7, "Ada", true, true)
	r.join(cy, street)
	r.pass(dan, 7, "Ada", false)
	r.join(dan, home(7))
	for _, c := range []*Client{ada, cy, dan} {
		drain(c)
	}
	ask := func(cl *Client, kind, id, verb string) {
		m := map[string]any{"t": "home_yard", "req": 1, "owner": 7, "kind": kind, "id": id, "verb": verb}
		if verb == "plant" {
			m["what"] = "bean_plain"
		}
		r.now = r.now.Add(yardEvery)
		r.do(cl, m)
		r.settle()
	}
	for _, c := range []struct{ kind, id, verb string }{
		{"tree", p + ":patch:0", "pet"}, {"tree", p + ":patch:0", "water"}, {"tree", p + ":patch_dark:1", "harvest"}, {"plot", p + ":patch:1", "pet"},
		{"node", p + ":node:dirt_pile:0", "dig"}, {"rock", p + ":rock:0", "mine"},
	} {
		n := len(r.site.calls)
		r.site.answer = yardAnswer{Status: "settled", Added: 3, Act: json.RawMessage(`{"id":"yd-0000000000000001","kind":"` + c.kind + `","target":"` + c.id + `","verb":"` + c.verb + `","took":0,"at":1}`)}
		ask(cy, c.kind, c.id, c.verb)
		if len(r.site.calls) != n+1 || r.site.calls[n].ID != c.id || r.site.calls[n].Kind != c.kind || r.site.calls[n].Verb != c.verb {
			t.Fatalf("the site decides %v: %+v", c, r.site.calls)
		}
		if f := only(t, drain(cy), "home_yard_done"); f["status"] != "settled" {
			t.Fatalf("Cy: %v", f)
		}
		if a := only(t, drain(ada), "home_yard_acted"); a["act"].(map[string]any)["target"] != c.id {
			t.Fatalf("the owner hears it: %v", a)
		}
		if got := drain(dan); len(got) != 0 {
			t.Fatalf("the street hears nothing of it: %v", got)
		}
	}
	n := len(r.site.calls)
	// From the home street, or another of the owner's treehouses, it is out of reach.
	for _, id := range []string{p + ":patch:0", p + "1:patch:0"} {
		who := dan
		if id == p+"1:patch:0" {
			who = cy
		}
		ask(who, "tree", id, "pet")
		if f := only(t, drain(who), "home_yard_done"); f["why"] != "away" || f["text"] != awayText {
			t.Fatalf("%s: %v", id, f)
		}
	}
	// The Patches are the owner's, and doubled prefixes are rejected (#1851 allows room rocks and nodes).
	for _, c := range [][3]string{
		{"plot", p + ":patch:0", "dig"}, {"plot", p + ":patch:0", "tend"}, {"plot", p + ":patch:0", "plant"}, {"plot", p + "1:patch:0", "dig"},
		{"tree", p + ":patch:0", "poison"}, {"tree", p + ":patch:0", "remove"}, {"node", p + ":b:node:peat_1:0", "harvest"}, {"tree", p + ":b:patch:0", "pet"},
	} {
		ask(cy, c[0], c[1], c[2])
		if f := only(t, drain(cy), "home_yard_done"); f["why"] != "bad" {
			t.Fatalf("%v: bad, got %v", c, f)
		}
	}
	if len(r.site.calls) != n {
		t.Fatalf("the site is not asked: %+v", r.site.calls[n:])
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

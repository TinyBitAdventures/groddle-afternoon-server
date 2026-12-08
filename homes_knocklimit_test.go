package main

import (
	"testing"
	"time"
)

// Austin 2026-12-08: a new player knocked again and again at another player's door. Two knocks reach
// the owner, then the visitor rests an hour ("You've knocked twice. Try again later."); Glitch had no
// limit (inc_houses.js houses_auth_request 126-128 refuses only while a request is waiting).
func TestKnocksRestAfterTwo(t *testing.T) {
	r := newHomesRig(t)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.pass(bo, 7, "Ada", false)
	r.atDoor(bo, 7)
	r.join(ada, house(7))
	drain(ada)
	drain(bo)
	knock := func() map[string]any {
		r.now = r.now.Add(homeKnockEvery)
		r.do(bo, map[string]any{"t": "home_knock", "owner": 7})
		got := drain(bo)
		if len(got) != 1 {
			t.Fatalf("one answer to a knock: %v", got)
		}
		return got[0]
	}
	for i := 0; i < homeKnocksMax; i++ {
		if f := knock(); f["t"] != "home_knock_sent" {
			t.Fatalf("knock %d: %v", i+1, f)
		}
		only(t, drain(ada), "home_knocked")
		r.do(ada, map[string]any{"t": "home_answer", "id": 9, "allow": false})
		drain(bo)
	}
	f := knock()
	if f["t"] != "home_refused" || f["why"] != "knocks" || f["text"] != "You've knocked twice. Try again later." {
		t.Fatalf("third knock: %v", f)
	}
	if got := drain(ada); len(got) != 0 {
		t.Fatalf("the owner sees no third knock: %v", got)
	}
	// Still resting a minute before the hour is up (a fresh pass changes nothing).
	r.now = r.now.Add(homeKnockRest - time.Minute - 2*homeKnockEvery)
	r.pass(bo, 7, "Ada", false)
	drain(bo)
	if f := knock(); f["why"] != "knocks" {
		t.Fatalf("within the hour: %v", f)
	}
	// After the hour: two more.
	r.now = r.now.Add(time.Minute)
	if f := knock(); f["t"] != "home_knock_sent" {
		t.Fatalf("after the hour: %v", f)
	}
	only(t, drain(ada), "home_knocked")
}

func TestKnockLimitIsPerOwnerAndAYesClearsIt(t *testing.T) {
	r := newHomesRig(t)
	ada, bo, cy := r.connect(7, "Ada"), r.connect(9, "Bo"), r.connect(11, "Cy")
	r.join(ada, house(7))
	for _, v := range []*Client{bo, cy} {
		r.pass(v, 7, "Ada", false)
		r.atDoor(v, 7)
		drain(v)
	}
	drain(ada)
	knock := func(cl *Client) string {
		r.now = r.now.Add(homeKnockEvery)
		r.do(cl, map[string]any{"t": "home_knock", "owner": 7})
		got := drain(cl)
		drain(ada)
		r.do(ada, map[string]any{"t": "home_answer", "id": cl.ID(), "allow": false})
		drain(cl)
		if f := got[0]; f["t"] == "home_refused" {
			return f["why"].(string)
		}
		return got[0]["t"].(string)
	}
	knock(bo)
	knock(bo)
	if got := knock(bo); got != "knocks" {
		t.Fatalf("Bo third: %s", got)
	}
	// Another visitor has their own two.
	if got := knock(cy); got != "home_knock_sent" {
		t.Fatalf("Cy first: %s", got)
	}
	// A yes clears the count: Cy knocks once more, is let in, and later knocks count from zero.
	r.now = r.now.Add(homeKnockEvery)
	r.do(cy, map[string]any{"t": "home_knock", "owner": 7})
	drain(cy)
	drain(ada)
	r.do(ada, map[string]any{"t": "home_answer", "id": 11, "allow": true})
	only(t, drain(cy), "home_let_in")
	if c := r.m.knocks[[2]int64{7, 11}]; c != nil {
		t.Fatalf("a yes clears the count: %+v", c)
	}
}

package main

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"
)

// #1548 / I555: a member's share of the week's Giant's Request is adaptively capped for the first
// 12 hours of the week (25% at 8+ active members, as street projects cap a phase), then lifts.

// hgCapStart puts the rig an hour into week 3992 (it starts at 1699938000000) before anyone asks.
func hgCapStart(r *hallGoalsRig) int64 {
	start := int64(1699938000000)
	r.now = time.UnixMilli(start + time.Hour.Milliseconds())
	return start
}

// hgSeedActive marks `count` active members in the group's Seen map at r.now so tests can target
// a specific adaptive cap tier (e.g. 8 active members -> 25% cap).
func hgSeedActive(r *hallGoalsRig, count int) {
	r.hub.mu.Lock()
	defer r.hub.mu.Unlock()
	g := r.g.group(hgGroup)
	g.Seen = map[string]int64{}
	now := r.now.UnixMilli()
	for i := 1; i <= count; i++ {
		g.Seen[strconv.Itoa(i)] = now
	}
}

func hgReq(st map[string]any) map[string]any { return st["req"].(map[string]any) }

func TestHallGoalsCapActsLiftsAfter12Hours1548(t *testing.T) {
	hallGoalsOnFor(t)
	r := newHallGoalsRig(t, "")
	start := hgCapStart(r)
	ada := r.at(hgAda, "Ada", hgHall)
	bo := r.at(hgBo, "Bo", hgLot)
	r.goals(ada)
	r.goals(bo)
	hgSeedActive(r, 8)         // 8+ active members -> 15% cap (#1739)
	r.setReq("zille_mine", 40) // a share is ceil(40*15/100) = 6
	r.do(ada, map[string]any{"t": "hall_req_add", "group": hgGroup, "act": "mine", "n": 4})
	if s := said(drain(ada)); len(s) != 1 || s[0]["ok"] != true || s[0]["n"].(float64) != 4 || s[0]["capped"] != nil {
		t.Fatalf("under the share: %v", s)
	}
	r.do(ada, map[string]any{"t": "hall_req_add", "group": hgGroup, "act": "mine", "n": 4})
	s := said(drain(ada))
	want := "You have reached your share of this request so other players can join in. The limit lifts in 11 hours."
	if len(s) != 1 || s[0]["ok"] != true || s[0]["n"].(float64) != 2 || s[0]["capped"] != true || s[0]["text"] != want {
		t.Fatalf("cut to the share: %v", s)
	}
	r.do(ada, map[string]any{"t": "hall_req_add", "group": hgGroup, "act": "mine", "n": 1})
	if s := said(drain(ada)); len(s) != 1 || s[0]["ok"] != false || s[0]["why"] != "cap" || s[0]["text"] != want {
		t.Fatalf("past the share: %v", s)
	}
	req := hgReq(r.goals(ada))
	if req["total"].(float64) != 6 || req["mine"].(float64) != 6 || req["cap"].(float64) != 6 || req["capLeft"].(float64) != 0 || int64(req["capLiftsAt"].(float64)) != start+12*time.Hour.Milliseconds() {
		t.Fatalf("Ada's window: %v", req)
	}
	// Bo has a share of his own.
	r.do(bo, map[string]any{"t": "hall_req_add", "group": hgGroup, "act": "mine", "n": 4})
	if s := said(drain(bo)); len(s) != 1 || s[0]["n"].(float64) != 4 {
		t.Fatalf("Bo: %v", s)
	}
	if req := hgReq(r.goals(bo)); req["capLeft"].(float64) != 2 || req["mine"].(float64) != 4 {
		t.Fatalf("Bo's window: %v", req)
	}
	// Reconnecting does not give a fresh share.
	r.hub.Disconnect(ada)
	ada = r.at(hgAda, "Ada", hgHall)
	r.goals(ada)
	r.do(ada, map[string]any{"t": "hall_req_add", "group": hgGroup, "act": "mine", "n": 1})
	if s := said(drain(ada)); len(s) != 1 || s[0]["why"] != "cap" {
		t.Fatalf("after a reconnect: %v", s)
	}
	// Twelve hours after the week's turn the cap lifts: a small group can finish.
	r.now = time.UnixMilli(start + 12*time.Hour.Milliseconds())
	r.do(ada, map[string]any{"t": "hall_req_add", "group": hgGroup, "act": "mine", "n": 20})
	if s := said(drain(ada)); len(s) != 1 || s[0]["ok"] != true || s[0]["n"].(float64) != 20 || s[0]["capped"] != nil {
		t.Fatalf("lifted: %v", s)
	}
	if req := hgReq(r.goals(ada)); req["cap"] != nil || req["capLeft"] != nil || req["capLiftsAt"] != nil {
		t.Fatalf("lifted, the window: %v", req)
	}
	// The site's call never carries a reader's share.
	_, out := hallGoalsService(r.hub, []byte(`{"group":12}`))
	b, _ := json.Marshal(out)
	var got map[string]any
	json.Unmarshal(b, &got)
	if req := got["req"].(map[string]any); req["cap"] != nil || req["capLeft"] != nil {
		t.Fatalf("the site's call: %s", b)
	}
}

func TestHallGoalsCapGivesTakeOnlyTheShare1548(t *testing.T) {
	hallGoalsOnFor(t)
	r := newHallGoalsRig(t, "")
	hgCapStart(r)
	ada := r.at(hgAda, "Ada", hgHall)
	r.goals(ada)
	hgSeedActive(r, 8)
	r.setReq("alph_planks", 40)
	r.do(ada, map[string]any{"t": "hall_req_give", "group": hgGroup, "op": "hreq-00000000000000b1", "class": "plank", "n": 25})
	r.settle()
	s := said(drain(ada))
	if len(s) != 1 || s[0]["ok"] != true || s[0]["n"].(float64) != 6 || s[0]["capped"] != true || r.spend.gaveLast.Items[0].N != 6 {
		t.Fatalf("cut: %v, the ledger took %v", s, r.spend.gaveLast)
	}
	r.do(ada, map[string]any{"t": "hall_req_give", "group": hgGroup, "op": "hreq-00000000000000b2", "class": "plank", "n": 1})
	r.settle()
	if s := said(drain(ada)); len(s) != 1 || s[0]["why"] != "cap" || len(r.spend.spends) != 1 {
		t.Fatalf("past the share, the ledger never asked: %v %v", s, r.spend.spends)
	}
	if req := hgReq(r.goals(ada)); req["total"].(float64) != 6 {
		t.Fatalf("total: %v", req)
	}
}

func TestHallGoalsCapTwoGivesAtOnce1548(t *testing.T) {
	hallGoalsOnFor(t)
	r := newHallGoalsRig(t, "")
	hgCapStart(r)
	ada := r.at(hgAda, "Ada", hgHall)
	r.goals(ada)
	hgSeedActive(r, 8)
	r.setReq("alph_planks", 40)
	// The ledger answers later: both gives are in flight together.
	var waiting []func()
	r.hub.mu.Lock()
	r.g.spawn = func(fn func()) { waiting = append(waiting, fn) }
	r.hub.mu.Unlock()
	r.do(ada, map[string]any{"t": "hall_req_give", "group": hgGroup, "op": "hreq-00000000000000c1", "class": "plank", "n": 4})
	r.do(ada, map[string]any{"t": "hall_req_give", "group": hgGroup, "op": "hreq-00000000000000c2", "class": "plank", "n": 4})
	r.do(ada, map[string]any{"t": "hall_req_give", "group": hgGroup, "op": "hreq-00000000000000c3", "class": "plank", "n": 4})
	if s := said(drain(ada)); len(s) != 1 || s[0]["why"] != "cap" || len(waiting) != 2 {
		t.Fatalf("the third give, with two in flight: %v (%d waiting)", s, len(waiting))
	}
	// The window counts what is with the ledger.
	if req := hgReq(r.goals(ada)); req["capLeft"].(float64) != 0 || req["total"].(float64) != 0 {
		t.Fatalf("in flight: %v", req)
	}
	for _, fn := range waiting {
		fn()
	}
	r.settle()
	s := said(drain(ada))
	if len(s) != 2 || s[0]["n"].(float64) != 4 || s[1]["n"].(float64) != 2 || s[1]["capped"] != true {
		t.Fatalf("answers: %v", s)
	}
	if req := hgReq(r.goals(ada)); req["total"].(float64) != 6 || req["capLeft"].(float64) != 0 {
		t.Fatalf("after: %v", req)
	}
	// A give the ledger refuses frees its part of the share again.
	r.setReq("alph_planks", 40)
	waiting = nil
	r.spend.status = "refused"
	r.do(ada, map[string]any{"t": "hall_req_give", "group": hgGroup, "op": "hreq-00000000000000c4", "class": "plank", "n": 6})
	for _, fn := range waiting {
		fn()
	}
	r.settle()
	drain(ada)
	if req := hgReq(r.goals(ada)); req["capLeft"].(float64) != 6 {
		t.Fatalf("refused, the share is free again: %v", req)
	}
}

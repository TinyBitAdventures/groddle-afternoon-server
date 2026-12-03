package main

import (
	"encoding/json"
	"testing"
	"time"
)

// #935: a new outfit is Glitch's avatar_update (players/inc_avatar.js 704-714; glitch-client
// NCMsgHandler.as do_AVATAR_UPDATE 2837): the location hears the new look, nobody leaves or arrives.

func TestLookChangeIsNoLeave(t *testing.T) {
	hub := NewHub(nil)
	left, joined := 0, 0
	hub.onLeave = append(hub.onLeave, func(cl *Client, street string) { left++ })
	hub.onJoin = append(hub.onJoin, func(cl *Client) { joined++ })
	a := hub.Connect(Claims{Sub: 1, Name: "Ada"})
	b := hub.Connect(Claims{Sub: 2, Name: "Bo"})
	if hello := kinds(drain(a), "hello"); len(hello) != 1 || hello[0]["look"] != true {
		t.Fatalf("hello does not say this server takes a look frame: %v", hello)
	}
	hub.Handle(a, []byte(`{"t":"join","street":"GHOUSE","x":100,"y":0,"look":{"v":1,"outfit":"one"}}`))
	hub.Handle(b, []byte(`{"t":"join","street":"GHOUSE","x":200,"y":0}`))
	drain(a)
	drain(b)
	left, joined = 0, 0

	// Ada puts on another saved Look.
	hub.Handle(a, []byte(`{"t":"look","look":{"v":1,"outfit":"two"}}`))
	got := drain(b)
	if n := len(kinds(got, "left")) + len(kinds(got, "joined")); n > 0 {
		t.Errorf("Bo was told Ada left or arrived (%d frames) for a change of outfit", n)
	}
	looked := kinds(got, "looked")
	if len(looked) != 1 || looked[0]["id"].(float64) != 1 || looked[0]["look"].(map[string]any)["outfit"] != "two" {
		t.Fatalf("Bo should hear Ada's new look once, got %v", got)
	}
	if left > 0 || joined > 0 {
		t.Errorf("a change of outfit ran %d leave and %d join hook(s): a hall line place, a challenge or a game grace goes with it", left, joined)
	}
	if mine := drain(a); len(mine) != 0 {
		t.Errorf("Ada hears nothing back for her own look, got %v", mine)
	}

	// Someone arriving after sees the new look in the street's roster.
	c := hub.Connect(Claims{Sub: 3, Name: "Cy"})
	drain(c)
	hub.Handle(c, []byte(`{"t":"join","street":"GHOUSE","x":0,"y":0}`))
	st := kinds(drain(c), "street")
	if len(st) != 1 {
		t.Fatalf("no street frame for Cy")
	}
	for _, p := range st[0]["players"].([]any) {
		pl := p.(map[string]any)
		if pl["id"].(float64) == 1 && pl["look"].(map[string]any)["outfit"] != "two" {
			t.Errorf("Cy sees Ada's old look: %v", pl["look"])
		}
	}
}

func TestLookOffStreetAndBad(t *testing.T) {
	hub := NewHub(nil)
	a := hub.Connect(Claims{Sub: 1, Name: "Ada"})
	b := hub.Connect(Claims{Sub: 2, Name: "Bo"})
	hub.Handle(b, []byte(`{"t":"join","street":"GA1","x":0,"y":0}`))
	drain(a)
	drain(b)
	// Off every street: nothing to tell, and no error.
	hub.Handle(a, []byte(`{"t":"look","look":{"v":1}}`))
	if got := drain(a); len(got) != 0 {
		t.Errorf("a look off the street answers nothing, got %v", got)
	}
	hub.Handle(a, []byte(`{"t":"join","street":"GA1","x":0,"y":0,"look":{"v":1,"outfit":"one"}}`))
	drain(a)
	drain(b)
	// No look, or one too big: ignored, the old look kept.
	hub.Handle(a, []byte(`{"t":"look"}`))
	big, _ := json.Marshal(map[string]any{"v": 1, "pad": string(make([]byte, maxLook))})
	hub.Handle(a, append(append([]byte(`{"t":"look","look":`), big...), '}'))
	if got := kinds(drain(b), "looked"); len(got) != 0 {
		t.Errorf("a missing or oversized look is no new look, got %v", got)
	}
	if string(a.player.Look) != `{"v":1,"outfit":"one"}` {
		t.Errorf("the old look should stay, got %s", a.player.Look)
	}
}

// Looks past lookBurst wait for the next token, and the newest goes then (nothing is lost, the street
// is not flooded).
func TestLookRateKeepsTheNewest(t *testing.T) {
	r := newPartyRig(t)
	a := r.connect(1, "Ada")
	b := r.connect(2, "Bo")
	r.join(a, "GA1")
	r.join(b, "GA1")
	drain(a)
	drain(b)
	for i := 0; i < lookBurst+3; i++ {
		r.do(a, map[string]any{"t": "look", "look": map[string]any{"v": 1, "n": i}})
	}
	if got := kinds(drain(b), "looked"); len(got) != lookBurst {
		t.Fatalf("want %d looks at once, got %d", lookBurst, len(got))
	}
	r.now = r.now.Add(lookEvery)
	if n := r.fire(lookEvery); n != 1 {
		t.Fatalf("want one look waiting, got %d", n)
	}
	got := kinds(drain(b), "looked")
	if len(got) != 1 || got[0]["look"].(map[string]any)["n"].(float64) != float64(lookBurst+2) {
		t.Fatalf("the look sent late should be the newest, got %v", got)
	}
}

// A join still waiting for its turn (joinRate) goes with the newest look.
func TestLookRidesAHeldJoin(t *testing.T) {
	r := newPartyRig(t)
	a := r.connect(1, "Ada")
	b := r.connect(2, "Bo")
	r.join(b, "GB")
	for i := 0; i < joinBurst; i++ {
		r.join(a, "GA1")
	}
	r.do(a, map[string]any{"t": "join", "street": "GB", "look": map[string]any{"v": 1, "outfit": "one"}})
	r.do(a, map[string]any{"t": "look", "look": map[string]any{"v": 1, "outfit": "two"}})
	drain(b)
	r.now = r.now.Add(time.Second)
	r.fire(joinEvery)
	j := kinds(drain(b), "joined")
	if len(j) != 1 || j[0]["player"].(map[string]any)["look"].(map[string]any)["outfit"] != "two" {
		t.Fatalf("the held join should carry the newest look, got %v", j)
	}
}

// R3 siblings: an open race challenge is not called off by a change of outfit (races.go onLeave).
func TestLookKeepsARaceChallenge(t *testing.T) {
	r := newRaceRig(t)
	ada := r.hub.Connect(Claims{Sub: 1, Name: "Ada"})
	bo := r.hub.Connect(Claims{Sub: 2, Name: "Bo"})
	r.at(ada, "GA1", 0, 0)
	r.at(bo, "GA1", 10, 0)
	r.do(ada, map[string]any{"t": "race_challenge", "course": "grab_em_good"})
	one(t, drain(bo), "race_challenged")
	drain(ada)
	r.do(ada, map[string]any{"t": "look", "look": map[string]any{"v": 1, "outfit": "two"}})
	if inv := r.m.invites[1]; inv == nil {
		t.Fatalf("Ada's challenge was called off by a change of outfit")
	}
	for _, m := range drain(ada) {
		if m["t"] != "looked" && m["t"] != nil {
			t.Errorf("Ada was told %v", m)
		}
	}
}

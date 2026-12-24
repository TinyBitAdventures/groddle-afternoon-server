package main

import (
	"encoding/json"
	"testing"
	"time"
)

// location.js 289-299: coming out of a gut street onto its exit, everyone else there hears BURP.
func TestGutExitBurpsToTheStreet(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	saved := modules
	modules = []moduleFactory{newGutBurp}
	h := NewHub(func() time.Time { return now })
	modules = saved
	send := func(cl *Client, msg map[string]any) {
		now = now.Add(2 * time.Second)
		b, _ := json.Marshal(msg)
		h.Handle(cl, b)
	}
	join := func(cl *Client, street string) {
		send(cl, map[string]any{"t": "join", "street": street, "x": 0, "y": -100})
	}
	sounds := func(cl *Client) []map[string]any { return kinds(drain(cl), "sound") }

	ada := h.Connect(Claims{Sub: 1, Name: "Ada"})
	bo := h.Connect(Claims{Sub: 2, Name: "Bo"})
	gut, exit := "GA9TKSRJ7LD3SGK", "GA9T7IFRDIA2N0K" // Duodenal Browns -> Tambra Tiss
	join(bo, exit)
	join(ada, exit)
	if n := len(sounds(bo)); n != 0 {
		t.Fatalf("a first arrival burped %d times", n)
	}
	join(ada, gut)
	if n := len(sounds(bo)); n != 0 {
		t.Fatalf("going into the gut burped")
	}
	join(ada, exit)
	got := sounds(bo)
	if len(got) != 1 || got[0]["key"] != "BURP" {
		t.Fatalf("Bo heard %v coming out of the gut", got)
	}
	if n := len(sounds(ada)); n != 0 {
		t.Fatalf("Ada was sent her own burp (her game plays it)")
	}
	// A rejoin of the same street (a new outfit) is no arrival from the gut.
	join(ada, exit)
	if n := len(sounds(bo)); n != 0 {
		t.Fatalf("a rejoin burped")
	}
	// Another gut street onto this exit: quiet.
	join(ada, "GA931BPTNLD3E35")
	join(ada, exit)
	if n := len(sounds(bo)); n != 0 {
		t.Fatalf("Glutton Greens burped onto Tambra Tiss")
	}
	// Every pair burps.
	for to, from := range gutExits {
		join(bo, to)
		join(ada, from)
		drain(bo)
		join(ada, to)
		if n := len(sounds(bo)); n != 1 {
			t.Fatalf("%s -> %s burped %d times", from, to, n)
		}
	}
}

// LA9BT2I0ILD340S.xml player_enter: dropping into Shim Shiri from above, everyone else there hears FART.
func TestShimShiriDropFartsToTheStreet(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	saved := modules
	modules = []moduleFactory{newGutBurp}
	h := NewHub(func() time.Time { return now })
	modules = saved
	join := func(cl *Client, street string, y float64) {
		now = now.Add(2 * time.Second)
		b, _ := json.Marshal(map[string]any{"t": "join", "street": street, "x": 0, "y": y})
		h.Handle(cl, b)
	}
	ada := h.Connect(Claims{Sub: 1, Name: "Ada"})
	bo := h.Connect(Claims{Sub: 2, Name: "Bo"})
	join(bo, gutFartStreet, 884)
	for _, c := range []struct {
		from string
		y    float64
		want int
	}{{"GA9TKSRJ7LD3SGK", 40, 1}, {"GA9TKSRJ7LD3SGK", 884, 0}, {gutFartStreet, 40, 0}} {
		if c.from != gutFartStreet {
			join(ada, c.from, 100)
		}
		drain(bo)
		drain(ada)
		join(ada, gutFartStreet, c.y)
		got := kinds(drain(bo), "sound")
		if len(got) != c.want || (c.want == 1 && got[0]["key"] != "FART") {
			t.Fatalf("from %s at %v Bo heard %v", c.from, c.y, got)
		}
		if n := len(kinds(drain(ada), "sound")); n != 0 {
			t.Fatalf("Ada was sent her own sound")
		}
	}
}

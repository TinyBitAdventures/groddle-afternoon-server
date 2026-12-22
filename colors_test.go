package main

import (
	"testing"
	"time"
)

// colorsRig is a hub with only the colors module and a clock the test moves.
func colorsRig(t *testing.T) (*Hub, *colors, func(time.Duration)) {
	t.Helper()
	now := time.UnixMilli(1_800_000_000_000)
	var mod *colors
	saved := modules
	modules = []moduleFactory{func(h *Hub) Module { mod = newColors(h).(*colors); return mod }}
	t.Cleanup(func() { modules = saved })
	hub := NewHub(func() time.Time { return now })
	return hub, mod, func(d time.Duration) { now = now.Add(d) }
}

func setColors(h *Hub, cl *Client, ms any) { send(h, cl, map[string]any{"t": "colors_set", "ms": ms}) }

func TestColorsReachTheStreetAndAJoinerWithTheTimeLeft(t *testing.T) {
	hub, _, pass := colorsRig(t)
	ada := joinAt(hub, 1, "Ada", "GBRILLAH", 100, 400)
	bo := joinAt(hub, 2, "Bo", "GBRILLAH", 300, 400)
	far := joinAt(hub, 3, "Cy", "GELSE", 300, 400)
	frames(ada)
	frames(bo)
	frames(far)
	setColors(hub, ada, 600000)
	got := kinds(frames(bo), "colors")
	if len(got) != 1 || got[0]["id"].(float64) != 1 || got[0]["ms"].(float64) != 600000 {
		t.Fatalf("Bo should hear Ada's ten minutes: %v", got)
	}
	if len(kinds(frames(ada), "colors")) != 0 || len(kinds(frames(far), "colors")) != 0 {
		t.Fatal("neither Ada nor another street should hear it")
	}
	pass(4 * time.Minute)
	dee := joinAt(hub, 4, "Dee", "GBRILLAH", 500, 400)
	st := kinds(frames(dee), "colors_state")
	if len(st) != 1 || st[0]["street"] != "GBRILLAH" {
		t.Fatalf("a joiner should get the street's colors: %v", st)
	}
	row := st[0]["players"].([]any)[0].(map[string]any)
	if row["id"].(float64) != 1 || row["ms"].(float64) != 360000 {
		t.Fatalf("six minutes are left: %v", row)
	}
	pass(6 * time.Minute)
	eve := joinAt(hub, 5, "Eve", "GBRILLAH", 500, 400)
	if len(kinds(frames(eve), "colors_state")) != 0 {
		t.Fatal("over after the ten minutes")
	}
}

func TestColorsAreBoundedAndOnlyEverTheSendersOwn(t *testing.T) {
	hub, mod, pass := colorsRig(t)
	ada := joinAt(hub, 1, "Ada", "GBRILLAH", 100, 400)
	bo := joinAt(hub, 2, "Bo", "GBRILLAH", 300, 400)
	frames(bo)
	send(hub, ada, map[string]any{"t": "colors_set", "ms": 1e15, "id": 2})
	got := kinds(frames(bo), "colors")
	if len(got) != 1 || got[0]["id"].(float64) != 1 || got[0]["ms"].(float64) != 600000 {
		t.Fatalf("a lie is ten minutes on the liar: %v", got)
	}
	if mod.left(2) != 0 {
		t.Fatal("nobody colors another player")
	}
	for _, bad := range []any{-5, "x", nil} {
		pass(10 * time.Second)
		setColors(hub, bo, bad)
	}
	if mod.left(2) != 0 {
		t.Fatal("nonsense colors nobody")
	}
	pass(time.Minute)
	frames(bo)
	for i := 0; i < 50; i++ {
		setColors(hub, ada, 1000+i)
	}
	if n := len(kinds(frames(bo), "colors")); n != colorsBurst {
		t.Fatalf("a flood reaches the street %d times, want %d", n, colorsBurst)
	}
}

func TestColorsEndEarlyAndGoWithTheirPlayer(t *testing.T) {
	hub, mod, _ := colorsRig(t)
	ada := joinAt(hub, 1, "Ada", "GBRILLAH", 100, 400)
	bo := joinAt(hub, 2, "Bo", "GBRILLAH", 300, 400)
	setColors(hub, ada, 0)
	frames(bo)
	setColors(hub, ada, 0)
	if len(kinds(frames(bo), "colors")) != 0 {
		t.Fatal("no colors and none before says nothing")
	}
	setColors(hub, ada, 600000)
	setColors(hub, ada, 0)
	got := kinds(frames(bo), "colors")
	if len(got) != 2 || got[1]["ms"].(float64) != 0 {
		t.Fatalf("the end reaches the street: %v", got)
	}
	setColors(hub, ada, 600000)
	hub.Disconnect(ada)
	if len(mod.until) != 0 || len(mod.rate) != 0 {
		t.Fatal("nothing is kept of a player who left")
	}
}

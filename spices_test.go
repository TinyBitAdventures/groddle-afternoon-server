package main

import (
	"testing"
	"time"
)

// spicesHub is a hub with only the spices module (on test data), fake timers and a credits stub.
func spicesHub(t *testing.T, d *spiceData) (*Hub, *spicesModule, *[]*fakeTimer, *[]string) {
	t.Helper()
	var mod *spicesModule
	saved := modules
	modules = []moduleFactory{func(h *Hub) Module { mod = newSpicesWith(h, d); return mod }}
	t.Cleanup(func() { modules = saved })
	clock := time.Unix(1_800_000_000, 0)
	hub := NewHub(func() time.Time { return clock })
	timers := &[]*fakeTimer{}
	hub.afterFunc = func(d time.Duration, fn func()) func() bool {
		ft := &fakeTimer{d: d, fn: fn}
		*timers = append(*timers, ft)
		return func() bool { ft.stopped = true; return true }
	}
	credits := &[]string{}
	hub.provided["credits.add"] = func(user int64, why string, g tradeGoods) string {
		for _, it := range g.Items {
			*credits = append(*credits, why+":"+it.C)
		}
		return "cr-t-test"
	}
	return hub, mod, timers, credits
}

func testSpiceData() *spiceData {
	d, err := parseSpiceData([]byte(`{"respawn":14400,"spots":[["GSTEST",1426,1669,"older_spice",1],["GSTEST",4980,1718,"camphor",1],["GSOTHER",3678,1950,"turmeric",1]]}`))
	if err != nil {
		panic(err)
	}
	return d
}

func TestSpicesEmbeddedData(t *testing.T) {
	d, err := parseSpiceData(spiceStacksJSON)
	if err != nil {
		t.Fatal(err)
	}
	if d.Respawn != 14400 {
		t.Fatalf("respawn %d, want one game day (14400 s)", d.Respawn)
	}
	// East Spice: three Camphor, an Allspice and an Old(er) Spice; Flipside: two Turmeric.
	count := map[string]int{}
	for _, i := range d.byStr["GM413SQ6LRN58"] {
		count[d.spots[i].Class] += d.spots[i].Count
	}
	if count["camphor"] != 3 || count["all_spice"] != 1 || count["older_spice"] != 1 {
		t.Fatalf("East Spice %v", count)
	}
	if len(d.byStr["GM410QQ0CHARO"]) != 2 {
		t.Fatalf("Flipside %v", d.byStr["GM410QQ0CHARO"])
	}
}

func TestSpicesSharedPickup(t *testing.T) {
	hub, _, timers, credits := spicesHub(t, testSpiceData())
	a := joinAt(hub, 7, "Ada", "GSTEST", 1500, 1669)
	b := joinAt(hub, 8, "Bea", "GSTEST", 1800, 1669)
	frames(a)
	frames(b)

	for _, cl := range []*Client{a, b} {
		send(hub, cl, map[string]any{"t": "spice_sync", "street": "GSTEST"})
		list := lastOf(t, cl, "spices")["spices"].([]any)
		if len(list) != 2 || list[0].(map[string]any)["here"] != true || list[0].(map[string]any)["c"] != "older_spice" {
			t.Fatalf("spices %v", list)
		}
	}

	send(hub, a, map[string]any{"t": "spice_take", "street": "GSTEST", "i": 0})
	got := lastOf(t, a, "spice_got")
	if got["c"] != "older_spice" || got["n"] != float64(1) || got["i"] != float64(0) {
		t.Fatalf("got %v", got)
	}
	if taken := lastOf(t, b, "spice_taken"); taken["id"] != float64(7) || taken["name"] != "Ada" {
		t.Fatalf("taken %v", taken)
	}
	if len(*credits) != 1 || (*credits)[0] != "take:older_spice" {
		t.Fatalf("credits %v", *credits)
	}

	send(hub, b, map[string]any{"t": "spice_take", "street": "GSTEST", "i": 0})
	if r := lastOf(t, b, "spice_refused"); r["why"] != "gone" {
		t.Fatalf("refused %v", r)
	}
	send(hub, b, map[string]any{"t": "spice_sync", "street": "GSTEST"})
	s0 := lastOf(t, b, "spices")["spices"].([]any)[0].(map[string]any)
	if s0["here"] != false || s0["back"] != float64(4*60*60*1000) {
		t.Fatalf("after the take %v", s0)
	}

	// A game day after the pickup it lies there again, for both.
	if len(*timers) != 1 || (*timers)[0].d != 4*time.Hour {
		t.Fatalf("timers %v", *timers)
	}
	(*timers)[0].fn()
	for _, cl := range []*Client{a, b} {
		if back := lastOf(t, cl, "spice_back"); back["i"] != float64(0) {
			t.Fatalf("back %v", back)
		}
	}
	send(hub, b, map[string]any{"t": "spice_take", "street": "GSTEST", "i": 0})
	if lastOf(t, b, "spice_got")["c"] != "older_spice" {
		t.Fatal("Bea could not take the stack that came back")
	}
}

func TestSpicesRefusals(t *testing.T) {
	hub, _, _, credits := spicesHub(t, testSpiceData())
	a := joinAt(hub, 7, "Ada", "GSTEST", 4980, 1718)
	frames(a)
	send(hub, a, map[string]any{"t": "spice_take", "street": "GSTEST", "i": 0})
	if r := lastOf(t, a, "spice_refused"); r["why"] != "far" {
		t.Fatalf("far %v", r)
	}
	send(hub, a, map[string]any{"t": "spice_take", "street": "GSTEST", "i": 2})
	if r := lastOf(t, a, "spice_refused"); r["why"] != "unknown" {
		t.Fatalf("unknown %v", r)
	}
	send(hub, a, map[string]any{"t": "spice_take", "street": "GSOTHER", "i": 2})
	if r := lastOf(t, a, "spice_refused"); r["why"] != "street" {
		t.Fatalf("street %v", r)
	}
	if len(*credits) != 0 {
		t.Fatalf("credited %v", *credits)
	}
	b := joinAt(hub, 8, "Bea", "GNOSPICE", 0, 0)
	frames(b)
	send(hub, b, map[string]any{"t": "spice_sync", "street": "GNOSPICE"})
	if list := lastOf(t, b, "spices")["spices"].([]any); len(list) != 0 {
		t.Fatalf("spices %v", list)
	}
	send(hub, b, map[string]any{"t": "spice_sync", "street": "GSTEST"})
	noneOf(t, b, "spices")
}

func TestSpicesRespawnFromEnv(t *testing.T) {
	t.Setenv("GRODDLE_SPICES_RESPAWN", "20")
	_, mod, _, _ := spicesHub(t, testSpiceData())
	if mod.respawn != 20*time.Second {
		t.Fatalf("respawn %v", mod.respawn)
	}
}

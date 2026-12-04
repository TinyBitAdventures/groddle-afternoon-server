package main

import (
	"testing"
	"time"
)

// gameAt is the moment `hour`:`minute` Dametime on game day `day` (js/game-day.js timestampForGameHour).
func gameAt(day int64, hour, minute int64) time.Time {
	return time.UnixMilli(gameEpochMs + day*gameDayMs + hour*gameHourMs + minute*gameHourMs/60)
}

func TestRareVendorStandsThereOnlyAtNight(t *testing.T) {
	const day = 30000
	cases := []struct {
		hour, minute int64
		here         bool
		until        time.Time
	}{
		{0, 0, true, gameAt(day, 5, 0)},
		{4, 59, true, gameAt(day, 5, 0)},
		{5, 0, false, gameAt(day, 21, 0)},
		{12, 0, false, gameAt(day, 21, 0)},
		{20, 59, false, gameAt(day, 21, 0)},
		{21, 0, true, gameAt(day+1, 5, 0)},
		{23, 30, true, gameAt(day+1, 5, 0)},
	}
	for _, c := range cases {
		here, until := rareVendorAt(gameAt(day, c.hour, c.minute))
		if here != c.here || !until.Equal(c.until) {
			t.Fatalf("%02d:%02d: here %v until %v, want %v until %v", c.hour, c.minute, here, until, c.here, c.until)
		}
	}
	// Night is a third of each four-hour game day: 80 real minutes.
	if gameDayMs-(rareVendorNightStart-rareVendorNightEnd) != 80*60*1000 {
		t.Fatal("night length")
	}
}

type rareRig struct {
	now    time.Time
	hub    *Hub
	timers []*toyTimer
}

func newRareRig(t *testing.T, at time.Time) *rareRig {
	t.Helper()
	r := &rareRig{now: at}
	saved := modules
	modules = []moduleFactory{newRareVendor}
	t.Cleanup(func() { modules = saved })
	r.hub = NewHub(func() time.Time { return r.now })
	r.hub.afterFunc = func(d time.Duration, fn func()) func() bool {
		ft := &toyTimer{at: r.now.Add(d), fn: fn}
		r.timers = append(r.timers, ft)
		return func() bool { ft.stopped = true; return true }
	}
	return r
}

// run moves the clock to `to`, firing due timers in order.
func (r *rareRig) run(to time.Time) {
	for {
		var next *toyTimer
		for _, ft := range r.timers {
			if !ft.stopped && !ft.at.After(to) && (next == nil || ft.at.Before(next.at)) {
				next = ft
			}
		}
		if next == nil {
			break
		}
		next.stopped = true
		r.now = next.at
		next.fn()
	}
	r.now = to
}

func TestRareVendorIsTheServersCallForEveryone(t *testing.T) {
	const day = 30000
	r := newRareRig(t, gameAt(day, 20, 0))
	ada := joinAt(r.hub, 1, "Ada", rareVendorStreet, 100, 100)
	got := lastOf(t, ada, "rare_vendor")
	if got["here"] != false || got["until"] != float64(gameAt(day, 21, 0).UnixMilli()) || got["street"] != rareVendorStreet {
		t.Fatalf("by day: %v", got)
	}
	// Someone elsewhere hears nothing of him.
	bo := joinAt(r.hub, 2, "Bo", "GLI2V0UN7RD1T2J", 100, 100)
	noneOf(t, bo, "rare_vendor")
	send(r.hub, bo, map[string]any{"t": "rare_vendor_sync"})
	noneOf(t, bo, "rare_vendor")
	// Night falls: everyone on the street is told at once.
	cy := joinAt(r.hub, 3, "Cy", rareVendorStreet, 300, 100)
	frames(ada)
	frames(cy)
	r.run(gameAt(day, 21, 0).Add(time.Second))
	for _, cl := range []*Client{ada, cy} {
		if g := lastOf(t, cl, "rare_vendor"); g["here"] != true || g["until"] != float64(gameAt(day+1, 5, 0).UnixMilli()) {
			t.Fatalf("at night: %v", g)
		}
	}
	// A sync gives the same answer; one flip timer at a time however many join.
	send(r.hub, cy, map[string]any{"t": "rare_vendor_sync"})
	if g := lastOf(t, cy, "rare_vendor"); g["here"] != true {
		t.Fatalf("sync: %v", g)
	}
	live := 0
	for _, ft := range r.timers {
		if !ft.stopped {
			live++
		}
	}
	if live != 1 {
		t.Fatalf("%d flip timers", live)
	}
	// Dawn: gone again.
	r.run(gameAt(day+1, 5, 0).Add(time.Second))
	if g := lastOf(t, ada, "rare_vendor"); g["here"] != false {
		t.Fatalf("at dawn: %v", g)
	}
	// With nobody on the street the timer lets go.
	send(r.hub, ada, map[string]any{"t": "join", "street": "GLI2V0UN7RD1T2J", "x": 0, "y": 0})
	send(r.hub, cy, map[string]any{"t": "join", "street": "GLI2V0UN7RD1T2J", "x": 0, "y": 0})
	r.run(gameAt(day+1, 21, 0).Add(time.Second))
	for _, ft := range r.timers {
		if !ft.stopped {
			t.Fatal("a timer kept running for an empty street")
		}
	}
	frames(ada)
	send(r.hub, ada, map[string]any{"t": "join", "street": rareVendorStreet, "x": 0, "y": 0})
	if g := lastOf(t, ada, "rare_vendor"); g["here"] != true {
		t.Fatalf("back at night: %v", g)
	}
}

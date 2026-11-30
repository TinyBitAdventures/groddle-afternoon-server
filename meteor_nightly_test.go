package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The night's own meteor shower (Austin 2026-11-28: once at a random time each Glitch night).

type meteorRig struct {
	t      *testing.T
	hub    *Hub
	mod    *meteors
	now    time.Time
	timers []*toyTimer
}

// newMeteorRig is a hub with only the meteor module, a clock the test moves and timers it fires.
func newMeteorRig(t *testing.T, at time.Time, path string) *meteorRig {
	t.Helper()
	r := &meteorRig{t: t, now: at}
	savedMods, savedPath := modules, meteorFileForTest
	meteorFileForTest = path
	modules = []moduleFactory{func(h *Hub) Module { m := newMeteors(h); r.mod = m.(*meteors); return m }}
	t.Cleanup(func() { modules, meteorFileForTest = savedMods, savedPath })
	r.hub = NewHub(func() time.Time { return r.now })
	r.hub.afterFunc = func(d time.Duration, fn func()) func() bool {
		ft := &toyTimer{at: r.now.Add(d), fn: fn}
		r.timers = append(r.timers, ft)
		return func() bool { ft.stopped = true; return true }
	}
	return r
}

func (r *meteorRig) advance(d time.Duration) {
	end := r.now.Add(d)
	for {
		var next *toyTimer
		for _, ft := range r.timers {
			if !ft.stopped && !ft.at.After(end) && (next == nil || ft.at.Before(next.at)) {
				next = ft
			}
		}
		if next == nil {
			break
		}
		next.stopped = true
		if next.at.After(r.now) {
			r.now = next.at
		}
		next.fn()
	}
	r.now = end
}

func (r *meteorRig) call(body map[string]any) map[string]any {
	r.t.Helper()
	raw, _ := json.Marshal(body)
	code, out := adminMeteor(r.hub, raw)
	if code != http.StatusOK {
		r.t.Fatalf("%v: %d %v", body, code, out)
	}
	b, _ := json.Marshal(out)
	var m map[string]any
	json.Unmarshal(b, &m)
	return m
}

// urAt is game day n at hh:mm on Ur's clock.
func urAt(n int64, hh, mm int64) time.Time {
	return time.UnixMilli(gameEpochMs + n*gameDayMs + (hh*60+mm)*meteorGameMinuteMs)
}

// meteorTestDay is a game day in late 2026.
const meteorTestDay = 38_700

func meteorFrames(cl *Client) []map[string]any {
	var out []map[string]any
	for _, f := range frames(cl) {
		if f["t"] == "meteor" {
			out = append(out, f)
		}
	}
	return out
}

func TestMeteorNightlyPicksOneTimeInsideEachNight(t *testing.T) {
	minutes := map[int64]bool{}
	ids := map[string]bool{}
	for n := int64(meteorTestDay - 5000); n < meteorTestDay+5000; n++ {
		e := meteorNightly(n)
		if again := meteorNightly(n); *again != *e {
			t.Fatalf("night %d picked twice differently: %+v %+v", n, e, again)
		}
		// From 21:30 on day n to 4:00 on day n+1, on a whole game minute, and over by 4:24
		// (full night runs 21:15 to 4:45: never its first or last quarter hour).
		off := e.Start.UnixMilli() - gameEpochMs - n*gameDayMs
		if off < meteorNightFrom || off > meteorNightFrom+meteorNightSpan*meteorGameMinuteMs || off%meteorGameMinuteMs != 0 {
			t.Fatalf("night %d starts %d ms into its day", n, off)
		}
		if off < (21*60+15+15)*meteorGameMinuteMs || off+e.Dur.Milliseconds() > gameDayMs+(4*60+45-15)*meteorGameMinuteMs {
			t.Fatalf("night %d: too near dusk or dawn (%d ms, %v)", n, off, e.Dur)
		}
		if e.Dur < meteorShowerMin || e.Dur > meteorShowerMax || e.Seed < 1 || e.Seed > meteorSeedMax || e.Kind != "shower" || !e.Nightly || e.Hint {
			t.Fatalf("night %d: %+v", n, e)
		}
		if !meteorIDRe.MatchString(e.ID) || ids[e.ID] {
			t.Fatalf("night %d id %s", n, e.ID)
		}
		ids[e.ID] = true
		// The night it belongs to, its sky and its warning a game hour before.
		if meteorNightOf(e.Start) != n || !meteorInNightSky(e.Start) || !meteorInNightSky(e.Start.Add(e.Dur)) || !meteorInNightSky(e.Start.Add(-meteorWarnLead)) {
			t.Fatalf("night %d not in its own sky", n)
		}
		minutes[off/meteorGameMinuteMs] = true
	}
	// Random through the window, not bunched.
	if len(minutes) < 350 {
		t.Fatalf("only %d different start minutes in 10000 nights", len(minutes))
	}
	// The game's solo pages pick the same (tests/meteor-nightly.test.js holds the same values).
	type pick struct {
		start, dur, seed int64
		id               string
	}
	golden := map[int64]pick{
		meteorTestDay:     {1795857660000, 196000, 1009001839, "mt-0000972c0f5c154d"},
		meteorTestDay + 1: {1795871720000, 214000, 1497203853, "mt-0000972d6de503ad"},
		0:                 {1238576070000, 184000, 1594822186, "mt-0000000092edf00e"},
	}
	for n, want := range golden {
		e := meteorNightly(n)
		if got := (pick{e.Start.UnixMilli(), e.Dur.Milliseconds(), e.Seed, e.ID}); got != want {
			t.Errorf("night %d: %+v, want %+v", n, got, want)
		}
	}
}

func TestMeteorNightlyWarnsEveryoneOnlineOnceAGameHourAhead(t *testing.T) {
	r := newMeteorRig(t, urAt(meteorTestDay, 12, 0), "")
	e := meteorNightly(meteorTestDay)
	ada := r.hub.Connect(Claims{Sub: 1, Name: "Ada"})
	bo := r.hub.Connect(Claims{Sub: 2, Name: "Bo"})
	r.advance(e.Start.Add(-meteorWarnLead).Sub(r.now) - time.Second)
	if f := meteorFrames(ada); len(f) != 0 {
		t.Fatalf("before the warning: %v", f)
	}
	if st := r.call(map[string]any{"op": "status"}); st["event"] != nil || st["tonight"].(map[string]any)["state"] != "due" {
		t.Fatalf("due: %v", st)
	}
	r.advance(time.Second)
	for _, cl := range []*Client{ada, bo} {
		f := meteorFrames(cl)
		if len(f) != 1 || f[0]["id"] != e.ID || f[0]["nightly"] != true || f[0]["hint"] != false || f[0]["seed"] != float64(e.Seed) || f[0]["dur"] != float64(e.Dur.Milliseconds()) {
			t.Fatalf("warning frame %v", f)
		}
		if lead := f[0]["start"].(float64) - f[0]["now"].(float64); lead != float64(meteorWarnLead.Milliseconds()) {
			t.Fatalf("lead %v", lead)
		}
	}
	st := r.call(map[string]any{"op": "status"})
	if st["event"].(map[string]any)["id"] != e.ID || st["tonight"].(map[string]any)["state"] != "warned" || st["tonight"].(map[string]any)["start"] != float64(e.Start.UnixMilli()) {
		t.Fatalf("warned: %v", st)
	}
	// Busy while it is coming; a late joiner mid-shower gets it from meteor_sync.
	if st := r.call(map[string]any{"op": "star"}); st["status"] != "busy" {
		t.Fatalf("star while coming: %v", st)
	}
	r.advance(meteorWarnLead + 90*time.Second)
	cy := r.hub.Connect(Claims{Sub: 3, Name: "Cy"})
	frames(cy)
	send(r.hub, cy, map[string]any{"t": "meteor_sync"})
	if f := meteorFrames(cy); len(f) != 1 || f[0]["id"] != e.ID || f[0]["start"] != float64(e.Start.UnixMilli()) {
		t.Fatalf("late joiner %v", f)
	}
	if st := r.call(map[string]any{"op": "status"}); st["tonight"].(map[string]any)["state"] != "on" {
		t.Fatalf("on: %v", st)
	}
	// Over: nothing on, the night says so, a star may cross.
	r.advance(e.Dur + meteorTail)
	if st := r.call(map[string]any{"op": "status"}); st["event"] != nil || st["tonight"].(map[string]any)["state"] != "over" {
		t.Fatalf("over: %v", st)
	}
	// Two whole days on: exactly one frame a night, each that night's.
	frames(ada)
	r.advance(2 * gameDayMs * time.Millisecond)
	f := meteorFrames(ada)
	if len(f) != 2 || f[0]["id"] != meteorNightly(meteorTestDay+1).ID || f[1]["id"] != meteorNightly(meteorTestDay+2).ID {
		t.Fatalf("next two nights %v", f)
	}
}

func TestMeteorNightlySurvivesARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "meteor.json")
	e := meteorNightly(meteorTestDay)
	mid := e.Start.Add(time.Minute)
	// A restart mid-shower: the new server has the same shower (same id, start and seed) for whoever connects.
	r := newMeteorRig(t, mid, path)
	ada := r.hub.Connect(Claims{Sub: 1, Name: "Ada"})
	if f := meteorFrames(ada); len(f) != 1 || f[0]["id"] != e.ID || f[0]["start"] != float64(e.Start.UnixMilli()) || f[0]["seed"] != float64(e.Seed) {
		t.Fatalf("after a restart %v", f)
	}
	send(r.hub, ada, map[string]any{"t": "meteor_sync"})
	if f := meteorFrames(ada); len(f) != 1 || f[0]["id"] != e.ID {
		t.Fatalf("sync after a restart %v", f)
	}
	// Stopped by hand: off for the night, and still off after another restart.
	if st := r.call(map[string]any{"op": "stop"}); st["status"] != "stopped" {
		t.Fatalf("stop %v", st)
	}
	if f := meteorFrames(ada); len(f) != 1 || f[0]["kind"] != "stop" || f[0]["id"] != e.ID {
		t.Fatalf("stop frame %v", f)
	}
	r2 := newMeteorRig(t, mid.Add(time.Second), path)
	bo := r2.hub.Connect(Claims{Sub: 2, Name: "Bo"})
	send(r2.hub, bo, map[string]any{"t": "meteor_sync"})
	if f := meteorFrames(bo); len(f) != 0 {
		t.Fatalf("stopped night came back after a restart: %v", f)
	}
	if st := r2.call(map[string]any{"op": "status"}); st["event"] != nil || st["tonight"].(map[string]any)["state"] != "stopped" {
		t.Fatalf("status %v", st)
	}
	// The next night is its own.
	r2.advance(meteorNightly(meteorTestDay + 1).Start.Sub(r2.now))
	if f := meteorFrames(bo); len(f) != 1 || f[0]["id"] != meteorNightly(meteorTestDay+1).ID {
		t.Fatalf("next night %v", f)
	}
}

func TestMeteorHandStartedShowerReplacesOnlyItsOwnNight(t *testing.T) {
	e := meteorNightly(meteorTestDay)
	// By day: a hand-started shower leaves the coming night's alone.
	r := newMeteorRig(t, urAt(meteorTestDay, 12, 0), "")
	ada := r.hub.Connect(Claims{Sub: 1, Name: "Ada"})
	if st := r.call(map[string]any{"op": "shower"}); st["status"] != "started" {
		t.Fatalf("shower %v", st)
	}
	r.advance(meteorShowerMax + meteorTail)
	if st := r.call(map[string]any{"op": "status"}); st["tonight"].(map[string]any)["state"] != "due" {
		t.Fatalf("by day %v", st)
	}
	// A lone star at dusk changes nothing either.
	r.advance(urAt(meteorTestDay, 18, 0).Sub(r.now))
	if st := r.call(map[string]any{"op": "star"}); st["status"] != "started" {
		t.Fatalf("star %v", st)
	}
	r.advance(meteorStarDur + meteorTail)
	if st := r.call(map[string]any{"op": "status"}); st["tonight"].(map[string]any)["state"] != "due" {
		t.Fatalf("after a star %v", st)
	}
	// A shower at dusk, in that night's sky before its own: it takes the night's place.
	frames(ada)
	if st := r.call(map[string]any{"op": "shower", "lead": 120}); st["status"] != "started" {
		t.Fatalf("dusk shower %v", st)
	}
	if st := r.call(map[string]any{"op": "status"}); st["tonight"].(map[string]any)["state"] != "replaced" {
		t.Fatalf("replaced %v", st)
	}
	frames(ada)
	r.advance(e.Start.Add(e.Dur).Sub(r.now))
	if f := meteorFrames(ada); len(f) != 0 {
		t.Fatalf("the replaced night's own still came: %v", f)
	}
	// The next night's comes as usual.
	r.advance(meteorNightly(meteorTestDay + 1).Start.Sub(r.now))
	if f := meteorFrames(ada); len(f) != 1 || f[0]["id"] != meteorNightly(meteorTestDay+1).ID {
		t.Fatalf("next night %v", f)
	}
}

// The header no longer quotes the nightly warning the game dropped (the game's meteorquiet lane, 2026-11-29).
func TestMeteorHeaderQuotesNoNightlyWarning(t *testing.T) {
	src, err := os.ReadFile("meteor.go")
	if err != nil {
		t.Skip()
	}
	for _, gone := range []string{"Look up tonight", "the game gives its own warning"} {
		if strings.Contains(string(src), gone) {
			t.Fatalf("meteor.go still says %q", gone)
		}
	}
}

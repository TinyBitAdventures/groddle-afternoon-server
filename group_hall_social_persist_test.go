package main

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// An open house outlives a restart of this server (group_hall_social_persist.go).
func TestHallOpenHouseSurvivesARestart(t *testing.T) {
	hallFeaturesFor(t)
	path := filepath.Join(t.TempDir(), "halls.json")
	r := newHallSocialRigAt(t, path, time.Time{})
	until := r.now.Add(time.Hour)
	if code := r.service(hallOpenService, map[string]any{"group": hsGroup, "job": hsJob, "name": "Ada Pals", "until": until.UnixMilli(), "by": "Ada", "announce": true}); code != http.StatusOK {
		t.Fatalf("hall_open: %d", code)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("no state file after opening: %v", err)
	}
	r.hub.Shutdown()

	// Ten minutes later the server is back: the hall is still open, to the same end.
	r2 := newHallSocialRigAt(t, path, r.now.Add(10*time.Minute))
	r2.hub.mu.Lock()
	open := r2.m.isOpen(hsJob)
	o := r2.m.open[hsJob]
	r2.hub.mu.Unlock()
	if !open || o == nil || !o.Until.Equal(time.UnixMilli(until.UnixMilli())) || o.Group != hsGroup || o.Name != "Ada Pals" || o.By != "Ada" {
		t.Fatalf("after the restart: open %v, %+v", open, o)
	}
	// A visitor goes in at once; a new socket hears it is open.
	bo := r2.at(hsOther, "Bo", hsLot)
	r2.do(bo, map[string]any{"t": "join", "street": hsHall})
	if bo.Street() != hsHall {
		t.Fatalf("a visitor after the restart: on %s", bo.Street())
	}
	cy := r2.hub.Connect(Claims{Sub: 3, Name: "Cy"})
	if got := kinds(drain(cy), "hall_open"); len(got) != 1 || got[0]["job"] != hsJob {
		t.Fatalf("connect replay after the restart: %v", got)
	}
	// Reopened within three hours of the first Global line: not announced again.
	r2.service(hallOpenService, map[string]any{"group": hsGroup, "job": hsJob, "name": "Ada Pals", "until": r2.now.Add(30 * time.Minute).UnixMilli(), "by": "Ada", "announce": true})
	if h := r2.history("global"); len(h) != 0 {
		t.Fatalf("announced again after the restart: %+v", h)
	}
	// Its end timer was armed: at the end the visitor is walked out and the file empties.
	drain(bo)
	r2.now = r2.now.Add(31 * time.Minute)
	r2.fireLong()
	if got := kinds(drain(bo), "hall_out"); len(got) != 1 || bo.Street() != "" {
		t.Fatalf("walked out at the end: %v on %q", got, bo.Street())
	}
	r2.hub.Shutdown()
	r3 := newHallSocialRigAt(t, path, r2.now.Add(time.Minute))
	r3.hub.mu.Lock()
	n := len(r3.m.open)
	r3.hub.mu.Unlock()
	if n != 0 {
		t.Fatalf("a closed open house came back: %d", n)
	}
}

// One that ended while the server was down does not come back; a resumed one ends on its timer.
func TestHallOpenHouseEndedWhileDownIsDropped(t *testing.T) {
	hallFeaturesFor(t)
	path := filepath.Join(t.TempDir(), "halls.json")
	r := newHallSocialRigAt(t, path, time.Time{})
	r.service(hallOpenService, map[string]any{"group": hsGroup, "job": hsJob, "name": "Ada Pals", "until": r.now.Add(time.Hour).UnixMilli(), "by": "Ada"})
	r.hub.Shutdown()
	r2 := newHallSocialRigAt(t, path, r.now.Add(2*time.Hour))
	r2.hub.mu.Lock()
	defer r2.hub.mu.Unlock()
	if len(r2.m.open) != 0 || r2.m.isOpen(hsJob) {
		t.Fatalf("an ended open house came back: %+v", r2.m.open)
	}
}

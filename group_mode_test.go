package main

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The hall's group name a message shows ("" when it is not about the hall).
func modeHallName(msgs []map[string]any) string {
	name := ""
	for _, m := range kinds(msgs, "project_state") {
		if m["job"] != hsJob {
			continue
		}
		name = m["row"].(map[string]any)["hall"].(map[string]any)["group"].(map[string]any)["name"].(string)
	}
	return name
}

// I461: a group going private hides its name on its hall from a player outside it at once, on the lot's
// street and far away; going public shows it again. The chat gets one line each time.
func TestGroupModeReachesTheHallSignForANonMember(t *testing.T) {
	r := newHallSocialRig(t)
	ada, bo, cy := r.at(hsMember, "Ada", hsLot), r.at(hsOther, "Bo", hsLot), r.at(3, "Cy", hsAway)
	r.hub.mu.Lock()
	r.ch.watch[hsMember] = &chanWatch{groups: map[int64]bool{hsGroup: true}}
	r.hub.mu.Unlock()
	if got := r.service(groupModeService, map[string]any{"group": hsGroup, "name": "Ada Pals", "private": true, "by": "Ada"}); got != http.StatusOK {
		t.Fatalf("group_mode %d", got)
	}
	mine := drain(ada)
	if g := kinds(mine, "group_mode"); len(g) != 1 || g[0]["private"] != true || num(g[0]["group"]) != float64(hsGroup) {
		t.Fatalf("Ada's list hears it: %v", g)
	}
	for _, cl := range []*Client{bo, cy} {
		msgs := drain(cl)
		if n := modeHallName(msgs); n != "A Private Group" {
			t.Fatalf("%s reads %q on the hall", cl.Name(), n)
		}
		if len(kinds(msgs, "group_mode")) != 0 || len(kinds(msgs, "channel_note")) != 0 {
			t.Fatalf("%s is outside the group and hears its news: %v", cl.Name(), msgs)
		}
	}
	// Someone who comes to the lot's street later reads the same.
	late := r.hub.Connect(Claims{Sub: 4, Name: "Di"})
	r.do(late, map[string]any{"t": "join", "street": hsLot})
	r.hub.mu.Lock()
	row := r.p.rowJSON(hsJob, r.p.st.Jobs[hsJob], 4)
	r.hub.mu.Unlock()
	if n := row["hall"].(map[string]any)["group"].(map[string]any)["name"]; n != "A Private Group" {
		t.Fatalf("a new reader gets %v", n)
	}
	if h := r.history("group:12"); len(h) != 1 || !h[0].Note || h[0].Text != "Ada made the group private. New members need an invitation." {
		t.Fatalf("one line in the chat: %+v", h)
	}
	r.service(groupModeService, map[string]any{"group": hsGroup, "name": "Ada Pals", "private": false, "by": "Ada"})
	if n := modeHallName(drain(bo)); n != "Ada Pals" {
		t.Fatalf("public again: Bo reads %q", n)
	}
	if h := r.history("group:12"); len(h) != 2 || h[1].Text != "Ada made the group public. Anyone can join it now." {
		t.Fatalf("the second line: %+v", h)
	}
	// Told again quietly: nothing new, nothing said.
	r.service(groupModeService, map[string]any{"group": hsGroup, "name": "Ada Pals", "private": false, "quiet": true})
	if n := modeHallName(drain(bo)); n != "" || len(r.history("group:12")) != 2 {
		t.Fatalf("a quiet repeat says nothing: %q %+v", n, r.history("group:12"))
	}
}

// The open house shows the group's name to everyone too: it changes with the group, without a new announcement.
func TestGroupModeReachesTheOpenHouse(t *testing.T) {
	r := newHallSocialRig(t)
	bo := r.at(hsOther, "Bo", hsAway)
	r.hub.mu.Lock()
	r.m.open[hsJob] = &hallOpen{Until: r.now.Add(30 * time.Minute), Group: hsGroup, Name: "Ada Pals", By: "Ada"}
	r.hub.mu.Unlock()
	r.service(groupModeService, map[string]any{"group": hsGroup, "name": "Ada Pals", "private": true, "by": "Ada"})
	open := kinds(drain(bo), "hall_open")
	if len(open) != 1 || open[0]["name"] != "A Private Group" || open[0]["announce"] != false {
		t.Fatalf("Bo's open house: %v", open)
	}
}

// A renamed group's hall reads its new name to a player outside the group; a private group's stays hidden.
func TestGroupRenameReachesTheHall(t *testing.T) {
	r := newHallSocialRig(t)
	bo := r.at(hsOther, "Bo", hsLot)
	r.service(groupRenameService, map[string]any{"group": hsGroup, "name": "Zebra Club", "by": "Ada"})
	if n := modeHallName(drain(bo)); n != "Zebra Club" {
		t.Fatalf("Bo reads %q", n)
	}
	r.service(groupModeService, map[string]any{"group": hsGroup, "name": "Zebra Club", "private": true, "by": "Ada"})
	drain(bo)
	r.service(groupRenameService, map[string]any{"group": hsGroup, "name": "Secret Zebras", "by": "Ada"})
	if n := modeHallName(drain(bo)); n != "A Private Group" {
		t.Fatalf("a private group's new name reaches Bo: %q", n)
	}
}

// The change is in the state file, so a restart keeps the sign; and a group with no hall is only told.
func TestGroupModeIsKeptAndRefusesWhatItCannotRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	now := time.Unix(1_700_000_000, 0)
	r, _ := newHallRig(t, path, now)
	a := r.player(1, "Ada", hallBoard)
	r.led.currants[1] = 200
	r.do(a, map[string]any{"t": "project_claim", "job": hallJob, "group": hallGroup1})
	r.settle()
	yes := true
	r.hub.mu.Lock()
	r.hub.hallGroupChanged(hallGroup1, "Ada Pals", &yes)
	r.m.flushSave()
	r.hub.mu.Unlock()
	r2, _ := newHallRig(t, path, now)
	if row := r2.m.st.Jobs[hallJob]; row == nil || row.Hall == nil || !row.Hall.Group.Private || row.Hall.Group.shown() != "A Private Group" {
		t.Fatalf("after a restart: %+v", row)
	}
	c := newChanRig(t)
	for _, body := range []string{`{"group":12,"name":"Zebra Club"}`, `{"group":0,"name":"Zebra Club","private":true}`, `{"group":12,"private":true}`, `{"group":12,"name":"Zebra Club","private":"yes"}`, `nope`} {
		if code, _ := groupModeService(c.hub, []byte(body)); code != http.StatusBadRequest {
			t.Fatalf("%s: %d", body, code)
		}
	}
	if code, _ := groupModeService(c.hub, []byte(`{"group":12,"name":"Zebra Club","private":true}`)); code != http.StatusOK {
		t.Fatalf("a group with no hall: %d", code)
	}
	if strings.ContainsAny(groupModeText("Ada", true, false)+groupModeText("Ada", false, false)+groupModeText("Ada", false, true), "—–") {
		t.Fatal("no long dashes in what players read")
	}
}

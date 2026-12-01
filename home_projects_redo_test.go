package main

// Report 883: a visitor finished a restoration on another player's home street while the
// owner was away. Once the finished job was forgotten (two hours on), the site still read the
// owner's stored save (the item still worn out) and signed the same job's token, so a fresh,
// empty restoration opened: anyone could restore it again for the rewards and the badge.

import (
	"encoding/json"
	"testing"
	"time"
)

// visitorFinishesRestoration runs the Metal Rock restoration (h7-c-1) to the end with Bo (9) alone on HOME_7.
func visitorFinishesRestoration(t *testing.T) (*projRig, *Client) {
	led := newFakeProjectLedger()
	led.items[9] = map[string]int64{"plain_crystal": 2, "krazy_salts": 3}
	r := newHomeProjRig(t, "", led, time.Unix(1_700_000_000, 0))
	bo := r.player(9, "Bo", "HOME_7")
	drain(bo)
	r.do(bo, map[string]any{"t": "project_home", "token": restoreToken(9, 7, homeJob, "proto_metal_rock", "street", 1, r.now)})
	r.do(bo, map[string]any{"t": "project_give", "job": homeJob, "req": "r1682", "n": 2})
	r.settle()
	r.now = r.now.Add(time.Second)
	r.do(bo, map[string]any{"t": "project_give", "job": homeJob, "req": "r1684", "n": 3})
	r.settle()
	for i := 0; i < 20; i++ {
		r.now = r.now.Add(1500 * time.Millisecond)
		r.do(bo, map[string]any{"t": "project_work", "job": homeJob, "req": "r1683"})
	}
	r.settle()
	if row := r.m.st.Jobs[homeJob]; row == nil || row.Done == 0 {
		t.Fatalf("not finished: %+v", row)
	}
	return r, bo
}

// While the owner is still owed home_restored, the finished job stays finished: the same token
// shows it done instead of opening a fresh one.
func TestHomeRestorationFinishedIsNotOfferedAgainWhileOwed(t *testing.T) {
	r, bo := visitorFinishesRestoration(t)
	drain(bo)
	r.now = r.now.Add(3 * time.Hour)
	r.do(bo, map[string]any{"t": "project_home", "token": restoreToken(9, 7, homeJob, "proto_metal_rock", "street", 1, r.now)})
	if row := r.m.st.Jobs[homeJob]; row == nil || row.Done == 0 {
		t.Fatalf("the finished restoration was reopened empty while its home_restored is still owed: row %+v, owed %d", row, len(r.m.st.Owed[7]))
	}
	if len(r.m.st.Owed[7]) != 1 {
		t.Fatalf("owner should still be owed home_restored once, got %d", len(r.m.st.Owed[7]))
	}
}

// Once the owner's game has applied home_restored (acked after its save is stored), the finished
// job is forgotten two hours after it was done, as before.
func TestHomeRestorationForgottenAfterOwnerAcks(t *testing.T) {
	r, bo := visitorFinishesRestoration(t)
	drain(bo)
	owner := r.player(7, "Al", "HOME_7")
	drain(owner)
	r.do(owner, map[string]any{"t": "project_ack", "id": homeRestoredPre + homeJob})
	if len(r.m.st.Owed[7]) != 0 {
		t.Fatalf("ack did not clear the owed message: %d", len(r.m.st.Owed[7]))
	}
	r.now = r.now.Add(3 * time.Hour)
	r.m.forgetHomeJobs()
	if r.m.st.Homes[homeJob] != nil || r.m.st.Jobs[homeJob] != nil {
		t.Fatal("an acked, finished restoration should be forgotten after two hours")
	}
}

// #883 (Austin 2026-12-01): a visitor's restore shows for everyone at once, like Glitch (quest.js
// doJobEffects 1871-1890): the site writes it to the owner's home, everyone at the home reads it again,
// and the owner is still owed home_restored, with the same end item the site wrote.
func TestHomeRestorationShowsForEveryoneAtOnce(t *testing.T) {
	led := newFakeProjectLedger()
	led.items[9] = map[string]int64{"plain_crystal": 2, "krazy_salts": 3}
	r := newHomeProjRig(t, "", led, time.Unix(1_700_000_000, 0))
	bo := r.player(9, "Bo", "HOME_7")
	cy := r.player(11, "Cy", "HOME_7")
	away := r.player(12, "Di", "GLI57DI72HI153U")
	drain(bo)
	drain(cy)
	drain(away)
	r.do(bo, map[string]any{"t": "project_home", "token": restoreToken(9, 7, homeJob, "proto_metal_rock", "street", 1, r.now)})
	r.do(bo, map[string]any{"t": "project_give", "job": homeJob, "req": "r1682", "n": 2})
	r.settle()
	r.now = r.now.Add(time.Second)
	r.do(bo, map[string]any{"t": "project_give", "job": homeJob, "req": "r1684", "n": 3})
	r.settle()
	for i := 0; i < 20; i++ {
		r.now = r.now.Add(1500 * time.Millisecond)
		r.do(bo, map[string]any{"t": "project_work", "job": homeJob, "req": "r1683"})
	}
	r.settle()
	if len(led.homes) != 1 {
		t.Fatalf("the site was asked %d times to write the restoration, want 1: %+v", len(led.homes), led.homes)
	}
	w := led.homes[0]
	ends := r.m.t.Restorations["proto_metal_rock"].Ends
	if w.Owner != 7 || w.Job != homeJob || w.Kind != "restore" || w.Proto != "proto_metal_rock" || w.Yard != "street" || len(ends) == 0 || !contains(ends, w.End) {
		t.Fatalf("site write %+v (ends %v)", w, ends)
	}
	if len(r.m.st.HomeWrites) != 0 {
		t.Fatalf("a written restoration is still waiting: %v", r.m.st.HomeWrites)
	}
	for name, cl := range map[string]*Client{"bo": bo, "cy": cy} {
		ref := kinds(drain(cl), "home_refresh")
		if len(ref) != 1 || ref[0]["what"] != "home" || ref[0]["owner"].(float64) != 7 {
			t.Fatalf("%s at the home was not told to read it again: %v", name, ref)
		}
	}
	if ref := kinds(drain(away), "home_refresh"); len(ref) != 0 {
		t.Fatalf("someone elsewhere was told: %v", ref)
	}
	owed := r.m.st.Owed[7]
	var msg map[string]any
	if len(owed) != 1 || json.Unmarshal(owed[0].Msg, &msg) != nil || msg["t"] != "home_restored" || msg["end"] != w.End {
		t.Fatalf("the owner's home_restored: %s", owed)
	}
}

// A write the site does not answer waits (kept across a restart) and goes again; the street hears once it is written.
func TestHomeRestorationWriteWaitsForTheSite(t *testing.T) {
	led := newFakeProjectLedger()
	led.items[9] = map[string]int64{"plain_crystal": 2, "krazy_salts": 3}
	r := newHomeProjRig(t, "", led, time.Unix(1_700_000_000, 0))
	bo := r.player(9, "Bo", "HOME_7")
	drain(bo)
	r.do(bo, map[string]any{"t": "project_home", "token": restoreToken(9, 7, homeJob, "proto_metal_rock", "street", 1, r.now)})
	r.do(bo, map[string]any{"t": "project_give", "job": homeJob, "req": "r1682", "n": 2})
	r.settle()
	r.now = r.now.Add(time.Second)
	r.do(bo, map[string]any{"t": "project_give", "job": homeJob, "req": "r1684", "n": 3})
	r.settle()
	for i := 0; i < 19; i++ {
		r.now = r.now.Add(1500 * time.Millisecond)
		r.do(bo, map[string]any{"t": "project_work", "job": homeJob, "req": "r1683"})
	}
	r.settle()
	led.mu.Lock()
	led.silent = true
	led.mu.Unlock()
	r.now = r.now.Add(1500 * time.Millisecond)
	r.do(bo, map[string]any{"t": "project_work", "job": homeJob, "req": "r1683"})
	r.settle()
	if r.m.st.HomeWrites[homeJob] == nil {
		t.Fatalf("the unanswered write was not kept: %v", r.m.st.HomeWrites)
	}
	if ref := kinds(drain(bo), "home_refresh"); len(ref) != 0 {
		t.Fatalf("told before the site wrote it: %v", ref)
	}
	led.mu.Lock()
	led.silent = false
	led.mu.Unlock()
	r.m.askHomeWrites()
	r.settle()
	if len(r.m.st.HomeWrites) != 0 || len(led.homes) != 1 {
		t.Fatalf("asked again: waiting %v, written %v", r.m.st.HomeWrites, led.homes)
	}
	if ref := kinds(drain(bo), "home_refresh"); len(ref) != 1 {
		t.Fatalf("not told once written: %v", ref)
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

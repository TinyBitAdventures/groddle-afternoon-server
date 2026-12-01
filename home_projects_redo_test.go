package main

// Report 883: a visitor finished a restoration on another player's home street while the
// owner was away. Once the finished job was forgotten (two hours on), the site still read the
// owner's stored save (the item still worn out) and signed the same job's token, so a fresh,
// empty restoration opened: anyone could restore it again for the rewards and the badge.

import (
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

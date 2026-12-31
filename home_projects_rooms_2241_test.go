package main

import (
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type fakeHomeWriteLedger struct {
	*fakeProjectLedger
	mu      sync.Mutex
	written []homeWrite
}

func (l *fakeHomeWriteLedger) homeWritten(w homeWrite) bool {
	l.mu.Lock()
	l.written = append(l.written, w)
	l.mu.Unlock()
	return true
}

func (l *fakeHomeWriteLedger) writes() []homeWrite {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]homeWrite(nil), l.written...)
}

// #2241: worn-down cultivations (proto_patch, proto_dirt_pile, proto_metal_rock, etc.) in
// apartments (Bog cellar & balcony), treehouses, estates (model homes), and extra Quarter lots
// open as shared restorations offered ONLY on that exact room's street, notify visitors there on
// completion, and survive restarts.
func TestRoomRestorationsAcrossAllHomeTypes2241(t *testing.T) {
	cases := []struct {
		name   string
		job    string
		yard   string
		street string
		proto  string
	}{
		{name: "bog_cellar_room0", job: "c7-5-1", yard: "bog_cellar", street: "APT_7", proto: "proto_patch"},
		{name: "balcony_room0", job: "p7-5-1", yard: "balcony", street: "APT_7", proto: "proto_patch"},
		{name: "bog_cellar_room2", job: "c7-5-1-2", yard: "bog_cellar:2", street: "APT_7_2", proto: "proto_dirt_pile"},
		{name: "balcony_room1", job: "p7-5-1-1", yard: "balcony:1", street: "APT_7_1", proto: "proto_patch"},
		{name: "treehouse_room0", job: "t7-5-1", yard: "tree", street: "TREE_7", proto: "proto_patch"},
		{name: "treehouse_room1", job: "t7-5-1-1", yard: "tree:1", street: "TREE_7_1", proto: "proto_metal_rock"},
		{name: "model_room1", job: "m7-5-1-1", yard: "model:1", street: "MODEL_7_1", proto: "proto_patch"},
		{name: "lot_room1", job: "l7-5-1-1", yard: "lot:1", street: "LOT_7_1", proto: "proto_patch"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			led := &fakeHomeWriteLedger{fakeProjectLedger: newFakeProjectLedger()}
			r := newHomeProjRig(t, "", led.fakeProjectLedger, time.Unix(1_700_000_000, 0))
			r.m.ledger = led
			in := r.player(9, "Nen", tc.street)
			out := r.player(11, "Cy", "HOME_7")
			drain(in)
			drain(out)

			r.do(in, map[string]any{"t": "project_home", "token": restoreToken(9, 7, tc.job, tc.proto, tc.yard, 1.05, r.now)})
			j := r.m.st.Homes[tc.job]
			if j == nil || j.Kind != "restore" || j.Owner != 7 || j.Yard != tc.yard || j.Street != tc.street {
				t.Fatalf("opened job %s: %+v", tc.job, j)
			}
			if len(j.Offer) != 1 || j.Offer[0] != tc.street {
				t.Fatalf("offer %v, want [%s]", j.Offer, tc.street)
			}
			drain(in)

			// project_sync in that room offers the job; project_sync on HOME_7 does not.
			r.do(in, map[string]any{"t": "project_sync"})
			if st := kinds(drain(in), "project_street"); len(st) != 1 || st[0]["jobs"].(map[string]any)[tc.job] == nil {
				t.Fatalf("sync on %s did not include %s: %v", tc.street, tc.job, st)
			}
			r.do(out, map[string]any{"t": "project_sync"})
			if st := kinds(drain(out), "project_street"); len(st) != 1 || st[0]["jobs"].(map[string]any)[tc.job] != nil {
				t.Fatalf("sync on HOME_7 leaked %s: %v", tc.job, st)
			}

			// Someone standing outside that room cannot contribute work.
			cls, ok := r.m.t.class(*j, 0)
			if !ok {
				t.Fatalf("no phase class for %s", tc.proto)
			}
			var workReq string
			for _, q := range cls.Reqs {
				if q.Type == "work" {
					workReq = q.ID
					break
				}
			}
			if workReq == "" {
				t.Fatalf("no work req for %s", tc.proto)
			}
			r.do(out, map[string]any{"t": "project_work", "job": tc.job, "req": workReq})
			if e := kinds(drain(out), "error"); len(e) != 1 || e[0]["message"] != projectTextNotHere {
				t.Fatalf("outside work: %v", e)
			}
		})
	}
}

func TestRoomRestorationRejectsInvalidWireAndYardCombos2241(t *testing.T) {
	r := newHomeProjRig(t, "", newFakeProjectLedger(), time.Unix(1_700_000_000, 0))
	bo := r.player(9, "Bo", "APT_7")
	drain(bo)

	bad := []struct {
		job  string
		yard string
	}{
		{"m7-5-1", "model"},           // model has no room 0
		{"l7-5-1", "lot"},             // lot has no room 0
		{"h7-5-1-1", "street"},        // street has no room 1
		{"y7-5-1-1", "back"},          // back yard has no room 1
		{"c7-5-1", "balcony"},         // prefix c is bog_cellar, not balcony
		{"p7-5-1", "bog_cellar"},      // prefix p is balcony, not bog_cellar
		{"c7-5-1", "bog_cellar:1"},    // room mismatch
		{"c7-5-1-1", "bog_cellar"},    // room mismatch
		{"c7-5-1-0", "bog_cellar"},    // leading-zero/zero room rejected
		{"t7-5-1", "street"},          // wrong yard
		{"m7-5-1-1", "model:2"},       // wrong room
		{"l7-5-1-1", "back"},          // wrong yard
		{"x7-5-1", "bog_cellar"},      // unknown prefix
		{"t7-3", "tree"},              // tower floor id is not a restoration
	}
	for _, b := range bad {
		r.do(bo, map[string]any{"t": "project_home", "token": restoreToken(9, 7, b.job, "proto_patch", b.yard, 1, r.now)})
		if r.m.st.Homes[b.job] != nil {
			t.Fatalf("bad combo %+v created a job", b)
		}
		drain(bo)
	}
}

func TestBogApartmentPatchRestoreCompletesWritesAndRefreshesRoom2241(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	led := &fakeHomeWriteLedger{fakeProjectLedger: newFakeProjectLedger()}
	led.items[9] = map[string]int64{}
	r := newHomeProjRig(t, path, led.fakeProjectLedger, time.Unix(1_700_000_000, 0))
	r.m.ledger = led
	owner := r.player(7, "Yen", "HOME_7")
	nen := r.player(9, "Nen", "APT_7")
	bystander := r.player(10, "Bo", "APT_7")
	drain(owner)
	drain(nen)
	drain(bystander)

	const jobID = "c7-5-1"
	r.do(nen, map[string]any{"t": "project_home", "token": restoreToken(9, 7, jobID, "proto_patch", "bog_cellar", 1, r.now)})
	j := r.m.st.Homes[jobID]
	if j == nil {
		t.Fatalf("job %s not created", jobID)
	}
	cls, ok := r.m.t.class(*j, 0)
	if !ok {
		t.Fatal("missing proto_patch phase class")
	}
	for _, q := range cls.Reqs {
		if q.Type == "item" {
			led.items[9][q.C] += q.Need
		}
	}
	// Verify restart persistence before finishing.
	r2 := newHomeProjRig(t, path, led.fakeProjectLedger, r.now)
	if r2.m.st.Homes[jobID] == nil || r2.m.st.Homes[jobID].Yard != "bog_cellar" || r2.m.st.Homes[jobID].Street != "APT_7" {
		t.Fatalf("job lost across restart: %+v", r2.m.st.Homes[jobID])
	}

	// Finish the proto_patch restoration inside APT_7.
	for _, q := range cls.Reqs {
		switch q.Type {
		case "item":
			r.now = r.now.Add(time.Second)
			r.do(nen, map[string]any{"t": "project_give", "job": jobID, "req": q.ID, "n": q.Need})
			r.settle()
		case "currants":
			led.currants[9] += q.Need
			r.now = r.now.Add(time.Second)
			r.do(nen, map[string]any{"t": "project_give", "job": jobID, "req": q.ID, "currants": q.Need})
			r.settle()
		case "work":
			for i := int64(0); i < q.Need; i++ {
				r.now = r.now.Add(1500 * time.Millisecond)
				r.do(nen, map[string]any{"t": "project_work", "job": jobID, "req": q.ID})
			}
			r.settle()
		}
	}
	r.settle()

	if row := r.m.st.Jobs[jobID]; row == nil || row.Done == 0 {
		t.Fatalf("proto_patch restoration not finished: %+v", row)
	}
	// Owner receives home_restored with yard "bog_cellar".
	restored := kinds(drain(owner), "home_restored")
	if len(restored) != 1 || restored[0]["job"] != jobID || restored[0]["yard"] != "bog_cellar" || restored[0]["proto"] != "proto_patch" {
		t.Fatalf("home_restored: %v", restored)
	}
	// Site writeback was called with yard "bog_cellar".
	written := led.writes()
	if len(written) != 1 || written[0].Job != jobID || written[0].Yard != "bog_cellar" || written[0].Owner != 7 {
		t.Fatalf("site writeback: %+v", written)
	}
	// Visitor standing in APT_7 receives home_refresh "home" immediately.
	refreshes := kinds(drain(bystander), "home_refresh")
	if len(refreshes) != 1 || refreshes[0]["what"] != "home" || refreshes[0]["job"] != jobID {
		t.Fatalf("APT_7 visitor did not receive home_refresh: %v", refreshes)
	}
	// Contributor Nen receives philanthropic reward.
	rw := kinds(drain(nen), "project_reward")
	if len(rw) != 1 || rw[0]["philanthropic"] != true || rw[0]["yard"] != "bog_cellar" {
		t.Fatalf("Nen's reward: %v", rw)
	}
}

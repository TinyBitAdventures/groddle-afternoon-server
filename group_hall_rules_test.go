package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// hallClaimed: Ada (1) claims hall 694 for group 12 with 200 currants; Bea (2, in no group) stands at the board too.
func hallClaimed(t *testing.T, path string) (*projRig, *fakeHallSite, *Client, *Client) {
	t.Helper()
	r, site := newHallRig(t, path, time.Unix(1_700_000_000, 0))
	a := r.player(1, "Ada", hallBoard)
	b := r.player(2, "Bea", hallBoard)
	r.led.currants[1] = 200
	r.do(a, map[string]any{"t": "project_claim", "job": hallJob, "group": hallGroup1})
	r.settle()
	drain(a)
	drain(b)
	if r.m.st.Jobs[hallJob] == nil || r.m.st.Jobs[hallJob].Hall == nil {
		t.Fatal("claimed")
	}
	return r, site, a, b
}

// giveBucket puts in a bucket's first group of items (who gives each in turn), so its work opens.
func (r *projRig) giveBucket(bucket string, who ...*Client) {
	r.t.Helper()
	job := r.m.t.Jobs[hallJob]
	cls, _ := r.m.t.class(job, r.m.st.Jobs[hallJob].Phase)
	i := 0
	for _, q := range cls.Reqs {
		if q.B != bucket || q.G != 1 || q.Type != "item" {
			continue
		}
		cl := who[i%len(who)]
		i++
		if r.led.items[cl.ID()] == nil {
			r.led.items[cl.ID()] = map[string]int64{}
		}
		r.led.items[cl.ID()][q.C] += q.Need
		r.now = r.now.Add(time.Second)
		r.do(cl, map[string]any{"t": "project_give", "job": hallJob, "req": q.ID, "n": q.Need})
		r.settle()
	}
}

// Austin 2026-12-08: when phase 1 runs out, everything comes back by mail: items, currants, hires and the claim.
func TestHallClaimRunsOutMailsEveryoneTheirThingsOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	r, site, a, b := hallClaimed(t, path)
	r.giveBucket("1", a, b) // hard_bubble and plank from Ada, earth from Bea
	q := reqOf(r, "r1025")
	r.led.currants[2] = 500
	r.now = r.now.Add(time.Second)
	r.do(b, map[string]any{"t": "project_hire", "job": hallJob, "req": "r1025", "max": q.Need * q.Cost})
	r.settle()
	drain(a)
	drain(b)
	claim := r.m.st.Jobs[hallJob].Hall.Claim
	// The site is away when the clock runs out: the refund is kept in the state file and asked again.
	site.silent = true
	r.now = r.now.Add(181 * time.Minute)
	r.m.expireHalls()
	r.settle()
	if r.m.st.Jobs[hallJob] != nil || r.m.st.Halls["expire:"+claim] == nil {
		t.Fatalf("reset, the refund kept: %v", r.m.st.Halls)
	}
	ea := kinds(drain(a), "project_expired")
	eb := kinds(drain(b), "project_expired")
	if len(ea) != 1 || !strings.Contains(ea[0]["text"].(string), "the claim's currants") || len(eb) != 1 || !strings.Contains(eb[0]["text"].(string), "back to you by mail") {
		t.Fatalf("both told: %v %v", ea, eb)
	}
	// A restart (the crash) before the site answered: the same refund is asked again, and mailed once.
	r2, _ := newHallRig(t, path, r.now.Add(time.Minute))
	r2.hub.mu.Lock()
	r2.m.halls = site
	r2.hub.mu.Unlock()
	site.silent = false
	r2.player(1, "Ada", hallBoard)
	r2.settle()
	r2.player(2, "Bea", hallBoard) // a second connect asks nothing new
	r2.settle()
	back := site.mailed["expire:"+claim]
	if len(back) != 2 || r2.m.st.Halls["expire:"+claim] != nil {
		t.Fatalf("mailed: %+v (waiting %v)", back, r2.m.st.Halls)
	}
	ada, bea := back[0], back[1]
	if ada.User != 1 || ada.Currants != 200 || ada.Items["hard_bubble"] != 2 || ada.Items["plank"] != 4 || ada.Items["earth"] != 0 {
		t.Fatalf("Ada gets the claim's 200 and her items: %+v", ada)
	}
	if bea.User != 2 || bea.Currants != q.Need*q.Cost || bea.Items["earth"] != 3 {
		t.Fatalf("Bea, an outsider, gets her earth and her hire: %+v", bea)
	}
	n := 0
	for _, c := range site.calls {
		if c == "expire:"+claim {
			n++
		}
	}
	if n != 2 { // once unanswered, once answered; the site's id keeps it to one set of letters
		t.Fatalf("asked %d times: %v", n, site.calls)
	}
}

// A give the ledger takes after the claim ran out goes back on its own.
func TestHallGiveCountedAfterTheClaimRanOutGoesBack(t *testing.T) {
	r, site, a, b := hallClaimed(t, "")
	job := r.m.t.Jobs[hallJob]
	cls, _ := r.m.t.class(job, 0)
	r.led.items[2] = map[string]int64{cls.Reqs[0].C: 5}
	r.led.silent = true
	r.now = r.now.Add(time.Second)
	r.do(b, map[string]any{"t": "project_give", "job": hallJob, "req": cls.Reqs[0].ID, "n": 2})
	r.settle()
	var give *projGive
	for _, g := range r.m.st.Gives {
		give = g
	}
	r.now = r.now.Add(181 * time.Minute)
	r.m.expireHalls()
	r.settle()
	drain(a)
	drain(b)
	// The ledger answers now: the items left Bea's pack, so they come back by mail.
	r.led.silent = false
	r.m.askGive(give)
	r.settle()
	msgs := drain(b)
	if len(kinds(msgs, "project_given")) != 1 || len(kinds(msgs, "project_expired")) != 1 || r.m.st.Jobs[hallJob] != nil {
		t.Fatalf("told and no row: %v %+v", msgs, r.m.st.Jobs[hallJob])
	}
	back := site.mailed["back:"+give.ID]
	if len(back) != 1 || back[0].User != 2 || back[0].Items[cls.Reqs[0].C] != 2 {
		t.Fatalf("Bea's two back by mail: %+v", back)
	}
}

// orphan is the site's hall_orphan call, signed and checked as the real one.
func orphanCall(t *testing.T, r *projRig, claim string, at time.Time) map[string]any {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"job": hallJob, "claim": claim, "at": at.Unix()})
	code, ans := hallOrphanService(r.hub, body)
	b, _ := json.Marshal(ans)
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	if code != 200 {
		t.Fatalf("hall_orphan: %d %v", code, out)
	}
	return out
}

// Austin 2026-12-08: a hall whose group has no members says so for 7 days, then its lot is free.
func TestHallWithNoMembersIsFreedAfterSevenDays(t *testing.T) {
	r, site, a, b := hallClaimed(t, "")
	r.fill(a, hallJob)
	r.now = r.now.Add(301 * time.Second)
	r.fill(a, hallJob)
	r.settle()
	row := r.m.st.Jobs[hallJob]
	if !row.Hall.Owned {
		t.Fatal("built")
	}
	claim := row.Hall.Claim
	drain(a)
	b = r.player(2, "Bea", hallBoard) // the fill's frames overflowed Bea's queue: she comes back
	drain(b)
	// The last member (Ada) leaves on the site: it tells this server.
	left := r.now
	site.orphans[claim] = left.Unix()
	if out := orphanCall(t, r, claim, left); out["orphan"] != true {
		t.Fatalf("orphaned: %v", out)
	}
	if out := orphanCall(t, r, claim, left.Add(time.Hour)); out["orphan"] != true || row.Hall.Orphan != left.Unix()*1000 {
		t.Fatalf("once: %v %d", out, row.Hall.Orphan)
	}
	hall := lastRow(t, drain(b), hallJob)["hall"].(map[string]any)
	if int64(num(hall["orphan"])) != left.Unix()*1000 || int64(num(hall["frees"])) != left.Unix()*1000+hallOrphanGrace.Milliseconds() || hall["owned"] != true {
		t.Fatalf("the lot says so: %v", hall)
	}
	armed := false
	for _, tm := range r.timers {
		armed = armed || (tm.d > hallOrphanGrace-time.Second && tm.d <= hallOrphanGrace)
	}
	if !armed {
		t.Fatal("the 7 days' timer")
	}
	// Nobody goes in, not even a member of a group that gets the same id later; nothing is given to it.
	if ok, _, why := r.m.hallGate(a, "G"+r.m.t.Jobs[hallJob].Street[1:]); ok || why != hallTextNoMembers {
		t.Fatalf("kept out: %v %q", ok, why)
	}
	if id, _ := r.m.hallOfGroup(hallGroup1); id != "" {
		t.Fatalf("no group has it: %q", id)
	}
	// Six days on: still there. Seven: released, the last member mailed its things (the site), the lot free.
	r.now = left.Add(6 * 24 * time.Hour)
	r.m.releaseHalls()
	r.settle()
	if r.m.st.Jobs[hallJob] == nil {
		t.Fatal("not yet")
	}
	r.now = left.Add(7*24*time.Hour + time.Second)
	r.m.releaseHalls()
	r.settle()
	if _, ok := site.mailed["release:"+claim]; !ok || r.m.st.Jobs[hallJob] != nil {
		t.Fatalf("released: %v %+v", site.calls, r.m.st.Jobs[hallJob])
	}
	if hall := lastRow(t, drain(b), hallJob)["hall"].(map[string]any); hall["claimed"] != false {
		t.Fatalf("free again: %v", hall)
	}
	// A new group claims the lot.
	site.members[13] = map[int64]bool{2: true}
	site.names[13] = "Bea Crew"
	r.led.currants[2] = 200
	r.now = r.now.Add(time.Second)
	r.do(b, map[string]any{"t": "project_claim", "job": hallJob, "group": 13})
	r.settle()
	if h := r.m.st.Jobs[hallJob].Hall; h == nil || h.Group.ID != 13 || h.Orphan != 0 {
		t.Fatalf("claimed anew: %+v", h)
	}
}

// An unfinished hall whose group ended is released as an expiry (everything back), and a start catches a lost call.
func TestHallUnfinishedWithNoMembersGoesBackAndAStartAsks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	r, site, a, b := hallClaimed(t, path)
	r.fill(a, hallJob)
	r.now = r.now.Add(301 * time.Second)
	r.giveBucket("1", b) // Bea gives in phase 2
	claim := r.m.st.Jobs[hallJob].Hall.Claim
	// The group ends while this server is away (its call lost); the next start asks the site.
	left := r.now
	site.orphans[claim] = left.Unix()
	r2, _ := newHallRig(t, path, left.Add(time.Minute))
	r2.hub.mu.Lock()
	r2.m.halls = site
	r2.m.checkHalls()
	r2.hub.mu.Unlock()
	r2.settle()
	if h := r2.m.st.Jobs[hallJob].Hall; h.Orphan != left.Unix()*1000 {
		t.Fatalf("the start learnt it: %+v", h)
	}
	b2 := r2.player(2, "Bea", hallBoard)
	cls, _ := r2.m.t.class(r2.m.t.Jobs[hallJob], 1)
	r2.led = site.led
	r2.m.ledger = site.led
	r2.led.items[2] = map[string]int64{cls.Reqs[3].C: 1}
	r2.now = r2.now.Add(time.Second)
	r2.do(b2, map[string]any{"t": "project_give", "job": hallJob, "req": cls.Reqs[0].ID, "n": 1})
	if got := errorsOf(drain(b2)); len(got) != 1 || got[0] != hallTextNoMembers {
		t.Fatalf("takes nothing more: %v", got)
	}
	r2.now = left.Add(7*24*time.Hour + time.Second)
	r2.m.releaseHalls()
	r2.settle()
	back := site.mailed["expire:"+claim]
	if r2.m.st.Jobs[hallJob] != nil || len(back) != 1 || back[0].User != 2 || len(back[0].Items) == 0 {
		t.Fatalf("phase 2's gifts back to Bea: %+v", back)
	}
	if got := kinds(drain(b2), "project_expired"); len(got) != 1 || !strings.Contains(got[0]["text"].(string), "no members for 7 days") {
		t.Fatalf("Bea told: %v", got)
	}
}

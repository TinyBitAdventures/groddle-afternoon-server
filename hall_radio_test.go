package main

import (
	"path/filepath"
	"testing"
	"time"
)

// The Hall Radio (I948, hall_radio.go): one radio for everyone in a Hall Room.

const hsOfficer = int64(4)

// leadsFor makes hsOfficer an officer of the rig's group.
func (r *hallSocialRig) leadsFor(t *testing.T) {
	t.Helper()
	r.lists[hsOfficer] = map[int64]bool{hsGroup: true}
	r.hub.mu.Lock()
	r.hub.provided["channels.leadsGroup"] = func(id, group int64) bool { return id == hsOfficer && group == hsGroup }
	r.hub.mu.Unlock()
}

// inRoom connects somebody into the Hall Room and answers the radio they were told of.
func (r *hallSocialRig) inRoom(id int64, name string) (*Client, map[string]any) {
	cl := r.hub.Connect(Claims{Sub: id, Name: name})
	r.do(cl, map[string]any{"t": "join", "street": hsRoom})
	return cl, radioTold(drain(cl))
}

func radioTold(msgs []map[string]any) map[string]any {
	got := kinds(msgs, "hall_radio")
	if len(got) == 0 {
		return nil
	}
	return got[len(got)-1]["radio"].(map[string]any)
}

func radioWhy(msgs []map[string]any) string {
	got := kinds(msgs, "hall_radio_refused")
	if len(got) != 1 {
		return ""
	}
	return got[0]["why"].(string)
}

func TestHallRadioPlaysForEveryoneInTheRoom(t *testing.T) {
	hallFeaturesFor(t)
	r := newHallSocialRig(t)
	r.leadsFor(t)
	ada, first := r.inRoom(hsMember, "Ada")
	if first == nil || first["on"] != false || first["pick"] != "" {
		t.Fatalf("a new hall's radio: %v", first)
	}
	olga, _ := r.inRoom(hsOfficer, "Olga")
	drain(ada)
	r.do(ada, map[string]any{"t": "hall_radio", "on": true})
	if why := radioWhy(drain(ada)); why != "pick" {
		t.Fatalf("on with no choice yet: %q", why)
	}
	for _, bad := range []string{"blocks", "where", "street", "https://x.example/a.mp3", "region:x"} {
		r.do(ada, map[string]any{"t": "hall_radio", "on": true, "pick": bad})
		if why := radioWhy(drain(ada)); why != "pick" {
			t.Fatalf("%s: %q", bad, why)
		}
	}
	start := r.now
	r.do(ada, map[string]any{"t": "hall_radio", "on": true, "pick": "region:56"})
	for _, cl := range []*Client{ada, olga} {
		got := radioTold(drain(cl))
		if got == nil || got["on"] != true || got["pick"] != "region:56" || got["by"] != "Ada" || int64(got["at"].(float64)) != start.UnixMilli() {
			t.Fatalf("%s was told %v", cl.Name(), got)
		}
	}

	// The wait is the player's own, and coming back in does not end it.
	r.now = r.now.Add(4 * time.Second)
	r.do(ada, map[string]any{"t": "hall_radio", "on": false})
	got := kinds(drain(ada), "hall_radio_refused")
	if len(got) != 1 || got[0]["why"] != "slow" || got[0]["wait_ms"].(float64) != 6000 {
		t.Fatalf("too soon: %v", got)
	}
	ada, told := r.inRoom(hsMember, "Ada")
	if told["on"] != true || int64(told["at"].(float64)) != start.UnixMilli() || int64(told["now"].(float64)) != r.now.UnixMilli() {
		t.Fatalf("whoever comes in hears it from where it is: %v", told)
	}
	drain(olga)
	r.do(ada, map[string]any{"t": "hall_radio", "on": false})
	if why := radioWhy(drain(ada)); why != "slow" {
		t.Fatalf("after coming back in: %q", why)
	}
	r.now = r.now.Add(6 * time.Second)
	r.do(ada, map[string]any{"t": "hall_radio", "on": false})
	if got := radioTold(drain(olga)); got == nil || got["on"] != false || got["pick"] != "region:56" {
		t.Fatalf("stopped, its choice kept: %v", got)
	}
	// Stopping what is stopped changes nothing and starts no wait.
	r.now = r.now.Add(11 * time.Second)
	r.do(ada, map[string]any{"t": "hall_radio", "on": false})
	drain(ada)
	r.do(ada, map[string]any{"t": "hall_radio", "on": true})
	if got := radioTold(drain(olga)); got == nil || got["on"] != true || int64(got["at"].(float64)) != r.now.UnixMilli() {
		t.Fatalf("on again, from the top: %v", got)
	}
}

func TestHallRadioLockIsTheOfficers(t *testing.T) {
	hallFeaturesFor(t)
	r := newHallSocialRig(t)
	r.leadsFor(t)
	ada, _ := r.inRoom(hsMember, "Ada")
	olga, _ := r.inRoom(hsOfficer, "Olga")
	r.do(ada, map[string]any{"t": "hall_radio", "on": true, "pick": "region:56"})
	r.now = r.now.Add(time.Minute)
	drain(ada)
	drain(olga)
	r.do(ada, map[string]any{"t": "hall_radio_lock", "locked": true})
	if why := radioWhy(drain(ada)); why != "lock" || len(kinds(drain(olga), "hall_radio")) != 0 {
		t.Fatalf("a member locked it: %q", why)
	}
	r.do(olga, map[string]any{"t": "hall_radio_lock", "locked": true})
	if got := radioTold(drain(ada)); got == nil || got["locked"] != true || got["locked_by"] != "Olga" || got["on"] != true {
		t.Fatalf("locked: %v", got)
	}
	r.do(ada, map[string]any{"t": "hall_radio", "on": false})
	if why := radioWhy(drain(ada)); why != "locked" {
		t.Fatalf("changed while locked: %q", why)
	}
	r.do(olga, map[string]any{"t": "hall_radio", "on": true, "pick": "track:Example"})
	r.do(olga, map[string]any{"t": "hall_radio", "on": false})
	if got := radioTold(drain(ada)); got == nil || got["on"] != false || got["pick"] != "track:Example" {
		t.Fatalf("an officer changes it while it is locked: %v", got)
	}
	r.do(olga, map[string]any{"t": "hall_radio_lock", "locked": false})
	if got := radioTold(drain(ada)); got == nil || got["locked"] != false || got["locked_by"] != "" {
		t.Fatalf("unlocked: %v", got)
	}
}

func TestHallRadioIsForWhoeverMayBeInTheRoom(t *testing.T) {
	hallFeaturesFor(t)
	r := newHallSocialRig(t)
	r.leadsFor(t)
	olga, _ := r.inRoom(hsOfficer, "Olga")
	bo := r.at(hsOther, "Bo", hsLot)
	r.do(bo, map[string]any{"t": "hall_radio", "on": true, "pick": "region:56"})
	if why := radioWhy(drain(bo)); why != "room" {
		t.Fatalf("from the street: %q", why)
	}
	r.do(olga, map[string]any{"t": "join", "street": hsHall})
	drain(olga)
	r.do(olga, map[string]any{"t": "hall_radio_lock", "locked": true})
	if why := radioWhy(drain(olga)); why != "room" {
		t.Fatalf("an officer from elsewhere: %q", why)
	}
	// An open house: a visitor may choose too, and may not lock.
	r.service(hallOpenService, map[string]any{"group": hsGroup, "job": hsJob, "name": "Ada Pals", "until": r.now.Add(time.Hour).UnixMilli(), "by": "Olga"})
	r.do(bo, map[string]any{"t": "join", "street": hsRoom})
	drain(bo)
	r.do(bo, map[string]any{"t": "hall_radio", "on": true, "pick": "region:56"})
	if got := radioTold(drain(bo)); got == nil || got["on"] != true || got["by"] != "Bo" {
		t.Fatalf("a visitor's choice: %v", got)
	}
	r.do(bo, map[string]any{"t": "hall_radio_lock", "locked": true})
	if why := radioWhy(drain(bo)); why != "lock" {
		t.Fatalf("a visitor locked it: %q", why)
	}
}

func TestHallRadioKeepsItsChoiceThroughARestart(t *testing.T) {
	hallFeaturesFor(t)
	path := filepath.Join(t.TempDir(), "halls.json")
	r := newHallSocialRigAt(t, path, time.Time{})
	r.leadsFor(t)
	olga, _ := r.inRoom(hsOfficer, "Olga")
	r.do(olga, map[string]any{"t": "hall_radio", "on": true, "pick": "region:56"})
	r.do(olga, map[string]any{"t": "hall_radio_lock", "locked": true})
	r.hub.Shutdown()

	r2 := newHallSocialRigAt(t, path, r.now.Add(time.Hour))
	_, got := r2.inRoom(hsMember, "Ada")
	if got == nil || got["on"] != true || got["pick"] != "region:56" || got["locked"] != true || got["locked_by"] != "Olga" || int64(got["at"].(float64)) != r.now.UnixMilli() {
		t.Fatalf("after the restart: %v", got)
	}
	// Another group's hall there: a fresh radio.
	r2.hub.mu.Lock()
	r2.p.st.Jobs[hsJob].Hall.Group.ID = 99
	r2.hub.mu.Unlock()
	r2.lists[hsOther] = map[int64]bool{99: true}
	if _, got := r2.inRoom(hsOther, "Bo"); got == nil || got["on"] != false || got["pick"] != "" || got["locked"] != false {
		t.Fatalf("another group's radio: %v", got)
	}
}

// Who the group's officers are is the site's signed word; a list from before it has none.
func TestChannelsLeadsGroup(t *testing.T) {
	r := newChanRig(t)
	cl := r.connect(hsOfficer, "Olga")
	leads := func(group int64) bool {
		r.hub.mu.Lock()
		defer r.hub.mu.Unlock()
		return r.m.leadsGroup(hsOfficer, group)
	}
	claims := map[string]any{"k": "groups", "sub": hsOfficer, "g": chanIDs(12, 30), "o": chanIDs(12, 77), "c": "global", "s": "", "iat": r.now.Unix(), "exp": r.now.Add(time.Hour).Unix()}
	r.send(cl, map[string]any{"t": "groups_watch", "token": chanSign(chanTestSecret, claims)})
	if !leads(12) || leads(30) || leads(77) {
		t.Fatalf("leads 12 %v, 30 %v, 77 (not in it) %v", leads(12), leads(30), leads(77))
	}
	r.now = r.now.Add(time.Minute)
	r.watch(cl, []int64{12, 30}, "global", "")
	if leads(12) {
		t.Fatal("a list without officers still has one")
	}
}

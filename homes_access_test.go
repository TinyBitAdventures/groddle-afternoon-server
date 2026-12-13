package main

import (
	"strconv"
	"testing"
	"time"
)

// Each place's own door setting (ours, Austin 2026-12-13): the house, the apartment and the treehouse are
// each open, knock (the default: every place before) or locked. The site keeps them (PlaceAccess.php) and
// puts the places not knock in the pass ("acc"); a change comes as the site's proof (home_access_tell).

// passWith is a pass whose "acc" names the owner's door settings.
func (r *homesRig) passWith(cl *Client, owner int64, key bool, acc map[string]string) {
	k := 0
	if key {
		k = 1
	}
	tok := signBuddy(homesTestSecret, map[string]any{"k": "home", "sub": cl.ID(), "o": owner, "name": "Ada", "key": k, "acc": acc, "iat": r.now.Unix(), "exp": r.now.Add(30 * time.Minute).Unix()})
	r.do(cl, map[string]any{"t": "home_pass", "token": tok})
	drain(cl)
}

// tellAccess sends the site's proof of owner's new setting for place from owner's socket.
func (r *homesRig) tellAccess(owner *Client, place, setting string) {
	r.n++
	tok := signBuddy(homesTestSecret, map[string]any{"k": "home_access", "sub": owner.ID(), "at": place, "v": setting, "iat": r.now.Unix(), "exp": r.now.Add(time.Minute).Unix(), "n": "a" + strconv.Itoa(r.n)})
	r.do(owner, map[string]any{"t": "home_access_tell", "token": tok})
}

// A pass from a site that sets nothing reads as knock everywhere: the house is as it always was.
func TestNoSettingIsKnockAsBefore(t *testing.T) {
	r := newHomesRig(t)
	if got := r.m.accessOf(7, placeHouse, nil); got != accessKnock {
		t.Fatalf("no pass, nothing told: %s", got)
	}
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.join(ada, home(7))
	drain(ada)
	r.passWith(bo, 7, false, nil)
	r.join(bo, house(7))
	if f := only(t, drain(bo), "error"); f["code"] != "home_locked" || f["message"] != "That house is locked." {
		t.Fatalf("no key, no knock: %v", f)
	}
	r.atDoor(bo, 7)
	drain(ada)
	r.do(bo, map[string]any{"t": "home_knock", "owner": 7})
	only(t, drain(bo), "home_knock_sent")
	only(t, drain(ada), "home_knocked")
}

// Open: anyone not blocked walks in, unasked, the owner told; the owner going offline leaves them in.
func TestAnOpenPlaceLetsVisitorsIn(t *testing.T) {
	r := newHomesRig(t)
	ada, bo, cy := r.connect(7, "Ada"), r.connect(9, "Bo"), r.connect(11, "Cy")
	r.join(ada, home(7))
	drain(ada)
	open := map[string]string{placeHouse: accessOpen}
	r.passWith(bo, 7, false, open)
	r.atDoor(bo, 7)
	drain(ada)
	r.do(bo, map[string]any{"t": "home_knock", "owner": 7})
	if f := only(t, drain(bo), "home_open"); f["why"] != "open" || f["at"] != placeHouse {
		t.Fatalf("an open door needs no knock: %v", f)
	}
	if got := buddyKinds(drain(ada)); got != "" {
		t.Fatalf("no knock reaches Ada: %s", got)
	}
	r.join(bo, house(7))
	if f := drain(bo); f[0]["t"] != "street" {
		t.Fatalf("in through the open door: %v", f)
	}
	if f := drain(ada); len(f) < 1 || f[len(f)-1]["t"] != "home_entered" || f[len(f)-1]["text"] != "Bo just entered your house." {
		t.Fatalf("Ada hears Bo come in: %v", f)
	}
	// Open is per place: the apartment stays as it was.
	r.join(bo, "APT_7")
	if f := only(t, drain(bo), "error"); f["message"] != "That apartment is locked." {
		t.Fatalf("the apartment's own line: %v", f)
	}
	r.join(bo, house(7))
	drain(bo)
	// Blocking beats every setting.
	r.ign.ign[[2]int64{7, 11}] = true
	r.passWith(cy, 7, false, open)
	r.join(cy, house(7))
	if f := only(t, drain(cy), "error"); f["code"] != "home_blocked" {
		t.Fatalf("blocked at an open door: %v", f)
	}
	r.hub.Disconnect(ada)
	if bo.Street() != house(7) {
		t.Fatalf("an open house stays open with its owner gone: %q", bo.Street())
	}
}

// Locked: key-holders only; a knock is refused with the place's own line; a let-in opens nothing.
func TestALockedPlaceTakesNoKnocks(t *testing.T) {
	r := newHomesRig(t)
	ada, bo, cy := r.connect(7, "Ada"), r.connect(9, "Bo"), r.connect(11, "Cy")
	r.join(ada, "APT_7")
	drain(ada)
	locked := map[string]string{placeApartment: accessLocked, placeTreehouse: accessLocked}
	r.passWith(bo, 7, false, locked)
	r.atAptDoor(bo, 7)
	r.do(bo, map[string]any{"t": "home_knock", "owner": 7})
	if f := only(t, drain(bo), "home_refused"); f["why"] != "locked" || f["text"] != "That apartment is locked." {
		t.Fatalf("a locked apartment: %v", f)
	}
	if got := buddyKinds(drain(ada)); got != "" {
		t.Fatalf("no knock reaches Ada: %s", got)
	}
	r.atTreeDoor(bo, 7)
	r.do(bo, map[string]any{"t": "home_knock", "owner": 7})
	if f := only(t, drain(bo), "home_refused"); f["text"] != "That treehouse is locked." {
		t.Fatalf("a locked treehouse: %v", f)
	}
	// The house's key still opens the (locked) treehouse; keys are as before.
	r.passWith(cy, 7, true, locked)
	r.join(cy, "TREE_7")
	if f := drain(cy); f[0]["t"] != "street" {
		t.Fatalf("a key opens a locked door: %v", f)
	}
	// A let-in from before the lock opens nothing.
	r.m.authed[7] = map[int64]map[string]bool{9: {placeApartment: true}}
	r.join(bo, "APT_7")
	if f := only(t, drain(bo), "error"); f["code"] != "home_locked" {
		t.Fatalf("let in before the lock: %v", f)
	}
}

// A change told by the owner: passes signed before it follow it, and whoever it no longer lets in walks out.
func TestAChangeIsToldAndWalksOutWhoItShuts(t *testing.T) {
	r := newHomesRig(t)
	ada, bo, cy, di := r.connect(7, "Ada"), r.connect(9, "Bo"), r.connect(11, "Cy"), r.connect(13, "Di")
	r.join(ada, home(7))
	drain(ada)
	// Bo and Di hold passes saying open, Cy a key.
	r.passWith(bo, 7, false, map[string]string{placeHouse: accessOpen})
	r.passWith(di, 7, false, map[string]string{placeHouse: accessOpen})
	r.passWith(cy, 7, true, nil)
	for _, cl := range []*Client{bo, cy} {
		r.join(cl, house(7))
	}
	drain(ada)
	drain(bo)
	drain(cy)
	// Knock: those inside stay (let in now); a newcomer with an old open pass must knock.
	r.now = r.now.Add(time.Second)
	r.tellAccess(ada, placeHouse, accessKnock)
	if f := only(t, drain(ada), "home_access_ok"); f["access"] != accessKnock {
		t.Fatalf("ok: %v", f)
	}
	if bo.Street() != house(7) {
		t.Fatal("going to knock walks nobody out")
	}
	r.join(di, house(7))
	if f := only(t, drain(di), "error"); f["code"] != "home_locked" {
		t.Fatalf("an old open pass after the change: %v", f)
	}
	// Locked: Bo (let in) walks out; Cy (a key) stays.
	r.tellAccess(ada, placeHouse, accessLocked)
	if f := only(t, drain(bo), "home_out"); f["why"] != "locked" || bo.Street() != "" {
		t.Fatalf("Bo walks out: %v", f)
	}
	if cy.Street() != house(7) {
		t.Fatal("a key-holder stays in a locked house")
	}
	r.atDoor(bo, 7)
	r.do(bo, map[string]any{"t": "home_knock", "owner": 7})
	if f := only(t, drain(bo), "home_refused"); f["why"] != "locked" || f["text"] != "That house is locked." {
		t.Fatalf("knocking at the locked house: %v", f)
	}
	// Open again: in at once.
	r.now = r.now.Add(time.Second)
	r.tellAccess(ada, placeHouse, accessOpen)
	r.join(bo, house(7))
	if f := drain(bo); f[0]["t"] != "street" {
		t.Fatalf("open again: %v", f)
	}
	// A fresh pass from the site after the change reads as the site says.
	r.now = r.now.Add(time.Second)
	r.passWith(di, 7, false, nil)
	if got := r.m.accessOf(7, placeHouse, r.m.pass(13, 7)); got != accessKnock {
		t.Fatalf("a pass signed after the change is the site's word: %s", got)
	}
}

// Only the owner's own proof, for a real place and setting, is taken.
func TestABadAccessTellIsRefused(t *testing.T) {
	r := newHomesRig(t)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	tok := signBuddy(homesTestSecret, map[string]any{"k": "home_access", "sub": 7, "at": placeHouse, "v": accessOpen, "iat": r.now.Unix(), "exp": r.now.Add(time.Minute).Unix(), "n": "x1"})
	r.do(bo, map[string]any{"t": "home_access_tell", "token": tok})
	if f := only(t, drain(bo), "error"); f["code"] != "homes" {
		t.Fatalf("someone else's proof: %v", f)
	}
	for _, bad := range []map[string]any{{"at": "hall", "v": accessOpen}, {"at": placeHouse, "v": "ajar"}} {
		tok := signBuddy(homesTestSecret, map[string]any{"k": "home_access", "sub": 7, "at": bad["at"], "v": bad["v"], "iat": r.now.Unix(), "exp": r.now.Add(time.Minute).Unix(), "n": "x2"})
		r.do(ada, map[string]any{"t": "home_access_tell", "token": tok})
		if f := only(t, drain(ada), "error"); f["code"] != "homes" {
			t.Fatalf("%v: %v", bad, f)
		}
	}
	if got := r.m.accessOf(7, placeHouse, nil); got != accessKnock {
		t.Fatalf("nothing changed: %s", got)
	}
}

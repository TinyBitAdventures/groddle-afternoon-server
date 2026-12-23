package main

import (
	"strconv"
	"testing"
	"time"
)

// Apartment keys (Austin 2026-11-30): a key per place, as Glitch kept a location's own keys
// (locations/inc_acl_keys.js acl_keys_player_has_key). The pass says "key" (the house's) and
// "aptKey" (the apartment's); a key proof names its place with "at".

func (r *homesRig) placePassToken(visitor, owner int64, name string, key, aptKey bool) string {
	b := func(v bool) int {
		if v {
			return 1
		}
		return 0
	}
	return signBuddy(homesTestSecret, map[string]any{"k": "home", "sub": visitor, "o": owner, "name": name, "key": b(key), "aptKey": b(aptKey), "iat": r.now.Unix(), "exp": r.now.Add(30 * time.Minute).Unix()})
}

func (r *homesRig) placePass(cl *Client, owner int64, name string, key, aptKey bool) map[string]any {
	r.do(cl, map[string]any{"t": "home_pass", "token": r.placePassToken(cl.ID(), owner, name, key, aptKey)})
	return only(r.t, drain(cl), "home_pass_ok")
}

func (r *homesRig) placeKeyProof(owner, holder int64, place string, on bool) string {
	r.n++
	o := 0
	if on {
		o = 1
	}
	return signBuddy(homesTestSecret, map[string]any{"k": "house_key", "sub": owner, "to": holder, "on": o, "at": place, "iat": r.now.Unix(), "exp": r.now.Add(time.Minute).Unix(), "n": "n" + strconv.Itoa(r.n)})
}

// An apartment key opens the apartment and not the house; a house key the house and not the apartment.
func TestAnApartmentKeyOpensTheApartmentNotTheHouse(t *testing.T) {
	r := newHomesRig(t)
	ada, bo, cy := r.connect(7, "Ada"), r.connect(9, "Bo"), r.connect(11, "Cy")
	r.join(ada, "APT_7")
	drain(ada)
	if ok := r.placePass(bo, 7, "Ada", false, true); ok["aptKey"] != true || ok["key"] != false {
		t.Fatalf("Bo's pass: %v", ok)
	}
	if ok := r.placePass(cy, 7, "Ada", true, false); ok["aptKey"] != false || ok["key"] != true {
		t.Fatalf("Cy's pass: %v", ok)
	}
	r.join(bo, house(7))
	if got := buddyKinds(drain(bo)); got != "error:home_locked" {
		t.Fatalf("an apartment key does not open the house: %s", got)
	}
	r.join(cy, "APT_7")
	if got := buddyKinds(drain(cy)); got != "error:home_locked" {
		t.Fatalf("a house key does not open the apartment: %s", got)
	}
	r.join(cy, house(7))
	if f := drain(cy); f[0]["t"] != "street" {
		t.Fatalf("a house key opens the house: %v", f)
	}
	drain(ada)
	// At the apartment's door an apartment key walks straight in: no knock reaches Ada.
	r.atAptDoor(bo, 7)
	r.do(bo, map[string]any{"t": "home_knock", "owner": 7})
	if f := only(t, drain(bo), "home_open"); f["why"] != "key" || f["at"] != placeApartment || f["inside"] != nil {
		t.Fatalf("Go inside with the apartment's key: %v", f)
	}
	r.join(bo, "APT_7")
	if f := drain(bo); f[0]["t"] != "street" {
		t.Fatalf("the apartment key opens the apartment: %v", f)
	}
	// inc_pols.js:463-473: the owner hears a key-holder come in.
	got := drain(ada)
	entered := kinds(got, "home_entered")
	if len(entered) != 1 || entered[0]["text"] != "Bo just entered your house." {
		t.Fatalf("Ada hears Bo come in with a key: %v", got)
	}
	// At the house's door an apartment key is no key: Bo knocks like anyone (Ada is not home).
	r.atDoor(bo, 7)
	r.now = r.now.Add(homeKnockEvery * 2)
	r.do(bo, map[string]any{"t": "home_knock", "owner": 7})
	if f := only(t, drain(bo), "home_refused"); f["why"] != "away" {
		t.Fatalf("the house's door with an apartment key: %v", f)
	}
	// The owner going offline leaves an apartment key-holder in the apartment (houses_logout keeps key-holders).
	r.join(bo, "APT_7")
	drain(bo)
	r.hub.Disconnect(ada)
	if got := buddyKinds(drain(bo)); got != "left" || bo.Street() != "APT_7" {
		t.Fatalf("Bo stays with his key: %s (%q)", got, bo.Street())
	}
}

// Taking an apartment key back works at once (whatever an older pass says) and walks its holder out of
// the apartment; taking back a house key leaves the apartment key alone.
func TestAnApartmentKeyTakenBackWalksItsHolderOut(t *testing.T) {
	r := newHomesRig(t)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.join(ada, home(7))
	drain(ada)
	old := r.placePassToken(9, 7, "Ada", true, true)
	r.do(bo, map[string]any{"t": "home_pass", "token": old})
	drain(bo)
	r.join(bo, "APT_7")
	drain(bo)
	drain(ada)
	// The house's key back: Bo stays in the apartment.
	r.now = r.now.Add(time.Minute)
	r.do(ada, map[string]any{"t": "home_key_tell", "token": r.placeKeyProof(7, 9, placeHouse, false)})
	if f := only(t, drain(bo), "home_key"); f["at"] != placeHouse || f["on"] != false || bo.Street() != "APT_7" {
		t.Fatalf("the house key back: %v (%q)", f, bo.Street())
	}
	// The apartment's key back: out at once.
	r.now = r.now.Add(homeTellEvery * 2)
	r.do(ada, map[string]any{"t": "home_key_tell", "token": r.placeKeyProof(7, 9, placeApartment, false)})
	got := drain(bo)
	if k := kinds(got, "home_key"); len(k) != 1 || k[0]["at"] != placeApartment || k[0]["on"] != false {
		t.Fatalf("told: %v", got)
	}
	if o := kinds(got, "home_out"); len(o) != 1 || o[0]["why"] != "revoked" || o[0]["at"] != placeApartment || bo.Street() != "" {
		t.Fatalf("walked out: %v (%q)", got, bo.Street())
	}
	// The old pass opens nothing now, in either place.
	r.now = r.now.Add(homePassEvery * 2)
	r.do(bo, map[string]any{"t": "home_pass", "token": old})
	if ok := only(t, drain(bo), "home_pass_ok"); ok["aptKey"] != false || ok["key"] != false {
		t.Fatalf("the old pass: %v", ok)
	}
	r.join(bo, "APT_7")
	if got := buddyKinds(drain(bo)); got != "error:home_locked" {
		t.Fatalf("the apartment stays shut: %s", got)
	}
	// Given again: a pass signed since opens it.
	r.now = r.now.Add(time.Minute)
	r.do(ada, map[string]any{"t": "home_key_tell", "token": r.placeKeyProof(7, 9, placeApartment, true)})
	if f := only(t, drain(bo), "home_key"); f["text"] != "Ada sent you a key to their apartment! (Keys can be found at your Magic Rock.)" {
		t.Fatalf("given again: %v", f)
	}
	r.now = r.now.Add(time.Second)
	if ok := r.placePass(bo, 7, "Ada", false, true); ok["aptKey"] != true {
		t.Fatalf("the new pass: %v", ok)
	}
}

// Giving the apartment up takes every key to it back (no backup: a new apartment starts with none) and
// walks everyone in it out.
func TestGivingUpTheApartmentClearsItsKeys(t *testing.T) {
	r := newHomesRig(t)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.join(ada, "APT_7")
	drain(ada)
	old := r.placePassToken(9, 7, "Ada", true, true)
	r.do(bo, map[string]any{"t": "home_pass", "token": old})
	drain(bo)
	r.join(bo, "APT_7")
	drain(bo)
	r.now = r.now.Add(time.Minute)
	gone := r.hub.ProvidedLocked("homes.apartmentGone").(func(int64, int, bool))
	gone(7, 0, true)
	got := drain(bo)
	if k := kinds(got, "home_key"); len(k) != 1 || k[0]["at"] != placeApartment || k[0]["on"] != false {
		t.Fatalf("Bo's keyring hears: %v", got)
	}
	if o := kinds(got, "home_out"); len(o) != 1 || o[0]["why"] != "gone" || bo.Street() != "" {
		t.Fatalf("Bo walks out: %v (%q)", got, bo.Street())
	}
	if ada.Street() != "APT_7" {
		t.Fatal("the owner stays where she is")
	}
	r.now = r.now.Add(homePassEvery * 2)
	r.do(bo, map[string]any{"t": "home_pass", "token": old})
	if ok := only(t, drain(bo), "home_pass_ok"); ok["aptKey"] != false || ok["key"] != true {
		t.Fatalf("the apartment key is gone, the house key stays: %v", ok)
	}
}

// inc_houses.js 452-457: a blocked visitor at a house or apartment hears "<Name> is blocking you."
func TestABlockedVisitorHearsWhoIsBlockingThem(t *testing.T) {
	r := newHomesRig(t)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.join(ada, home(7))
	drain(ada)
	r.placePass(bo, 7, "Ada", true, true)
	r.ign.ign[[2]int64{7, 9}] = true
	for _, street := range []string{house(7), "HOUSE_7_1", "APT_7"} {
		r.join(bo, street)
		got := drain(bo)
		if len(got) != 1 || got[0]["t"] != "error" || got[0]["code"] != "home_blocked" || got[0]["message"] != "Ada is blocking you." {
			t.Fatalf("%s: %v", street, got)
		}
	}
	r.atAptDoor(bo, 7)
	r.do(bo, map[string]any{"t": "home_knock", "owner": 7})
	if f := only(t, drain(bo), "home_refused"); f["text"] != "Ada is blocking you." {
		t.Fatalf("the apartment door's knock: %v", f)
	}
}

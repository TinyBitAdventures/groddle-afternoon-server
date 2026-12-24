package main

import (
	"strconv"
	"testing"
	"time"
)

// A key to one home (I772): the pass names each place its visitor has a key to ("keys"), a key proof with
// "one" is about its place alone, and keys to a home end with it.

func (r *roomsRig) keysToken(visitor int64, aptKey int, keys ...string) string {
	key := 0
	for _, k := range keys {
		if k == placeHouse {
			key = 1
		}
	}
	return signBuddy(homesTestSecret, map[string]any{"k": "home", "sub": visitor, "o": 7, "name": "Ada", "key": key, "aptKey": aptKey, "keys": append([]string{}, keys...), "iat": r.now.Unix(), "exp": r.now.Add(30 * time.Minute).Unix()})
}

func (r *roomsRig) hand(cl *Client, token string) map[string]any {
	r.now = r.now.Add(homePassEvery * 2)
	r.do(cl, map[string]any{"t": "home_pass", "token": token})
	return only(r.t, drain(cl), "home_pass_ok")
}

func (r *roomsRig) keyProofOne(holder int64, place string, on bool) string {
	r.n++
	o := 0
	if on {
		o = 1
	}
	return signBuddy(homesTestSecret, map[string]any{"k": "house_key", "sub": 7, "to": holder, "on": o, "at": place, "one": 1, "iat": r.now.Unix(), "exp": r.now.Add(time.Minute).Unix(), "n": "one" + strconv.Itoa(r.n)})
}

func (r *roomsRig) tellKey(ada *Client, token string) {
	r.now = r.now.Add(homeTellEvery * 2)
	r.do(ada, map[string]any{"t": "home_key_tell", "token": token})
}

func TestAKeyOpensOneHomeOnly(t *testing.T) {
	r := newRoomsRig(t, apt(210, 0), apt(220, 1), treeRow(1105, 0), treeRow(1115, 1))
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.in(ada, "HOME_7")
	ok := r.hand(bo, r.keysToken(9, 0, "apartment:1", "treehouse", "apartment:0", "attic", "house:1"))
	if keys, _ := ok["keys"].([]any); len(keys) != 2 || keys[0] != "apartment:1" || keys[1] != "treehouse" || ok["key"] != false || ok["aptKey"] != false {
		t.Fatalf("the places, and only places there can be: %v", ok)
	}
	r.in(bo, "APT_7_1")
	r.in(bo, "TREE_7")
	r.shut(bo, "APT_7", "That apartment is locked.")
	r.shut(bo, "TREE_7_1", "That treehouse is locked.")
	r.shut(bo, "HOUSE_7", "That house is locked.")
	drain(ada)
	// At the door it opens, in; at the one beside it, a knock like anyone's.
	r.in(bo, aptFloor)
	r.ask(bo, map[string]any{"t": "home_knock", "owner": 7, "lot": 220})
	if f := only(t, drain(bo), "home_open"); f["why"] != "key" || f["at"] != "apartment:1" {
		t.Fatalf("its own door: %v", f)
	}
	r.ask(bo, map[string]any{"t": "home_knock", "owner": 7, "lot": 210})
	if f := only(t, drain(bo), "home_refused"); f["why"] != "away" {
		t.Fatalf("the other door: %v", f)
	}
	// The house's key is the house's alone.
	r.hand(bo, r.keysToken(9, 0, placeHouse))
	r.in(bo, "HOUSE_7")
	r.shut(bo, "TREE_7", "That treehouse is locked.")
	// No key at all, said by an empty list.
	r.in(bo, "HOME_7")
	if ok := r.hand(bo, r.keysToken(9, 0)); ok["keys"] == nil || ok["key"] != false {
		t.Fatalf("none: %v", ok)
	}
	r.shut(bo, "HOUSE_7", "That house is locked.")
}

func TestTakingOneHomesKeyBackLeavesTheOthers(t *testing.T) {
	r := newRoomsRig(t, apt(210, 0), apt(220, 1), treeRow(1105, 0))
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.in(ada, "HOME_7")
	old := r.keysToken(9, 1, placeHouse, "apartment", "apartment:1", "treehouse")
	if ok := r.hand(bo, old); ok["aptKey"] != true || ok["key"] != true {
		t.Fatalf("every key: %v", ok)
	}
	r.in(bo, "APT_7_1")
	r.tellKey(ada, r.keyProofOne(9, "apartment", false))
	if f := drain(bo); len(f) != 1 || f[0]["t"] != "home_key" || f[0]["at"] != placeApartment || f[0]["place"] != "apartment" || f[0]["on"] != false || bo.Street() != "APT_7_1" {
		t.Fatalf("the first apartment's key: %v (%q)", f, bo.Street())
	}
	r.shut(bo, "APT_7", "That apartment is locked.")
	r.in(bo, "APT_7_1")
	r.tellKey(ada, r.keyProofOne(9, "apartment:1", false))
	if o := kinds(drain(bo), "home_out"); len(o) != 1 || o[0]["at"] != "apartment:1" || o[0]["why"] != "revoked" {
		t.Fatalf("out of the second: %v", o)
	}
	// The house's back: the treehouse still opens.
	r.in(bo, "TREE_7")
	r.tellKey(ada, r.keyProofOne(9, placeHouse, false))
	if len(kinds(drain(bo), "home_out")) != 0 || bo.Street() != "TREE_7" {
		t.Fatal("the treehouse's key is its own")
	}
	// The pass from before opens what was not taken back, after a restart too (the journal).
	if ok := r.hand(bo, old); len(ok["keys"].([]any)) != 1 || ok["keys"].([]any)[0] != "treehouse" || ok["key"] != false || ok["aptKey"] != false {
		t.Fatalf("the old pass: %v", ok)
	}
	// Given again: at once, and the words name the home's kind.
	r.tellKey(ada, r.keyProofOne(9, "apartment:1", true))
	if f := only(t, drain(bo), "home_key"); f["at"] != placeApartment || f["place"] != "apartment:1" || f["text"] != "Ada sent you a key to their apartment! (Keys can be found at your Magic Rock.)" {
		t.Fatalf("given: %v", f)
	}
	r.in(bo, "APT_7_1")
	r.shut(bo, "APT_7", "That apartment is locked.")
	r.tellKey(ada, r.keyProofOne(9, "treehouse", true))
	if f := only(t, drain(bo), "home_key"); f["at"] != placeHouse || f["place"] != "treehouse" || f["text"] != "Ada sent you a key to their treehouse! (Keys can be found at your Magic Rock.)" {
		t.Fatalf("the treehouse's: %v", f)
	}
	// An older game's take back is every home of the kind.
	r.hand(bo, r.keysToken(9, 1, placeHouse, "apartment", "apartment:1", "treehouse"))
	r.in(bo, "TREE_7")
	r.tellKey(ada, r.placeKeyProof(7, 9, placeHouse, false))
	if o := kinds(drain(bo), "home_out"); len(o) != 1 || o[0]["at"] != placeTreehouse {
		t.Fatalf("the house's with the treehouse's: %v", o)
	}
	r.in(bo, "APT_7")
	drain(ada)
	// Proofs that name no place there can be.
	for _, bad := range []string{"apartment:0", "house:1", "attic"} {
		r.tellKey(ada, r.keyProofOne(9, bad, true))
		if got := buddyKinds(drain(ada)); got != "error:homes" {
			t.Fatalf("%q: %s", bad, got)
		}
	}
}

func TestAKeyToASoldHomeDoesNotOpenTheNextWithItsNumber(t *testing.T) {
	r := newRoomsRig(t, apt(210, 0), apt(220, 1), treeRow(1105, 0))
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	old := r.keysToken(9, 1, "apartment", "apartment:1", "treehouse")
	r.hand(bo, old)
	r.in(ada, "APT_7_1")
	r.in(bo, "APT_7_1")
	drain(ada)
	r.ask(ada, map[string]any{"t": "quarter_release", "kind": "apartment", "street": aptFloor, "lot": 220})
	drain(ada)
	f := drain(bo)
	if k := kinds(f, "home_key"); len(k) != 1 || k[0]["place"] != "apartment:1" || k[0]["on"] != false {
		t.Fatalf("Bo's keyring hears: %v", f)
	}
	if o := kinds(f, "home_out"); len(o) != 1 || o[0]["at"] != "apartment:1" || o[0]["why"] != "gone" {
		t.Fatalf("Bo walks out: %v", f)
	}
	r.in(bo, "APT_7")
	// The next apartment takes the number: shut to him, by the pass he has and by the one from before.
	r.in(ada, aptFloor)
	r.ask(ada, map[string]any{"t": "quarter_claim", "lot": 230})
	if f := pick(t, drain(ada), "quarter_claimed"); f["room"] != float64(1) {
		t.Fatalf("the number again: %v", f)
	}
	r.shut(bo, "APT_7_1", "That apartment is locked.")
	if ok := r.hand(bo, old); len(ok["keys"].([]any)) != 2 || ok["aptKey"] != false {
		t.Fatalf("the old pass: %v", ok)
	}
	r.shut(bo, "APT_7_1", "That apartment is locked.")
	// The only treehouse, sold: its key-holder walks out with everyone.
	r.in(bo, "TREE_7")
	r.ask(ada, map[string]any{"t": "quarter_release", "street": treeBlock, "lot": 1105})
	if o := kinds(drain(bo), "home_out"); len(o) != 1 || o[0]["at"] != placeTreehouse || o[0]["why"] != "gone" {
		t.Fatalf("out of the treehouse: %v", o)
	}
}

// A pass from a site before this one knows kinds only: a key given since to one home opens nothing by it.
func TestAKeyToOneHomeDoesNotWidenAnOlderPass(t *testing.T) {
	r := newRoomsRig(t, apt(210, 0), apt(220, 1), treeRow(1105, 0))
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.pass(bo, 7, "Ada", false)
	drain(bo)
	r.tellKey(ada, r.keyProofOne(9, "apartment:1", true))
	r.tellKey(ada, r.keyProofOne(9, placeHouse, true))
	drain(bo)
	for street, text := range map[string]string{"APT_7": "That apartment is locked.", "APT_7_1": "That apartment is locked.", "TREE_7": "That treehouse is locked."} {
		r.shut(bo, street, text)
	}
}

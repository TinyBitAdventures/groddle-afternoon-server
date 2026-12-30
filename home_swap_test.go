package main

import (
	"encoding/json"
	"testing"
)

// I1328: after a swap at the site both homes have their new holders here, their blocks hear it, and only a home that was boxed up is left.
func TestASwapChangesBothHoldersAndWalksPeopleOutOfABoxedHome(t *testing.T) {
	site := newFakeQuarterSite()
	site.price = 1500
	site.purses[7], site.purses[8] = 5000, 5000
	gone := []int64{}
	r := newQuarterRigWith(t, site, func(r *quarterRig) {
		r.hub.provided["homes.apartmentGone"] = func(owner int64, room int, _ bool) { gone = append(gone, owner, int64(room)) }
	})
	owner := r.hub.provided["quarter.owner"].(func(string, int) int64)
	ada, bo, cy := r.connect(7, "Ada"), r.connect(8, "Bo"), r.connect(9, "Cy")
	for _, cl := range []*Client{ada, bo, cy} {
		r.at(cl, aptGregarious2)
	}
	r.claim(ada, 210)
	r.claim(bo, 220)
	for _, cl := range []*Client{ada, bo, cy} {
		drain(cl)
	}
	call := func(body string, want int) {
		t.Helper()
		if code, _ := serviceHandlers["home_swap"](r.hub, []byte(body)); code != want {
			t.Fatalf("%s: %d", body, code)
		}
	}
	table := func(a, aRoom, b, bRoom int) string {
		rows, _ := json.Marshal([]map[string]any{
			{"street": aptGregarious2, "lot": 210, "owner": a, "name": "N", "at": 5, "room": aRoom},
			{"street": aptGregarious2, "lot": 220, "owner": b, "name": "N", "at": 5, "room": bRoom},
		})
		return string(rows)
	}

	call(`{"players":[8],"what":"offer"}`, 200)
	if got := pick(t, drain(bo), "home_swap"); got["what"] != "offer" {
		t.Fatalf("Bo hears of the offer: %v", got)
	}
	if owner(aptGregarious2, 210) != 7 {
		t.Fatal("an offer moves nobody")
	}

	call(`{"players":[7,8],"what":"settled","lots":`+table(8, 0, 7, 0)+`,"freed":[]}`, 200)
	if owner(aptGregarious2, 210) != 8 || owner(aptGregarious2, 220) != 7 || len(gone) != 0 {
		t.Fatalf("kept in place: %d %d, nobody walked out: %v", owner(aptGregarious2, 210), owner(aptGregarious2, 220), gone)
	}
	pick(t, drain(ada), "home_swap")
	if rows := quarterOwners(t, pick(t, drain(cy), "quarter_lots")); rows[210] != 8 || rows[220] != 7 {
		t.Fatalf("everyone on the floor hears it: %v", rows)
	}

	call(`{"players":[7,8],"what":"settled","lots":`+table(7, 1, 8, 1)+`,"freed":[{"id":7,"kind":"apartment","room":0,"last":true},{"id":8,"kind":"apartment","room":0,"last":true}]}`, 200)
	if len(gone) != 4 || gone[0] != 7 || gone[1] != 0 || gone[2] != 8 {
		t.Fatalf("both old rooms are left: %v", gone)
	}
	// Word of a room its holder still has walks nobody out.
	call(`{"players":[7,8],"what":"settled","lots":`+table(7, 1, 8, 1)+`,"freed":[{"id":7,"kind":"apartment","room":1},{"id":7,"kind":"castle","room":0}]}`, 200)
	if len(gone) != 4 {
		t.Fatalf("still theirs: %v", gone)
	}
	call(`{"players":[],"what":"offer"}`, 400)
	call(`{"players":[7],"what":"anything"}`, 400)
	call(`{"players":[1,2,3],"what":"offer"}`, 400)
	call(`nonsense`, 400)
}

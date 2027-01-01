package main

import (
	"testing"
	"time"
)

func TestRedteamRaceChallengeBlocksGamesAndRefusedStreets(t *testing.T) {
	t.Run("crowns.busy and mayhem.busy block everybody and same-street challenges", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			provider string
		}{
			{"crowns.busy", "crowns.busy"},
			{"mayhem.busy", "mayhem.busy"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				r := newCallRig(t)
				r.hub.provided[tc.provider] = func(id int64) bool { return id == r.ada.ID() }
				r.ask(r.ada)
				if got := one(t, drain(r.ada), "race_refused"); got["why"] != "busy" {
					t.Fatalf("%s everybody: %v", tc.name, got)
				}
				// Also blocks a same-street challenge when another player is present.
				r.at(r.bo, r.a, 0, 0)
				r.clear()
				r.now = r.now.Add(time.Second)
				r.do(r.ada, map[string]any{"t": "race_challenge", "course": "canyon_run"})
				if got := one(t, drain(r.ada), "race_refused"); got["why"] != "busy" {
					t.Fatalf("%s same-street: %v", tc.name, got)
				}
			})
		}
	})

	t.Run("CROWNS_, MAYHEM_, LAB_TESTERS, and streetRefused streets block challenges", func(t *testing.T) {
		r := newCallRig(t)
		refused := func(street, wantWhy string) {
			t.Helper()
			r.at(r.ada, street, 0, 0)
			drain(r.ada)
			r.now = r.now.Add(time.Second)
			r.ask(r.ada)
			if got := one(t, drain(r.ada), "race_refused"); got["why"] != wantWhy {
				t.Fatalf("street %q: want why=%q, got %v", street, wantWhy, got)
			}
			if len(r.m.invites) != 0 {
				t.Fatalf("street %q: challenge should not have opened", street)
			}
		}

		refused("CROWNS_0000000000000001", "busy")
		refused("MAYHEM_0000000000000001", "busy")
		refused(testerLabStreet, "street")

		checkedRefused := 0
		for s, why := range streetRefused {
			if why == "lab" || why == "lab_home" || why == "quest" {
				refused(s, "street")
				// Also test L-prefixed alias (gStreet normalizes L -> G).
				if len(s) > 1 && s[0] == 'G' {
					refused("L"+s[1:], "street")
				}
				checkedRefused++
				if checkedRefused >= 6 {
					break
				}
			}
		}
		if checkedRefused == 0 {
			t.Fatal("expected at least one streetRefused entry to test")
		}
	})
}

func TestRedteamRaceStartRechecksChallenger(t *testing.T) {
	var labRefusedStreet string
	for s, why := range streetRefused {
		if why == "lab" || why == "lab_home" {
			labRefusedStreet = s
			break
		}
	}
	if labRefusedStreet == "" {
		t.Fatal("expected a lab streetRefused entry")
	}

	cases := []struct {
		name  string
		setup func(r *callRig)
	}{
		{
			name: "challenger enters crowns.busy during countdown",
			setup: func(r *callRig) {
				r.hub.provided["crowns.busy"] = func(id int64) bool { return id == r.ada.ID() }
			},
		},
		{
			name: "challenger enters mayhem.busy during countdown",
			setup: func(r *callRig) {
				r.hub.provided["mayhem.busy"] = func(id int64) bool { return id == r.ada.ID() }
			},
		},
		{
			name: "challenger moves to CROWNS_ street during countdown",
			setup: func(r *callRig) {
				r.at(r.ada, "CROWNS_0000000000000001", 0, 0)
			},
		},
		{
			name: "challenger moves to MAYHEM_ street during countdown",
			setup: func(r *callRig) {
				r.at(r.ada, "MAYHEM_0000000000000001", 0, 0)
			},
		},
		{
			name: "challenger moves to LAB_TESTERS during countdown",
			setup: func(r *callRig) {
				r.at(r.ada, testerLabStreet, 0, 0)
			},
		},
		{
			name: "challenger moves to streetRefused street during countdown",
			setup: func(r *callRig) {
				r.at(r.ada, labRefusedStreet, 0, 0)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newCallRig(t)
			r.ask(r.ada)
			r.do(r.bo, map[string]any{"t": "race_accept", "from": r.ada.ID()})
			one(t, drain(r.ada), "race_starting")
			one(t, drain(r.bo), "race_starting")

			tc.setup(r)
			r.clear()
			r.fire(raceStartDelay)

			fa := one(t, drain(r.ada), "race_failed")
			if fa["refund"] != true {
				t.Fatalf("challenger should get refund when match aborts: %v", fa)
			}
			fb := one(t, drain(r.bo), "race_failed")
			if fb["refund"] != false {
				t.Fatalf("opponent should not get refund: %v", fb)
			}
			if len(r.m.matches) != 0 || r.m.busy(r.ada.ID()) || r.m.busy(r.bo.ID()) {
				t.Fatalf("no race should have started")
			}
		})
	}
}

func TestRedteamCatFetchFinalThrowerGetsRoundCredit(t *testing.T) {
	r := newFetchRig(t)
	ada, bo := r.join(1, "Ada"), r.join(2, "Bo")
	r.is(t, ada, "join", "free")

	// Ada completes all catFetchThrows (3) throws alone.
	for i := 0; i < catFetchThrows; i++ {
		r.fetchOnce(t, ada)
		r.is(t, ada, "throw", "free")
	}

	// Bo (who did NOT throw earlier in the round) hands over the final ball that puts the cat to nap.
	r.fetchOnce(t, bo)
	s := r.is(t, bo, "nap", "nap")
	round, ok := s["round"].([]any)
	if !ok {
		t.Fatalf("missing round in nap frame: %v", s)
	}
	got := map[int64]bool{}
	for _, v := range round {
		got[int64(v.(float64))] = true
	}
	if len(round) != 2 || !got[ada.ID()] || !got[bo.ID()] {
		t.Fatalf("expected round to credit both Ada (1) and final hand-over Bo (2), got %v", round)
	}
}

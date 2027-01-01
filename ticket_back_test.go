package main

import (
	"testing"
	"time"
)

// I1605: a race or Game of Crowns that ends before GO gives its ticket back, exactly once, when that was
// not the ticket holder's doing. The page puts one back for the "refund" in its end message (owed, by its
// oid); the ledger hears one credit.

// ticketRace is Ada's paid challenge (a Race Ticket that rolled Canyon Run) taken by Bo, the match made.
func ticketRace(t *testing.T) (r *raceRig, ada, bo *Client, match map[string]any, got *[]creditEvent) {
	t.Helper()
	r = newRaceRig(t)
	led := newFakeUseLedger()
	led.give(1, "race_ticket", 1)
	r.m.uses.ledger = led
	r.m.uses.spawn = func(fn func()) { fn() }
	got = caughtCredits(r.hub)
	ada = r.hub.Connect(Claims{Sub: 1, Name: "Ada"})
	bo = r.hub.Connect(Claims{Sub: 2, Name: "Bo"})
	r.at(ada, "GA1", 0, 0)
	r.at(bo, "GA1", 50, 0)
	r.do(ada, map[string]any{"t": "race_challenge", "course": "canyon_run", "ticket": "race_ticket"})
	r.fire(0)
	r.do(bo, map[string]any{"t": "race_accept", "from": 1})
	drain(ada)
	r.fire(raceStartDelay)
	match = one(t, drain(ada), "race_match")
	if len(*got) != 0 || led.held[1]["race_ticket"] != 0 {
		t.Fatalf("the ticket is spent: %v %v", *got, led.held[1])
	}
	r.at(ada, match["street"].(string), 0, 500)
	r.at(bo, match["street"].(string), 0, 400)
	drain(ada)
	drain(bo)
	return
}

func wantTicketBack(t *testing.T, end map[string]any, got []creditEvent, class string) {
	t.Helper()
	if end["refund"] != true || end["ticket"] != class || end["winner"] != nil || end["oid"] == nil {
		t.Fatalf("the holder's end: %v", end)
	}
	if len(got) != 1 || !sameCredit(got[0], creditEvent{User: 1, Why: "race", Got: creditItem(class, 1)}) {
		t.Fatalf("credits %+v", got)
	}
}

func wantNoTicket(t *testing.T, end map[string]any, got []creditEvent) {
	t.Helper()
	if _, ok := end["refund"]; ok || end["ticket"] != nil {
		t.Fatalf("a ticket in %v", end)
	}
	if len(got) != 0 {
		t.Fatalf("credits %+v", got)
	}
}

func TestARaceOffBeforeGoGivesTheTicketBack(t *testing.T) {
	ready := func(r *raceRig, cl *Client, match map[string]any) {
		r.do(cl, map[string]any{"t": "race_ready", "match": match["match"]})
	}
	leave := func(r *raceRig, cl *Client, match map[string]any) {
		r.do(cl, map[string]any{"t": "race_leave", "match": match["match"]})
	}
	for name, off := range map[string]func(r *raceRig, ada, bo *Client, match map[string]any){
		"leaves": func(r *raceRig, ada, bo *Client, match map[string]any) { leave(r, bo, match) },
		"goes to another street": func(r *raceRig, ada, bo *Client, match map[string]any) {
			r.at(bo, "GA2", 0, 0)
		},
		"drops": func(r *raceRig, ada, bo *Client, match map[string]any) {
			r.hub.Disconnect(bo)
			r.fire(raceGrace)
		},
		"idles": func(r *raceRig, ada, bo *Client, match map[string]any) {
			ready(r, ada, match)
			r.now = r.now.Add(raceAutoLeave)
			r.fire(raceAutoLeave)
		},
		"leaves while it is starting soon": func(r *raceRig, ada, bo *Client, match map[string]any) {
			ready(r, ada, match)
			ready(r, bo, match)
			leave(r, bo, match)
		},
		"leaves in the countdown": func(r *raceRig, ada, bo *Client, match map[string]any) {
			ready(r, ada, match)
			ready(r, bo, match)
			r.fire(raceSoon)
			leave(r, bo, match)
		},
		"is cut off by a restart": func(r *raceRig, ada, bo *Client, match map[string]any) {
			r.hub.AnnounceRestart()
		},
	} {
		t.Run(name, func(t *testing.T) {
			r, ada, bo, match, got := ticketRace(t)
			off(r, ada, bo, match)
			end := one(t, drain(ada), "race_end")
			wantTicketBack(t, end, *got, "race_ticket")
			// Nobody else is told of a ticket.
			for _, e := range kinds(drain(bo), "race_end") {
				if e["refund"] != nil {
					t.Fatalf("Bo hears of a ticket: %v", e)
				}
			}
			// Asked again, left, timed out, and every clock run out: still the one.
			r.do(ada, map[string]any{"t": "race_pending", "course": "canyon_run"})
			if tk := kinds(drain(ada), "race_ticket"); len(tk) != 1 || tk[0]["refund"] != false {
				t.Fatalf("the fate would pay it twice: %v", tk)
			}
			leave(r, ada, match)
			r.fire(raceCountdown)
			r.fire(raceGrace)
			r.fire(raceAutoLeave)
			r.fire(raceMaxLife)
			if len(*got) != 1 {
				t.Fatalf("credits %+v", *got)
			}
		})
	}
}

// The end is owed: a page that lost its socket hears the same one again (the same oid, which the page
// applies once), and the ledger still has one credit.
func TestTheTicketBackIsTheSameOneAfterAReconnect(t *testing.T) {
	r, ada, bo, match, got := ticketRace(t)
	r.do(bo, map[string]any{"t": "race_leave", "match": match["match"]})
	first := one(t, drain(ada), "race_end")
	r.hub.Disconnect(ada)
	ada = r.hub.Connect(Claims{Sub: 1, Name: "Ada"})
	again := one(t, drain(ada), "race_end")
	wantTicketBack(t, again, *got, "race_ticket")
	if again["oid"] != first["oid"] {
		t.Fatalf("two results: %v, %v", first["oid"], again["oid"])
	}
	r.do(ada, map[string]any{"t": "owed_ack", "id": again["oid"]})
	r.hub.Disconnect(ada)
	ada = r.hub.Connect(Claims{Sub: 1, Name: "Ada"})
	if e := kinds(drain(ada), "race_end"); len(e) != 0 || len(*got) != 1 {
		t.Fatalf("after the ack: %v, %+v", e, *got)
	}
}

func TestATicketHolderWhoGoesKeepsItSpent(t *testing.T) {
	for name, off := range map[string]func(r *raceRig, ada, bo *Client, match map[string]any){
		"leaves": func(r *raceRig, ada, bo *Client, match map[string]any) {
			r.do(ada, map[string]any{"t": "race_leave", "match": match["match"]})
			r.do(bo, map[string]any{"t": "race_leave", "match": match["match"]})
		},
		"goes to another street": func(r *raceRig, ada, bo *Client, match map[string]any) { r.at(ada, "GA2", 0, 0) },
		"drops": func(r *raceRig, ada, bo *Client, match map[string]any) {
			r.hub.Disconnect(ada)
			r.fire(raceGrace)
		},
		"drops, and the other one gives up waiting": func(r *raceRig, ada, bo *Client, match map[string]any) {
			r.hub.Disconnect(ada)
			r.do(bo, map[string]any{"t": "race_leave", "match": match["match"]})
			r.fire(raceGrace)
		},
		"never clicks start": func(r *raceRig, ada, bo *Client, match map[string]any) {
			r.do(bo, map[string]any{"t": "race_ready", "match": match["match"]})
			r.now = r.now.Add(raceAutoLeave)
			r.fire(raceAutoLeave)
		},
		"never clicks start, nor the other one, whose clock runs out first": func(r *raceRig, ada, bo *Client, match map[string]any) {
			r.now = r.now.Add(raceAutoLeave)
			r.hub.mu.Lock()
			r.m.idle(r.m.matchOf[2], 2)
			r.hub.mu.Unlock()
		},
		"comes back on a reloaded page": func(r *raceRig, ada, bo *Client, match map[string]any) {
			r.do(ada, map[string]any{"t": "race_pending", "course": "canyon_run"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			r, ada, bo, match, got := ticketRace(t)
			off(r, ada, bo, match)
			if len(*got) != 0 {
				t.Fatalf("credits %+v", *got)
			}
			ada2 := r.hub.Connect(Claims{Sub: 1, Name: "Ada"})
			for _, e := range append(append(kinds(drain(ada), "race_end"), kinds(drain(ada2), "race_end")...), kinds(drain(bo), "race_end")...) {
				wantNoTicket(t, e, *got)
			}
		})
	}
}

func TestARaceThatReachedGoKeepsItsTicket(t *testing.T) {
	r, ada, bo, match, got := ticketRace(t)
	r.do(ada, map[string]any{"t": "race_ready", "match": match["match"]})
	r.do(bo, map[string]any{"t": "race_ready", "match": match["match"]})
	r.fire(raceSoon)
	r.fire(raceCountdown)
	one(t, drain(ada), "race_go")
	r.do(bo, map[string]any{"t": "race_leave", "match": match["match"]})
	wantNoTicket(t, one(t, drain(ada), "race_end"), *got)
}

// —— The Game of Crowns ——

// ticketCrowns is Ada's paid Game of Crowns with Bo, Cy and Di, all in the arena.
func ticketCrowns(t *testing.T) (r *crownRig, cls []*Client, match map[string]any, got *[]creditEvent) {
	t.Helper()
	r = newCrownRig(t)
	got = caughtCredits(r.hub)
	// four() plays with no ledger: the match is given the ledger's word afterwards.
	cls, match = r.four()
	r.m.matches[match["match"].(string)].ticket.use = map[string]any{"c": crownsTicket, "spent": true}
	for _, cl := range cls {
		r.at(cl, match["street"].(string), 100, 200)
	}
	for _, cl := range cls {
		drain(cl)
	}
	return
}

func TestACrownsGameOffBeforeGoGivesTheTicketBack(t *testing.T) {
	say := func(r *crownRig, kind string, match map[string]any, cls ...*Client) {
		for _, cl := range cls {
			r.do(cl, map[string]any{"t": kind, "match": match["match"]})
		}
	}
	for name, off := range map[string]func(r *crownRig, c []*Client, match map[string]any){
		"two leave": func(r *crownRig, c []*Client, match map[string]any) { say(r, "crown_leave", match, c[1], c[2]) },
		"two drop": func(r *crownRig, c []*Client, match map[string]any) {
			r.hub.Disconnect(c[1])
			r.hub.Disconnect(c[3])
			r.fire(crownsGrace)
		},
		"two never click start": func(r *crownRig, c []*Client, match map[string]any) {
			say(r, "crown_ready", match, c[0], c[1])
			r.now = r.now.Add(crownsAutoLeave)
			r.fire(crownsAutoLeave)
		},
		"two leave in a late countdown": func(r *crownRig, c []*Client, match map[string]any) {
			say(r, "crown_ready", match, c[0], c[1], c[2])
			r.now = r.now.Add(crownsAutoLeave - time.Second)
			say(r, "crown_ready", match, c[3])
			r.now = r.now.Add(crownsSoon)
			r.fire(crownsSoon)
			say(r, "crown_leave", match, c[1], c[2])
		},
		"a restart comes": func(r *crownRig, c []*Client, match map[string]any) { r.hub.AnnounceRestart() },
	} {
		t.Run(name, func(t *testing.T) {
			r, cls, match, got := ticketCrowns(t)
			off(r, cls, match)
			end := one(t, drain(cls[0]), "crown_end")
			wantTicketBack(t, end, *got, crownsTicket)
			for _, cl := range cls[1:] {
				for _, e := range kinds(drain(cl), "crown_end") {
					if e["refund"] != nil || e["oid"] != nil {
						t.Fatalf("somebody else hears of a ticket: %v", e)
					}
				}
			}
			// A dropped page hears the same one again, and nothing later pays another.
			r.hub.Disconnect(cls[0])
			ada := r.hub.Connect(Claims{Sub: 1, Name: "Ada"})
			msgs := drain(ada)
			if again := one(t, msgs, "crown_end"); again["oid"] != end["oid"] {
				t.Fatalf("two results: %v, %v", end, again)
			}
			r.do(ada, map[string]any{"t": "crown_pending"})
			if tk := one(t, drain(ada), "crown_ticket"); tk["refund"] != false {
				t.Fatalf("the fate would pay it twice: %v", tk)
			}
			r.fire(crownsGrace)
			r.fire(crownsAutoLeave)
			r.fire(crownsMaxLife)
			if len(*got) != 1 {
				t.Fatalf("credits %+v", *got)
			}
		})
	}
}

func TestACrownsTicketStaysSpentWhenItsHolderGoesOrTheGameBegan(t *testing.T) {
	for name, off := range map[string]func(r *crownRig, c []*Client, match map[string]any){
		"the holder leaves, then another": func(r *crownRig, c []*Client, match map[string]any) {
			r.do(c[0], map[string]any{"t": "crown_leave", "match": match["match"]})
			r.do(c[1], map[string]any{"t": "crown_leave", "match": match["match"]})
		},
		"another leaves, then the holder": func(r *crownRig, c []*Client, match map[string]any) {
			r.do(c[1], map[string]any{"t": "crown_leave", "match": match["match"]})
			r.do(c[0], map[string]any{"t": "crown_leave", "match": match["match"]})
		},
		"the holder is away when the others go": func(r *crownRig, c []*Client, match map[string]any) {
			r.hub.Disconnect(c[0])
			r.do(c[1], map[string]any{"t": "crown_leave", "match": match["match"]})
			r.do(c[2], map[string]any{"t": "crown_leave", "match": match["match"]})
		},
		"nobody clicks start": func(r *crownRig, c []*Client, match map[string]any) {
			r.now = r.now.Add(crownsAutoLeave)
			r.hub.mu.Lock()
			mt := r.m.matchOf[1]
			for _, id := range []int64{4, 3, 2, 1} {
				r.m.idle(mt, id)
			}
			r.hub.mu.Unlock()
		},
		"it reached GO": func(r *crownRig, c []*Client, match map[string]any) {
			r.play(c, match)
			for _, cl := range c[1:] {
				r.do(cl, map[string]any{"t": "crown_leave", "match": match["match"]})
			}
			r.do(c[0], map[string]any{"t": "crown_leave", "match": match["match"]})
		},
		"Play Again falls short": func(r *crownRig, c []*Client, match map[string]any) {
			id, _ := r.play(c, match)
			r.hub.mu.Lock()
			mt := r.m.matches[id]
			r.m.end(mt, &crownRef{1, "Ada"}, "won")
			r.hub.mu.Unlock()
			r.do(c[0], map[string]any{"t": "crown_again", "match": id})
			r.do(c[1], map[string]any{"t": "crown_leave", "match": id})
			r.do(c[2], map[string]any{"t": "crown_leave", "match": id})
		},
	} {
		t.Run(name, func(t *testing.T) {
			r, cls, match, got := ticketCrowns(t)
			off(r, cls, match)
			for _, cl := range cls {
				for _, e := range kinds(drain(cl), "crown_end") {
					wantNoTicket(t, e, *got)
				}
			}
			if len(*got) != 0 {
				t.Fatalf("credits %+v", *got)
			}
		})
	}
}

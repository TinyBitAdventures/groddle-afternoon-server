package main

import "testing"

// Lane devlook (Austin 2026-12-12): the administrator's own look. The Patch Hoodie rides on the player as
// the street sees them (Player.Hood, from the site's ticket claim), and only a team socket may sit down
// with the laptop out (/code: a ground sit whose f is codeSeat). Both are the site's word, never a client's.

// teamOnStreet connects a team member (wearing the hoodie when hood) and a player, both on seatStreet.
func (r *seatRig) teamOnStreet(hood bool) (team, player *Client) {
	team = r.hub.Connect(Claims{Sub: 1, Name: "Austin", Team: true, Hood: hood})
	player = r.hub.Connect(Claims{Sub: 9, Name: "Ada"})
	r.join(team, seatStreet, 0)
	r.join(player, seatStreet, 0)
	drain(team)
	drain(player)
	return team, player
}

func TestCodeSeatGoesToTheStreetFromTheTeam(t *testing.T) {
	r := newSeatRig(t)
	team, player := r.teamOnStreet(true)
	r.sit(team, codeSeat, "sit_ground", -1)
	got := kinds(drain(player), "seated")
	if len(got) != 1 {
		t.Fatalf("the player should see the team member sit down with the laptop once, got %v", got)
	}
	s := seatOf(t, got[0])
	if s["f"] != "code" || s["pose"] != "sit_ground" || s["side"].(float64) != -1 {
		t.Fatalf("the laptop sit should come through as sent, got %v", s)
	}
	// Someone arriving later is told, as for any seat.
	late := r.hub.Connect(Claims{Sub: 11, Name: "Cy"})
	r.join(late, seatStreet, 0)
	seats := kinds(drain(late), "seats")
	if len(seats) != 1 || seats[0]["seats"].([]any)[0].(map[string]any)["f"] != "code" {
		t.Fatalf("a late arrival should be told about the laptop sit, got %v", seats)
	}
	// Standing up goes out as any stand.
	r.stand(team)
	if up := kinds(drain(player), "seated"); len(up) != 1 || seatOf(t, up[0]) != nil {
		t.Fatalf("standing up should put the laptop away for the street, got %v", up)
	}
}

func TestCodeSeatIsRefusedToAPlayer(t *testing.T) {
	r := newSeatRig(t)
	team, player := r.teamOnStreet(false)
	r.sit(player, codeSeat, "sit_ground", 1)
	if errs := kinds(drain(player), "error"); len(errs) != 1 || errs[0]["code"] != "bad_seat" {
		t.Fatalf("a player's /code seat should be refused bad_seat, got %v", errs)
	}
	if got := kinds(drain(team), "seated"); len(got) != 0 {
		t.Fatalf("no one should see a player with the laptop, got %v", got)
	}
	// The player's ordinary ground sit still goes through.
	r.sit(player, "ground", "sit_ground", 1)
	if got := kinds(drain(team), "seated"); len(got) != 1 || seatOf(t, got[0])["f"] != "ground" {
		t.Fatalf("a player's ground sit should still be seen, got %v", got)
	}
	// And a refused laptop does not replace the seat already held.
	r.sit(player, codeSeat, "sit_ground", 1)
	if got := kinds(drain(team), "seated"); len(got) != 0 {
		t.Fatalf("a refused laptop sit changes nothing, got %v", got)
	}
}

func TestCodeSeatAllowedForLabTestersAndRefusedForPlainPlayers(t *testing.T) {
	r := newSeatRig(t)
	tester := r.hub.Connect(Claims{Sub: 2, Name: "Tess", Lab: true})
	player := r.hub.Connect(Claims{Sub: 9, Name: "Ada"})
	r.join(tester, seatStreet, 0)
	r.join(player, seatStreet, 0)
	drain(tester)
	drain(player)

	r.sit(tester, codeSeat, "sit_ground", 1)
	got := kinds(drain(player), "seated")
	if len(got) != 1 {
		t.Fatalf("the player should see the lab tester sit with the laptop, got %v", got)
	}
	s := seatOf(t, got[0])
	if s["f"] != codeSeat || s["pose"] != "sit_ground" || s["side"].(float64) != 1 {
		t.Fatalf("unexpected laptop seat from lab tester: %v", s)
	}

	r.sit(player, codeSeat, "sit_ground", 1)
	if errs := kinds(drain(player), "error"); len(errs) != 1 || errs[0]["code"] != "bad_seat" {
		t.Fatalf("a plain player's /code seat should still be refused bad_seat, got %v", errs)
	}
	if seen := kinds(drain(tester), "seated"); len(seen) != 0 {
		t.Fatalf("the lab tester should not see a plain player take /code, got %v", seen)
	}
}

func TestHoodRidesOnTheTeamPlayerOnly(t *testing.T) {
	r := newSeatRig(t)
	team := r.hub.Connect(Claims{Sub: 1, Name: "Austin", Team: true, Hood: true})
	r.join(team, seatStreet, 0)
	drain(team)
	// A player who sends a look asking for the hoodie does not get it: only the claim makes it.
	player := r.hub.Connect(Claims{Sub: 9, Name: "Ada"})
	r.hub.Handle(player, []byte(`{"t":"join","street":"`+seatStreet+`","x":0,"y":0,"look":{"v":1,"hood":true,"vector":{"outfit":{"coat":"patch_hoodie"}}}}`))
	st := kinds(drain(player), "street")
	if len(st) != 1 {
		t.Fatalf("no street frame for the player")
	}
	var saw bool
	for _, p := range st[0]["players"].([]any) {
		pl := p.(map[string]any)
		if pl["id"].(float64) == 1 {
			saw = pl["hood"] == true
		}
	}
	if !saw {
		t.Fatalf("the player should see the team member's hoodie in the street's roster: %v", st[0]["players"])
	}
	joined := kinds(drain(team), "joined")
	if len(joined) != 1 {
		t.Fatalf("the team member should hear the player arrive")
	}
	if _, has := joined[0]["player"].(map[string]any)["hood"]; has {
		t.Fatalf("a player's own look cannot ask for the hoodie: %v", joined[0]["player"])
	}
	// The team member arriving again is heard with it.
	r.join(team, "GA5101HF7F429V6", 0)
	r.join(team, seatStreet, 0)
	again := kinds(drain(player), "joined")
	if len(again) != 1 || again[0]["player"].(map[string]any)["hood"] != true {
		t.Fatalf("the team member's arrival should carry the hoodie, got %v", again)
	}
}

package main

import "testing"

// "Guests may take this" (I1613): the owner opens a thing on their own table to guests. It is a drop that
// stays where it lies, so the first to pick it up has it.

func (r *dropRig) openDrop(cl *Client, c string, n int, extra map[string]any) map[string]any {
	msg := map[string]any{"open": true, "y": 540}
	for k, v := range extra {
		msg[k] = v
	}
	return r.houseDrop(cl, c, n, 1000, msg)
}

func TestTheOwnerOpensAThingOnTheirTableToGuests(t *testing.T) {
	r, ada, bo := houseRig(t)
	got := r.openDrop(ada, "apple", 3, nil)
	if got["status"] != "settled" {
		t.Fatalf("opened: %v", got)
	}
	st := got["stack"].(map[string]any)
	if st["open"] != true || st["x"] != float64(250) || st["y"] != float64(540) || !r.site.drops[0].Open {
		t.Fatalf("it stays where it lies, and the site is told: %v %+v", st, r.site.drops[0])
	}
	if s := only(t, drain(bo), "ground_added")["stack"].(map[string]any); s["open"] != true {
		t.Fatalf("the guest sees it is open: %v", s)
	}
	// Like things dropped by it lie on their own: what lies on the table is what was opened.
	r.houseDrop(ada, "apple", 2, 1005, nil)
	if c := r.site.drops[1]; c.Into != "" || c.Open {
		t.Fatalf("a floor drop does not join it: %+v", c)
	}
	drain(bo)
	// Ada stands right beside it: a floor stack would be held for her, this one is not.
	r.at(bo, "HOUSE_7", 1000, 600)
	r.at(ada, "HOUSE_7", 1000, 600)
	r.settle()
	drain(bo)
	id := st["id"].(string)
	r.do(bo, map[string]any{"t": "ground_pickup", "id": id, "ox": 750})
	// The owner turns the switch off at the same moment: one of the two has it.
	r.do(ada, map[string]any{"t": "ground_pickup", "id": id, "ox": 750})
	r.settle()
	var took, refused int
	for _, cl := range []*Client{ada, bo} {
		for _, f := range drain(cl) {
			if f["t"] != "ground_taken" {
				continue
			}
			if f["status"] == "settled" {
				took++
				if cl != bo || f["item"].(map[string]any)["n"] != float64(3) {
					t.Fatalf("the first to ask has all of it: %v", f)
				}
			} else {
				refused++
			}
		}
	}
	if took != 1 || refused != 1 || r.m.stacks[id] != nil || len(r.site.takes) != 1 {
		t.Fatalf("taken once: took %d refused %d takes %v", took, refused, r.site.takes)
	}
}

func TestOnlyTheOwnerIndoorsOpensAThing(t *testing.T) {
	r, ada, bo := houseRig(t)
	if got := r.openDrop(bo, "apple", 1, nil); got["status"] != "refused" || got["why"] != "open_place" {
		t.Fatalf("a guest opens nothing in someone's home: %v", got)
	}
	// The attic is the owner's alone to pick up from.
	if got := r.openDrop(ada, "apple", 1, map[string]any{"y": 100}); got["why"] != "open_place" {
		t.Fatalf("not in the attic: %v", got)
	}
	if got := r.openDrop(ada, "apple", 1, map[string]any{"float": true}); got["why"] != "open_place" {
		t.Fatalf("nor floating: %v", got)
	}
	r.at(ada, "HOME_7", 900, 600)
	r.settle()
	drain(ada)
	if got := r.openDrop(ada, "apple", 1, nil); got["why"] != "open_place" {
		t.Fatalf("nor outdoors: %v", got)
	}
	if len(r.site.drops) != 0 {
		t.Fatalf("the site was never asked: %+v", r.site.drops)
	}
}

func TestAnOpenedThingStaysOpenOverARestartAndClosesWhenMoved(t *testing.T) {
	r, ada, bo := houseRig(t)
	s := r.m.addRow(dropRow{ID: "drop-00000000000000aa", By: 7, Name: "Ada", Street: dropSiteStreet("HOUSE_7"), X: 250, Y: 540, Open: true, C: "sno_cone_blue", N: 1, At: r.now.Unix() - 7200})
	if s == nil || !s.Open || !s.unlocked {
		t.Fatalf("loaded open: %+v", s)
	}
	// A cone set out on a table does not melt there, as it did not before the switch.
	r.m.melt(s)
	if r.m.stacks[s.ID] != s || s.melting {
		t.Fatalf("it keeps on the table: %+v", s)
	}
	r.site.held = map[string]int{s.ID: 1}
	r.do(ada, map[string]any{"t": "ground_move", "id": s.ID, "x": 1100, "y": 600, "ox": 750})
	r.settle()
	if s.Open || s.view()["open"] != nil || s.X != 350 {
		t.Fatalf("on the floor it is an ordinary stack: %+v", s)
	}
	drain(bo)
	if st := r.m.stateMsg("HOUSE_7"); st["open"] != true {
		t.Fatalf("the game is told this server knows the switch: %v", st["open"])
	}
	if st := r.m.stateMsg("LA5ROPHTK4G31DO"); st["open"] != false {
		t.Fatalf("not on a street: %v", st["open"])
	}
}

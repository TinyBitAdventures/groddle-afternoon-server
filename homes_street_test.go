package main

import (
	"encoding/json"
	"testing"
	"time"
)

type furnCall struct {
	op                  string
	buyer, owner, price int64
	street              string
}

type fakeFurnSite struct {
	calls  []furnCall
	answer furnAnswer
}

func (f *fakeFurnSite) furniture(op string, buyer, owner, price int64, street string) furnAnswer {
	f.calls = append(f.calls, furnCall{op, buyer, owner, price, street})
	return f.answer
}

type homeStreetRig struct {
	hub     *Hub
	m       *homeStreet
	ign     *fakeIgnores
	site    *fakeFurnSite
	pending []func()
	now     time.Time
	timers  []*rigTimer
}

func newHomeStreetRig(t *testing.T) *homeStreetRig {
	r := &homeStreetRig{now: time.Unix(1_700_000_000, 0), ign: &fakeIgnores{ign: map[[2]int64]bool{}}, site: &fakeFurnSite{}}
	saved := modules
	modules = []moduleFactory{
		func(h *Hub) Module {
			r.m = newHomeStreet(h).(*homeStreet)
			r.m.site = r.site
			r.m.spawn = func(fn func()) { r.pending = append(r.pending, fn) }
			return r.m
		},
		func(h *Hub) Module { return r.ign },
	}
	r.hub = NewHub(func() time.Time { return r.now })
	modules = saved
	r.hub.afterFunc = func(d time.Duration, fn func()) func() bool {
		tm := &rigTimer{d: d, fn: fn}
		r.timers = append(r.timers, tm)
		return func() bool { was := !tm.stopped; tm.stopped = true; return was }
	}
	return r
}

// run lets the site answer the purchases waiting, then the hub's After(0).
func (r *homeStreetRig) run() {
	for _, fn := range r.pending {
		fn()
	}
	r.pending = nil
	for _, tm := range append([]*rigTimer{}, r.timers...) {
		if tm.d == 0 && !tm.stopped {
			tm.stopped = true
			tm.fn()
		}
	}
}

func (r *homeStreetRig) do(cl *Client, msg map[string]any) {
	b, _ := json.Marshal(msg)
	r.hub.Handle(cl, b)
}

func (r *homeStreetRig) at(id int64, name, street string) *Client {
	cl := r.hub.Connect(Claims{Sub: id, Name: name})
	r.do(cl, map[string]any{"t": "join", "street": street})
	drain(cl)
	return cl
}

const furnOp = "furn-0123456789abcdef"

func TestFurnitureBuyerMustBeInTheHouse(t *testing.T) {
	r := newHomeStreetRig(t)
	r.at(7, "Ada", "HOUSE_7")
	out := r.at(9, "Bo", "HOME_7")
	in := r.at(10, "Cy", "HOUSE_7")
	own := r.hub.ClientLocked(7)
	cases := []struct {
		cl   *Client
		msg  map[string]any
		why  string
		text string
	}{
		{out, map[string]any{"t": "furn_buy", "owner": 7, "op": furnOp, "price": 100}, "away", furnTextAway},
		{in, map[string]any{"t": "furn_buy", "owner": 7, "op": "furn-xyz", "price": 100}, "bad", furnTextBad},
		{in, map[string]any{"t": "furn_buy", "owner": 7, "op": furnOp, "price": 0}, "bad", furnTextBad},
		{in, map[string]any{"t": "furn_buy", "owner": 7, "op": furnOp, "price": 1_000_000}, "bad", furnTextBad},
		{own, map[string]any{"t": "furn_buy", "owner": 7, "op": furnOp, "price": 100}, "own", furnTextOwn},
	}
	for i, c := range cases {
		r.now = r.now.Add(5 * time.Second)
		r.do(c.cl, c.msg)
		got := kinds(drain(c.cl), "furn_bought")
		if len(got) != 1 || got[0]["status"] != "refused" || got[0]["why"] != c.why || got[0]["text"] != c.text {
			t.Fatalf("case %d: %v", i, got)
		}
	}
	r.ign.ign[[2]int64{7, 10}] = true
	r.now = r.now.Add(5 * time.Second)
	r.do(in, map[string]any{"t": "furn_buy", "owner": 7, "op": furnOp, "price": 100})
	if got := kinds(drain(in), "furn_bought"); len(got) != 1 || got[0]["why"] != "blocked" {
		t.Fatalf("blocked: %v", got)
	}
	if len(r.site.calls) != 0 || len(r.pending) != 0 {
		t.Fatalf("the site was asked: %v", r.site.calls)
	}
}

func TestFurnitureSaleSettlesThroughTheSite(t *testing.T) {
	r := newHomeStreetRig(t)
	owner := r.at(7, "Ada", "HOUSE_7")
	bo := r.at(9, "Bo", "HOUSE_7")
	cy := r.at(10, "Cy", "HOUSE_7")
	r.site.answer = furnAnswer{Status: "settled", Class: "furniture_bed", UID: 4, Price: 1200, X: 610}
	r.do(bo, map[string]any{"t": "furn_buy", "owner": 7, "op": furnOp, "price": 1200})
	// While the site weighs it, nobody else can buy that piece.
	r.do(cy, map[string]any{"t": "furn_buy", "owner": 7, "op": furnOp, "price": 1200})
	if got := kinds(drain(cy), "furn_bought"); len(got) != 1 || got[0]["why"] != "busy" {
		t.Fatalf("second buyer: %v", got)
	}
	r.run()
	if len(r.site.calls) != 1 || r.site.calls[0] != (furnCall{furnOp, 9, 7, 1200, "HOUSE_7"}) {
		t.Fatalf("site calls: %v", r.site.calls)
	}
	got := kinds(drain(bo), "furn_bought")
	if len(got) != 1 || got[0]["status"] != "settled" || got[0]["class"] != "furniture_bed" || got[0]["uid"].(float64) != 4 || got[0]["price"].(float64) != 1200 {
		t.Fatalf("buyer: %v", got)
	}
	sold := kinds(drain(owner), "furn_sold")
	if len(sold) != 1 || sold[0]["buyer"].(map[string]any)["name"] != "Bo" || sold[0]["x"].(float64) != 610 {
		t.Fatalf("owner: %v", sold)
	}
	if gone := kinds(drain(cy), "furn_gone"); len(gone) != 1 || gone[0]["uid"].(float64) != 4 {
		t.Fatalf("others: %v", gone)
	}
	// The piece is free again for the site to refuse.
	if len(r.m.busy) != 0 {
		t.Fatalf("busy left: %v", r.m.busy)
	}
}

func TestFurnitureRefusalsAndSilence(t *testing.T) {
	r := newHomeStreetRig(t)
	r.at(7, "Ada", "HOUSE_7")
	bo := r.at(9, "Bo", "HOUSE_7")
	r.site.answer = furnAnswer{Status: "refused", Why: "price", Text: "Oops, the price appears to have changed underneath you. Please try your purchase again."}
	r.do(bo, map[string]any{"t": "furn_buy", "owner": 7, "op": furnOp, "price": 1100})
	r.run()
	if got := kinds(drain(bo), "furn_bought"); len(got) != 1 || got[0]["why"] != "price" || got[0]["class"] != nil {
		t.Fatalf("price: %v", got)
	}
	r.site.answer = furnAnswer{}
	r.now = r.now.Add(5 * time.Second)
	r.do(bo, map[string]any{"t": "furn_buy", "owner": 7, "op": furnOp, "price": 1200})
	r.run()
	if got := kinds(drain(bo), "furn_bought"); len(got) != 1 || got[0]["why"] != "off" || got[0]["text"] != furnTextOff {
		t.Fatalf("no answer: %v", got)
	}
	r.m.site = nil
	r.now = r.now.Add(5 * time.Second)
	r.do(bo, map[string]any{"t": "furn_buy", "owner": 7, "op": furnOp, "price": 1200})
	if got := kinds(drain(bo), "furn_bought"); len(got) != 1 || got[0]["why"] != "off" {
		t.Fatalf("no site: %v", got)
	}
}

func TestBuyerLeavingFreesThePiece(t *testing.T) {
	r := newHomeStreetRig(t)
	r.at(7, "Ada", "HOUSE_7")
	bo := r.at(9, "Bo", "HOUSE_7")
	r.do(bo, map[string]any{"t": "furn_buy", "owner": 7, "op": furnOp, "price": 1200})
	r.hub.Disconnect(bo)
	if len(r.m.busy) != 0 {
		t.Fatalf("busy after leaving: %v", r.m.busy)
	}
}

func TestHomeRefreshReachesEveryoneAtTheOwnersHome(t *testing.T) {
	r := newHomeStreetRig(t)
	owner := r.at(7, "Ada", "HOME_7")
	street := r.at(9, "Bo", "HOME_7")
	house := r.at(10, "Cy", "HOUSE_7")
	// Note Poles stand on the Tower's floors too.
	tower := r.at(12, "Ed", "TOWER_7_1")
	elsewhere := r.at(11, "Di", "HOME_9")
	r.do(owner, map[string]any{"t": "home_refresh", "what": "poles"})
	r.do(owner, map[string]any{"t": "home_refresh", "what": "everything"})
	for _, cl := range []*Client{street, house, tower} {
		got := kinds(drain(cl), "home_refresh")
		if len(got) != 1 || got[0]["owner"].(float64) != 7 || got[0]["what"] != "poles" {
			t.Fatalf("%d: %v", cl.ID(), got)
		}
	}
	if got := kinds(drain(owner), "home_refresh"); len(got) != 0 {
		t.Fatalf("the sender heard it: %v", got)
	}
	if got := kinds(drain(elsewhere), "home_refresh"); len(got) != 0 {
		t.Fatalf("another home heard it: %v", got)
	}
	// A visitor can only refresh their own home, not someone else's.
	r.do(street, map[string]any{"t": "home_refresh", "what": "tags"})
	if got := kinds(drain(owner), "home_refresh"); len(got) != 0 {
		t.Fatalf("a visitor refreshed the owner's home: %v", got)
	}
}

// G944 (M1, M4): the owner's own changes at home reach everyone there: "yard" the street and the
// house, "home" also the Tower's floors; another owner's home and the sender hear nothing.
func TestHomeRefreshCarriesTheOwnersYardAndHome(t *testing.T) {
	r := newHomeStreetRig(t)
	owner := r.at(7, "Ada", "HOME_7")
	street := r.at(9, "Bo", "HOME_7")
	house := r.at(10, "Cy", "HOUSE_7")
	tower := r.at(11, "Di", "TOWER_7_2")
	elsewhere := r.at(12, "Ed", "TOWER_9_2")
	r.do(owner, map[string]any{"t": "home_refresh", "what": "yard"})
	for _, cl := range []*Client{street, house} {
		got := kinds(drain(cl), "home_refresh")
		if len(got) != 1 || got[0]["what"] != "yard" || got[0]["owner"].(float64) != 7 {
			t.Fatalf("yard %d: %v", cl.ID(), got)
		}
	}
	if got := kinds(drain(tower), "home_refresh"); len(got) != 0 {
		t.Fatalf("yard reached the Tower: %v", got)
	}
	r.now = r.now.Add(5 * time.Second)
	r.do(owner, map[string]any{"t": "home_refresh", "what": "home"})
	for _, cl := range []*Client{street, house, tower} {
		got := kinds(drain(cl), "home_refresh")
		if len(got) != 1 || got[0]["what"] != "home" {
			t.Fatalf("home %d: %v", cl.ID(), got)
		}
	}
	for _, cl := range []*Client{owner, elsewhere} {
		if got := kinds(drain(cl), "home_refresh"); len(got) != 0 {
			t.Fatalf("%d heard it: %v", cl.ID(), got)
		}
	}
	// Find Sellers (Austin 2026-11-29): "boxes" reaches the Tower's floors too, where its boxes sell.
	r.now = r.now.Add(5 * time.Second)
	r.do(owner, map[string]any{"t": "home_refresh", "what": "boxes"})
	for _, cl := range []*Client{house, tower} {
		if got := kinds(drain(cl), "home_refresh"); len(got) != 1 || got[0]["what"] != "boxes" {
			t.Fatalf("boxes %d: %v", cl.ID(), got)
		}
	}
	drain(street)
	// A visitor's "home" refreshes their own home only.
	r.now = r.now.Add(5 * time.Second)
	r.do(tower, map[string]any{"t": "home_refresh", "what": "home"})
	if got := kinds(drain(street), "home_refresh"); len(got) != 0 {
		t.Fatalf("a visitor refreshed the owner's home: %v", got)
	}
}

// #1314 (R34): "home" and "boxes" reach visitors in the owner's apartment, treehouse, upper house
// floors, ground floor, home street, and Tower floors (and "yard" still reaches street, house,
// apartment, and treehouse). Another owner's rooms and the sender hear nothing.
func TestHomeRefreshReachesApartmentTreehouseAndUpperFloors(t *testing.T) {
	r := newHomeStreetRig(t)
	owner := r.at(7, "Ada", "APT_7")
	street := r.at(9, "Bo", "HOME_7")
	ground := r.at(10, "Cy", "HOUSE_7")
	floor1 := r.at(11, "Di", "HOUSE_7_1")
	floor2 := r.at(12, "Ed", "HOUSE_7_2")
	tower0 := r.at(13, "Fi", "TOWER_7_0")
	apt := r.at(14, "Gi", "APT_7")
	tree := r.at(15, "Hi", "TREE_7")
	otherApt := r.at(16, "Io", "APT_9")
	otherTree := r.at(17, "Jo", "TREE_9")
	otherFloor := r.at(18, "Ki", "HOUSE_9_1")

	allHome := []*Client{street, ground, floor1, floor2, tower0, apt, tree}
	others := []*Client{owner, otherApt, otherTree, otherFloor}

	for _, what := range []string{"home", "boxes"} {
		r.now = r.now.Add(5 * time.Second)
		r.do(owner, map[string]any{"t": "home_refresh", "what": what})
		for _, cl := range allHome {
			got := kinds(drain(cl), "home_refresh")
			if len(got) != 1 || got[0]["what"] != what || got[0]["owner"].(float64) != 7 {
				t.Fatalf("%s did not reach %s (%d): %v", what, cl.Street(), cl.ID(), got)
			}
		}
		for _, cl := range others {
			if got := kinds(drain(cl), "home_refresh"); len(got) != 0 {
				t.Fatalf("%s leaked to %s (%d): %v", what, cl.Street(), cl.ID(), got)
			}
		}
	}

	// Verify "yard" still covers HOME_, HOUSE_*, APT_, TREE_ (and does not reach Tower).
	r.now = r.now.Add(5 * time.Second)
	r.do(owner, map[string]any{"t": "home_refresh", "what": "yard"})
	for _, cl := range []*Client{street, ground, floor1, floor2, apt, tree} {
		got := kinds(drain(cl), "home_refresh")
		if len(got) != 1 || got[0]["what"] != "yard" || got[0]["owner"].(float64) != 7 {
			t.Fatalf("yard did not reach %s (%d): %v", cl.Street(), cl.ID(), got)
		}
	}
	for _, cl := range append([]*Client{tower0}, others...) {
		if got := kinds(drain(cl), "home_refresh"); len(got) != 0 {
			t.Fatalf("yard leaked to %s (%d): %v", cl.Street(), cl.ID(), got)
		}
	}
}

// I422 (locations/tower.js is_home): furniture on a Tower floor can be bought by a visitor standing on
// that exact Tower floor; the server forwards the exact street key (TOWER_<owner>_<floor>) to the site,
// broadcasts furn_gone only to that Tower floor, refuses invalid/other-owner Tower streets, and relays
// home_refresh "tags" to Tower floors.
func TestFurnitureSaleOnTowerFloor(t *testing.T) {
	r := newHomeStreetRig(t)
	owner := r.at(7, "Ada", "HOME_7")
	bo := r.at(9, "Bo", "TOWER_7_2")
	cy := r.at(10, "Cy", "TOWER_7_2")
	floor0 := r.at(11, "Di", "TOWER_7_0")
	house := r.at(12, "Ed", "HOUSE_7")
	otherTower := r.at(13, "Fi", "TOWER_9_2")
	badFloor := r.at(14, "Gi", "TOWER_7_9")
	upperHouse := r.at(15, "Hi", "HOUSE_7_1")

	// Settle on TOWER_7_2: forwards exact street key, sends furn_sold to owner, furn_gone only to TOWER_7_2.
	r.site.answer = furnAnswer{Status: "settled", Class: "furniture_chair", UID: 3000004, Price: 750, X: 420}
	r.do(bo, map[string]any{"t": "furn_buy", "owner": 7, "op": furnOp, "price": 750})
	r.run()
	if len(r.site.calls) != 1 || r.site.calls[0] != (furnCall{furnOp, 9, 7, 750, "TOWER_7_2"}) {
		t.Fatalf("site calls: %v", r.site.calls)
	}
	if got := kinds(drain(bo), "furn_bought"); len(got) != 1 || got[0]["status"] != "settled" || got[0]["uid"].(float64) != 3000004 {
		t.Fatalf("buyer: %v", got)
	}
	if sold := kinds(drain(owner), "furn_sold"); len(sold) != 1 || sold[0]["uid"].(float64) != 3000004 || sold[0]["x"].(float64) != 420 {
		t.Fatalf("owner: %v", sold)
	}
	if gone := kinds(drain(cy), "furn_gone"); len(gone) != 1 || gone[0]["uid"].(float64) != 3000004 {
		t.Fatalf("same tower floor bystander: %v", gone)
	}
	for _, bystander := range []*Client{floor0, house, otherTower} {
		if gone := kinds(drain(bystander), "furn_gone"); len(gone) != 0 {
			t.Fatalf("furn_gone leaked to %s: %v", bystander.Street(), gone)
		}
	}

	// Wrong-floor refusal from site (e.g., buyer on TOWER_7_0 tries to buy piece on TOWER_7_2).
	r.now = r.now.Add(5 * time.Second)
	r.site.answer = furnAnswer{Status: "refused", Why: "away", Text: "You need to be on that floor of their Tower to buy that."}
	r.do(floor0, map[string]any{"t": "furn_buy", "owner": 7, "op": furnOp, "price": 750})
	r.run()
	if got := kinds(drain(floor0), "furn_bought"); len(got) != 1 || got[0]["status"] != "refused" || got[0]["why"] != "away" {
		t.Fatalf("wrong floor refusal: %v", got)
	}
	if len(r.site.calls) != 2 || r.site.calls[1].street != "TOWER_7_0" {
		t.Fatalf("expected TOWER_7_0 forwarded to site: %v", r.site.calls)
	}

	// Invalid streets (other owner's tower, out-of-range floor 9, upper house floor) refused locally without calling site.
	for _, cl := range []*Client{otherTower, badFloor, upperHouse} {
		r.now = r.now.Add(5 * time.Second)
		r.do(cl, map[string]any{"t": "furn_buy", "owner": 7, "op": furnOp, "price": 750})
		if got := kinds(drain(cl), "furn_bought"); len(got) != 1 || got[0]["status"] != "refused" || got[0]["why"] != "away" {
			t.Fatalf("%s expected away refusal: %v", cl.Street(), got)
		}
	}
	if len(r.site.calls) != 2 {
		t.Fatalf("invalid streets should not call site: %v", r.site.calls)
	}

	// Self-buy on own Tower floor refused locally.
	ownTower := r.at(7, "Ada", "TOWER_7_2")
	r.now = r.now.Add(5 * time.Second)
	r.do(ownTower, map[string]any{"t": "furn_buy", "owner": 7, "op": furnOp, "price": 750})
	if got := kinds(drain(ownTower), "furn_bought"); len(got) != 1 || got[0]["why"] != "own" {
		t.Fatalf("self-buy on tower: %v", got)
	}

	// home_refresh "tags" reaches visitors on Tower floors too (and not other owners' Towers).
	r.now = r.now.Add(5 * time.Second)
	r.do(ownTower, map[string]any{"t": "home_refresh", "what": "tags"})
	for _, cl := range []*Client{bo, cy, floor0, house} {
		if got := kinds(drain(cl), "home_refresh"); len(got) != 1 || got[0]["what"] != "tags" || got[0]["owner"].(float64) != 7 {
			t.Fatalf("tags refresh did not reach %s: %v", cl.Street(), got)
		}
	}
	if got := kinds(drain(otherTower), "home_refresh"); len(got) != 0 {
		t.Fatalf("tags refresh leaked to other tower: %v", got)
	}
}

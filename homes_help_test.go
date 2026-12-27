package main

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeButler stands in for the site's groddle/v1/ledger/butler.
type fakeButler struct {
	calls  []map[string]any
	answer butlerAnswer
	hold   func()
}

func (f *fakeButler) butler(op string, from, to int64, gave tradeGoods, box []tradeItem, text string) butlerAnswer {
	f.calls = append(f.calls, map[string]any{"op": op, "from": from, "to": to, "gave": gave, "box": box, "text": text})
	if f.hold != nil {
		f.hold()
	}
	return f.answer
}

// helpRig is the homes rig with the help module too, the site faked and its calls run in place.
type helpRig struct {
	*homesRig
	help    *homeHelp
	site    *fakeButler
	pending []func()
}

func newHelpRig(t *testing.T) *helpRig {
	r := &helpRig{homesRig: &homesRig{t: t, now: time.Unix(1_700_000_000, 0), ign: &fakeIgnores{ign: map[[2]int64]bool{}}}, site: &fakeButler{answer: butlerAnswer{Status: "settled"}}}
	savedSecret, savedHelp := homesSecretForTest, homeHelpSecretForTest
	homesSecretForTest, homeHelpSecretForTest = homesTestSecret, homesTestSecret
	saved := modules
	modules = []moduleFactory{
		func(h *Hub) Module { r.m = newHomes(h).(*homes); return r.m },
		func(h *Hub) Module { r.help = newHomeHelp(h).(*homeHelp); return r.help },
		func(h *Hub) Module { return r.ign },
	}
	r.hub = NewHub(func() time.Time { return r.now })
	modules = saved
	homesSecretForTest, homeHelpSecretForTest = savedSecret, savedHelp
	r.hub.afterFunc = func(d time.Duration, fn func()) func() bool {
		tm := &rigTimer{d: d, fn: fn}
		r.timers = append(r.timers, tm)
		return func() bool { was := !tm.stopped; tm.stopped = true; return was }
	}
	r.help.site = r.site
	r.help.spawn = func(fn func()) { r.pending = append(r.pending, fn) }
	n := 0
	r.help.newID = func() string { n++; return strings.Repeat("0", 15) + string(rune('0'+n)) }
	return r
}

// settle runs the site calls waiting, then their answers under the hub lock.
func (r *helpRig) settle() {
	for len(r.pending) > 0 {
		fn := r.pending[0]
		r.pending = r.pending[1:]
		fn()
	}
	r.fire(0)
}

// visiting puts Bo (9) on Ada's (7) home street with Ada there.
func (r *helpRig) visiting() (ada, bo *Client) {
	ada, bo = r.connect(7, "Ada"), r.connect(9, "Bo")
	r.join(ada, home(7))
	r.pass(bo, 7, "Ada", false)
	r.join(bo, home(7))
	drain(ada)
	drain(bo)
	return ada, bo
}

func TestAVisitorLeavesAPackageWithTheButler(t *testing.T) {
	r := newHelpRig(t)
	ada, bo := r.visiting()
	r.do(bo, map[string]any{"t": "butler_leave", "owner": 7, "item": map[string]any{"c": "cherry", "n": 3}, "text": "  For <b>you</b>,\n Ada!  "})
	if got := drain(bo); len(got) != 0 {
		t.Fatalf("nothing until the site answers: %v", got)
	}
	r.settle()
	if len(r.site.calls) != 1 {
		t.Fatalf("one call: %v", r.site.calls)
	}
	c := r.site.calls[0]
	g := c["gave"].(tradeGoods)
	if c["op"] != "butler-0000000000000001" || c["from"] != int64(9) || c["to"] != int64(7) || c["text"] != "For you, Ada!" || len(g.Items) != 1 || g.Items[0].C != "cherry" || g.Items[0].N != 3 || g.Currants != 0 {
		t.Fatalf("the call: %+v", c)
	}
	f := only(t, drain(bo), "butler_left")
	if f["status"] != "settled" || f["op"] != "butler-0000000000000001" || f["owner"] != float64(7) || f["message"] != true || f["item"].(map[string]any)["c"] != "cherry" {
		t.Fatalf("Bo is told: %v", f)
	}
	p := only(t, drain(ada), "butler_parcel")
	if p["from"].(map[string]any)["name"] != "Bo" || p["item"] != true || p["message"] != true {
		t.Fatalf("Ada, online, is told: %v", p)
	}
}

func TestTheButlerTakesOnlyFromItsHomeStreetAndOneVisitorAtATime(t *testing.T) {
	r := newHelpRig(t)
	_, bo := r.visiting()
	cy := r.connect(11, "Cy")
	r.pass(cy, 7, "Ada", false)
	drain(cy)
	// Cy is not on Ada's street.
	r.do(cy, map[string]any{"t": "butler_leave", "owner": 7, "text": "hi"})
	if f := only(t, drain(cy), "butler_left"); f["status"] != "refused" || f["why"] != "away" {
		t.Fatalf("from afar: %v", f)
	}
	r.join(cy, home(7))
	drain(cy)
	drain(bo)
	r.do(bo, map[string]any{"t": "butler_leave", "owner": 7, "text": "first"})
	r.do(cy, map[string]any{"t": "butler_leave", "owner": 7, "text": "second"})
	if f := only(t, drain(cy), "butler_left"); f["why"] != "busy" || f["text"] != "The Butler is talking to somebody else right now." {
		t.Fatalf("busy: %v", f)
	}
	r.settle()
	if f := only(t, drain(bo), "butler_left"); f["status"] != "settled" {
		t.Fatalf("Bo's: %v", f)
	}
	r.now = r.now.Add(10 * time.Second)
	r.do(cy, map[string]any{"t": "butler_leave", "owner": 7, "text": "second"})
	r.settle()
	if f := only(t, drain(cy), "butler_left"); f["status"] != "settled" {
		t.Fatalf("Cy, after: %v", f)
	}
	if len(r.site.calls) != 2 {
		t.Fatalf("two calls: %d", len(r.site.calls))
	}
}

func TestTheButlerRefusesBadParcelsBlockedVisitorsAndWhatTheSiteRefuses(t *testing.T) {
	r := newHelpRig(t)
	_, bo := r.visiting()
	for i, msg := range []map[string]any{
		{"t": "butler_leave", "owner": 7},
		{"t": "butler_leave", "owner": 7, "text": "   "},
		{"t": "butler_leave", "owner": 7, "item": map[string]any{"c": "Cherry!", "n": 1}},
		{"t": "butler_leave", "owner": 7, "item": map[string]any{"c": "cherry", "n": 0}},
		{"t": "butler_leave", "owner": 7, "item": map[string]any{"c": "cherry", "n": 10000}},
		{"t": "butler_leave", "owner": 9, "text": "to myself"},
	} {
		r.now = r.now.Add(10 * time.Second)
		r.do(bo, msg)
		if f := only(t, drain(bo), "butler_left"); f["status"] != "refused" {
			t.Fatalf("%d: %v", i, f)
		}
	}
	r.ign.ign[[2]int64{7, 9}] = true
	r.now = r.now.Add(10 * time.Second)
	r.do(bo, map[string]any{"t": "butler_leave", "owner": 7, "text": "hello"})
	if f := only(t, drain(bo), "butler_left"); f["why"] != "blocked" {
		t.Fatalf("blocked: %v", f)
	}
	delete(r.ign.ign, [2]int64{7, 9})
	if len(r.site.calls) != 0 {
		t.Fatalf("no call for any of those: %v", r.site.calls)
	}
	r.site.answer = butlerAnswer{Status: "refused", Why: "full", Text: "Sorry, I can't carry any more packages."}
	r.now = r.now.Add(10 * time.Second)
	r.do(bo, map[string]any{"t": "butler_leave", "owner": 7, "item": map[string]any{"c": "cherry", "n": 1}})
	r.settle()
	if f := only(t, drain(bo), "butler_left"); f["status"] != "refused" || f["text"] != "Sorry, I can't carry any more packages." {
		t.Fatalf("the site's no: %v", f)
	}
	// No answer at all is a no (the site's op is idempotent, but nobody asks again).
	r.site.answer = butlerAnswer{}
	r.now = r.now.Add(10 * time.Second)
	r.do(bo, map[string]any{"t": "butler_leave", "owner": 7, "text": "anyone?"})
	r.settle()
	if f := only(t, drain(bo), "butler_left"); f["status"] != "refused" || f["why"] != "off" {
		t.Fatalf("no answer: %v", f)
	}
	// Without a site the Butler takes nothing.
	r.help.site = nil
	r.now = r.now.Add(10 * time.Second)
	r.do(bo, map[string]any{"t": "butler_leave", "owner": 7, "text": "anyone?"})
	if f := only(t, drain(bo), "butler_left"); f["why"] != "off" {
		t.Fatalf("no site: %v", f)
	}
}

func TestAButlerMessageIsOneLineOf431(t *testing.T) {
	long := strings.Repeat("é", 500)
	if got := cleanButlerText(long); len([]rune(got)) != 431 {
		t.Fatalf("431 characters: %d", len([]rune(got)))
	}
	if got := cleanButlerText("a\tb\n\nc <script>x</script> d"); got != "a b c x d" {
		t.Fatalf("cleaned: %q", got)
	}
	// "<3" opens no tag: the words after it stay (they were cut to the end of the line).
	for in, want := range map[string]string{
		"I <3 your garden, come by":  "I <3 your garden, come by",
		"look here >:) <3 you >":     "look here >:) <3 you >",
		"5 < 6 > 4":                  "5 < 6 > 4",
		"x <<b>i>y</i> <img src=x o": "x y img src=x o",
	} {
		if got := cleanButlerText(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestAVisitorLeavingFreesTheButler(t *testing.T) {
	r := newHelpRig(t)
	_, bo := r.visiting()
	r.do(bo, map[string]any{"t": "butler_leave", "owner": 7, "text": "brb"})
	r.hub.Disconnect(bo)
	if len(r.help.busy) != 0 {
		t.Fatalf("busy after a disconnect: %v", r.help.busy)
	}
	r.settle() // the answer finds nobody, and nothing breaks
}

func (r *helpRig) tendToken(visitor, owner int64, n string, exp time.Duration) string {
	return signBuddy(homesTestSecret, map[string]any{"k": "home_tend", "sub": visitor, "o": owner, "acts": []map[string]any{{"y": "street", "g": "c1", "p": "1-1", "a": "water", "s": "", "at": 5}}, "iat": r.now.Unix(), "exp": r.now.Add(exp).Unix(), "n": n})
}

func TestTendingReachesTheOwnerAndEveryoneThereOnce(t *testing.T) {
	r := newHelpRig(t)
	ada, bo := r.visiting()
	cy := r.connect(11, "Cy")
	r.pass(cy, 7, "Ada", false)
	r.join(cy, home(7))
	drain(cy)
	drain(ada)
	drain(bo)
	for i, tok := range []string{"nope", r.tendToken(11, 7, "x", time.Minute), r.tendToken(9, 7, "y", -time.Second),
		signBuddy([]byte("another-secret-another-secret-another"), map[string]any{"k": "home_tend", "sub": 9, "o": 7, "acts": []any{map[string]any{"a": "water"}}, "exp": r.now.Add(time.Minute).Unix(), "n": "z"})} {
		r.do(bo, map[string]any{"t": "home_tend_tell", "token": tok})
		if got := buddyKinds(drain(bo)); got != "error:homes" {
			t.Fatalf("token %d: %s", i, got)
		}
	}
	tok := r.tendToken(9, 7, "n1", time.Minute)
	r.do(bo, map[string]any{"t": "home_tend_tell", "token": tok})
	if got := drain(bo); len(got) != 0 {
		t.Fatalf("the tender is not told: %v", got)
	}
	a := only(t, drain(ada), "home_tended")
	acts := a["acts"].([]any)
	if a["owner"] != float64(7) || a["from"].(map[string]any)["name"] != "Bo" || len(acts) != 1 || acts[0].(map[string]any)["a"] != "water" {
		t.Fatalf("Ada: %v", a)
	}
	only(t, drain(cy), "home_tended")
	r.do(bo, map[string]any{"t": "home_tend_tell", "token": tok})
	if got := drain(ada); len(got) != 0 {
		t.Fatalf("a proof works once: %v", got)
	}
}

func TestAHouseWithFourPlayersAndItsOwnerCountsAHostedParty(t *testing.T) {
	r := newHelpRig(t)
	ada := r.connect(7, "Ada")
	r.join(ada, house(7))
	drain(ada)
	var guests []*Client
	for i := int64(0); i < 17; i++ {
		g := r.connect(20+i, "G")
		r.pass(g, 7, "Ada", true)
		drain(g)
		guests = append(guests, g)
	}
	kinds := func() string {
		var out []string
		for _, f := range drain(ada) {
			if f["t"] == "home_hosted" {
				out = append(out, strings.Repeat("3", 1)+map[bool]string{true: "+17", false: ""}[f["seventeen"] == true])
			}
		}
		return strings.Join(out, ",")
	}
	for i := 0; i < 2; i++ {
		r.join(guests[i], house(7))
	}
	if got := kinds(); got != "" {
		t.Fatalf("three players is no party: %s", got)
	}
	r.join(guests[2], house(7))
	if got := kinds(); got != "3" {
		t.Fatalf("four players: %s", got)
	}
	for i := 3; i < 17; i++ {
		r.join(guests[i], house(7))
	}
	if got := kinds(); !strings.HasSuffix(got, "3+17") || strings.Count(got, "+17") != 1 {
		t.Fatalf("eighteen players: %s", got)
	}
	// Without the owner in the house nobody counts anything.
	r.join(ada, home(7))
	drain(ada)
	r.do(guests[0], map[string]any{"t": "leave"})
	r.join(guests[0], house(7))
	if got := kinds(); got != "" {
		t.Fatalf("owner out: %s", got)
	}
}

// fakeVisits stands in for the site's groddle/v1/ledger/butler/visit.
type fakeVisits struct {
	calls  []map[string]any
	answer func(op string, owner, visitor int64) butlerVisitAnswer
}

func (f *fakeVisits) butlerVisit(op string, owner, visitor int64) butlerVisitAnswer {
	f.calls = append(f.calls, map[string]any{"op": op, "owner": owner, "visitor": visitor})
	if f.answer == nil {
		return butlerVisitAnswer{Status: "visited"}
	}
	return f.answer(op, owner, visitor)
}

// withVisits gives the help rig a site that notes visits; the first visitor to come gets an apple.
func (r *helpRig) withVisits() *fakeVisits {
	given := map[int64]bool{}
	f := &fakeVisits{answer: func(op string, owner, visitor int64) butlerVisitAnswer {
		if given[visitor] {
			return butlerVisitAnswer{Status: "visited"}
		}
		given[visitor] = true
		return butlerVisitAnswer{Status: "visited", Gift: &tradeItem{C: "apple", N: 1}, Credit: op}
	}}
	r.help.visits = f
	return f
}

func TestTheButlerHandsAVisitorTheOwnersGiftAndTellsTheOwner(t *testing.T) {
	r := newHelpRig(t)
	site := r.withVisits()
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.join(ada, home(7))
	r.pass(bo, 7, "Ada", false)
	drain(ada)
	drain(bo)
	r.join(bo, home(7))
	if len(r.pending) != 1 || len(site.calls) != 0 {
		t.Fatalf("one call waiting, off the hub lock: %d %v", len(r.pending), site.calls)
	}
	r.settle()
	if len(site.calls) != 1 || site.calls[0]["op"] != "bvisit-0000000000000001" || site.calls[0]["owner"] != int64(7) || site.calls[0]["visitor"] != int64(9) {
		t.Fatalf("the call: %v", site.calls)
	}
	g := only(t, kinds(drain(bo), "butler_gift"), "butler_gift")
	if g["owner"] != float64(7) || g["op"] != "bvisit-0000000000000001" || g["item"].(map[string]any)["c"] != "apple" || g["item"].(map[string]any)["n"] != float64(1) {
		t.Fatalf("Bo gets the gift: %v", g)
	}
	v := only(t, kinds(drain(ada), "butler_visit"), "butler_visit")
	if v["from"].(map[string]any)["name"] != "Bo" || v["gift"] != true {
		t.Fatalf("Ada, online, hears of it: %v", v)
	}
	// Into the house and out again at once: not asked again; after the gap it is, and gives nothing twice.
	r.join(bo, house(7))
	r.join(bo, home(7))
	if len(r.pending) != 0 {
		t.Fatalf("the house is not the Butler's street, and the gap holds: %d", len(r.pending))
	}
	r.now = r.now.Add(butlerVisitGap)
	r.join(bo, "GA5101HF7F429V5")
	r.join(bo, home(7))
	r.settle()
	if len(site.calls) != 2 {
		t.Fatalf("a second visit is noted: %v", site.calls)
	}
	if got := kinds(drain(bo), "butler_gift"); len(got) != 0 {
		t.Fatalf("no second gift: %v", got)
	}
	if v := only(t, kinds(drain(ada), "butler_visit"), "butler_visit"); v["gift"] != false {
		t.Fatalf("the owner hears of the visit without a gift: %v", v)
	}
}

func TestTheButlerGivesWhileTheOwnerIsAwayButNeverToTheOwnerOrTheBlocked(t *testing.T) {
	r := newHelpRig(t)
	site := r.withVisits()
	ada := r.connect(7, "Ada")
	r.join(ada, home(7))
	r.settle()
	if len(site.calls) != 0 {
		t.Fatalf("the owner is no visitor: %v", site.calls)
	}
	r.do(ada, map[string]any{"t": "leave"})
	r.hub.Disconnect(ada)
	bo := r.connect(9, "Bo")
	r.pass(bo, 7, "Ada", false)
	drain(bo)
	r.join(bo, home(7))
	r.settle()
	if g := only(t, kinds(drain(bo), "butler_gift"), "butler_gift"); g["item"].(map[string]any)["c"] != "apple" {
		t.Fatalf("Ada offline, Bo still gets it: %v", g)
	}
	cy := r.connect(11, "Cy")
	r.pass(cy, 7, "Ada", false)
	drain(cy)
	r.ign.ign[[2]int64{7, 11}] = true
	r.join(cy, home(7))
	r.settle()
	if len(site.calls) != 1 {
		t.Fatalf("a blocked visitor is not asked about: %v", site.calls)
	}
	// The site refusing (no Butler) sends nothing.
	site.answer = func(string, int64, int64) butlerVisitAnswer {
		return butlerVisitAnswer{Status: "refused", Why: "no_butler"}
	}
	di := r.connect(12, "Di")
	r.pass(di, 7, "Ada", false)
	drain(di)
	r.join(di, home(7))
	r.settle()
	if got := kinds(drain(di), "butler_gift"); len(got) != 0 || len(site.calls) != 2 {
		t.Fatalf("refused: %v %v", got, site.calls)
	}
}

func TestNoVisitsWithoutTheSite(t *testing.T) {
	r := newHelpRig(t)
	_, bo := r.visiting()
	if len(r.pending) != 0 {
		t.Fatalf("no site, no call: %d", len(r.pending))
	}
	if got := kinds(drain(bo), "butler_gift"); len(got) != 0 {
		t.Fatalf("no gift: %v", got)
	}
}

// G332: bag_butler.js:1013, a wrapped Gift Box goes to the Butler whole.
func TestAVisitorLeavesAWrappedGiftBoxWithTheButler(t *testing.T) {
	r := newHelpRig(t)
	ada, bo := r.visiting()
	r.do(bo, map[string]any{"t": "butler_leave", "owner": 7, "item": map[string]any{"c": "bag_gift_box_wrapped", "n": 1, "ref": "w2", "box": []map[string]any{{"c": "cherry", "n": 3}, {"c": "pick", "n": 1, "r": 40}}}})
	r.settle()
	if len(r.site.calls) != 1 {
		t.Fatalf("one call: %v", r.site.calls)
	}
	c := r.site.calls[0]
	g := c["gave"].(tradeGoods)
	box := c["box"].([]tradeItem)
	if len(g.Items) != 3 || g.Items[0].C != "bag_gift_box" || g.Items[0].N != 1 || g.Items[1].C != "cherry" || g.Items[2].C != "pick" || len(box) != 2 || box[1].R == nil || *box[1].R != 40 {
		t.Fatalf("the box and what is inside: %+v %+v", g, box)
	}
	f := only(t, drain(bo), "butler_left")
	it := f["item"].(map[string]any)
	if f["status"] != "settled" || it["c"] != "bag_gift_box_wrapped" || it["ref"] != "w2" || len(it["box"].([]any)) != 2 {
		t.Fatalf("Bo is told: %v", f)
	}
	only(t, drain(ada), "butler_parcel")

	// Not a box: empty, four stacks, a box inside, a doubled class.
	for _, bad := range [][]map[string]any{
		{},
		{{"c": "a", "n": 1}, {"c": "b", "n": 1}, {"c": "c", "n": 1}, {"c": "d", "n": 1}},
		{{"c": "bag_gift_box", "n": 1}},
		{{"c": "cherry", "n": 1}, {"c": "cherry", "n": 2}},
	} {
		r.now = r.now.Add(butlerEvery * 2) // past the rate limit
		r.do(bo, map[string]any{"t": "butler_leave", "owner": 7, "item": map[string]any{"c": "bag_gift_box_wrapped", "n": 1, "box": bad}})
		if f := only(t, drain(bo), "butler_left"); f["status"] != "refused" || f["why"] != "bad" {
			t.Fatalf("not a box %v: %v", bad, f)
		}
	}
	if len(r.site.calls) != 1 {
		t.Fatalf("no call for a bad box: %d", len(r.site.calls))
	}
}

// G974 (R18): a copy left with a Butler keeps its own wear and words, checked as a trade's
// stack (bag_butler.js leave_package and giveGift moved the itemstack, instance props and all).
func TestAButlerParcelAndGiftCarryTheCopy(t *testing.T) {
	r := newHelpRig(t)
	ada, bo := r.visiting()
	r.do(bo, map[string]any{"t": "butler_leave", "owner": 7, "item": map[string]any{"c": "npc_cubimal_butler", "n": 1, "t": "Rufus"}})
	r.settle()
	if len(r.site.calls) != 1 {
		t.Fatalf("one call: %v", r.site.calls)
	}
	g := r.site.calls[0]["gave"].(tradeGoods)
	if len(g.Items) != 1 || g.Items[0].C != "npc_cubimal_butler" || string(g.Items[0].T) != `"Rufus"` {
		t.Fatalf("the named Cubimal goes with its name: %+v", g)
	}
	only(t, drain(bo), "butler_left")
	only(t, drain(ada), "butler_parcel")

	// A worn pick keeps its wear (at most its capacity); words a class does not keep, or on more than one copy, go.
	for _, c := range []struct {
		item  map[string]any
		r     int
		noTag bool
	}{
		{map[string]any{"c": "pick", "n": 1, "r": 40}, 40, true},
		{map[string]any{"c": "pick", "n": 1, "r": 4000}, 100, true},
		{map[string]any{"c": "cherry", "n": 3, "t": "Rufus"}, -1, true},
		{map[string]any{"c": "npc_cubimal_butler", "n": 2, "t": "Rufus"}, -1, true},
	} {
		r.now = r.now.Add(butlerEvery * 2)
		r.do(bo, map[string]any{"t": "butler_leave", "owner": 7, "item": c.item})
		r.settle()
		it := r.site.calls[len(r.site.calls)-1]["gave"].(tradeGoods).Items[0]
		if (c.r < 0) != (it.R == nil) || (it.R != nil && *it.R != c.r) || (c.noTag && it.T != nil) {
			t.Fatalf("%v went as %+v", c.item, it)
		}
		drain(bo)
		drain(ada)
	}

	// Inside a wrapped box too.
	r.now = r.now.Add(butlerEvery * 2)
	r.do(bo, map[string]any{"t": "butler_leave", "owner": 7, "item": map[string]any{"c": "bag_gift_box_wrapped", "n": 1, "box": []map[string]any{{"c": "npc_cubimal_butler", "n": 1, "t": "Rufus"}, {"c": "cherry", "n": 2, "t": "x"}}}})
	r.settle()
	box := r.site.calls[len(r.site.calls)-1]["box"].([]tradeItem)
	if len(box) != 2 || string(box[0].T) != `"Rufus"` || box[1].T != nil {
		t.Fatalf("the box keeps the name inside: %+v", box)
	}

	// The owner's gift for visitors: the copy the site hands over reaches the visitor as it is.
	r2 := newHelpRig(t)
	r2.help.visits = &fakeVisits{answer: func(op string, owner, visitor int64) butlerVisitAnswer {
		return butlerVisitAnswer{Status: "visited", Gift: &tradeItem{C: "npc_cubimal_butler", N: 1, T: []byte(`"Rufus"`)}, Credit: op}
	}}
	_, cy := r2.visiting()
	r2.settle()
	gift := only(t, kinds(drain(cy), "butler_gift"), "butler_gift")["item"].(map[string]any)
	if gift["c"] != "npc_cubimal_butler" || gift["t"] != "Rufus" {
		t.Fatalf("the visitor gets the named Cubimal: %v", gift)
	}
}

func (r *helpRig) iconToken(actor, owner int64, n string, exp time.Duration) string {
	return signBuddy(homesTestSecret, map[string]any{"k": "home_icon", "sub": actor, "o": owner, "act": map[string]any{"id": "icon-0123456789abcdef", "i": "icon3", "pl": "street", "a": "tithe", "n": 15, "t": actor, "at": 5, "x": "dropped"}, "iat": r.now.Unix(), "exp": r.now.Add(exp).Unix(), "n": n})
}

// #697: a use of a Giant Icon placed in a home (the site's HomeIcons) reaches its owner and everyone there once.
func TestAnIconUseReachesTheOwnerAndEveryoneThereOnce(t *testing.T) {
	r := newHelpRig(t)
	ada, bo := r.visiting()
	cy := r.connect(11, "Cy")
	r.pass(cy, 7, "Ada", false)
	r.join(cy, home(7))
	drain(cy)
	drain(ada)
	drain(bo)
	for i, tok := range []string{r.iconToken(11, 7, "a", time.Minute), r.iconToken(9, 7, "b", -time.Minute), r.tendToken(9, 7, "c", time.Minute),
		signBuddy([]byte("another-secret-another-secret-another"), map[string]any{"k": "home_icon", "sub": 9, "o": 7, "act": map[string]any{"a": "tithe"}, "exp": r.now.Add(time.Minute).Unix(), "n": "z"})} {
		r.do(bo, map[string]any{"t": "home_icon_tell", "token": tok})
		if got := buddyKinds(drain(bo)); got != "error:homes" {
			t.Fatalf("token %d: %s", i, got)
		}
	}
	tok := r.iconToken(9, 7, "n1", time.Minute)
	r.do(bo, map[string]any{"t": "home_icon_tell", "token": tok})
	if got := drain(bo); len(got) != 0 {
		t.Fatalf("the one who used it is not told: %v", got)
	}
	a := only(t, drain(ada), "home_iconed")
	act := a["act"].(map[string]any)
	if a["owner"] != float64(7) || a["from"].(map[string]any)["name"] != "Bo" || act["i"] != "icon3" || act["n"] != float64(15) || act["t"] != float64(9) || act["x"] != nil {
		t.Fatalf("Ada: %v", a)
	}
	only(t, drain(cy), "home_iconed")
	r.do(bo, map[string]any{"t": "home_icon_tell", "token": tok})
	if got := drain(ada); len(got) != 0 {
		t.Fatalf("a proof works once: %v", got)
	}
	// The owner's own use reaches the visitors there, not the owner twice.
	r.do(ada, map[string]any{"t": "home_icon_tell", "token": r.iconToken(7, 7, "n2", time.Minute)})
	if got := drain(ada); len(got) != 0 {
		t.Fatalf("the owner is not told their own use: %v", got)
	}
	only(t, drain(bo), "home_iconed")
	only(t, drain(cy), "home_iconed")
}

// Apartment keys (2026-11-30): a key-holder tending the apartment balcony's gardens is heard in the apartment too.
func TestTendingReachesTheApartment(t *testing.T) {
	r := newHelpRig(t)
	ada, bo := r.visiting()
	di := r.connect(12, "Di")
	r.do(di, map[string]any{"t": "home_pass", "token": signBuddy(homesTestSecret, map[string]any{"k": "home", "sub": 12, "o": 7, "name": "Ada", "key": 0, "aptKey": 1, "iat": r.now.Unix(), "exp": r.now.Add(30 * time.Minute).Unix()})})
	r.join(di, "APT_7")
	drain(di)
	drain(ada)
	drain(bo)
	r.do(bo, map[string]any{"t": "home_tend_tell", "token": r.tendToken(9, 7, "apt1", time.Minute)})
	only(t, drain(ada), "home_tended")
	only(t, drain(di), "home_tended")
}

// Tending in a treehouse's garden is told to those in that very treehouse, the first ("tree") as any other, and
// to nobody on the home street, in the house or in the apartment.
func TestTendingReachesTheTreehouse(t *testing.T) {
	r := newHelpRig(t)
	ada, bo := r.visiting()
	in := map[string]*Client{}
	for i, street := range []string{"TREE_7", "TREE_7_1", "APT_7", "HOUSE_7", "HOME_7"} {
		cl := r.connect(int64(12+i), "V"+strconv.Itoa(i))
		r.do(cl, map[string]any{"t": "home_pass", "token": signBuddy(homesTestSecret, map[string]any{"k": "home", "sub": cl.ID(), "o": 7, "name": "Ada", "key": 1, "aptKey": 1, "iat": r.now.Unix(), "exp": r.now.Add(30 * time.Minute).Unix()})})
		r.join(cl, street)
		if cl.Street() != street {
			t.Fatalf("into %s: %q", street, cl.Street())
		}
		in[street] = cl
	}
	for i, c := range []struct{ yard, heard string }{{"tree", "TREE_7"}, {"tree:1", "TREE_7_1"}} {
		drain(ada)
		for _, cl := range in {
			drain(cl)
		}
		acts := []map[string]any{{"y": c.yard, "g": "c1", "p": "1-1", "a": "water", "s": "", "at": 5}}
		r.do(bo, map[string]any{"t": "home_tend_tell", "token": signBuddy(homesTestSecret, map[string]any{"k": "home_tend", "sub": 9, "o": 7, "acts": acts, "iat": r.now.Unix(), "exp": r.now.Add(time.Minute).Unix(), "n": "tree" + strconv.Itoa(i)})})
		only(t, drain(ada), "home_tended")
		for street, cl := range in {
			if got := len(kinds(drain(cl), "home_tended")); (got == 1) != (street == c.heard) || got > 1 {
				t.Errorf("%s: %s hears it %d times", c.yard, street, got)
			}
		}
	}
}

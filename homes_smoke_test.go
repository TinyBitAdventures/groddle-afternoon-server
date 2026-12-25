package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"
)

// Chimney smoke (I766): who is told whose chimney is lit, and that nothing tells a hidden or blocked
// owner from one who is not there.

const smokeBlock = "GQRMM1100BLOCK1"

// smokeRig is presence.go beside the real buddy lists and the real lots table, on a manual clock.
type smokeRig struct {
	*buddyRig
	q    *quarter
	site *fakeQuarterSite
}

func newSmokeRig(t *testing.T, rows ...quarterRow) *smokeRig {
	r := &smokeRig{buddyRig: &buddyRig{t: t, now: time.Unix(1_700_000_000, 0)}, site: newFakeQuarterSite()}
	for _, row := range rows {
		r.site.rows[fmt.Sprintf("%s#%d", row.Street, row.Lot)] = row
	}
	savedSecret, saved := buddySecretForTest, modules
	buddySecretForTest = buddyTestSecret
	modules = []moduleFactory{
		func(h *Hub) Module { r.m = newBuddies(h).(*buddies); return r.m },
		newPresence,
		func(h *Hub) Module { r.q = newQuarter(h).(*quarter); return r.q },
	}
	r.hub = NewHub(func() time.Time { return r.now })
	modules, buddySecretForTest = saved, savedSecret
	r.hub.afterFunc = func(d time.Duration, fn func()) func() bool {
		tm := &rigTimer{d: d, fn: fn}
		r.timers = append(r.timers, tm)
		return func() bool { was := !tm.stopped; tm.stopped = true; return was }
	}
	r.q.site = r.site
	r.q.spawn = func(fn func()) { fn() }
	r.q.load()
	r.fire(0)
	return r
}

// settle runs presence.go's flush.
func (r *smokeRig) settle() { r.fire(presenceSettle) }

// in connects a character with their (empty, or blocking) list in, as the game does.
func (r *smokeRig) in(id int64, name string, blocks ...int64) *Client {
	cl := r.connect(id, name)
	r.watch(cl, nil, nil, blocks)
	r.settle()
	drain(cl)
	return cl
}

func (r *smokeRig) hide(id int64, off bool) {
	r.t.Helper()
	body, _ := json.Marshal(map[string]any{"player": id, "off": off})
	if code, _ := presenceHideService(r.hub, body); code != http.StatusOK {
		r.t.Fatalf("presence_hide %d", code)
	}
}

func smokes(cl *Client) string {
	out := ""
	for _, f := range kinds(drain(cl), "home_smoke") {
		b, _ := json.Marshal(f)
		out += string(b) + "\n"
	}
	return out
}

func (r *smokeRig) want(cl *Client, step, want string) {
	r.t.Helper()
	r.settle()
	if got := smokes(cl); got != want {
		r.t.Fatalf("%s: got %q, want %q", step, got, want)
	}
}

const (
	home7On  = `{"on":true,"street":"HOME_7","t":"home_smoke"}` + "\n"
	home7Off = `{"on":false,"street":"HOME_7","t":"home_smoke"}` + "\n"
)

func lotsLine(lots string) string {
	return `{"lots":[` + lots + `],"street":"` + smokeBlock + `","t":"home_smoke"}` + "\n"
}

func TestAChimneySmokesWhileItsOwnerIsSignedInAnywhere(t *testing.T) {
	r := newSmokeRig(t)
	bo := r.in(9, "Bo")
	r.join(bo, home(7))
	r.want(bo, "nobody home", home7Off)
	ada := r.in(7, "Ada")
	r.want(bo, "she signs in", home7On)
	r.join(ada, "GLI32HBOUTD1GQV")
	r.want(bo, "she walks elsewhere", "")
	r.hub.Disconnect(ada)
	r.want(bo, "a dropped socket has its grace", "")
	r.now = r.now.Add(presenceGrace + time.Second)
	r.fire(presenceGrace + time.Millisecond)
	r.want(bo, "she is gone", home7Off)
	r.in(7, "Ada")
	r.want(bo, "she is back", home7On)
	r.join(bo, "GLI32HBOUTD1GQV")
	r.want(bo, "an ordinary street has no chimneys", "")
	r.join(bo, home(7))
	r.want(bo, "told again on a join", home7On)
}

// The roof over a house's rooms has the chimney too, so a visitor on it is told as on the street outside.
func TestInsideTheirHouseTooOnEveryFloor(t *testing.T) {
	r := newSmokeRig(t)
	bo := r.in(9, "Bo")
	for _, street := range []string{house(7), houseStreet(7, 1)} {
		r.join(bo, street)
		r.want(bo, street+", nobody home", home7Off)
	}
	ada := r.in(7, "Ada")
	r.want(bo, "she signs in", home7On)
	r.join(bo, house(7))
	r.want(bo, "down to the ground floor", home7On)
	r.join(ada, houseStreet(7, 1))
	r.want(ada, "her own, never sent", "")
	r.hide(7, true)
	r.want(bo, "Appear offline goes on", home7Off)
}

func TestYourOwnChimneyIsNeverSent(t *testing.T) {
	r := newSmokeRig(t, quarterRow{Street: smokeBlock, Lot: 1105, Owner: 7, Name: "Ada"}, quarterRow{Street: smokeBlock, Lot: 1125, Owner: 9, Name: "Bo"})
	ada := r.in(7, "Ada")
	r.join(ada, home(7))
	r.want(ada, "her own street", "")
	r.join(ada, house(7))
	r.want(ada, "her own house", "")
	r.join(ada, smokeBlock)
	r.want(ada, "her own lot", lotsLine(""))
	r.in(9, "Bo")
	r.want(ada, "a neighbour signs in", lotsLine("1125"))
}

func TestABlockLightsTheLotsOfThoseSignedIn(t *testing.T) {
	r := newSmokeRig(t,
		quarterRow{Street: smokeBlock, Lot: 1105, Owner: 7, Name: "Ada"},
		quarterRow{Street: smokeBlock, Lot: 1165, Owner: 7, Name: "Ada"},
		quarterRow{Street: smokeBlock, Lot: 1125, Owner: 11, Name: "Cy"},
		quarterRow{Street: treeBlock, Lot: 1115, Owner: 7, Name: "Ada"},
		quarterRow{Street: "GDOBRLULU2V24DS", Lot: 110, Owner: 7, Name: "Ada"},
	)
	bo := r.in(9, "Bo")
	r.join(bo, smokeBlock)
	r.want(bo, "nobody", lotsLine(""))
	r.in(7, "Ada")
	r.want(bo, "both her lots", lotsLine("1105,1165"))
	r.in(11, "Cy")
	r.want(bo, "and Cy's", lotsLine("1105,1125,1165"))
	// Sold: an empty lot never smokes.
	r.hub.mu.Lock()
	r.q.setTable([]quarterRow{{Street: smokeBlock, Lot: 1105, Owner: 7, Name: "Ada"}}, true)
	r.q.ownersChanged()
	r.hub.mu.Unlock()
	r.want(bo, "sold", lotsLine("1105"))
	r.join(bo, treeBlock)
	r.settle()
	if got := smokes(bo); got != `{"lots":[],"street":"`+treeBlock+`","t":"home_smoke"}`+"\n" {
		t.Fatalf("the treehouse she sold: %q", got)
	}
	r.join(bo, "GDOBRLULU2V24DS")
	r.want(bo, "an apartment floor has no chimneys", "")
}

// Everything a viewer hears, from an owner's arrival to well after they have gone, is the same to the
// byte whether that owner is not there at all, has Appear offline on, or has a block with the viewer.
func TestAHiddenOrBlockedOwnerLooksExactlyLikeNobody(t *testing.T) {
	run := func(owner func(r *smokeRig) (*Client, func()), viewerBlocks ...int64) string {
		r := newSmokeRig(t, quarterRow{Street: smokeBlock, Lot: 1105, Owner: 7, Name: "Ada"})
		heard := ""
		hear := func(cl *Client, step string) {
			r.settle()
			b, _ := json.Marshal(drain(cl))
			heard += step + " " + string(b) + "\n"
		}
		bo := r.connect(9, "Bo")
		r.join(bo, home(7))
		hear(bo, "before his own list is in")
		r.watch(bo, nil, nil, viewerBlocks)
		hear(bo, "home street")
		var ada *Client
		var list func()
		if owner != nil {
			ada, list = owner(r)
		}
		hear(bo, "her socket is in, her list not yet")
		if list != nil {
			list()
		}
		hear(bo, "her list is in")
		r.join(bo, smokeBlock)
		hear(bo, "block")
		r.join(bo, house(7))
		hear(bo, "inside the house")
		r.join(bo, home(7))
		hear(bo, "home street again")
		if ada != nil {
			r.hub.Disconnect(ada)
		}
		hear(bo, "her grace")
		r.join(bo, smokeBlock)
		hear(bo, "block in her grace")
		r.now = r.now.Add(presenceGrace + time.Second)
		r.fire(presenceGrace + time.Millisecond)
		hear(bo, "gone")
		return heard
	}
	nobody := run(nil)
	hidden := func(r *smokeRig) (*Client, func()) {
		cl := r.hub.Connect(Claims{Sub: 7, Name: "Ada", Off: true, Iat: r.now.Unix()})
		return cl, func() { r.watch(cl, nil, nil, nil) }
	}
	blocks := func(r *smokeRig) (*Client, func()) {
		cl := r.connect(7, "Ada")
		return cl, func() { r.watch(cl, nil, nil, []int64{9}) }
	}
	open := func(r *smokeRig) (*Client, func()) {
		cl := r.connect(7, "Ada")
		return cl, func() { r.watch(cl, nil, nil, nil) }
	}
	webOnly := func(r *smokeRig) (*Client, func()) { return nil, func() { r.hide(7, false) } }
	if got := run(hidden); got != nobody {
		t.Fatalf("Appear offline shows:\n%s\nwant\n%s", got, nobody)
	}
	if got := run(blocks); got != nobody {
		t.Fatalf("her block shows:\n%s\nwant\n%s", got, nobody)
	}
	if got := run(open, 7); got != nobody {
		t.Fatalf("his block shows:\n%s\nwant\n%s", got, nobody)
	}
	if got := run(webOnly); got != nobody {
		t.Fatalf("a setting changed while away shows:\n%s\nwant\n%s", got, nobody)
	}
	if got := run(open); got == nobody {
		t.Fatal("an ordinary owner should light her chimney")
	}
}

func TestHidingOrBlockingPutsTheSmokeOut(t *testing.T) {
	r := newSmokeRig(t)
	bo := r.in(9, "Bo")
	ada := r.in(7, "Ada")
	r.join(bo, home(7))
	r.want(bo, "lit", home7On)
	r.hide(7, true)
	r.want(bo, "Appear offline goes on", home7Off)
	r.hide(7, false)
	r.want(bo, "and off again", home7On)
	r.watch(ada, nil, nil, []int64{9})
	r.want(bo, "she blocks him", home7Off)
	r.watch(ada, nil, nil, nil)
	r.want(bo, "and unblocks him", home7On)
	r.watch(bo, nil, nil, []int64{7})
	r.want(bo, "he blocks her", home7Off)
	r.watch(bo, nil, nil, nil)
	r.want(bo, "and unblocks her", home7On)
	// Hidden from the website in the moments after her socket dropped: out at once.
	r.hub.Disconnect(ada)
	r.want(bo, "her grace", "")
	r.hide(7, true)
	r.hub.mu.Lock()
	r.hub.provided["presence.changed"].(func())()
	r.hub.mu.Unlock()
	r.want(bo, "hidden in her grace", home7Off)
}

// A reload replaces the socket: the smoke neither stops nor blinks while the new one's list comes.
func TestAReloadDoesNotBlink(t *testing.T) {
	r := newSmokeRig(t)
	bo := r.in(9, "Bo")
	ada := r.in(7, "Ada")
	r.join(bo, home(7))
	r.want(bo, "lit", home7On)
	r.hub.Disconnect(ada)
	r.settle()
	again := r.connect(7, "Ada")
	r.want(bo, "her new socket", "")
	r.watch(again, nil, nil, nil)
	r.want(bo, "and its list", "")
}

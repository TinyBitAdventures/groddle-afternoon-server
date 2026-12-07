package main

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeGiftLedger is the site's ledger/event-gift: one give per op.
type fakeGiftLedger struct {
	ops   map[string]map[string]any
	calls int
	fail  bool
}

func (f *fakeGiftLedger) call(route string, payload any) ledgerAnswer {
	f.calls++
	if (route != ledgerRouteEventGift && route != ledgerRouteEventCake) || f.fail {
		return ledgerAnswer{}
	}
	p := payload.(map[string]any)
	op := p["op"].(string)
	if f.ops == nil {
		f.ops = map[string]map[string]any{}
	}
	if _, ok := f.ops[op]; !ok {
		f.ops[op] = p
	}
	return ledgerAnswer{Status: "settled"}
}

type bdayRig struct {
	*spaceRig
	b   *birthday
	led *fakeGiftLedger
}

func newBdayRig(t *testing.T) *bdayRig {
	r := &bdayRig{spaceRig: newSpaceRig(t, newBirthday)}
	r.b = r.hub.birthdayOf()
	if r.b == nil {
		t.Fatal("no birthday module")
	}
	r.led = &fakeGiftLedger{}
	r.b.ledger = r.led
	r.b.spawn = func(fn func()) { fn() }
	return r
}

func (r *bdayRig) start(body string) map[string]any {
	r.t.Helper()
	code, out := bdayStartService(r.hub, []byte(body))
	if code != 200 {
		r.t.Fatalf("start: %d %v", code, out)
	}
	b, _ := json.Marshal(out)
	var m map[string]any
	json.Unmarshal(b, &m)
	return m
}

// gift takes c and runs the ledger's answer (h.After(0)).
func (r *bdayRig) gift(cl *Client, c string) {
	r.do(cl, map[string]any{"t": "bday_gift", "c": c})
	r.settle()
}

func bdayOf(t *testing.T, msgs []map[string]any) map[string]any {
	t.Helper()
	return one2(t, msgs, "bday_event")
}

func TestBirthdayCapturesEveryoneOnlineAtTheStart(t *testing.T) {
	r := newBdayRig(t)
	a, b, c := r.threesome()
	out := r.start(`{"name":"Flask","message":"Have a lovely day","by":"Austin"}`)
	if out["status"] != "started" || out["captured"].(float64) != 3 {
		t.Fatalf("start: %v", out)
	}
	ev := out["event"].(map[string]any)
	street := ev["street"].(string)
	if !strings.HasPrefix(street, partySpaceStreet) || len(street) != len(partySpaceStreet)+16 {
		t.Fatalf("street %q is not a Party Space instance", street)
	}
	if ev["left_ms"].(float64) != float64(10*time.Minute/time.Millisecond) || ev["minutes"].(float64) != 10 {
		t.Fatalf("10 minutes by default: %v %v", ev["left_ms"], ev["minutes"])
	}
	for _, cl := range []*Client{a, b, c} {
		m := bdayOf(t, drain(cl))
		if m["capture"] != true || m["why"] != "started" || m["event"].(map[string]any)["name"] != "Flask" {
			t.Fatalf("%s not captured: %v", cl.Name(), m)
		}
	}
	// Cy is in no party, yet the Party Spaces gate lets the event's street through to the birthday's gate.
	r.join(c, street)
	if c.Street() != street {
		t.Fatalf("Cy could not go in: %v", drain(c))
	}
	// A second start while it runs is refused, and says what is going.
	if again := r.start(`{"name":"Bo"}`); again["status"] != "going" {
		t.Fatalf("second start: %v", again)
	}
}

func TestBirthdayCapturesASignInDuringTheEvent(t *testing.T) {
	r := newBdayRig(t)
	r.start(`{"name":"Flask"}`)
	d := r.connect(4, "Dee")
	m := bdayOf(t, drain(d))
	if m["capture"] != true || m["why"] != "connect" || m["left"] != false {
		t.Fatalf("a sign-in mid-event is captured: %v", m)
	}
}

func TestBirthdayLeavingIsForGoodEvenAfterAReconnect(t *testing.T) {
	r := newBdayRig(t)
	a := r.connect(1, "Ada")
	out := r.start(`{"name":"Flask"}`)
	street := out["event"].(map[string]any)["street"].(string)
	r.join(a, street)
	drain(a)
	r.do(a, map[string]any{"t": "bday_leave"})
	if a.Street() != "" {
		t.Fatal("leaving takes them off the event's street")
	}
	m := bdayOf(t, drain(a))
	if m["capture"] != false || m["left"] != true || m["why"] != "left" {
		t.Fatalf("left: %v", m)
	}
	r.join(a, street)
	msgs := drain(a)
	if a.Street() == street || len(kinds(msgs, "error")) != 1 || kinds(msgs, "error")[0]["code"] != "bday_left" {
		t.Fatalf("the door refuses: %v", msgs)
	}
	// A reconnect (a reload) is not captured again.
	a2 := r.connect(1, "Ada")
	m = bdayOf(t, drain(a2))
	if m["capture"] != false || m["left"] != true {
		t.Fatalf("reconnect after leaving: %v", m)
	}
}

func TestBirthdayWarnsAtFiveAndOneMinuteAndPutsEveryoneOutAtTheEnd(t *testing.T) {
	r := newBdayRig(t)
	a, b := r.connect(1, "Ada"), r.connect(2, "Bo")
	r.join(b, "GSTREET1")
	out := r.start(`{"name":"Flask","minutes":30}`)
	street := out["event"].(map[string]any)["street"].(string)
	r.join(a, street)
	drain(a)
	drain(b)
	if r.fire(25*time.Minute) != 1 {
		t.Fatal("no five-minute warning timer")
	}
	m := bdayOf(t, drain(a))
	if m["why"] != "warning" || m["text"] != bdayTextWarning5 {
		t.Fatalf("5 min: %v", m)
	}
	if len(kinds(drain(b), "bday_event")) != 0 {
		t.Fatal("the warning is for those in the room")
	}
	if r.fire(29*time.Minute) != 1 {
		t.Fatal("no one-minute warning timer")
	}
	if m := bdayOf(t, drain(a)); m["text"] != bdayTextWarning1 {
		t.Fatalf("1 min: %v", m)
	}
	if r.fire(30*time.Minute) != 1 {
		t.Fatal("no end timer")
	}
	for _, cl := range []*Client{a, b} {
		m := bdayOf(t, drain(cl))
		if m["event"] != nil || m["why"] != "ended" {
			t.Fatalf("%s: %v", cl.Name(), m)
		}
	}
	if a.Street() != "" {
		t.Fatal("the end puts everyone in the room out")
	}
	if code, _ := bdayEndService(r.hub, []byte(`{}`)); code != 200 || r.b.ev != nil {
		t.Fatal("ended")
	}
	// A sign-in after the end is not captured; a page that kept the event asks and hears there is none.
	e := r.connect(5, "Eve")
	if len(kinds(drain(e), "bday_event")) != 0 {
		t.Fatal("nothing after the end")
	}
	r.do(e, map[string]any{"t": "bday_sync"})
	if m := bdayOf(t, drain(e)); m["event"] != nil {
		t.Fatalf("sync after the end: %v", m)
	}
}

func TestBirthdayLengthsAndTheWarningsScale(t *testing.T) {
	r := newBdayRig(t)
	a := r.connect(1, "Ada")
	out := r.start(`{"name":"Flask","minutes":5}`)
	street := out["event"].(map[string]any)["street"].(string)
	r.join(a, street)
	drain(a)
	// A 5-minute party: no five-minute warning, the one-minute one, then the end.
	if n := r.fire(4 * time.Minute); n != 1 {
		t.Fatalf("timers due by 4 min: %d", n)
	}
	if m := bdayOf(t, drain(a)); m["text"] != bdayTextWarning1 {
		t.Fatalf("only the 1-minute warning: %v", m)
	}
	r.fire(5 * time.Minute)
	drain(a)
	if r.b.ev != nil {
		t.Fatal("over at 5 minutes")
	}
	// Only the console's lengths; anything else is 10.
	for in, want := range map[string]float64{`15`: 15, `30`: 30, `7`: 10, `600`: 10, `0`: 10} {
		ev := r.start(`{"name":"Flask","minutes":` + in + `}`)["event"].(map[string]any)
		if ev["minutes"].(float64) != want {
			t.Fatalf("minutes %s: %v", in, ev["minutes"])
		}
		bdayEndService(r.hub, []byte(`{}`))
	}
	// The console's status names who is inside.
	r.start(`{"name":"Flask"}`)
	r.join(a, r.b.ev.Street)
	_, st := bdayStatusService(r.hub, []byte(`{}`))
	if g := st.(map[string]any)["guests"].([]string); len(g) != 1 || g[0] != "Ada" {
		t.Fatalf("guests: %v", st)
	}
}

func TestBirthdayGiftsOncePerPlayerThroughTheLedger(t *testing.T) {
	r := newBdayRig(t)
	a, b, c := r.connect(1, "Ada"), r.connect(2, "Bo"), r.connect(3, "Cy")
	out := r.start(`{"name":"Flask","gifts":[{"c":"pumpkin_pie","n":1},{"c":"bubble_tea","n":2}]}`)
	street := out["event"].(map[string]any)["street"].(string)
	r.join(a, street)
	r.join(b, street)
	drain(a)
	drain(b)
	drain(c)
	r.gift(a, "pumpkin_pie")
	give := one2(t, drain(a), "admin_give")
	op := give["op"].(string)
	if !adminGiveOpRe.MatchString(op) || r.led.ops[op] == nil || r.led.ops[op]["id"].(int64) != 1 {
		t.Fatalf("the give went through the ledger: %v %v", give, r.led.ops)
	}
	items := give["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["c"] != "pumpkin_pie" {
		t.Fatalf("items: %v", items)
	}
	// Again: refused, the ledger not asked.
	calls := r.led.calls
	r.gift(a, "pumpkin_pie")
	if ref := one2(t, drain(a), "bday_gift_refused"); ref["why"] != "taken" || r.led.calls != calls {
		t.Fatalf("twice: %v", ref)
	}
	// Bo takes the same gift: per player, not first come first served.
	r.gift(b, "pumpkin_pie")
	if g := one2(t, drain(b), "admin_give"); g["op"] == op {
		t.Fatal("each player's take is its own op")
	}
	// Not on the list; not in the room.
	r.gift(a, "npc_cubimal_factorydefect_chick")
	if ref := one2(t, drain(a), "bday_gift_refused"); ref["why"] != "gift" {
		t.Fatalf("off the list: %v", ref)
	}
	r.gift(c, "bubble_tea")
	if ref := one2(t, drain(c), "bday_gift_refused"); ref["why"] != "room" {
		t.Fatalf("outside: %v", ref)
	}
	// The op is the same for the same event, player and class (the site gives it once).
	if bdayGiftOp(r.b.ev.ID, 1, "pumpkin_pie") != op {
		t.Fatal("op is stable")
	}
	// A reconnect says what was taken.
	m := bdayOf(t, drain(r.connect(1, "Ada")))
	if tk := m["taken"].([]any); len(tk) != 1 || tk[0] != "pumpkin_pie" {
		t.Fatalf("taken: %v", m)
	}
	// A failed ledger call takes nothing.
	r.led.fail = true
	a = r.hub.ClientLocked(1)
	r.join(a, street)
	drain(a)
	r.gift(a, "bubble_tea")
	if ref := one2(t, drain(a), "bday_gift_refused"); ref["why"] != "ledger" || r.b.ev.Taken[1]["bubble_tea"] {
		t.Fatalf("ledger down: %v", ref)
	}
}

func TestBirthdayDedicationIsPlainTextAndOnlyTheSiteCanStartIt(t *testing.T) {
	r := newBdayRig(t)
	out := r.start(`{"name":"<b>Fl\u0000ask</b> & \"co\"","message":"<script>alert(1)</script>\nhi"}`)
	ev := out["event"].(map[string]any)
	if ev["name"] != "bFlask/b co" || ev["message"] != "scriptalert(1)/script hi" {
		t.Fatalf("cleaned: %q %q", ev["name"], ev["message"])
	}
	if got := bdayClean(strings.Repeat("x", 80), bdayNameMax); len([]rune(got)) != bdayNameMax {
		t.Fatalf("capped: %d", len(got))
	}
	if code, _ := bdayStartService(r.hub, []byte(`{"name":"<>"}`)); code != 400 {
		t.Fatal("an empty name is refused")
	}
	// A socket cannot start or end one: no module handles those kinds.
	a := r.connect(1, "Ada")
	drain(a)
	r.do(a, map[string]any{"t": "birthday_start", "name": "Me"})
	r.do(a, map[string]any{"t": "birthday_end"})
	if len(kinds(drain(a), "error")) != 2 || r.b.ev == nil {
		t.Fatal("socket frames are refused")
	}
	// The service calls ride the signed POST (teleport.go): unsigned, refused.
	if _, ok := serviceHandlers["birthday_start"]; !ok {
		t.Fatal("birthday_start is a service call")
	}
}

func TestBirthdayComesBackAfterARestart(t *testing.T) {
	dir := t.TempDir()
	bdayFileForTest = dir + "/b.json"
	defer func() { bdayFileForTest = "" }()
	r := newBdayRig(t)
	a := r.connect(1, "Ada")
	r.start(`{"name":"Flask"}`)
	r.do(a, map[string]any{"t": "bday_leave"})
	flushStateWrites("")
	r2 := newBdayRig(t)
	if r2.b.ev == nil || r2.b.ev.Name != "Flask" || !r2.b.ev.Left[1] {
		t.Fatalf("restored: %+v", r2.b.ev)
	}
	if m := bdayOf(t, drain(r2.connect(1, "Ada"))); m["left"] != true {
		t.Fatalf("still out after a restart: %v", m)
	}
}

func cakeOf(t *testing.T, m map[string]any) (slices, left float64) {
	t.Helper()
	c := m["event"].(map[string]any)["cake"].(map[string]any)
	if c["c"] != bdayCakeClass {
		t.Fatalf("cake class: %v", c)
	}
	return c["slices"].(float64), c["left"].(float64)
}

func TestBirthdayCakeOneSliceEachThroughTheLedger(t *testing.T) {
	r := newBdayRig(t)
	a, b := r.connect(1, "Ada"), r.connect(2, "Bo")
	out := r.start(`{"name":"Flask"}`)
	street := out["event"].(map[string]any)["street"].(string)
	if n, left := cakeOf(t, map[string]any{"event": out["event"]}); n != bdayCakeMin || left != bdayCakeMin {
		t.Fatalf("a whole cake of %d slices: %v %v", bdayCakeMin, n, left)
	}
	// Not in the room: no slice.
	r.do(a, map[string]any{"t": "bday_cake"})
	if m := one2(t, drain(a), "bday_cake_refused"); m["why"] != "room" {
		t.Fatalf("outside the room: %v", m)
	}
	r.join(a, street)
	r.join(b, street)
	drain(a)
	drain(b)
	r.do(a, map[string]any{"t": "bday_cake"})
	r.settle()
	msgs := drain(a)
	give := one2(t, msgs, "admin_give")
	items := give["items"].([]any)
	if give["op"] != bdayCakeOp(r.b.ev.ID, 1) || len(items) != 1 || items[0].(map[string]any)["c"] != bdayCakeClass || items[0].(map[string]any)["n"].(float64) != 1 {
		t.Fatalf("a slice is one %s by its own op: %v", bdayCakeClass, give)
	}
	if !strings.Contains(give["text"].(string), "slice of Flask's birthday cake") {
		t.Fatalf("text: %v", give["text"])
	}
	if _, ok := r.led.ops[bdayCakeOp(r.b.ev.ID, 1)]; !ok {
		t.Fatal("the site's ledger was asked")
	}
	// Everyone in the room sees the cake shrink; only Ada has had hers.
	ma := bdayOf(t, msgs)
	mb := bdayOf(t, drain(b))
	if _, left := cakeOf(t, mb); left != bdayCakeMin-1 || mb["slice"] != false || ma["slice"] != true || mb["why"] != "cake" {
		t.Fatalf("after one slice: a %v b %v", ma, mb)
	}
	// A second slice is refused, and the ledger is not asked again.
	calls := r.led.calls
	r.do(a, map[string]any{"t": "bday_cake"})
	r.settle()
	if m := one2(t, drain(a), "bday_cake_refused"); m["why"] != "taken" || m["text"] != bdayTextSlice || r.led.calls != calls {
		t.Fatalf("second slice: %v", m)
	}
	// The slice op differs from any gift's, so a Pumpkin Pie gift and a slice are two gives.
	if bdayCakeOp(r.b.ev.ID, 1) == bdayGiftOp(r.b.ev.ID, 1, bdayCakeClass) {
		t.Fatal("cake and gift ops collide")
	}
}

func TestBirthdayCakeIsCutForEveryoneWhoCame(t *testing.T) {
	r := newBdayRig(t)
	out := r.start(`{"name":"Flask"}`)
	street := out["event"].(map[string]any)["street"].(string)
	var last *Client
	for i := int64(1); i <= bdayCakeMin+2; i++ {
		last = r.connect(i, "P"+strconv.FormatInt(i, 10))
		r.join(last, street)
	}
	if n := r.b.slices(); n != bdayCakeMin+2 {
		t.Fatalf("one slice for each of %d guests: %d", bdayCakeMin+2, n)
	}
	// Everyone in the room heard the cake grow past its least size.
	if n, left := cakeOf(t, bdayOf(t, drain(last))); n != bdayCakeMin+2 || left != n {
		t.Fatalf("grown: %v %v", n, left)
	}
	// Each takes theirs; nobody is ever short.
	for i := int64(1); i <= bdayCakeMin+2; i++ {
		cl := r.hub.ClientLocked(i)
		r.do(cl, map[string]any{"t": "bday_cake"})
		r.settle()
		if len(kinds(drain(cl), "admin_give")) != 1 {
			t.Fatalf("guest %d had no slice", i)
		}
	}
	if v := r.b.cakeView(); v["left"] != 0 {
		t.Fatalf("all eaten: %v", v)
	}
}

func TestBirthdayRadioAnyGuestSwitchesItForTheRoom(t *testing.T) {
	r := newBdayRig(t)
	a, b := r.connect(1, "Ada"), r.connect(2, "Bo")
	out := r.start(`{"name":"Flask"}`)
	street := out["event"].(map[string]any)["street"].(string)
	r.join(a, street)
	r.join(b, street)
	drain(a)
	drain(b)
	r.do(b, map[string]any{"t": "bday_radio", "on": true, "pick": "region:56"})
	for _, cl := range []*Client{a, b} {
		rad := one2(t, drain(cl), "bday_radio")["radio"].(map[string]any)
		if rad["on"] != true || rad["pick"] != "region:56" || rad["by"] != "Bo" || rad["at"].(float64) != float64(r.now.UnixMilli()) || rad["locked"] != false {
			t.Fatalf("%s hears: %v", cl.Name(), rad)
		}
	}
	// A pick that is not a region or a theme track is refused (blocks and Play where I am are a player's own).
	for _, bad := range []string{"blocks", "where", "region:abc", "track:../x", "http://x"} {
		r.now = r.now.Add(bdayRadioEvery)
		r.do(a, map[string]any{"t": "bday_radio", "on": true, "pick": bad})
		if m := one2(t, drain(a), "bday_radio_refused"); m["why"] != "pick" {
			t.Fatalf("%q: %v", bad, m)
		}
	}
	// A short wait between one guest's changes.
	r.now = r.now.Add(bdayRadioEvery)
	r.do(a, map[string]any{"t": "bday_radio", "on": true, "pick": "track:AMBIENT_TEST.mp3"})
	drain(b)
	r.now = r.now.Add(3 * time.Second)
	r.do(a, map[string]any{"t": "bday_radio", "on": false})
	m := one2(t, drain(a), "bday_radio_refused")
	if m["why"] != "slow" || m["wait_ms"].(float64) != float64((bdayRadioEvery-3*time.Second).Milliseconds()) {
		t.Fatalf("too soon: %v", m)
	}
	if len(kinds(drain(b), "bday_radio")) != 0 {
		t.Fatal("a refused change reaches nobody")
	}
	// Bo stops it; on again with no pick plays the last one from the top.
	r.do(b, map[string]any{"t": "bday_radio", "on": false})
	if rad := one2(t, drain(a), "bday_radio")["radio"].(map[string]any); rad["on"] != false || rad["pick"] != "track:AMBIENT_TEST.mp3" {
		t.Fatalf("stopped keeps the pick: %v", rad)
	}
	r.now = r.now.Add(bdayRadioEvery)
	r.do(a, map[string]any{"t": "bday_radio", "on": true})
	if rad := one2(t, drain(b), "bday_radio")["radio"].(map[string]any); rad["on"] != true || rad["pick"] != "track:AMBIENT_TEST.mp3" || rad["at"].(float64) != float64(r.now.UnixMilli()) {
		t.Fatalf("on again: %v", rad)
	}
	// A late arrival reads it in the event's view.
	c := r.connect(3, "Cy")
	r.join(c, street)
	rad := bdayOf(t, drain(c))["event"].(map[string]any)["radio"].(map[string]any)
	if rad["pick"] != "track:AMBIENT_TEST.mp3" || rad["on"] != true {
		t.Fatalf("late arrival: %v", rad)
	}
	// Outside the room nobody switches it.
	r.do(c, map[string]any{"t": "bday_leave"})
	drain(c)
	r.do(c, map[string]any{"t": "bday_radio", "on": false})
	if m := one2(t, drain(c), "bday_radio_refused"); m["why"] != "left" {
		t.Fatalf("left: %v", m)
	}
}

func TestBirthdayRadioLockIsTheBirthdayGlitchsAndAdministrators(t *testing.T) {
	r := newBdayRig(t)
	flask := r.connect(1, "flask")
	bo := r.connect(2, "Bo")
	mod := r.hub.Connect(Claims{Sub: 3, Name: "Austin", Adm: true})
	out := r.start(`{"name":"Flask"}`)
	street := out["event"].(map[string]any)["street"].(string)
	for _, cl := range []*Client{flask, bo, mod} {
		r.join(cl, street)
	}
	if m := bdayOf(t, drain(flask)); m["may_lock"] != true {
		t.Fatalf("the birthday Glitch (any case) may lock: %v", m)
	}
	if m := bdayOf(t, drain(bo)); m["may_lock"] != false {
		t.Fatalf("a guest may not: %v", m)
	}
	drain(mod)
	r.do(bo, map[string]any{"t": "bday_radio_lock", "locked": true})
	if m := one2(t, drain(bo), "bday_radio_refused"); m["why"] != "lock" || m["text"] != bdayTextNoLock {
		t.Fatalf("a guest's lock: %v", m)
	}
	r.do(flask, map[string]any{"t": "bday_radio_lock", "locked": true})
	if rad := one2(t, drain(bo), "bday_radio")["radio"].(map[string]any); rad["locked"] != true || rad["locked_by"] != "flask" {
		t.Fatalf("locked: %v", rad)
	}
	r.do(bo, map[string]any{"t": "bday_radio", "on": true, "pick": "region:56"})
	if m := one2(t, drain(bo), "bday_radio_refused"); m["why"] != "locked" || m["text"] != "flask locked the radio." {
		t.Fatalf("locked to guests: %v", m)
	}
	// The birthday Glitch and an administrator still change it, with no wait between.
	r.do(flask, map[string]any{"t": "bday_radio", "on": true, "pick": "region:56"})
	r.do(flask, map[string]any{"t": "bday_radio", "on": true, "pick": "region:63"})
	r.do(mod, map[string]any{"t": "bday_radio", "on": false})
	if rads := kinds(drain(bo), "bday_radio"); len(rads) != 3 || rads[2]["radio"].(map[string]any)["by"] != "Austin" {
		t.Fatalf("keepers' changes: %v", rads)
	}
	drain(flask)
	r.do(mod, map[string]any{"t": "bday_radio_lock", "locked": false})
	r.do(bo, map[string]any{"t": "bday_radio", "on": true})
	if rad := kinds(drain(flask), "bday_radio"); len(rad) != 2 || rad[1]["radio"].(map[string]any)["on"] != true {
		t.Fatalf("unlocked, a guest plays it again: %v", rad)
	}
}

func TestBirthdayCakeAndRadioKeptInTheStateFile(t *testing.T) {
	r := newBdayRig(t)
	a := r.connect(1, "Ada")
	out := r.start(`{"name":"Flask"}`)
	street := out["event"].(map[string]any)["street"].(string)
	r.join(a, street)
	r.do(a, map[string]any{"t": "bday_cake"})
	r.settle()
	r.do(a, map[string]any{"t": "bday_radio", "on": true, "pick": "region:56"})
	b, _ := json.Marshal(map[string]any{"event": r.b.ev})
	var back struct {
		Event *bdayEvent `json:"event"`
	}
	if err := json.Unmarshal(b, &back); err != nil || !back.Event.Cake[1] || !back.Event.Joined[1] || back.Event.Radio.Pick != "region:56" || !back.Event.Radio.On {
		t.Fatalf("round trip: %v %+v", err, back.Event)
	}
}

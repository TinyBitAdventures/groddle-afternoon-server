package main

import (
	"encoding/json"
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
	if route != ledgerRouteEventGift || f.fail {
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

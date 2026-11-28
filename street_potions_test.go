package main

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

// potionRig is a hub with only the street potions, a fake clock and timers, and (optionally) the
// fake ledger answering in place.
type potionRig struct {
	t      *testing.T
	hub    *Hub
	mod    *streetPotions
	now    time.Time
	timers []*fakeTimer
	led    *fakeUseLedger
}

func newPotionRig(t *testing.T, withLedger bool) *potionRig {
	t.Helper()
	r := &potionRig{t: t, now: time.UnixMilli(1_800_000_000_000)}
	saved := modules
	modules = []moduleFactory{func(h *Hub) Module { r.mod = newStreetPotions(h).(*streetPotions); return r.mod }}
	t.Cleanup(func() { modules = saved })
	r.hub = NewHub(func() time.Time { return r.now })
	r.hub.afterFunc = func(d time.Duration, fn func()) func() bool {
		ft := &fakeTimer{d: r.now.Sub(time.UnixMilli(0)) + d, fn: fn}
		r.timers = append(r.timers, ft)
		return func() bool { ft.stopped = true; return true }
	}
	r.mod.roll = func(n int) int { return 16 } // 'E' (weight 5)
	if withLedger {
		r.led = newFakeUseLedger()
		r.mod.uses.ledger = r.led
		r.mod.uses.spawn = func(fn func()) { fn() }
		n := 0
		r.mod.uses.newOp = func() string { n++; return fmt.Sprintf("use-%016x", n) }
	}
	return r
}

func (r *potionRig) advance(d time.Duration) {
	r.now = r.now.Add(d)
	for {
		ran := false
		for _, ft := range r.timers {
			if !ft.stopped && ft.d <= r.now.Sub(time.UnixMilli(0)) {
				ft.stopped = true
				ft.fn()
				ran = true
			}
		}
		if !ran {
			return
		}
	}
}

func (r *potionRig) join(id int64, name, street string, x, y float64) *Client {
	return joinAt(r.hub, id, name, street, x, y)
}

func (r *potionRig) pour(cl *Client, cls string, extra map[string]any) {
	msg := map[string]any{"t": "potion_pour", "cls": cls, "street": cl.Street()}
	for k, v := range extra {
		msg[k] = v
	}
	send(r.hub, cl, msg)
	r.advance(0) // the ledger's answer comes back through h.After(0)
}

func itemOf(t *testing.T, m map[string]any) map[string]any {
	t.Helper()
	it, ok := m["item"].(map[string]any)
	if !ok {
		t.Fatalf("no item in %v", m)
	}
	return it
}

// #758: Rainbow Juice poured online is the street's: everyone there gets it, it lasts 5 minutes and
// ends for everyone together; a player arriving meanwhile is sent it.
func TestRainbowJuiceIsOnTheStreetForEveryoneForFiveMinutes(t *testing.T) {
	r := newPotionRig(t, true)
	r.led.give(1, "potion_rainbow_juice", 1)
	ada := r.join(1, "Ada", "GPOTION", 500, 400)
	bo := r.join(2, "Bo", "GPOTION", 900, 400)
	frames(ada)
	frames(bo)
	r.pour(ada, "potion_rainbow_juice", nil)
	ok := lastOf(t, ada, "potion_poured")
	if ok["ok"] != true || ok["use"] == nil {
		t.Fatalf("poured %v", ok)
	}
	it := itemOf(t, ok)
	if it["item"] != "anti_gravitys_rainbow" || it["x"].(float64) != 500 || it["y"].(float64) != 400 || it["ms"].(float64) != 300000 || it["name"] != "Ada" {
		t.Fatalf("item %v", it)
	}
	got := lastOf(t, bo, "potion_item")
	seen := itemOf(t, got)
	if got["street"] != "GPOTION" || seen["id"] != it["id"] || seen["item"] != "anti_gravitys_rainbow" {
		t.Fatalf("Bo saw %v", seen)
	}
	r.advance(2 * time.Minute)
	cy := r.join(3, "Cy", "GPOTION", 100, 400)
	st := lastOf(t, cy, "potion_state")
	items := st["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["ms"].(float64) != 180000 {
		t.Fatalf("Cy arriving %v", st)
	}
	frames(ada)
	frames(bo)
	r.advance(3*time.Minute - time.Millisecond)
	noneOf(t, bo, "potion_gone")
	r.advance(time.Millisecond)
	for _, cl := range []*Client{ada, bo, cy} {
		if g := lastOf(t, cl, "potion_gone"); g["id"] != it["id"] {
			t.Fatalf("gone %v", g)
		}
	}
	dee := r.join(4, "Dee", "GPOTION", 100, 400)
	noneOf(t, dee, "potion_state") // nothing there any more
}

// The bottle is the ledger's: without one nothing goes on the street and nobody hears of it.
func TestAStreetPotionIsRefusedWithoutTheBottle(t *testing.T) {
	r := newPotionRig(t, true)
	ada := r.join(1, "Ada", "GPOTION", 500, 400)
	bo := r.join(2, "Bo", "GPOTION", 900, 400)
	frames(bo)
	r.pour(ada, "potion_avatar_large", nil)
	no := lastOf(t, ada, "potion_poured")
	if no["ok"] != false || no["why"] != "no_item" || no["message"] != useTextLacks {
		t.Fatalf("refused %v", no)
	}
	noneOf(t, bo, "potion_item")
	if n := len(r.mod.items["GPOTION"]); n != 0 {
		t.Fatalf("%d items", n)
	}
}

// The clouds' pours are 5 a bottle: each pour uses one through the ledger, k naming the bottle.
func TestEmbiggenifyingUsesOnePourOfTheNamedBottle(t *testing.T) {
	r := newPotionRig(t, true)
	r.led.give(1, "potion_avatar_large", 2)
	ada := r.join(1, "Ada", "GPOTION", 500, 400)
	r.pour(ada, "potion_avatar_large", map[string]any{"k": 1})
	ok := lastOf(t, ada, "potion_poured")
	use := ok["use"].(map[string]any)
	if ok["ok"] != true || use["left"].(float64) != 4 || use["spent"] != false || len(r.led.copies) != 1 || r.led.copies[0] != "potion_avatar_large #1" {
		t.Fatalf("poured %v, copies %v", ok, r.led.copies)
	}
	if it := itemOf(t, ok); it["item"] != "avatar_embiggenifier" || it["ms"].(float64) != 120000 {
		t.Fatalf("item %v", it)
	}
}

// Touching a cloud is the toucher's; the rest of the street is told so they see them big.
func TestTouchingACloudIsToldToTheStreetAndArrivalsSeeTheScale(t *testing.T) {
	r := newPotionRig(t, false)
	ada := r.join(1, "Ada", "GPOTION", 500, 400)
	bo := r.join(2, "Bo", "GPOTION", 900, 400)
	r.pour(ada, "potion_avatar_small", nil)
	id := itemOf(t, lastOf(t, ada, "potion_poured"))["id"]
	frames(bo)
	send(r.hub, bo, map[string]any{"t": "potion_touch", "id": id})
	noneOf(t, ada, "potion_touched") // Bo is 400 px off: no touch
	send(r.hub, bo, map[string]any{"t": "move", "x": 510, "y": 400, "dir": 1})
	send(r.hub, bo, map[string]any{"t": "potion_touch", "id": id})
	got := lastOf(t, ada, "potion_touched")
	if got["id"].(float64) != 2 || got["cls"] != "avatar_smallifier" || got["ms"].(float64) != 10000 {
		t.Fatalf("touched %v", got)
	}
	noneOf(t, bo, "potion_touched")
	r.advance(4 * time.Second)
	cy := r.join(3, "Cy", "GPOTION", 100, 400)
	sc := lastOf(t, cy, "potion_state")["scaled"].([]any)
	if len(sc) != 1 || sc[0].(map[string]any)["id"].(float64) != 2 || sc[0].(map[string]any)["ms"].(float64) != 6000 {
		t.Fatalf("Cy sees %v", sc)
	}
}

// Alphabet Sauce: the street hears the phrase, everyone within 450 px gets a letter all can see,
// walking in rolls a new one, and leaving while it is there takes it off.
func TestAlphabetSauceLettersAreTheStreets(t *testing.T) {
	r := newPotionRig(t, true)
	r.led.give(1, "potion_alphabet_sauce", 1)
	ada := r.join(1, "Ada", "GPOTION", 500, 400)
	bo := r.join(2, "Bo", "GPOTION", 800, 400)  // 300 px: within 450
	cy := r.join(3, "Cy", "GPOTION", 2000, 400) // far
	frames(ada)
	frames(bo)
	frames(cy)
	r.pour(ada, "potion_alphabet_sauce", map[string]any{"word": "Hi there"})
	if no := lastOf(t, ada, "potion_poured"); no["ok"] != false || no["why"] != "word" {
		t.Fatalf("a word with a space and capitals %v", no)
	}
	r.advance(potionPourEvery)
	r.pour(ada, "potion_alphabet_sauce", map[string]any{"word": "hithere"})
	ok := lastOf(t, ada, "potion_poured")
	if ok["ok"] != true || itemOf(t, ok)["word"] != "hithere" {
		t.Fatalf("poured %v", ok)
	}
	var letters []map[string]any
	for _, m := range frames(cy) {
		switch m["t"] {
		case "potion_item":
			if itemOf(t, m)["word"] != "hithere" || itemOf(t, m)["name"] != "Ada" {
				t.Fatalf("Cy saw %v", m)
			}
		case "potion_letter":
			letters = append(letters, m)
		}
	}
	if len(letters) != 2 || letters[0]["id"].(float64) != 1 || letters[1]["id"].(float64) != 2 || letters[0]["letter"] != "E" {
		t.Fatalf("letters %v", letters)
	}
	r.mod.roll = func(n int) int { return n - 1 } // the roll past the end: '1'
	send(r.hub, cy, map[string]any{"t": "move", "x": 600, "y": 400, "dir": 1})
	frames(ada)
	send(r.hub, cy, map[string]any{"t": "potion_touch", "id": itemOf(t, ok)["id"]})
	if l := lastOf(t, ada, "potion_letter"); l["id"].(float64) != 3 || l["letter"] != "1" {
		t.Fatalf("Cy's roll %v", l)
	}
	dee := r.join(4, "Dee", "GPOTION", 0, 400)
	if st := lastOf(t, dee, "potion_state"); len(st["letters"].([]any)) != 3 {
		t.Fatalf("Dee arriving %v", st)
	}
	send(r.hub, bo, map[string]any{"t": "join", "street": "GELSEWHERE", "x": 0, "y": 0})
	if r.mod.letters[2] != "" {
		t.Fatalf("Bo kept %q leaving a street with the sauce", r.mod.letters[2])
	}
}

// Forged and stray pours: another street's name, an unknown class, a full street, too fast.
func TestStreetPotionGuards(t *testing.T) {
	r := newPotionRig(t, false)
	ada := r.join(1, "Ada", "GPOTION", 500, 400)
	send(r.hub, ada, map[string]any{"t": "potion_pour", "cls": "potion_rainbow_juice", "street": "GOTHER"})
	if no := lastOf(t, ada, "potion_poured"); no["why"] != "where" {
		t.Fatalf("other street %v", no)
	}
	send(r.hub, ada, map[string]any{"t": "potion_pour", "cls": "potion_xp"})
	noneOf(t, ada, "potion_poured")
	r.pour(ada, "potion_rainbow_juice", nil)
	r.pour(ada, "potion_rainbow_juice", nil)
	if no := lastOf(t, ada, "potion_poured"); no["why"] != "slow" {
		t.Fatalf("paced %v", no)
	}
	for i := 1; i < potionStreetMax; i++ {
		r.advance(potionPourEvery)
		r.pour(ada, "potion_rainbow_juice", nil)
	}
	frames(ada)
	r.advance(potionPourEvery)
	r.pour(ada, "potion_rainbow_juice", nil)
	if no := lastOf(t, ada, "potion_poured"); no["why"] != "full" {
		t.Fatalf("full %v", no)
	}
	b, _ := json.Marshal(map[string]any{"t": "potion_touch", "id": 999})
	r.hub.Handle(ada, b) // an item that is not there: nothing
	noneOf(t, ada, "potion_touched")
}

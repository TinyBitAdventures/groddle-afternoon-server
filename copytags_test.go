package main

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// The game's shared cases (its tests/fixtures/copy-tag-vectors.json, copied here; the game's
// tests/item-copies-own-state-3.test.js checks the copy is the same file).
func TestCopyTagsPassTheSharedVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/copy-tag-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Now     int64 `json:"now"`
		Vectors []struct {
			Kind string          `json:"kind"`
			In   json.RawMessage `json:"in"`
			Out  json.RawMessage `json:"out"`
		} `json:"vectors"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	table := loadTradeTable(t)
	now := time.UnixMilli(v.Now)
	for _, c := range v.Vectors {
		got := table.Tags.clean(c.Kind, c.In, now)
		var want, have any
		_ = json.Unmarshal(c.Out, &want)
		if got != nil {
			_ = json.Unmarshal(got, &have)
		}
		wj, _ := json.Marshal(want)
		hj, _ := json.Marshal(have)
		if !bytes.Equal(wj, hj) {
			t.Errorf("%s %s: got %s, want %s", c.Kind, c.In, hj, wj)
		}
		// Checked words check the same again.
		if got != nil {
			if again := table.Tags.clean(c.Kind, got, now); !bytes.Equal(again, got) {
				t.Errorf("%s %s: again %s", c.Kind, got, again)
			}
		}
	}
}

func loadTradeTable(t *testing.T) tradeTable {
	t.Helper()
	var table tradeTable
	if err := json.Unmarshal(tradeJSON, &table); err != nil {
		t.Fatal(err)
	}
	if table.Tags.Name.Max != 32 || table.Tags.Phrases.Max != 3 || table.Items["npc_cubimal_chick"].Tag != "name" || table.Items["potion_favor"].Tag != "giant" || table.Items["still"].Tag != "still" || table.Items["pumpkin_lit_1"].Tag != "phrases" || table.Items["teleportation_script"].Tag != "script" || table.Tags.Script.ID != 32 {
		t.Fatalf("the trade table's tag rules: %+v", table.Tags)
	}
	return table
}

func TestTagsOnlyRideOnOneCopyOfAClassThatKeepsThem(t *testing.T) {
	table := loadTradeTable(t)
	now := time.Unix(1_700_000_000, 0)
	cases := []struct {
		it   tradeItem
		want string
	}{
		{tradeItem{C: "npc_cubimal_chick", N: 1, T: json.RawMessage(`"Bob"`)}, `"Bob"`},
		{tradeItem{C: "npc_cubimal_chick", N: 1, T: json.RawMessage(`"fuck"`)}, `"#!@$"`},
		{tradeItem{C: "npc_cubimal_chick", N: 2, T: json.RawMessage(`"Bob"`)}, ``},
		{tradeItem{C: "apple", N: 1, T: json.RawMessage(`"Bob"`)}, ``},
		{tradeItem{C: "potion_favor", N: 1, T: json.RawMessage(`"Bob"`)}, ``},
		{tradeItem{C: "potion_favor", N: 1, T: json.RawMessage(`"lem"`)}, `"lem"`},
		{tradeItem{C: "pumpkin_lit_2", N: 1, T: json.RawMessage(`["Boo", "<i>x</i>"]`)}, `["Boo","ix/i"]`},
		{tradeItem{C: "still", N: 1, T: json.RawMessage(`{"hopper":700,"hooch":4}`)}, `{"hopper":600,"hooch":4,"workingSince":0}`},
		{tradeItem{C: "still", N: 1, T: json.RawMessage(`"` + strings.Repeat("x", 5000) + `"`)}, ``},
	}
	for _, c := range cases {
		it := c.it
		table.cleanTag(&it, now)
		if string(it.T) != c.want {
			t.Errorf("%s x%d %s: %q, want %q", c.it.C, c.it.N, c.it.T, it.T, c.want)
		}
	}
}

// A trade carries each one-copy slot's words to the other side, checked; the other side's own
// offer is theirs alone.
func TestATradeCarriesACopysWords(t *testing.T) {
	r := newTradeRig(t, "")
	a, b := r.two()
	id := r.open(a, b)
	r.do(a, map[string]any{"t": "trade_offer", "trade": id, "v": 1, "items": []map[string]any{{"c": "npc_cubimal_chick", "n": 1, "r": 0, "t": "Shit Bob"}, {"c": "apple", "n": 2, "t": "x"}}, "currants": 0})
	sb := lastState(t, drain(b))
	items := side(sb, "theirs")["items"].([]any)
	if items[0].(map[string]any)["t"] != "#!@$ Bob" || items[1].(map[string]any)["t"] != nil {
		t.Fatalf("Bo sees Ada's slots: %v", items)
	}
	r.do(b, map[string]any{"t": "trade_offer", "trade": id, "v": 1, "items": []map[string]any{{"c": "potion_favor", "n": 1, "r": 7, "t": "humbaba"}}, "currants": 0})
	drain(a)
	drain(b)
	r.do(a, map[string]any{"t": "trade_accept", "trade": id, "mine": 1, "seen": 1})
	r.do(b, map[string]any{"t": "trade_accept", "trade": id, "mine": 1, "seen": 1})
	da := kinds(drain(a), "trade_done")
	db := kinds(drain(b), "trade_done")
	if len(da) != 1 || len(db) != 1 {
		t.Fatalf("done: %v %v", da, db)
	}
	ja, _ := json.Marshal(da[0]["got"])
	jb, _ := json.Marshal(db[0]["got"])
	if string(ja) != `{"currants":0,"items":[{"c":"potion_favor","n":1,"r":7,"t":"humbaba"}]}` || string(jb) != `{"currants":0,"items":[{"c":"npc_cubimal_chick","n":1,"r":0,"t":"#!@$ Bob"},{"c":"apple","n":2}]}` {
		t.Fatalf("got: Ada %s, Bo %s", ja, jb)
	}
}

func TestAGiftCarriesACopysWordsAndABoxItsContents(t *testing.T) {
	r := newGiftRig(t)
	ada, bo := r.together()
	r.do(ada, map[string]any{"t": "gift_give", "to": 9, "ref": "s1", "item": map[string]any{"c": "npc_cubimal_chick", "n": 1, "r": 0, "t": "Bob"}})
	r.settle()
	if c := r.site.calls[0]; string(c.Gave.Items[0].T) != `"Bob"` {
		t.Fatalf("the site is asked: %+v", c.Gave.Items)
	}
	drain(ada)
	if got := only(t, drain(bo), "gift_got"); got["item"].(map[string]any)["t"] != "Bob" {
		t.Fatalf("Bo is told: %v", got)
	}
	r.do(ada, map[string]any{"t": "gift_give", "to": 9, "ref": "s2", "box": []map[string]any{{"c": "still", "n": 1, "r": 0, "t": map[string]any{"hopper": 140, "hooch": 2}}, {"c": "cherry", "n": 3, "t": "no"}}})
	r.settle()
	drain(ada)
	got := only(t, drain(bo), "gift_got")
	box, _ := json.Marshal(got["box"])
	if string(box) != `[{"c":"still","n":1,"r":0,"t":{"hooch":2,"hopper":140,"workingSince":0}},{"c":"cherry","n":3}]` {
		t.Fatalf("the box: %s", box)
	}
}

func TestAStackOnTheGroundKeepsItsWordsForWhoeverPicksItUp(t *testing.T) {
	r := newDropRig(t)
	ada, bo, cy := r.trio()
	r.do(ada, map[string]any{"t": "ground_drop", "ref": "d1", "item": map[string]any{"c": "npc_cubimal_chick", "n": 1, "r": 0, "t": "Bob"}, "x": 1050, "y": -120})
	r.settle()
	op := r.site.drops[0].Op
	if string(r.site.drops[0].Item.T) != `"Bob"` {
		t.Fatalf("the site is asked: %+v", r.site.drops[0].Item)
	}
	drain(ada)
	if s := only(t, drain(cy), "ground_added")["stack"].(map[string]any); s["t"] != "Bob" {
		t.Fatalf("the street sees: %v", s)
	}
	// Ada walks away; Bo walks over and picks it up, claiming other words: the stack's own are the ones he gets.
	r.move(ada, 3000, -100)
	r.move(bo, 1050, -120)
	drain(ada)
	drain(bo)
	r.do(bo, map[string]any{"t": "ground_pickup", "id": op, "t2": "Mine", "item": map[string]any{"c": "npc_cubimal_chick", "n": 1, "t": "Mine"}})
	r.settle()
	got := pick(t, drain(bo), "ground_taken")
	if got["status"] != "settled" || got["item"].(map[string]any)["t"] != "Bob" {
		t.Fatalf("Bo takes: %v", got)
	}
	// After a restart the site's stored words come back with the stack (checked again).
	r2 := newDropRig(t)
	r2.site.ground = []dropRow{{ID: "drop-00000000000000aa", By: 7, Name: "Ada", Street: dropStreet, X: 1000, Y: -100, C: "pumpkin_lit_1", N: 1, T: json.RawMessage(`["Boo","fuck"]`), At: r2.now.Unix()}}
	r2.m.loaded = false
	r2.m.load()
	r2.settle()
	dee := r2.connect(13, "Dee")
	r2.at(dee, dropStreet, 0, 0)
	st := pick(t, drain(dee), "ground_state")
	s, _ := json.Marshal(st["stacks"].([]any)[0].(map[string]any)["t"])
	if string(s) != `["Boo","#!@$"]` {
		t.Fatalf("after a restart: %s", s)
	}
}

// Austin 2026-12-12: a Book goes everywhere an item goes, its words carried as its site key alone (the
// site keeps them, src/Books.php). A Book with no key, or words in place of one, carries nothing.
func TestABookTravelsAsItsKey(t *testing.T) {
	table := loadTradeTable(t)
	if table.Items["book"].Tag != "book" || table.Items["book"].Max != 1 || len(table.Tags.Book.Covers) != 9 || table.Tags.Book.Covers[0] != "blue" {
		t.Fatalf("the trade table's Book: %+v %+v", table.Items["book"], table.Tags.Book)
	}
	now := time.Unix(1_700_000_000, 0)
	for _, c := range []struct{ in, want string }{
		{`{"key":"0123456789abcdef","cover":"plum","title":"T","pages":[{"title":"p","body":"b","by":"player"}]}`, `{"key":"0123456789abcdef","cover":"plum"}`},
		{`{"key":"0123456789abcdef","cover":"blue"}`, `{"key":"0123456789abcdef"}`},
		// I428: the item pictured on its cover, by class id; a file, an address or no such item is dropped.
		{`{"key":"0123456789abcdef","cover":"plum","pic":"cherry"}`, `{"key":"0123456789abcdef","cover":"plum","pic":"cherry"}`},
		{`{"key":"0123456789abcdef","pic":"../cherry.webp"}`, `{"key":"0123456789abcdef"}`},
		{`{"key":"0123456789abcdef","pic":"https://example.com/a.png"}`, `{"key":"0123456789abcdef"}`},
		{`{"title":"T","pages":[{"title":"p","body":"b","by":"player"}]}`, ``},
		{`{"key":"0123456789ABCDEF"}`, ``},
	} {
		it := tradeItem{C: "book", N: 1, T: json.RawMessage(c.in)}
		table.cleanTag(&it, now)
		if string(it.T) != c.want {
			t.Errorf("%s: %q, want %q", c.in, it.T, c.want)
		}
	}
	// Dropped on a street, everyone there sees its key, and whoever picks it up gets it.
	r := newDropRig(t)
	ada, bo, cy := r.trio()
	r.do(ada, map[string]any{"t": "ground_drop", "ref": "d1", "item": map[string]any{"c": "book", "n": 1, "t": map[string]any{"key": "0123456789abcdef", "cover": "teal", "pages": []any{}}}, "x": 1050, "y": -120})
	r.settle()
	if len(r.site.drops) != 1 || string(r.site.drops[0].Item.T) != `{"key":"0123456789abcdef","cover":"teal"}` {
		t.Fatalf("the site is asked: %+v", r.site.drops)
	}
	op := r.site.drops[0].Op
	drain(ada)
	s := only(t, drain(cy), "ground_added")["stack"].(map[string]any)
	if k, _ := s["t"].(map[string]any); k == nil || k["key"] != "0123456789abcdef" {
		t.Fatalf("the street sees: %v", s)
	}
	r.move(ada, 3000, -100)
	r.move(bo, 1050, -120)
	drain(ada)
	drain(bo)
	r.do(bo, map[string]any{"t": "ground_pickup", "id": op, "item": map[string]any{"c": "book", "n": 1}})
	r.settle()
	got := pick(t, drain(bo), "ground_taken")
	if k, _ := got["item"].(map[string]any)["t"].(map[string]any); got["status"] != "settled" || k == nil || k["key"] != "0123456789abcdef" || k["cover"] != "teal" {
		t.Fatalf("Bo takes: %v", got)
	}
}

// R63 (2026-12-13): a Glitchmas Card travels as its poem and, once signed, its site key (the site keeps the
// words and the signer, src/GlitchmasCards.php); each copy keeps its own through a trade and the ground. A
// signed card with no key yet, or words in place of one, carries nothing; a cracker joke keeps its line.
func TestGlitchmasCardsTravelAsTheirPoemAndKey(t *testing.T) {
	table := loadTradeTable(t)
	if table.Items["glitchmas_card"].Tag != "card" || table.Tags.Card.Poems != 4 || table.Items["glitchmas_cracker_joke"].Tag != "line" || table.Tags.Line.Max != 30 {
		t.Fatalf("the trade table's cards: %+v %+v %+v", table.Items["glitchmas_card"], table.Tags.Card, table.Tags.Line)
	}
	now := time.Unix(1_700_000_000, 0)
	for _, c := range []struct{ c, in, want string }{
		{"glitchmas_card", `{"poem":2,"key":"0123456789abcdef","title":"T","body":"b","by":"player"}`, `{"poem":2,"key":"0123456789abcdef"}`},
		{"glitchmas_card", `{"poem":1}`, `{"poem":1}`},
		{"glitchmas_card", `{"poem":1,"title":"T","body":"made up","by":"player:9","name":"Bo"}`, ``},
		{"glitchmas_card", `{"poem":9}`, ``},
		{"glitchmas_cracker_joke", `{"i":13}`, `{"i":13}`},
		{"glitchmas_cracker_factoid", `{"i":30}`, ``},
	} {
		it := tradeItem{C: c.c, N: 1, T: json.RawMessage(c.in)}
		table.cleanTag(&it, now)
		if string(it.T) != c.want {
			t.Errorf("%s %s: %q, want %q", c.c, c.in, it.T, c.want)
		}
	}
	// Two cards in one trade: each slot keeps its own key.
	r := newTradeRig(t, "")
	a, b := r.two()
	id := r.open(a, b)
	r.do(a, map[string]any{"t": "trade_offer", "trade": id, "v": 1, "items": []map[string]any{
		{"c": "glitchmas_card", "n": 1, "t": map[string]any{"poem": 0, "key": "aaaaaaaaaaaaaaaa"}},
		{"c": "glitchmas_card", "n": 1, "t": map[string]any{"poem": 3, "key": "bbbbbbbbbbbbbbbb"}},
	}, "currants": 0})
	drain(a)
	drain(b)
	r.do(a, map[string]any{"t": "trade_accept", "trade": id, "mine": 1, "seen": 0})
	r.do(b, map[string]any{"t": "trade_accept", "trade": id, "mine": 0, "seen": 1})
	all := drain(b)
	db := kinds(all, "trade_done")
	if len(db) != 1 {
		t.Fatalf("done: %v", all)
	}
	jb, _ := json.Marshal(db[0]["got"])
	if string(jb) != `{"currants":0,"items":[{"c":"glitchmas_card","n":1,"t":{"key":"aaaaaaaaaaaaaaaa","poem":0}},{"c":"glitchmas_card","n":1,"t":{"key":"bbbbbbbbbbbbbbbb","poem":3}}]}` {
		t.Fatalf("Bo gets: %s", jb)
	}
	// Dropped on a street, whoever picks it up gets its poem and key.
	d := newDropRig(t)
	ada, bo, _ := d.trio()
	d.do(ada, map[string]any{"t": "ground_drop", "ref": "d1", "item": map[string]any{"c": "glitchmas_card", "n": 1, "t": map[string]any{"poem": 2, "key": "cccccccccccccccc"}}, "x": 1050, "y": -120})
	d.settle()
	if len(d.site.drops) != 1 || string(d.site.drops[0].Item.T) != `{"poem":2,"key":"cccccccccccccccc"}` {
		t.Fatalf("the site is asked: %+v", d.site.drops)
	}
	op := d.site.drops[0].Op
	d.move(ada, 3000, -100)
	d.move(bo, 1050, -120)
	drain(ada)
	drain(bo)
	d.do(bo, map[string]any{"t": "ground_pickup", "id": op, "item": map[string]any{"c": "glitchmas_card", "n": 1}})
	d.settle()
	got := pick(t, drain(bo), "ground_taken")
	if k, _ := got["item"].(map[string]any)["t"].(map[string]any); got["status"] != "settled" || k == nil || k["key"] != "cccccccccccccccc" || k["poem"] != float64(2) {
		t.Fatalf("Bo takes: %v", got)
	}
}

// #1861: a Note Pole keeps its look on its own copy (note_pole.js instanceProps 20-38): each slot its own
// through a trade, one of the known lists only, and a plain pole carries nothing.
func TestNotePolesKeepTheirLook(t *testing.T) {
	table := loadTradeTable(t)
	if table.Items["note_pole"].Tag != "pole" || len(table.Tags.Pole.Sizes) != 3 || len(table.Tags.Pole.Poles) != 10 || len(table.Tags.Pole.Signs) != 9 {
		t.Fatalf("the trade table's pole: %+v %+v", table.Items["note_pole"], table.Tags.Pole)
	}
	r := newTradeRig(t, "")
	a, b := r.two()
	id := r.open(a, b)
	r.do(a, map[string]any{"t": "trade_offer", "trade": id, "v": 1, "items": []map[string]any{
		{"c": "note_pole", "n": 1, "t": map[string]any{"size": "Short", "pole": "4", "sign": "7", "flip": true}},
		{"c": "note_pole", "n": 1, "t": map[string]any{"size": "Huge", "pole": "99", "c": "pile_of_currants", "n": 500}},
		{"c": "note_pole", "n": 1, "t": map[string]any{"size": "Medium"}},
	}, "currants": 0})
	drain(a)
	drain(b)
	r.do(a, map[string]any{"t": "trade_accept", "trade": id, "mine": 1, "seen": 0})
	r.do(b, map[string]any{"t": "trade_accept", "trade": id, "mine": 0, "seen": 1})
	db := kinds(drain(b), "trade_done")
	if len(db) != 1 {
		t.Fatalf("done: %v", db)
	}
	jb, _ := json.Marshal(db[0]["got"])
	if string(jb) != `{"currants":0,"items":[{"c":"note_pole","n":1,"t":{"flip":true,"pole":"4","sign":"7","size":"Short"}},{"c":"note_pole","n":1},{"c":"note_pole","n":1,"t":{"pole":"1","sign":"1","size":"Medium"}}]}` {
		t.Fatalf("Bo gets: %s", jb)
	}
}

package main

import (
	"encoding/json"
	"testing"
)

// canon is JSON with its keys in order (frames come back through a map), for comparing.
func canon(t *testing.T, v any) string {
	t.Helper()
	b, _ := json.Marshal(v)
	if s, ok := v.(string); ok {
		b = []byte(s)
	}
	var x any
	if err := json.Unmarshal(b, &x); err != nil {
		t.Fatalf("not JSON: %s", b)
	}
	out, _ := json.Marshal(x)
	return string(out)
}

// R63: a written note traded arrives with its words, filtered (note.js 228-260 kept title, contents and
// last_editor on the item). Before, the trade table named no words for a note, so the other side got a
// blank one.
//
// notes2 (Austin 2026-12-02): and with its real writer. The giver's game names who wrote it; the server
// sends that as a claim and the site finds the writer from its own records (NoteTrail), so a note Ada
// wrote that Bo trades to Cy reads "Ada", never on Bo's word alone. Until it settles the other side sees
// the words without a writer. On shared1202 the server named the giver as the writer every time, so this
// fails there: Cy read "Bo" on Ada's note.
func TestTradeANoteCarriesItsWords(t *testing.T) {
	site := func(kind, trade string) ledgerAnswer {
		// The site found Ada (1) wrote the note Bo (2) gives, and Bo the one Ada gives.
		return ledgerAnswer{Status: "settled", Gave: []tradeGoods{
			{Items: []tradeItem{{C: "note", N: 1, T: json.RawMessage(`{"title":"#!@$ list","body":"Meet me\nby the tree","author":{"id":1,"name":"Ada"}}`)}}},
			{Items: []tradeItem{
				{C: "note", N: 1, T: json.RawMessage(`{"title":"From someone","body":"I say I wrote it","author":{"id":2,"name":"Bo"}}`)},
				{C: "note", N: 1},
			}},
		}}
	}
	r, f := ledgerRig(t, "", site)
	a, b := r.two()
	id := r.open(a, b)
	r.do(a, map[string]any{"t": "trade_offer", "trade": id, "v": 1, "items": []map[string]any{
		{"c": "note", "n": 1, "t": map[string]any{"title": "shit list", "body": "Meet me\nby the tree", "author": 0}},
	}, "currants": 0})
	r.do(b, map[string]any{"t": "trade_offer", "trade": id, "v": 1, "items": []map[string]any{
		{"c": "note", "n": 1, "t": map[string]any{"title": "From someone", "body": "I say I wrote it", "author": 7}},
		{"c": "note", "n": 1, "t": map[string]any{"title": " ", "body": ""}},
	}, "currants": 0})
	// The other side sees the words before it accepts (the trade window names the note by its title), but
	// no writer: nobody has checked the one the giver's game names yet.
	st := lastState(t, drain(b))
	theirs, _ := json.Marshal(side(st, "theirs")["items"])
	if canon(t, json.RawMessage(theirs)) != canon(t, `[{"c":"note","n":1,"t":{"title":"#!@$ list","body":"Meet me\nby the tree"}}]`) {
		t.Fatalf("Bo sees Ada's note's words alone: %s", theirs)
	}
	st = lastState(t, drain(a))
	theirs, _ = json.Marshal(side(st, "theirs")["items"])
	if canon(t, json.RawMessage(theirs)) != canon(t, `[{"c":"note","n":1,"t":{"title":"From someone","body":"I say I wrote it"}},{"c":"note","n":1}]`) {
		t.Fatalf("Ada sees Bo's words with no writer, and a blank note: %s", theirs)
	}
	r.do(a, map[string]any{"t": "trade_accept", "trade": id, "mine": 1, "seen": 1})
	r.do(b, map[string]any{"t": "trade_accept", "trade": id, "mine": 1, "seen": 1})
	// The site is asked with each giver's claim: the words and the writer their game names (0: the giver).
	if len(f.settles) != 1 {
		t.Fatalf("one settle: %d", len(f.settles))
	}
	sent, _ := json.Marshal(f.settles[0].Gave)
	if canon(t, json.RawMessage(sent)) != canon(t, `[{"items":[{"c":"note","n":1,"t":{"title":"#!@$ list","body":"Meet me\nby the tree","author":0}}],"currants":0},{"items":[{"c":"note","n":1,"t":{"title":"From someone","body":"I say I wrote it","author":7}},{"c":"note","n":1}],"currants":0}]`) {
		t.Fatalf("the site gets the claims: %s", sent)
	}
	r.fire(0)
	da, db := kinds(drain(a), "trade_done"), kinds(drain(b), "trade_done")
	if len(da) != 1 || len(db) != 1 {
		t.Fatalf("both hear the trade is done: %v %v", da, db)
	}
	got, _ := json.Marshal(db[0]["got"].(map[string]any)["items"])
	if canon(t, json.RawMessage(got)) != canon(t, `[{"c":"note","n":1,"t":{"title":"#!@$ list","body":"Meet me\nby the tree","author":{"id":1,"name":"Ada"}}}]`) {
		t.Fatalf("Bo gets Ada's words and Ada as the writer: %s", got)
	}
	// The writer Bo's game named (7) did not reach Bo, so the site named Bo; a blank note goes blank.
	got, _ = json.Marshal(da[0]["got"].(map[string]any)["items"])
	if canon(t, json.RawMessage(got)) != canon(t, `[{"c":"note","n":1,"t":{"title":"From someone","body":"I say I wrote it","author":{"id":2,"name":"Bo"}}},{"c":"note","n":1}]`) {
		t.Fatalf("Ada gets Bo's words with the writer the site found, and a blank note: %s", got)
	}
}

// notes2: the site's writer is the one that sticks. A note Ada wrote, traded on by Bo, reaches Cy as
// Ada's; a site that names none (one from before) leaves the giver, as before.
func TestATradedNoteKeepsTheWriterTheSiteFound(t *testing.T) {
	for _, tc := range []struct {
		name string
		site []tradeGoods
		want string
	}{
		{"the site names Ada", []tradeGoods{{Items: []tradeItem{{C: "note", N: 1, T: json.RawMessage(`{"title":"Map","body":"Go left","author":{"id":7,"name":"Ada"}}`)}}}, {}}, `{"title":"Map","body":"Go left","author":{"id":7,"name":"Ada"}}`},
		{"a site from before", nil, `{"title":"Map","body":"Go left","author":{"id":1,"name":"Ada"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, _ := ledgerRig(t, "", func(string, string) ledgerAnswer { return ledgerAnswer{Status: "settled", Gave: tc.site} })
			a, b := r.two()
			id := r.open(a, b)
			r.do(a, map[string]any{"t": "trade_offer", "trade": id, "v": 1, "items": []map[string]any{{"c": "note", "n": 1, "t": map[string]any{"title": "Map", "body": "Go left", "author": 7}}}, "currants": 0})
			r.do(b, map[string]any{"t": "trade_offer", "trade": id, "v": 1, "items": []map[string]any{}, "currants": 0})
			r.do(a, map[string]any{"t": "trade_accept", "trade": id, "mine": 1, "seen": 1})
			r.do(b, map[string]any{"t": "trade_accept", "trade": id, "mine": 1, "seen": 1})
			r.fire(0)
			db := kinds(drain(b), "trade_done")
			if len(db) != 1 {
				t.Fatalf("Bo hears it done: %v", db)
			}
			got, _ := json.Marshal(db[0]["got"].(map[string]any)["items"].([]any)[0].(map[string]any)["t"])
			if canon(t, json.RawMessage(got)) != canon(t, tc.want) {
				t.Fatalf("Bo's note: %s, want %s", got, tc.want)
			}
		})
	}
}

// notes2: a note given (the pack's Give) sends the writer its game names to the site, and the receiver
// hears the writer the site found; a site that names none leaves the giver. On shared1202 the server
// dropped the named writer and Bo read the giver, Ada, on a note Cy wrote.
func TestAGivenNoteKeepsTheWriterTheSiteFound(t *testing.T) {
	r := newGiftRig(t)
	ada, bo := r.together()
	r.site.answer = giftAnswer{Status: "settled", Level: 4, Note: json.RawMessage(`{"title":"Map","body":"Go left","author":{"id":11,"name":"Cy"}}`)}
	r.do(ada, map[string]any{"t": "gift_give", "to": 9, "item": map[string]any{"c": "note", "n": 1}, "note": map[string]any{"title": "Map", "body": "Go left", "author": 11}})
	r.settle()
	if c := r.site.calls[0]; c.Note == nil || c.Note.Author != 11 || c.Note.Title != "Map" {
		t.Fatalf("the site is asked with the writer Ada's game names: %+v", c.Note)
	}
	drain(ada)
	got, _ := json.Marshal(only(t, drain(bo), "gift_got")["note"])
	if canon(t, json.RawMessage(got)) != canon(t, `{"title":"Map","body":"Go left","author":{"id":11,"name":"Cy"}}`) {
		t.Fatalf("Bo reads Cy's note: %s", got)
	}
	// A site that names none: the giver, as before (and the giver's own note names nobody else).
	r.site.answer = giftAnswer{Status: "settled", Level: 4}
	r.do(ada, map[string]any{"t": "gift_give", "to": 9, "item": map[string]any{"c": "note", "n": 1}, "note": map[string]any{"title": "Mine", "body": "Hi", "author": 7}})
	r.settle()
	if c := r.site.calls[1]; c.Note == nil || c.Note.Author != 0 {
		t.Fatalf("a note Ada names herself for is the giver's (0): %+v", c.Note)
	}
	drain(ada)
	got, _ = json.Marshal(only(t, drain(bo), "gift_got")["note"])
	if canon(t, json.RawMessage(got)) != canon(t, `{"title":"Mine","body":"Hi","author":{"id":7,"name":"Ada"}}`) {
		t.Fatalf("Bo reads Ada's note: %s", got)
	}
}

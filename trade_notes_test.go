package main

import (
	"encoding/json"
	"testing"
)

// R63: a written note traded arrives with its words, filtered, and its giver as the writer (note.js
// 228-260 kept title, contents and last_editor on the item). Before, the trade table named no words for
// a note, so the other side got a blank one.
func TestTradeANoteCarriesItsWords(t *testing.T) {
	r := newTradeRig(t, "")
	a, b := r.two()
	id := r.open(a, b)
	r.do(a, map[string]any{"t": "trade_offer", "trade": id, "v": 1, "items": []map[string]any{
		{"c": "note", "n": 1, "t": map[string]any{"title": "shit list", "body": "Meet me\nby the tree", "author": 0}},
	}, "currants": 0})
	r.do(b, map[string]any{"t": "trade_offer", "trade": id, "v": 1, "items": []map[string]any{
		{"c": "note", "n": 1, "t": map[string]any{"title": "From someone", "body": "I say I wrote it", "author": 7}},
		{"c": "note", "n": 1, "t": map[string]any{"title": " ", "body": ""}},
	}, "currants": 0})
	// The other side sees the words before it accepts (the trade window names the note by its title).
	st := lastState(t, drain(b))
	theirs, _ := json.Marshal(side(st, "theirs")["items"])
	if string(theirs) != `[{"c":"note","n":1,"t":{"author":{"id":1,"name":"Ada"},"body":"Meet me\nby the tree","title":"#!@$ list"}}]` {
		t.Fatalf("Bo sees Ada's note: %s", theirs)
	}
	drain(a)
	r.do(a, map[string]any{"t": "trade_accept", "trade": id, "mine": 1, "seen": 1})
	r.do(b, map[string]any{"t": "trade_accept", "trade": id, "mine": 1, "seen": 1})
	da, db := kinds(drain(a), "trade_done"), kinds(drain(b), "trade_done")
	if len(da) != 1 || len(db) != 1 {
		t.Fatalf("both hear the trade is done: %v %v", da, db)
	}
	got, _ := json.Marshal(db[0]["got"].(map[string]any)["items"])
	if string(got) != `[{"c":"note","n":1,"t":{"author":{"id":1,"name":"Ada"},"body":"Meet me\nby the tree","title":"#!@$ list"}}]` {
		t.Fatalf("Bo gets Ada's words and Ada as the writer: %s", got)
	}
	// A writer the giver's game names is not taken on its word: the giver wrote it, as far as the server
	// knows. A blank note goes as a blank note.
	got, _ = json.Marshal(da[0]["got"].(map[string]any)["items"])
	if string(got) != `[{"c":"note","n":1,"t":{"author":{"id":2,"name":"Bo"},"body":"I say I wrote it","title":"From someone"}},{"c":"note","n":1}]` {
		t.Fatalf("Ada gets Bo's words with Bo as the writer, and a blank note: %s", got)
	}
}

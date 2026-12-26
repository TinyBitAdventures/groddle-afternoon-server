package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// #891: a note dropped on a street lies there for everyone, with its title, words and writer.

func noteDrop(r *dropRig, cl *Client, t map[string]any) {
	r.do(cl, map[string]any{"t": "ground_drop", "ref": "n1", "item": map[string]any{"c": "note", "n": 1, "r": 0, "t": t}, "x": 1050, "y": -120})
	r.settle()
}

func noteFrame(frames []map[string]any, kind string) map[string]any {
	for _, f := range frames {
		if f["t"] == kind {
			return f
		}
	}
	return nil
}

func stackNote(t *testing.T, stack any) noteTag {
	t.Helper()
	b, _ := json.Marshal(stack.(map[string]any)["t"])
	var n noteTag
	if json.Unmarshal(b, &n) != nil {
		t.Fatalf("no note words: %v", stack)
	}
	return n
}

func TestANoteDroppedOnAStreetCarriesItsWordsFilteredToEveryoneThere(t *testing.T) {
	r := newDropRig(t)
	ada, bo, _ := r.trio()
	noteDrop(r, ada, map[string]any{"title": "Hello\x07 <b>there", "body": "Meet me at the shrine, fuck it\nbye", "author": 0})
	if len(r.site.drops) != 1 {
		t.Fatalf("one call: %v", r.site.drops)
	}
	var claim noteClaim
	if json.Unmarshal(r.site.drops[0].Item.T, &claim) != nil || claim.Title != "Hello <b>there" || claim.Body != "Meet me at the shrine, #!@$ it\nbye" || claim.Author != 0 {
		t.Fatalf("the site is asked to keep the words, cleaned and filtered: %s", r.site.drops[0].Item.T)
	}
	added := noteFrame(drain(bo), "ground_added")
	if added == nil {
		t.Fatal("Bo sees the note")
	}
	n := stackNote(t, added["stack"])
	if n.Title != "Hello <b>there" || n.Body != "Meet me at the shrine, #!@$ it\nbye" || n.Author == nil || n.Author.ID != 7 || n.Author.Name != "Ada" {
		t.Fatalf("the note as Bo sees it: %+v", n)
	}
	// Someone joining later sees it too, and the server says notes are shared here.
	cy2 := r.connect(13, "Di")
	r.at(cy2, dropStreet, 1500, -100)
	st := noteFrame(drain(cy2), "ground_state")
	if st == nil || st["notes"] != true || len(st["stacks"].([]any)) != 1 {
		t.Fatalf("ground_state: %v", st)
	}
	_ = ada
}

func TestTheSitesWordsAndWriterWinOverTheDroppersClaim(t *testing.T) {
	r := newDropRig(t)
	ada, bo, _ := r.trio()
	r.site.answer = dropAnswer{Status: "settled", T: json.RawMessage(`{"title":"Map","body":"Go left","author":{"id":9,"name":"Bo"}}`)}
	noteDrop(r, ada, map[string]any{"title": "Map", "body": "Go left", "author": 9})
	var claim noteClaim
	_ = json.Unmarshal(r.site.drops[0].Item.T, &claim)
	if claim.Author != 9 {
		t.Fatalf("the writer the game names goes to the site to check: %+v", claim)
	}
	n := stackNote(t, noteFrame(drain(bo), "ground_added")["stack"])
	if n.Author == nil || n.Author.ID != 9 || n.Author.Name != "Bo" {
		t.Fatalf("the site's writer: %+v", n)
	}
}

func TestPickingUpANoteTakesItsWords(t *testing.T) {
	r := newDropRig(t)
	ada, bo, _ := r.trio()
	noteDrop(r, ada, map[string]any{"title": "Lost", "body": "Found a key", "author": 0})
	drain(bo)
	r.move(ada, 3000, -100) // walks off: the 100 px guard is gone
	id := r.site.drops[0].Op
	r.do(bo, map[string]any{"t": "ground_pickup", "id": id})
	r.settle()
	taken := noteFrame(drain(bo), "ground_taken")
	if taken == nil || taken["status"] != "settled" {
		t.Fatalf("Bo picks it up: %v", taken)
	}
	b, _ := json.Marshal(taken["item"])
	var it tradeItem
	_ = json.Unmarshal(b, &it)
	var n noteTag
	if it.C != "note" || it.N != 1 || json.Unmarshal(it.T, &n) != nil || n.Title != "Lost" || n.Body != "Found a key" || n.Author == nil || n.Author.ID != 7 {
		t.Fatalf("the note comes with its words: %s", b)
	}
}

func TestOnlyTheWriterWritesOnANoteOnTheGround(t *testing.T) {
	r := newDropRig(t)
	ada, bo, cy := r.trio()
	noteDrop(r, ada, map[string]any{"title": "Draft", "body": "one", "author": 0})
	id := r.site.drops[0].Op
	drain(ada)
	drain(bo)
	drain(cy)
	// Bo did not write it (note.js:126).
	r.do(bo, map[string]any{"t": "ground_write", "id": id, "title": "Mine now", "body": "two"})
	r.settle()
	if f := noteFrame(drain(bo), "ground_written"); f == nil || f["status"] != "refused" || f["why"] != "mine" || len(r.site.writes) != 0 {
		t.Fatalf("Bo is refused: %v %v", f, r.site.writes)
	}
	// Ada writes on it: the site keeps the words, the street sees them.
	r.do(ada, map[string]any{"t": "ground_write", "id": id, "title": "Final", "body": "fuck happens"})
	r.settle()
	if len(r.site.writes) != 1 || r.site.writes[0].ID != 7 || r.site.writes[0].Title != "Final" || r.site.writes[0].Body != "#!@$ happens" {
		t.Fatalf("the site is asked, filtered: %+v", r.site.writes)
	}
	if f := noteFrame(drain(ada), "ground_written"); f == nil || f["status"] != "settled" {
		t.Fatalf("Ada hears it took: %v", f)
	}
	added := noteFrame(drain(cy), "ground_added")
	if added == nil {
		t.Fatal("Cy sees the new words")
	}
	if n := stackNote(t, added["stack"]); n.Title != "Final" || n.Body != "#!@$ happens" {
		t.Fatalf("the new words: %+v", n)
	}
}

func TestABlankNoteIsAnyonesToWriteOn(t *testing.T) {
	r := newDropRig(t)
	ada, bo, _ := r.trio()
	r.site.answer = dropAnswer{Status: "settled", T: json.RawMessage(`{"title":"","body":"","author":null}`)}
	noteDrop(r, ada, map[string]any{"title": "", "body": "", "author": 0})
	id := r.site.drops[0].Op
	drain(bo)
	r.move(bo, 1100, -100)
	r.do(bo, map[string]any{"t": "ground_write", "id": id, "title": "Hi", "body": "from Bo"})
	r.settle()
	if f := noteFrame(drain(bo), "ground_written"); f == nil || f["status"] != "settled" || len(r.site.writes) != 1 {
		t.Fatalf("a note nobody wrote on is Bo's to write on (note.js last_editor null): %v", f)
	}
}

func TestANoteOnAGreetingStreetStaysForNewPlayers(t *testing.T) {
	r := newDropRig(t)
	if len(r.m.table.Greeting.Streets) == 0 || len(r.m.table.Greeting.Classes) == 0 {
		t.Fatal("the trade table names the greeting streets and note classes")
	}
	start := "L" + strings.TrimPrefix(r.m.table.Greeting.Streets[0], "G")
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.at(ada, start, 1000, -100)
	r.at(bo, start, 1100, -100)
	noteDrop(r, ada, map[string]any{"title": "Welcome", "body": "Hello new friend", "author": 0})
	id := r.site.drops[0].Op
	r.move(ada, 3000, -100)
	drain(bo)
	r.do(bo, map[string]any{"t": "ground_pickup", "id": id})
	r.settle()
	if f := noteFrame(drain(bo), "ground_taken"); f == nil || f["status"] != "refused" || f["why"] != "greeting" || f["text"] != pickTextGreeting {
		t.Fatalf("note.js canPickup: %v", f)
	}
	if len(r.site.takes) != 0 {
		t.Fatalf("nothing asked of the site: %v", r.site.takes)
	}
}

func TestNotesGoDownOneAtATime(t *testing.T) {
	r := newDropRig(t)
	ada, _, _ := r.trio()
	r.do(ada, map[string]any{"t": "ground_drop", "ref": "n2", "item": map[string]any{"c": "note", "n": 2}, "x": 1050, "y": -120})
	r.settle()
	if f := noteFrame(drain(ada), "ground_dropped"); f == nil || f["status"] != "refused" || len(r.site.drops) != 0 {
		t.Fatalf("two notes in one drop: %v", f)
	}
}

func TestAnAdministratorRemovesANoteFromTheGround(t *testing.T) {
	r := newDropRig(t)
	ada, bo, _ := r.trio()
	noteDrop(r, ada, map[string]any{"title": "Rude", "body": "words", "author": 0})
	id := r.site.drops[0].Op
	drain(bo)
	code, out := serviceHandlers["drop_remove"](r.hub, []byte(`{"id":"`+id+`"}`))
	if code != 200 || out.(map[string]string)["status"] != "removed" {
		t.Fatalf("removed: %d %v", code, out)
	}
	if f := noteFrame(drain(bo), "ground_gone"); f == nil || f["id"] != id || f["why"] != "removed" {
		t.Fatalf("the street sees it go: %v", f)
	}
	if code, out := serviceHandlers["drop_remove"](r.hub, []byte(`{"id":"`+id+`"}`)); code != 200 || out.(map[string]string)["status"] != "none" {
		t.Fatalf("gone already: %v", out)
	}
	if code, _ := serviceHandlers["drop_remove"](r.hub, []byte(`{"id":"x"}`)); code != 400 {
		t.Fatal("not a drop id")
	}
}

func TestANoteLoadedFromTheSiteKeepsItsWords(t *testing.T) {
	r := newDropRig(t)
	r.m.loaded = false
	r.site.ground = []dropRow{{ID: "drop-00000000000000aa", By: 7, Name: "Ada", Street: dropStreet, X: 900, Y: -100, C: "note", N: 1,
		T: json.RawMessage(`{"title":"Old","body":"still here","author":{"id":7,"name":"Ada"}}`), At: r.now.Unix()}}
	r.m.load()
	r.settle()
	s := r.m.stacks["drop-00000000000000aa"]
	if s == nil {
		t.Fatal("loaded")
	}
	if n := noteOf(s); n.Title != "Old" || n.Body != "still here" || n.Author == nil || n.Author.Name != "Ada" {
		t.Fatalf("its words: %s", s.T)
	}
}

func TestANoteLeftAtSomeonesHomeStaysForVisitorsAndTheOwnerPicksItUp(t *testing.T) {
	r := newDropRig(t)
	home := "HOME_7"
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.at(ada, home, 1000, -100)
	r.at(bo, home, 1100, -100)
	drain(ada)
	r.do(bo, map[string]any{"t": "ground_drop", "ref": "n1", "item": map[string]any{"c": "note", "n": 1, "t": map[string]any{"title": "Thanks", "body": "Lovely garden", "author": 0}}, "x": 1100, "y": -120, "ox": 0})
	r.settle()
	id := r.site.drops[0].Op
	if n := stackNote(t, noteFrame(drain(ada), "ground_added")["stack"]); n.Body != "Lovely garden" || n.Author == nil || n.Author.ID != 9 {
		t.Fatalf("the owner reads the visitor's note: %+v", n)
	}
	// A visitor's other stacks go home after dropKeep; the note stays.
	r.now = r.now.Add(dropKeep + time.Hour)
	r.m.sweep()
	r.settle()
	if r.m.stacks[id] == nil || len(r.site.takes) != 0 {
		t.Fatalf("the note stays at the home: %v", r.site.takes)
	}
	r.move(bo, 3000, -100)
	r.do(ada, map[string]any{"t": "ground_pickup", "id": id})
	r.settle()
	if f := noteFrame(drain(ada), "ground_taken"); f == nil || f["status"] != "settled" {
		t.Fatalf("the owner picks it up: %v", f)
	}
}

// I202: a copy of a note says so on the way to the site, which finds its writer and copier itself;
// the copier the site names reaches everyone on the street.
func TestACopyGoesToTheSiteMarkedAndShowsTheCopierTheSiteFound(t *testing.T) {
	r := newDropRig(t)
	ada, bo, _ := r.trio()
	r.site.answer = dropAnswer{Status: "settled", T: json.RawMessage(`{"title":"Map","body":"Go left","author":{"id":9,"name":"Bo"},"copier":{"id":7,"name":"Ada"}}`)}
	noteDrop(r, ada, map[string]any{"title": "Map", "body": "Go left", "author": 9, "copied": true, "copier": 13})
	var claim noteClaim
	_ = json.Unmarshal(r.site.drops[0].Item.T, &claim)
	if claim.Author != 9 || !claim.Copied || claim.Copier != 13 {
		t.Fatalf("the copy and its copier go to the site to check: %+v", claim)
	}
	n := stackNote(t, noteFrame(drain(bo), "ground_added")["stack"])
	if n.Author == nil || n.Author.ID != 9 || n.Copier == nil || n.Copier.ID != 7 || n.Copier.Name != "Ada" {
		t.Fatalf("the site's writer and copier: %+v", n)
	}
}

func TestACopyClaimOnlyCountsOnSomebodyElsesNote(t *testing.T) {
	own := cleanNoteClaim(json.RawMessage(`{"title":"Mine","body":"x","author":0,"copied":true,"copier":9}`), 7, nil)
	if own.Copied || own.Copier != 0 {
		t.Fatalf("a copy of the dropper's own note is just theirs: %+v", own)
	}
	self := cleanNoteClaim(json.RawMessage(`{"title":"Map","body":"x","author":9,"copied":true,"copier":7}`), 7, nil)
	if !self.Copied || self.Copier != 0 {
		t.Fatalf("the dropper as copier is no other copier: %+v", self)
	}
	bad := cleanNoteClaim(json.RawMessage(`{"title":"Map","body":"x","author":9,"copied":"yes","copier":1.5}`), 7, nil)
	if bad.Copied || bad.Copier != 0 {
		t.Fatalf("only true and whole ids: %+v", bad)
	}
	if b := cleanNoteTag(json.RawMessage(`{"title":"Map","body":"x","author":null,"copier":{"id":7,"name":"Ada"}}`)); strings.Contains(string(b), "copier") {
		t.Fatalf("no copier on a note nobody wrote: %s", b)
	}
}

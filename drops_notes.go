package main

// Notes on the shared ground (#891, Austin 2026-12-02, "as Glitch, with the filter and Report"). In the
// original a note was an item like any other: dropped on a street or at someone's home it lay in the
// location for everyone there, with its title, contents and last editor on the item itself
// (GameServerJS items/note.js onInputBoxResponse 228-260), so anyone there could Read it, its last
// editor (or anyone, on a note nobody has written on) could Write on it (verbs.read and verbs.write_on,
// ok_states in_location 109/166; write_on hidden for anyone but the last editor, 126), and the first to
// pick it up had it, words and all (takeable_pickup 53-102), except off a greeting location's street
// (canPickup 200-207: Gentle Island and the Start streets).
//
// Here a note's words ride with its stack as "t", as a Cubimal's name does (copytags.go); a note traded,
// given, mailed or auctioned carries them too (R63), its writer named by the site (notes2). On the wire:
//
//	ground_drop item "t":  {"title":"…","body":"…","author":7}         who the game says wrote it (0: the dropper)
//	a stack's "t":          {"title":"…","body":"…","author":{"id":7,"name":"Ada"}|null,"remake"?:true}
//
// The words go through the gift note's cleaning (gifts.go cleanNoteText: 150 and 1000 characters,
// note.js 246-247) and the word filter (wordfilter.go) when the note goes public: here on the drop and
// on a Write on, and again at the site (LedgerDrop::noteCall). The game filters them when they are
// written too (js/street-furniture.js editNote), but that is the writer's own game; this filter is
// the one every reader gets, and it catches a note written before a word was added to the list. A
// filtered word shows as chat shows one (its symbols).
//
// Who wrote it is the site's to say (LedgerDrop, LedgerBoard::writer): the dropper, unless the game names
// another player and that player's very words reached the dropper unchanged (a pickup, a board take or a
// gift); nobody on a blank note (note.js onCreate: last_editor null) or on the remake's own words (a
// note whose body is one of the remake's notices, boards.go remake). Write on, on the ground:
//
//	{"t":"ground_write","id":"drop-…","title":"…","body":"…"}
//	{"t":"ground_written","id":"drop-…","status":"settled"|"refused","why":"…","text":"…"}
//	and the street hears the note's new words as ground_added (the same stack, its new "t").
//
// Only the writer (or anyone, on a note with no writer), within verb_radius (800 px, main.js 2970), with
// the stack not being picked up. The game checks Penpersonship and a working Quill first (note.js
// write_on conditions 128-141) and wears the Quill on its own save, as the pack's Write on does (ours:
// the server does not see a player's skills or tools).
//
// A player's Report of a note on the ground goes to the site (POST groddle/v1/drops/{id}/report, a
// ticket with the note's words and writer, never an IM); an administrator's Remove takes it off the
// ground for everyone (the console's Boards tab, the site's AdminBoards; the signed call drop_remove
// below). Nothing goes back to anyone, as a board note removed.
//
// A note left at someone's home (their home street, house or a Tower floor) stays there for visitors
// until someone picks it up, the owner most likely (Austin 2026-12-02): the sweep that sends other
// stacks home after dropKeep leaves it (drops.go sweep), as Glitch never cleared a location.
//
// Ours: a game that does not see "notes": true in ground_state keeps its notes its own (a server from
// before this sent no words, and the site would have kept none).

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"slices"
	"strings"
)

const (
	noteClass    = "note"
	noteTitleMax = 150  // note.js:246
	noteBodyMax  = 1000 // note.js:247
	noteNameMax  = 64

	ledgerRouteDropWrite = "/groddle/v1/ledger/drop/write"

	writeTextNotYours = "This is not your note."                               // the game's NOTE_TEXT.notYours (js/street-furniture.js)
	writeTextGone     = "That note has already been picked up."                // ours
	writeTextBusy     = "Someone is already picking that up."                  // drops.go pickTextBusy
	writeTextOff      = "You can't write on that right now."                   // ours
	pickTextGreeting  = "Notes left on this street stay here for new players." // js/ground-rules.js GROUND_RULE_TEXT.note
)

// noteAuthor is a note's writer as the street sees it.
type noteAuthor struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// noteTag is a note's words as a stack on the ground carries them ("t").
type noteTag struct {
	Title  string      `json:"title"`
	Body   string      `json:"body"`
	Author *noteAuthor `json:"author"`
	Copier *noteAuthor `json:"copier,omitempty"` // I202: who copied it, as the site found it (GroundNotes::settledTag)
	Remake bool        `json:"remake,omitempty"`
}

// noteClaim is a note's words as a game sends them with a drop, and as the site is asked to keep them.
type noteClaim struct {
	Title  string `json:"title"`
	Body   string `json:"body"`
	Author int64  `json:"author"`
	Remake bool   `json:"remake,omitempty"`
	// I202: the game says the note is a copy (and who made it, when not the dropper); the site checks
	// both against its own records (GroundNotes::settledTag, NoteTrail::published) before naming anyone.
	Copied bool  `json:"copied,omitempty"`
	Copier int64 `json:"copier,omitempty"`
}

// noteWords cleans a note's title and body (gifts.go cleanNoteText, then the word filter).
func noteWords(title, body string) (string, string) {
	return filterWords(cleanNoteText(title, noteTitleMax, false)), filterWords(cleanNoteText(body, noteBodyMax, true))
}

// cleanNoteClaim is a dropper's note words: cleaned and filtered, the author a whole number (0 for the
// dropper, or a note's own writer the dropper names), and remake set here only (remake: the body is one
// of the remake's notices). Anything that is not a note's words is a blank note.
func cleanNoteClaim(raw json.RawMessage, dropper int64, remake func(string) bool) noteClaim {
	var m map[string]json.RawMessage
	_ = json.Unmarshal(raw, &m)
	var title, body string
	_ = json.Unmarshal(m["title"], &title)
	_ = json.Unmarshal(m["body"], &body)
	title, body = noteWords(title, body)
	out := noteClaim{Title: title, Body: body}
	var author float64
	if json.Unmarshal(m["author"], &author) == nil && author > 0 && author < 1e18 && author == math.Trunc(author) {
		out.Author = int64(author)
	}
	if out.Author == dropper {
		out.Author = 0
	}
	if body != "" && remake != nil && remake(body) {
		out.Remake, out.Author = true, 0
	}
	// A copy only of a note somebody else wrote (a copy of your own is simply yours).
	var copied bool
	if out.Author > 0 && json.Unmarshal(m["copied"], &copied) == nil && copied {
		out.Copied = true
		var copier float64
		if json.Unmarshal(m["copier"], &copier) == nil && copier > 0 && copier < 1e18 && copier == math.Trunc(copier) && int64(copier) != dropper && int64(copier) != out.Author {
			out.Copier = int64(copier)
		}
	}
	return out
}

// cleanNoteTag is a stack's note words as the site sent them, checked again (cleaned, filtered, the
// writer's name cut), or nil when they are not one.
func cleanNoteTag(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil || m == nil {
		return nil
	}
	var title, body string
	_ = json.Unmarshal(m["title"], &title)
	_ = json.Unmarshal(m["body"], &body)
	title, body = noteWords(title, body)
	out := noteTag{Title: title, Body: body}
	var remake bool
	_ = json.Unmarshal(m["remake"], &remake)
	if remake {
		out.Remake = true
	} else {
		var a struct {
			ID   float64 `json:"id"`
			Name string  `json:"name"`
		}
		if json.Unmarshal(m["author"], &a) == nil && a.ID > 0 && a.ID < 1e18 && a.ID == math.Trunc(a.ID) {
			name := strings.TrimSpace(cleanNoteText(a.Name, noteNameMax, false))
			if name == "" {
				name = unnamedPlayer
			}
			out.Author = &noteAuthor{ID: int64(a.ID), Name: name}
			var c struct {
				ID   float64 `json:"id"`
				Name string  `json:"name"`
			}
			if json.Unmarshal(m["copier"], &c) == nil && c.ID > 0 && c.ID < 1e18 && c.ID == math.Trunc(c.ID) && int64(c.ID) != out.Author.ID {
				cname := strings.TrimSpace(cleanNoteText(c.Name, noteNameMax, false))
				if cname == "" {
					cname = unnamedPlayer
				}
				out.Copier = &noteAuthor{ID: int64(c.ID), Name: cname}
			}
		}
	}
	b, err := json.Marshal(out)
	if err != nil || len(b) > copyTagMax*4 {
		return nil
	}
	return b
}

// noteOf is a stack's note words (a blank note with no writer when it carries none).
func noteOf(s *groundStack) noteTag {
	var n noteTag
	if s != nil && len(s.T) > 0 {
		_ = json.Unmarshal(s.T, &n)
	}
	return n
}

// cleanWords checks a stack's words in place: a note's as a note's (a stack of one), any other class's
// by the trade table (copytags.go).
func (m *drops) cleanWords(it *tradeItem) {
	if it.C == noteClass {
		if it.N != 1 {
			it.T = nil
			return
		}
		it.T = cleanNoteTag(it.T)
		return
	}
	m.table.cleanTag(it, m.h.Now())
}

// remakeNote: the body is one of the remake's notices (boards.go data/boards.json remake).
func (m *drops) remakeNote(body string) bool {
	fn, ok := m.h.ProvidedLocked("boards.remake").(func(string) bool)
	return ok && fn(body)
}

// noteDropTag is the stack's words when the site did not send them (a site from before, or a
// settled drop asked again): the dropper's cleaned claim, written by the dropper.
func noteDropTag(c noteClaim, by int64, name string) json.RawMessage {
	t := noteTag{Title: c.Title, Body: c.Body, Remake: c.Remake}
	if !c.Remake && (c.Title != "" || c.Body != "") {
		t.Author = &noteAuthor{ID: by, Name: name}
	}
	b, _ := json.Marshal(t)
	return b
}

// greetingNote: a note class lying on a greeting location's street, which nobody picks up (note.js canPickup
// 200-207; the trade table's greeting, from the game's js/ground-rules.js).
func (m *drops) greetingNote(s *groundStack) bool {
	if !slices.Contains(m.table.Greeting.Classes, s.C) {
		return false
	}
	street := s.Street
	if strings.HasPrefix(street, "L") {
		street = "G" + street[1:]
	}
	return slices.Contains(m.table.Greeting.Streets, street)
}

func (m *drops) refuseWrite(cl *Client, id, why, text string) {
	m.h.SendLocked(cl, map[string]any{"t": "ground_written", "id": id, "status": "refused", "why": why, "text": text})
}

// writeFrame is note.js write_on of a note lying on the ground: its writer changes its words for everyone there.
func (m *drops) writeFrame(cl *Client, frame json.RawMessage) {
	if !m.allow(cl) {
		return
	}
	var msg struct {
		ID    string   `json:"id"`
		Title string   `json:"title"`
		Body  string   `json:"body"`
		Ox    *float64 `json:"ox"`
	}
	if json.Unmarshal(frame, &msg) != nil || !dropOpRe.MatchString(msg.ID) {
		m.refuseWrite(cl, msg.ID, "bad", writeTextGone)
		return
	}
	s := m.stacks[msg.ID]
	if s == nil || s.Street != cl.Street() || s.C != noteClass || s.N != 1 {
		m.refuseWrite(cl, msg.ID, "gone", writeTextGone)
		return
	}
	n := noteOf(s)
	// note.js:126 (and onInputBoxResponse 230): only its last editor; a note nobody wrote, anyone.
	if n.Author != nil && n.Author.ID != cl.ID() {
		m.refuseWrite(cl, s.ID, "mine", writeTextNotYours)
		return
	}
	if m.site == nil {
		m.refuseWrite(cl, s.ID, "off", writeTextOff)
		return
	}
	if s.picking != 0 || s.eating || s.melting {
		m.refuseWrite(cl, s.ID, "busy", writeTextBusy)
		return
	}
	px, py := cl.Pos()
	px -= dropOrigin(s.Street, msg.Ox)
	if dropHomeOwner(s.Street) != cl.ID() && math.Hypot(s.X-px, s.Y-py) > dropReach {
		m.refuseWrite(cl, s.ID, "far", fmt.Sprintf(pickTextFar, "Note"))
		return
	}
	title, body := noteWords(msg.Title, msg.Body)
	by, name := cl.ID(), cl.Name()
	s.picking = by // nobody takes it while the site weighs the words
	site := m.site
	m.spawn(func() {
		a := site.dropWrite(dropWriteCall{Op: s.ID, ID: by, Title: title, Body: body})
		m.h.After(0, func() {
			if s.picking == by {
				s.picking = 0
			}
			if a.Status == "" {
				a.Status, a.Why, a.Text = "refused", "off", writeTextOff
			}
			if a.Status != "settled" {
				if a.Text == "" {
					a.Text = writeTextGone
					if a.Why == "mine" {
						a.Text = writeTextNotYours
					}
				}
				if c := m.h.ClientLocked(by); c != nil {
					m.refuseWrite(c, s.ID, a.Why, a.Text)
				}
				return
			}
			t := cleanNoteTag(a.T)
			if t == nil {
				t = noteDropTag(noteClaim{Title: title, Body: body}, by, name)
			}
			if c := m.h.ClientLocked(by); c != nil {
				m.h.SendLocked(c, map[string]any{"t": "ground_written", "id": s.ID, "status": "settled", "why": "", "text": ""})
			}
			if m.stacks[s.ID] != s {
				return
			}
			s.T = t
			log.Printf("drops: %d wrote on %s on %s", by, s.ID, s.Street)
			m.h.BroadcastStreetLocked(s.Street, map[string]any{"t": "ground_added", "stack": s.view()}, 0)
		})
	})
}

// dropWriteCall is a Write on as the site is asked it (LedgerDrop::write).
type dropWriteCall struct {
	Op    string `json:"op"`
	ID    int64  `json:"id"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

func (l *httpLedger) dropWrite(c dropWriteCall) dropAnswer {
	body, _ := json.Marshal(c)
	return l.dropAsk(ledgerRouteDropWrite, body)
}

// removeLocked takes a stack off the ground for everyone (an administrator's Remove; the site has
// already marked it removed, so nobody's take of it settles): "removed", or "none" when it is not here.
func (m *drops) removeLocked(id string) string {
	s := m.stacks[id]
	if s == nil {
		return "none"
	}
	m.remove(s)
	log.Printf("drops: %s (%s) removed by an administrator", s.ID, s.C)
	m.h.BroadcastStreetLocked(s.Street, map[string]any{"t": "ground_gone", "id": s.ID, "by": nil, "why": "removed"}, 0)
	return "removed"
}

// adminDropRemove is the console's drop_remove {"id":"drop-…"}: 200 {"status":"removed"|"none"}.
func adminDropRemove(h *Hub, body []byte) (int, any) {
	var c struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(body, &c) != nil || !dropOpRe.MatchString(strings.TrimSpace(c.ID)) {
		return http.StatusBadRequest, adminBad
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	m, _ := h.provided["drops.self"].(*drops)
	if m == nil {
		return http.StatusOK, statusOf("none")
	}
	return http.StatusOK, statusOf(m.removeLocked(strings.TrimSpace(c.ID)))
}

func init() { serviceHandlers["drop_remove"] = adminDropRemove }

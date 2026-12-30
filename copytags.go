package main

// A copy's own words on the way between players (2026-11-04): a Cubimal's name, a Draught of Giant
// Amicability's Giant, a Still's hopper and Hooch, a lit pumpkin's phrases, a Teleportation Script's
// destination. The game keeps them beside
// each copy (js/tools.js row.tags) and sends them as an item's "t", beside its wear "r", on a
// one-copy stack: trades, gifts (a Gift Box's contents too) and shared ground drops. Each is checked
// here before it is kept or passed on, by the rules the game writes into data/trade.json ("tags", and
// each class's "tag" kind), the same rules as the game's js/copy-tags.js and the site's
// src/CopyTags.php (the three agree on tests/fixtures/copy-tag-vectors.json in the game repo):
//
//   - name: the characters a Cubimal name keeps (letters, digits, spaces and the word filter's
//     symbols), at most max of them, the word filter, spaces trimmed (npc_cubimal_chick.js
//     onInputBoxResponse 41). A figure that has won a battle (G40, cubimal_battle.go) keeps
//     {"name","level","xp"} (its instance props level and xp): the name as above ("" for none),
//     level a whole number from 1 to levelMax, xp from 0 to xpMax; at level 1 with no xp it is
//     just the name again.
//   - phrases: at most max; each one line with no control characters or angle brackets, spaces
//     trimmed, at most len characters, the word filter, trimmed; empty ones dropped (lit_pumpkin_base).
//     U+FFFD (what an invalid character becomes) is dropped too.
//   - giant: one of the giants (potion_favor.js config.giants).
//   - still: {"hopper","hooch","workingSince"} whole numbers, at most hopper and hooch, and a start
//     no later than now (still.js 30-31).
//   - script: a Teleportation Script's {"tsid","x","y","label","hubId","hubName","imbued","note"}
//     (teleportation_script.js 298-319): tsid and hubId letters, digits, _ and -, at most id; x and y
//     whole numbers within coord (null when not known); label and hubName as one phrase of len. No
//     tsid is no words.
//   - plop: a Piggy Plop's seeds {"seed","n"} (plop.js instanceProps seed_class, seed_count; npc_animal
//     doPlop 1315-1350): seed one of the crop seed classes (seeds), n a whole number from 1 to max
//     (doPlop's randInt(2, 7)). G605: its seeds ride with a shared Plop (objects_pigs_plops.go).
//   - note: a Note's words as its giver sends them (R63) {"title","body","author"}: title and body as
//     cleanNoteText cleans them (gifts.go: at most title and body characters, a line break only in the
//     body) and the word filter, as they go to another player; author the writer the giver's game names,
//     a whole number (0: the giver). A blank note is no words. Who wrote it is not taken from the
//     giver: the site names it from its own records (notes2: NoteTrail for a trade, trade.go
//     notesSettled; LedgerGift, LedgerMail, LedgerAuction, ButlerParcels). On the shared ground a
//     note keeps its own path (drops_notes.go).
//   - card (R63, 2026-12-13): a Glitchmas Card as it travels, {"poem","key"}: poem a whole number below
//     poems (glitchmas_card.js which_poem, one of four), key 16 lowercase hex when it is signed. A signed
//     card's words wait at the site under its key with the signer the site saw sign it
//     (groddle-afternoon-site src/GlitchmasCards.php), so no words or signer ride here. A card that says
//     it is signed ("by") with no key is not ready to travel: no words. No poem is no words.
//   - line (R63, 2026-12-13): a Glitchmas Cracker joke's or fun fact's place in its fixed list, {"i"}, a
//     whole number below max (glitchmas_cracker_joke.js onCreate 212-226 choose_one).
//   - pole (#1861): a Note Pole's look {"size","pole","sign","flip"} (note_pole.js instancePropsChoices
//     33-38, flip 90-122): each one of its own list (sizes, poles, signs), anything else its first; flip
//     only when true. The look of a new pole is no words.
//   - book: a Book's site key and cover {"key","cover","pic"} (Austin 2026-12-12: a Book goes
//     everywhere a normal item goes). The site keeps a Book's words, page writers and all, under its
//     key (groddle-afternoon-site src/Books.php), so only the key travels: 16 lowercase hex, and a
//     cover one of covers, left out when it is the first (blue), and a pic one of pics (I428: the item
//     pictured on it, a class id). No key is no words.
//
// Words a class does not keep, words on a stack of more than one, or words that come out empty are
// dropped: the copy goes without them, as before. Only the side giving a copy sends its words; a
// pickup takes the stack's own (drops.go), never a client's.

import (
	"encoding/json"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// copyTagMax is the most bytes one copy's words may take once checked.
const copyTagMax = 2048

// noteTagMax is the most a note's words may take (150 and 1000 characters, escaped; drops_notes.go keeps
// the same room on the ground).
const noteTagMax = copyTagMax * 4

type copyTagRules struct {
	Name struct {
		Max      int   `json:"max"`
		LevelMax int64 `json:"levelMax"`
		XPMax    int64 `json:"xpMax"`
	} `json:"name"`
	Phrases struct {
		Max int `json:"max"`
		Len int `json:"len"`
	} `json:"phrases"`
	Giant struct {
		Giants []string `json:"giants"`
	} `json:"giant"`
	Still struct {
		Hopper int64 `json:"hopper"`
		Hooch  int64 `json:"hooch"`
	} `json:"still"`
	Script struct {
		ID    int   `json:"id"`
		Len   int   `json:"len"`
		Coord int64 `json:"coord"`
		Note  int   `json:"note"`
	} `json:"script"`
	Plop struct {
		Seeds []string `json:"seeds"`
		Max   int64    `json:"max"`
	} `json:"plop"`
	Note struct {
		Title int `json:"title"`
		Body  int `json:"body"`
		Name  int `json:"name"`
	} `json:"note"`
	Book struct {
		Covers []string `json:"covers"`
		Pics   []string `json:"pics"`
	} `json:"book"`
	Card struct {
		Poems int64 `json:"poems"`
	} `json:"card"`
	Line struct {
		Max int64 `json:"max"`
	} `json:"line"`
	Pole struct {
		Sizes []string `json:"sizes"`
		Poles []string `json:"poles"`
		Signs []string `json:"signs"`
	} `json:"pole"`
}

type poleTag struct {
	Size string `json:"size"`
	Pole string `json:"pole"`
	Sign string `json:"sign"`
	Flip bool   `json:"flip,omitempty"`
}

// copyTagChoice is a JSON string that is one of list, else its first ("" for an empty list).
func copyTagChoice(raw json.RawMessage, list []string) string {
	if len(list) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) != nil || !slices.Contains(list, s) {
		return list[0]
	}
	return s
}

type cardTag struct {
	Poem int64  `json:"poem"`
	Key  string `json:"key,omitempty"`
}

type lineTag struct {
	I int64 `json:"i"`
}

// copyTagBelow is a JSON number that is a whole number from 0 below n, else -1.
func copyTagBelow(raw json.RawMessage, n int64) int64 {
	var f float64
	if len(raw) == 0 || json.Unmarshal(raw, &f) != nil || f != math.Trunc(f) || f < 0 || f >= float64(n) {
		return -1
	}
	return int64(f)
}

type bookTag struct {
	Key   string `json:"key"`
	Cover string `json:"cover,omitempty"`
	Pic   string `json:"pic,omitempty"`
}

// bookKey is a Book's site key: 16 lowercase hex ("" for anything else).
func bookKey(raw json.RawMessage) string {
	var s string
	if len(raw) == 0 || json.Unmarshal(raw, &s) != nil || len(s) != 16 {
		return ""
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return ""
		}
	}
	return s
}

type plopTag struct {
	Seed string `json:"seed"`
	N    int64  `json:"n"`
}

type cubimalTag struct {
	Name  string `json:"name"`
	Level int64  `json:"level"`
	XP    int64  `json:"xp"`
}

type stillTag struct {
	Hopper       int64 `json:"hopper"`
	Hooch        int64 `json:"hooch"`
	WorkingSince int64 `json:"workingSince"`
}

type scriptTag struct {
	Tsid    string `json:"tsid"`
	X       *int64 `json:"x"`
	Y       *int64 `json:"y"`
	Label   string `json:"label"`
	HubID   string `json:"hubId"`
	HubName string `json:"hubName"`
	Imbued  bool   `json:"imbued"`
	Note    string `json:"note,omitempty"`
}

// cleanTag checks an item's words in place: kept in their checked form, or dropped.
func (t *tradeTable) cleanTag(it *tradeItem, now time.Time) {
	if len(it.T) == 0 {
		it.T = nil
		return
	}
	kind := t.Items[it.C].Tag
	if kind == "" || it.N != 1 {
		it.T = nil
		return
	}
	it.T = t.Tags.clean(kind, it.T, now)
}

// clean is the checked words of kind, as JSON, or nil.
func (r *copyTagRules) clean(kind string, raw json.RawMessage, now time.Time) json.RawMessage {
	var out any
	switch kind {
	case "name":
		var s string
		if json.Unmarshal(raw, &s) == nil {
			if v := cleanCopyName(s, r.Name.Max); v != "" {
				out = v
			}
			break
		}
		var m map[string]json.RawMessage
		if json.Unmarshal(raw, &m) != nil || m == nil {
			return nil
		}
		name := ""
		if json.Unmarshal(m["name"], &s) == nil {
			name = cleanCopyName(s, r.Name.Max)
		}
		v := cubimalTag{Name: name, Level: max(1, copyTagWhole(m["level"], r.Name.LevelMax)), XP: copyTagWhole(m["xp"], r.Name.XPMax)}
		if v.Level > 1 || v.XP > 0 {
			out = v
		} else if name != "" {
			out = name
		}
	case "phrases":
		var list []json.RawMessage
		if json.Unmarshal(raw, &list) != nil {
			return nil
		}
		if len(list) > r.Phrases.Max {
			list = list[:r.Phrases.Max]
		}
		var kept []string
		for _, p := range list {
			var s string
			if json.Unmarshal(p, &s) != nil {
				continue
			}
			if v := cleanCopyPhrase(s, r.Phrases.Len); v != "" {
				kept = append(kept, v)
			}
		}
		if len(kept) > 0 {
			out = kept
		}
	case "giant":
		var s string
		if json.Unmarshal(raw, &s) != nil {
			return nil
		}
		for _, g := range r.Giant.Giants {
			if g == s {
				out = s
			}
		}
	case "still":
		var m map[string]json.RawMessage
		if json.Unmarshal(raw, &m) != nil || m == nil {
			return nil
		}
		v := stillTag{
			Hopper:       copyTagWhole(m["hopper"], r.Still.Hopper),
			Hooch:        copyTagWhole(m["hooch"], r.Still.Hooch),
			WorkingSince: copyTagWhole(m["workingSince"], now.UnixMilli()),
		}
		if v.Hopper > 0 || v.Hooch > 0 || v.WorkingSince > 0 {
			out = v
		}
	case "plop":
		var m map[string]json.RawMessage
		if json.Unmarshal(raw, &m) != nil || m == nil {
			return nil
		}
		var seed string
		if json.Unmarshal(m["seed"], &seed) != nil || !slices.Contains(r.Plop.Seeds, seed) {
			return nil
		}
		if n := copyTagWhole(m["n"], r.Plop.Max); n >= 1 {
			out = plopTag{Seed: seed, N: n}
		}
	case "script":
		var m map[string]json.RawMessage
		if json.Unmarshal(raw, &m) != nil || m == nil {
			return nil
		}
		tsid := scriptID(m["tsid"], r.Script.ID)
		if tsid == "" {
			return nil
		}
		var imbued bool
		if json.Unmarshal(m["imbued"], &imbued) != nil {
			imbued = false
		}
		out = scriptTag{
			Tsid:    tsid,
			X:       scriptCoord(m["x"], r.Script.Coord),
			Y:       scriptCoord(m["y"], r.Script.Coord),
			Label:   scriptText(m["label"], r.Script.Len),
			HubID:   scriptID(m["hubId"], r.Script.ID),
			HubName: scriptText(m["hubName"], r.Script.Len),
			Imbued:  imbued,
			Note:    scriptText(m["note"], r.Script.Note),
		}
	case "book":
		var m map[string]json.RawMessage
		if json.Unmarshal(raw, &m) != nil || m == nil {
			return nil
		}
		key := bookKey(m["key"])
		if key == "" {
			return nil
		}
		v := bookTag{Key: key}
		var cover string
		if json.Unmarshal(m["cover"], &cover) == nil && len(r.Book.Covers) > 0 && cover != r.Book.Covers[0] && slices.Contains(r.Book.Covers, cover) {
			v.Cover = cover
		}
		// I428: the item pictured on its cover, a class id the Encyclopedia shows and never a file.
		var pic string
		if json.Unmarshal(m["pic"], &pic) == nil && slices.Contains(r.Book.Pics, pic) {
			v.Pic = pic
		}
		out = v
	case "card":
		var m map[string]json.RawMessage
		if json.Unmarshal(raw, &m) != nil || m == nil {
			return nil
		}
		poem := copyTagBelow(m["poem"], r.Card.Poems)
		if poem < 0 {
			return nil
		}
		v := cardTag{Poem: poem}
		if key := bookKey(m["key"]); key != "" {
			v.Key = key
		} else {
			var by string
			if json.Unmarshal(m["by"], &by) == nil && by != "" {
				return nil
			}
		}
		out = v
	case "line":
		var m map[string]json.RawMessage
		if json.Unmarshal(raw, &m) != nil || m == nil {
			return nil
		}
		i := copyTagBelow(m["i"], r.Line.Max)
		if i < 0 {
			return nil
		}
		out = lineTag{I: i}
	case "pole":
		var m map[string]json.RawMessage
		if json.Unmarshal(raw, &m) != nil || m == nil {
			return nil
		}
		v := poleTag{Size: copyTagChoice(m["size"], r.Pole.Sizes), Pole: copyTagChoice(m["pole"], r.Pole.Poles), Sign: copyTagChoice(m["sign"], r.Pole.Signs)}
		if json.Unmarshal(m["flip"], &v.Flip) != nil {
			v.Flip = false
		}
		plain := poleTag{Size: copyTagChoice(nil, r.Pole.Sizes), Pole: copyTagChoice(nil, r.Pole.Poles), Sign: copyTagChoice(nil, r.Pole.Signs)}
		if v != plain {
			out = v
		}
	case "note":
		var m map[string]json.RawMessage
		if json.Unmarshal(raw, &m) != nil || m == nil {
			return nil
		}
		var title, body string
		_ = json.Unmarshal(m["title"], &title)
		_ = json.Unmarshal(m["body"], &body)
		title = filterWords(cleanNoteText(title, r.Note.Title, false))
		body = filterWords(cleanNoteText(body, r.Note.Body, true))
		if title == "" && body == "" {
			return nil
		}
		v := noteClaim{Title: title, Body: body}
		var a float64
		if json.Unmarshal(m["author"], &a) == nil && a > 0 && a < 1e15 && a == math.Trunc(a) {
			v.Author = int64(a)
		}
		b, err := json.Marshal(v)
		if err != nil || len(b) > noteTagMax {
			return nil
		}
		return b
	}
	if out == nil {
		return nil
	}
	b, err := json.Marshal(out)
	if err != nil || len(b) > copyTagMax {
		return nil
	}
	return b
}

// copyTagWhole is a JSON number as a whole number from 0 to max (anything else is 0).
func copyTagWhole(raw json.RawMessage, max int64) int64 {
	var f float64
	if len(raw) == 0 || json.Unmarshal(raw, &f) != nil || f != f || f <= 0 {
		return 0
	}
	if f >= float64(max) {
		return max
	}
	n := int64(f)
	if n < 0 {
		return 0
	}
	return n
}

// scriptID is a JSON string of letters, digits, _ and -, at most max ("" for anything else).
func scriptID(raw json.RawMessage, max int) string {
	var s string
	if len(raw) == 0 || json.Unmarshal(raw, &s) != nil || s == "" || len(s) > max {
		return ""
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c == '_' || c == '-' || isWordLetter(c) || isWordDigit(c)) {
			return ""
		}
	}
	return s
}

// scriptCoord is a JSON number as a whole number within max, toward zero (nil for anything else).
func scriptCoord(raw json.RawMessage, max int64) *int64 {
	var f *float64
	if len(raw) == 0 || json.Unmarshal(raw, &f) != nil || f == nil || *f != *f {
		return nil
	}
	var n int64
	switch {
	case *f >= float64(max):
		n = max
	case *f <= -float64(max):
		n = -max
	default:
		n = int64(*f)
	}
	return &n
}

// scriptText is a JSON string as one phrase ("" for anything else).
func scriptText(raw json.RawMessage, n int) string {
	var s string
	if len(raw) == 0 || json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return cleanCopyPhrase(s, n)
}

// cleanCopyName keeps a Cubimal name's characters (unified NFC Unicode object-name rule plus
// grawlix symbols, object_names.go), at most max code points, then the word filter.
func cleanCopyName(s string, max int) string {
	return sanitizeCopyObjectName(s, max)
}

// cleanCopyPhrase is one pumpkin phrase: one line, no control characters or angle brackets, at most n characters.
func cleanCopyPhrase(s string, n int) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == utf8.RuneError || r == '<' || r == '>':
		case r == '\n' || r == '\r' || r == '\t':
			b.WriteByte(' ')
		case r < 0x20 || (r >= 0x7f && r < 0xa0) || r == 0x2028 || r == 0x2029:
		default:
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), " ")
	if utf8.RuneCountInString(out) > n {
		out = string([]rune(out)[:n])
	}
	return strings.Trim(filterWords(out), " ")
}

package main

// Giving things to another player (register G332), the ways the original had
// besides the trade window:
//
//   - The pack's Give verb ("Or, drag item to player"): every takeable item
//     (GameServerJS items/include/takeable.js takeable_give_conditions
//     220-246, takeable_give 248-292) goes to a player in the same location
//     (pc.location.activePlayers, 250), never yourself, never someone offline
//     (main.js doVerb 3158-3206), never between a blocked pair (takeable.js
//     258-264); give has no reach limit (main.js:3203, "bugs.tinyspeck.com/9235").
//     The giver hears "You gave <name> <stack>." and the receiver
//     "<name> gave you <stack>." (272-273).
//   - A written Note is a takeable item like any other; its title and text
//     travel with it (items/note.js: title 150, body 1000 characters, 246-247).
//   - A wrapped Gift Box (items/bag_gift_box.js wrap 254-297, at most three
//     stacks, capacity 3 in onCreate 684-690, no bags, elements or furniture,
//     canContain 666-672 and bag_generic's parent_canContain 719-721) is given
//     whole, contents unseen; the receiver unwraps it
//     (bag_gift_box_wrapped.js unwrap 419-484).
//   - #1586 (Austin 2026-12-19): a bag goes whole with what it holds, as the
//     Give verb moved the bag's own itemstack (takeable.js 276
//     targetPC.addItemStack(this)), refused when anything inside is soulbound
//     (takeable_give_conditions 225-233). The giver's game names the bag (its
//     pack key, for the giver's own pack) and lists each slot it holds; the
//     site moves the bag and every class inside in one transaction or nothing.
//
// Nothing moves on the client's word. A give is asked of the site's ledger
// (groddle-afternoon-site src/LedgerGift.php, POST groddle/v1/ledger/gift,
// signed as ledger.go signs): the goods leave the giver's ledger and reach
// the receiver's in one transaction, recorded once per op (a settled trade,
// a: the giver, b: the receiver, b gave nothing), refused with the source's
// words when the giver's ledger lacks them. Only then do both players hear
// it; each game applies the op once through the trade slice's applied list,
// and a game that missed the answer applies it on its next load or connect
// (the site lists a player's gifts not yet applied).
//
// Client to server:
//
//	{"t":"gift_give","to":7,"ref":"…","item":{"c":"apple","n":3,"r":40}}                     a stack (r: a tool's points left)
//	{"t":"gift_give","to":7,"ref":"…","item":{"c":"note","n":1},"note":{"title":"…","body":"…","author":9}}  a written note (author: the writer its game names, 0 for the giver)
//	{"t":"gift_give","to":7,"ref":"<box id>","box":[{"c":"apple","n":3},…]}                  a wrapped Gift Box
//	{"t":"gift_give","to":7,"ref":"…","item":{"c":"bag_bigger","n":1},"bag":[{"c":"apple","n":3},{"c":"pick","n":1,"r":40},…],"bagKey":"b2"}  a bag and its slots (#1586)
//	{"t":"gift_holds","slots":32}                                                            how many slots of a given bag this game reads (I699; never sent: 16)
//
// Server to client:
//
//	{"t":"gift_given","op":"gift-…","ref":"…","to":{"id":7,"name":"Ada"},"status":"settled"|"refused","why":"…","text":"…","item":{…}|null,"box":[…]|null,"bag"?:[…],"bagKey"?:"b2","note":bool,"level":4}
//	{"t":"gift_got","op":"gift-…","from":{"id":9,"name":"Bo"},"item":{…}|null,"box":[…]|null,"bag"?:[…],"note":{"title":"…","body":"…","author":{"id":7,"name":"Ada"}|null,"remake"?:true}|null}
//
// A note's writer (notes2, Austin 2026-12-02): Glitch's note kept its last_editor wherever it went
// (note.js 228-260), so a note Ada wrote reads "Ada" when Bo gives it on. The giver's game names a
// writer; the site takes it only when that writer's very words reached the giver (its NoteTrail) and
// answers the note with the writer it found, which is what the receiver hears. A site from before
// names none: the giver is the writer, as before.
//
// level is the receiver's level as the site has it saved (for the giver's
// quests, takeable.js 283-289: give_player_level1); 0 when it is not known.
//
// Ours: one give at a time per giver (the site answers in milliseconds); a
// class the ledger does not carry cannot be given (the source let no_trade
// items be given, but nothing here could vouch for them); the receiver's
// pack is not asked whether it has room (the source said "Their bag is
// full!", 268-270): the receiver's game takes what the ledger gave it.

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	ledgerRouteGift = "/groddle/v1/ledger/gift"
	giftBoxSlots    = 3    // bag_gift_box.js onCreate 687: capacity 3
	giftOldBagSlots = 16   // I699: the most of a given bag's slots a game reads that never sent gift_holds
	giftHoldsMax    = 64   // the most slots a bag keeps in any place (js/whole-stack.js WHOLE_CONTENTS_MAX)
	giftNoteTitle   = 150  // note.js:246
	giftNoteBody    = 1000 // note.js:247
	giftBurst       = 6
	giftEvery       = time.Second

	giftTextSelf      = "You can't do that to yourself."                                           // main.js:3166
	giftTextOffline   = "That player has gone offline."                                            // main.js:3182
	giftTextNotThere  = "You can't do that to a player that isn't there!"                          // main.js:3177
	giftTextBlockedBy = "You are blocked by that player and cannot give them anything."            // takeable.js:259
	giftTextBlocking  = "You are blocking that player and cannot give them anything."              // takeable.js:263
	giftTextSoulbound = "This item is locked to you and can't be given to another player."         // takeable.js:222
	giftTextCant      = "That can't be given to another player."                                   // ours: the ledger does not carry it
	giftTextTooMany   = "You don't have enough of that item."                                      // inc_trading.js:456
	giftTextBoxBad    = "A Gift Box holds up to three stacks, and no bags, elements or furniture." // ours (bag_gift_box.js canContain 666-672)
	giftTextBusy      = "Wait a moment, you are still giving something."                           // ours
	giftTextOff       = "You can't give things right now."                                         // ours: no ledger to move them
	giftTextBad       = "Give a stack, a note or a wrapped Gift Box."                              // ours
	giftTextBagLocked = "This contains items locked to you and can't be given to another player."  // takeable.js:231
	giftTextBagCant   = "Something in this bag can't be given. Take it out first."                 // ours (#1586)
	giftTextBagNote   = "Take the notes out first. A note is given on its own."                    // ours (#1586)
	giftTextBagOld    = "Their game can't hold this much in one bag yet. Ask them to reload it."   // ours (I699)
)

// giftBagSlots is each pack bag the trade table carries, with its slots (spike js/pack-slots.js BAG_DEFS, the
// same numbers; spike tests/big-toolbox-i699.test.js keeps the two alike). A class not here holds nothing.
var giftBagSlots = map[string]int{
	"bag_generic": 10, "bag_generic_blue": 10, "bag_generic_gray": 10, "bag_generic_green": 10, "bag_generic_pink": 10,
	"bag_bigger": 16, "bag_bigger_blue": 16, "bag_bigger_gray": 16, "bag_bigger_green": 16, "bag_bigger_pink": 16,
	"bag_toolbox_red": 16, "bag_toolbox_green": 16, "bag_toolbox_chrome": 16,
	"bag_toolbox_big": 32, // ours (I699)
	"bag_spicerack":   16, "bag_alchemistry_kit": 16, "bag_cubimal_case": 16, "bag_elemental_pouch": 4,
}

var (
	giftRefRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)
	// bag_generic parent_canContain 719-721: no bags, elements, furniture or no_bag (npc_crafty_bot) in a box.
	giftNoBoxRe = regexp.MustCompile(`^(bag_|furniture_|element_)|^npc_crafty_bot$`)
	// #1586: never inside a given bag: a bag (PackDisplayManager.as:675), furniture, a no_bag item.
	giftNoBagRe  = regexp.MustCompile(`^(bag_|furniture_)|^npc_crafty_bot$`)
	giftBagKeyRe = regexp.MustCompile(`^[A-Za-z0-9_]{1,40}$`) // js/pack-slots.js cleanKey
)

func init() { modules = append(modules, newGifts) }

// giftAnswer is the site's word on a give. Status "" means no answer came.
type giftAnswer struct {
	Status string          `json:"status"` // settled | refused
	Why    string          `json:"why,omitempty"`
	Text   string          `json:"text,omitempty"`
	Level  int             `json:"level,omitempty"`
	Note   json.RawMessage `json:"note,omitempty"`  // notes2: the note's words with the writer the site found
	Items  []tradeItem     `json:"items,omitempty"` // red-team 12-19: the goods as settled, each tool's points from the giver's save (siteWear)
}

// siteWear is what was given with each tool's points as the site settled them (the giver's stored wear,
// LedgerGift::heldWear), so a tool given worn never reaches the receiver repaired on the giver's word.
// The site's points only ever lower the giver's; nil when its list does not line up with what was asked.
func siteWear(gave, site []tradeItem) []tradeItem {
	if len(site) != len(gave) {
		return nil
	}
	out := make([]tradeItem, len(gave))
	for i, it := range gave {
		if site[i].C != it.C || site[i].N != it.N {
			return nil
		}
		if r := site[i].R; r != nil && (it.R == nil || *r < *it.R) {
			v := *r
			it.R = &v
		}
		out[i] = it
	}
	return out
}

// giftCall is one give as the site is asked it.
type giftCall struct {
	Op   string     `json:"op"`
	From int64      `json:"from"`
	To   int64      `json:"to"`
	Gave tradeGoods `json:"gave"`
	Box  bool       `json:"box"`
	Ref  string     `json:"ref,omitempty"`
	Note *giftNote  `json:"note,omitempty"`
	Bag  *giftBag   `json:"bag,omitempty"` // #1586: Gave.Items is the bag, then each slot it held
}

// giftBag marks a give of a bag with what it holds: the giver's own pack key for it (the site's catch-up
// takes that very bag out of a save that missed the answer).
type giftBag struct {
	Key string `json:"key"`
}

type giftNote struct {
	Title  string `json:"title"`
	Body   string `json:"body"`
	Author int64  `json:"author,omitempty"` // the writer the giver's game names (a claim the site checks)
	Remake bool   `json:"remake,omitempty"` // the remake's own words (boards.go), as on the ground
}

// giftSite is the site's ledger (httpLedger). Calls block; the module makes them off the hub lock.
type giftSite interface {
	gift(c giftCall) giftAnswer
}

func (l *httpLedger) gift(c giftCall) giftAnswer {
	body, _ := json.Marshal(map[string]any{"op": c.Op, "from": c.From, "to": c.To, "gave": goodsJSON(c.Gave), "box": c.Box, "ref": c.Ref, "note": c.Note, "bag": c.Bag})
	for try := 0; try < ledgerTries; try++ {
		if try > 0 {
			l.pause(time.Duration(try) * ledgerPauseStep)
		}
		a, err := l.giftOnce(body)
		if err == nil {
			return a
		}
		log.Printf("gifts: %s: %v", ledgerRouteGift, err)
	}
	return giftAnswer{}
}

func (l *httpLedger) giftOnce(body []byte) (giftAnswer, error) {
	var nb [8]byte
	rand.Read(nb[:])
	req, err := http.NewRequest(http.MethodPost, l.base+"/wp-json"+ledgerRouteGift, bytes.NewReader(body))
	if err != nil {
		return giftAnswer{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Groddle-Service", signService(l.secret, http.MethodPost, ledgerRouteGift, l.now().Unix(), hex.EncodeToString(nb[:]), body))
	res, err := l.client.Do(req)
	if err != nil {
		return giftAnswer{}, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<16))
	var a giftAnswer
	if (res.StatusCode == http.StatusOK || res.StatusCode == http.StatusConflict) && json.Unmarshal(raw, &a) == nil && (a.Status == "settled" || a.Status == "refused") {
		return a, nil
	}
	return giftAnswer{}, fmt.Errorf("HTTP %d: %.200s", res.StatusCode, raw)
}

type gifts struct {
	h     *Hub
	table tradeTable
	site  giftSite // nil: nothing can be given (no -ledger-url, or -trade-ledger off)
	spawn func(func())
	newID func() string
	busy  map[int64]string // giver -> the op the site is weighing
	rates map[int64]*bucket
	holds map[*Client]int // I699: the slots of a given bag each game reads (gift_holds)
}

func newGifts(h *Hub) Module {
	var table tradeTable
	if err := json.Unmarshal(tradeJSON, &table); err != nil || len(table.Items) == 0 {
		panic(fmt.Sprintf("realtime: data/trade.json: %v", err))
	}
	m := &gifts{h: h, table: table, spawn: func(fn func()) { go fn() }, busy: map[int64]string{}, rates: map[int64]*bucket{}, holds: map[*Client]int{},
		newID: func() string {
			b := make([]byte, 8)
			rand.Read(b)
			return hex.EncodeToString(b)
		}}
	if !testing.Testing() {
		if site, _ := newLedgerFromFlags(); site != nil {
			if l, ok := site.(*httpLedger); ok {
				m.site = l
			}
		}
	}
	return m
}

func (m *gifts) Register(r *Registry) {
	r.Handle("gift_give", m.give)
	r.Handle("gift_holds", m.hold)
	r.OnDisconnect(func(cl *Client) { delete(m.busy, cl.ID()); delete(m.rates, cl.ID()); delete(m.holds, cl) })
}

// hold is a game saying how many slots of a given bag it reads ({"t":"gift_holds","slots":32}, once it is
// online; js/gifts.js GIFT_HOLDS). One that never says is from before the Big Toolbox: giftOldBagSlots (I699).
func (m *gifts) hold(cl *Client, frame json.RawMessage) {
	var msg struct {
		Slots int `json:"slots"`
	}
	if json.Unmarshal(frame, &msg) != nil || msg.Slots < giftOldBagSlots {
		return
	}
	m.holds[cl] = min(msg.Slots, giftHoldsMax)
}

func (m *gifts) holdsOf(cl *Client) int {
	return max(giftOldBagSlots, m.holds[cl])
}

// giftNoteOut is a given note as the receiver hears it: the site's words and writer (notes2), or, from a
// site that names none, the giver's words with the giver as the writer (nobody on the remake's words).
func giftNoteOut(n *giftNote, site json.RawMessage, from int64, fromName string) json.RawMessage {
	if t := cleanNoteTag(site); t != nil {
		return t
	}
	if fromName == "" {
		fromName = unnamedPlayer
	}
	return noteDropTag(noteClaim{Title: n.Title, Body: n.Body, Remake: n.Remake}, from, fromName)
}

// cleanNoteText is a note's title or body: valid text with no control characters but
// line breaks (a body keeps them; a title is one line), at most n characters. < and > stay as
// written ("I <3 visitors"): the game draws a note as text, never HTML, and the site escapes it.
func cleanNoteText(s string, n int, lines bool) string {
	s = strings.ToValidUTF8(s, "")
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n' && lines:
			b.WriteRune('\n')
		case r == '\r' || r == '\t' || unicode.IsSpace(r):
			b.WriteRune(' ')
		case unicode.IsControl(r):
		default:
			b.WriteRune(r)
		}
	}
	out := strings.TrimSpace(b.String())
	if utf8.RuneCountInString(out) > n {
		out = strings.TrimSpace(string([]rune(out)[:n]))
	}
	return out
}

// stack checks one stack against the trade table (the classes the ledger carries).
func (m *gifts) stack(it *tradeItem) string {
	cls, ok := m.table.Items[it.C]
	if !ok {
		if m.table.Untradeable[it.C] == "soulbound" {
			return giftTextSoulbound
		}
		return giftTextCant
	}
	if it.N < 1 || it.N > cls.Max || it.N > tradeSlotMax {
		return giftTextTooMany
	}
	if it.R != nil {
		if *it.R < 0 || *it.R > tradeMaxPoints {
			return giftTextCant
		}
		if cls.Pts > 0 && *it.R > cls.Pts {
			r := cls.Pts
			it.R = &r
		}
	}
	m.table.cleanTag(it, m.h.Now()) // the giver's own copy: its words, checked (copytags.go)
	return ""
}

func (m *gifts) refuse(cl *Client, ref string, to int64, toName, why, text string) {
	m.h.SendLocked(cl, map[string]any{"t": "gift_given", "ref": ref, "to": map[string]any{"id": to, "name": toName}, "status": "refused", "why": why, "text": text})
}

// give is takeable_give: one stack, a note or a wrapped Gift Box to a player on your street.
func (m *gifts) give(cl *Client, frame json.RawMessage) {
	b := m.rates[cl.ID()]
	if b == nil {
		b = &bucket{}
		m.rates[cl.ID()] = b
	}
	if !b.take(m.h.Now(), giftBurst, giftEvery) {
		m.h.ErrorLocked(cl, "slow_down", "Slow down a little.")
		return
	}
	var msg struct {
		To     int64           `json:"to"`
		Ref    string          `json:"ref"`
		Item   *tradeItem      `json:"item"`
		Box    []tradeItem     `json:"box"`
		Bag    []tradeItem     `json:"bag"`
		BagKey string          `json:"bagKey"`
		Note   json.RawMessage `json:"note"`
	}
	if json.Unmarshal(frame, &msg) != nil {
		m.refuse(cl, "", 0, "", "bad", giftTextBad)
		return
	}
	ref := ""
	if giftRefRe.MatchString(msg.Ref) {
		ref = msg.Ref
	}
	to, from := msg.To, cl.ID()
	target := m.h.ClientLocked(to)
	toName := ""
	if target != nil {
		toName = target.Name()
	}
	switch {
	case to <= 0:
		m.refuse(cl, ref, to, toName, "bad", giftTextNotThere)
		return
	case to == from:
		m.refuse(cl, ref, to, toName, "self", giftTextSelf)
		return
	case target == nil:
		m.refuse(cl, ref, to, toName, "offline", giftTextOffline)
		return
	case cl.Street() == "" || target.Street() != cl.Street():
		m.refuse(cl, ref, to, toName, "away", giftTextNotThere)
		return
	}
	if ign, ok := m.h.ProvidedLocked("buddies.ignoring").(func(int64, int64) bool); ok {
		if ign(to, from) {
			m.refuse(cl, ref, to, toName, "blocked", giftTextBlockedBy)
			return
		}
		if ign(from, to) {
			m.refuse(cl, ref, to, toName, "blocking", giftTextBlocking)
			return
		}
	}
	call := giftCall{From: from, To: to, Ref: ref}
	var itemOut, boxOut, bagOut any
	noNote := len(msg.Note) == 0 || string(msg.Note) == "null"
	switch {
	case msg.Item != nil && msg.Box == nil && msg.Bag != nil && noNote:
		// #1586: a bag and every slot it holds, the bag itself first.
		bag := *msg.Item
		if bag.N != 1 || bag.R != nil || len(bag.T) > 0 || !giftBagKeyRe.MatchString(msg.BagKey) || msg.BagKey == "pack" || len(msg.Bag) < 1 || len(msg.Bag) > giftBagSlots[bag.C] {
			m.refuse(cl, ref, to, toName, "bad", giftTextBad)
			return
		}
		// I699: a game from before the Big Toolbox reads 16 slots of a bag and would lose the rest.
		if len(msg.Bag) > m.holdsOf(target) {
			m.refuse(cl, ref, to, toName, "bag", giftTextBagOld)
			return
		}
		if why := m.stack(&bag); why != "" {
			m.refuse(cl, ref, to, toName, "item", why)
			return
		}
		items := []tradeItem{bag}
		// takeable_give_conditions 225-233: anything soulbound inside keeps the bag, whatever else it holds.
		for _, raw := range msg.Bag {
			if m.table.Untradeable[raw.C] == "soulbound" {
				m.refuse(cl, ref, to, toName, "bag", giftTextBagLocked)
				return
			}
		}
		for _, raw := range msg.Bag {
			it := raw
			if it.C == "note" {
				m.refuse(cl, ref, to, toName, "bag", giftTextBagNote)
				return
			}
			if giftNoBagRe.MatchString(it.C) {
				m.refuse(cl, ref, to, toName, "bag", giftTextBagCant)
				return
			}
			if why := m.stack(&it); why != "" {
				if why == giftTextCant || why == giftTextSoulbound {
					why = giftTextBagCant
				}
				m.refuse(cl, ref, to, toName, "bag", why)
				return
			}
			items = append(items, it)
		}
		call.Gave, call.Bag = tradeGoods{Items: items}, &giftBag{Key: msg.BagKey}
		itemOut, bagOut = items[0], items[1:]
	case msg.Item != nil && msg.Box == nil && msg.Bag == nil:
		it := *msg.Item
		if why := m.stack(&it); why != "" {
			m.refuse(cl, ref, to, toName, "item", why)
			return
		}
		if it.C == "note" {
			if len(msg.Note) > 0 && string(msg.Note) != "null" {
				// wordfilter.go, and the writer the giver's game names (drops_notes.go cleanNoteClaim).
				remake, _ := m.h.ProvidedLocked("boards.remake").(func(string) bool)
				c := cleanNoteClaim(msg.Note, from, remake)
				if c.Title != "" || c.Body != "" {
					call.Note = &giftNote{Title: c.Title, Body: c.Body, Author: c.Author, Remake: c.Remake}
				}
			}
			it.N, it.R, it.T = 1, nil, nil
		} else if len(msg.Note) > 0 && string(msg.Note) != "null" {
			m.refuse(cl, ref, to, toName, "bad", giftTextBad)
			return
		}
		call.Gave = tradeGoods{Items: []tradeItem{it}}
		itemOut = it
	case msg.Box != nil && msg.Item == nil && msg.Bag == nil && noNote:
		if len(msg.Box) < 1 || len(msg.Box) > giftBoxSlots {
			m.refuse(cl, ref, to, toName, "box", giftTextBoxBad)
			return
		}
		items := []tradeItem{{C: "bag_gift_box", N: 1}}
		seen := map[string]bool{}
		for _, raw := range msg.Box {
			it := raw
			if giftNoBoxRe.MatchString(it.C) || seen[it.C] {
				m.refuse(cl, ref, to, toName, "box", giftTextBoxBad)
				return
			}
			seen[it.C] = true
			if why := m.stack(&it); why != "" {
				m.refuse(cl, ref, to, toName, "item", why)
				return
			}
			items = append(items, it)
		}
		call.Gave, call.Box = tradeGoods{Items: items}, true
		boxOut = items[1:]
	default:
		m.refuse(cl, ref, to, toName, "bad", giftTextBad)
		return
	}
	if _, waiting := m.busy[from]; waiting {
		m.refuse(cl, ref, to, toName, "busy", giftTextBusy)
		return
	}
	if m.site == nil {
		m.refuse(cl, ref, to, toName, "off", giftTextOff)
		return
	}
	call.Op = "gift-" + m.newID()
	m.busy[from] = call.Op
	site := m.site
	fromName := cl.Name()
	m.spawn(func() {
		a := site.gift(call)
		m.h.After(0, func() {
			if m.busy[from] == call.Op {
				delete(m.busy, from)
			}
			if a.Status == "" {
				// No answer: the op is idempotent at the site; a settled one reaches both games on their next connect.
				a.Status, a.Why, a.Text = "refused", "off", giftTextOff
			}
			if w := siteWear(call.Gave.Items, a.Items); a.Status == "settled" && w != nil {
				switch {
				case call.Bag != nil:
					itemOut, bagOut = w[0], w[1:]
				case call.Box:
					boxOut = w[1:]
				default:
					itemOut = w[0]
				}
			}
			out := map[string]any{"t": "gift_given", "op": call.Op, "ref": ref, "to": map[string]any{"id": to, "name": toName}, "status": a.Status, "why": a.Why, "text": a.Text, "item": itemOut, "box": boxOut, "note": call.Note != nil}
			if call.Bag != nil {
				out["bag"], out["bagKey"] = bagOut, call.Bag.Key
			}
			if a.Status == "settled" {
				// W201 + Dec 30 chat: if the receiver's persisted save or connect ticket lags behind their live
				// in-session level-up, use the max of persisted save, connect ticket, and levels.reached so
				// kindly_randomness ("Give to 5 Level 3, 4, or 5 Players") still credits reliably.
				lvl := a.Level
				if o := m.h.ClientLocked(to); o != nil && o.Level() > lvl {
					lvl = o.Level()
				}
				if since, _ := m.h.ProvidedLocked("levels.reached").(func(int64) int); since != nil {
					if r := since(to); r > lvl {
						lvl = r
					}
				}
				out["level"] = lvl
			}
			if c := m.h.ClientLocked(from); c != nil {
				m.h.SendLocked(c, out)
			}
			if a.Status != "settled" {
				return
			}
			log.Printf("gifts: %d gave %d %s", from, to, call.Op)
			if o := m.h.ClientLocked(to); o != nil {
				var note any
				if call.Note != nil {
					note = giftNoteOut(call.Note, a.Note, from, fromName)
				}
				got := map[string]any{"t": "gift_got", "op": call.Op, "from": map[string]any{"id": from, "name": fromName}, "item": itemOut, "box": boxOut, "note": note}
				if call.Bag != nil {
					got["bag"] = bagOut
				}
				m.h.SendLocked(o, got)
			}
		})
	})
}

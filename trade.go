package main

// Trading (multiplayer phase 4): two players on the same street offer items
// and currants, both accept, and the server says what each one receives, as
// in the original. The rules are GameServerJS players/inc_trading.js and
// main.js (doStartTrade 5868 .. doTradeUnlock 5952); the client flow and its
// words are glitch-client TradeDialog.as and TradeManager.as.
//
// Client to server:
//
//	{"t":"trade_start","id":7}                     offer to trade with player 7 (or "name":"Ada", someone on your street)
//	{"t":"trade_offer","trade":"…","v":3,"items":[{"c":"apple","n":5,"r":40}],"currants":20}
//	                                               your whole offer, version v (each one higher); r is a tool's points left
//	{"t":"trade_accept","trade":"…","mine":3,"seen":2}  accept: your offer v3 for theirs v2
//	{"t":"trade_unlock","trade":"…"}               edit again (your acceptance goes)
//	{"t":"trade_cancel","trade":"…"}
//	{"t":"trade_check","trade":"…"}                you hold items for this trade: what became of it?
//	{"t":"trade_ack","trade":"…"}                  you applied its trade_done and saved
//
// Server to client:
//
//	{"t":"trade_open","trade":"…","with":{"id":7,"name":"Ada"},"by":7}
//	{"t":"trade_state","trade":"…","mine":Side,"theirs":Side,"rejected":4}   after every change; rejected: your offer v4 was refused
//	{"t":"trade_cancel","trade":"…","by":{"id":7,"name":"Ada"}}           it ended without a swap (by is absent when you ended it)
//	{"t":"trade_void","trade":"…"}                 the answer to a check: it never completed, take your items back
//	{"t":"trade_done","trade":"…","with":{…},"gave":Offer,"got":Offer}   sent until you trade_ack it, again on each connect
//	{"t":"trade_activity","text":"…"}              a line for the activity log
//	{"t":"error","code":"trade","message":"…"}     the source's refusal, said to the player
//
// Side is {"v","items","currants","accepted"}; Offer is {"items","currants"}.
//
// Escrow. The source moves offered items out of the pack into a hidden escrow
// bag (trading_add_item_do 422-579, bag_escrow, 6 slots) and currants into
// trading.currants (805-868); cancel or logout puts them back (rollback
// 288-349, player.js:242 and :171), completion moves each escrow into the
// other pack (trading_transfer 1065-1130). Here each client keeps its own
// escrow, the trade hold, saved with the character before it sends an offer;
// the server holds both offers and decides. A trade_done lists exactly what
// each side gave and gets; the client removes the gave part of its hold,
// returns the rest, adds the got part and saves, then acks. Until the ack the
// done stays pending: it is sent again on every connect and answers every
// check, and that character cannot start another trade (the source's
// "unsettled items from a previous trade", 99-104). Pending dones are written
// to a journal before they are sent (tradeJournal), so a server restart does
// not forget a swap one side has not applied yet.
//
// Rules kept from the source:
//   - Start (trading_request_start 79-210): not while trading or unsettled,
//     not with yourself, the other player online and on the same street, not
//     busy or unsettled (they hear why); the window opens for both at once
//     (trade_start is sent to the target, the requester opens on its ok).
//   - Any change to either offer clears both acceptances (389-390, 611-612,
//     740-741, 831-832); unlock clears only your own (948); when both have
//     accepted the trade completes (911-916).
//   - Leaving the street (teleport, player.js:611), going offline (logout,
//     player.js:242) and cancelling end it; the other player is told
//     "<name> canceled their trade with you." (268-275).
//   - Items: at most 6 slots (TradeDialog.as:50), each one stack of one
//     class up to its stackmax (MakingSlot.as:162); no_trade and soulbound
//     classes refused (TradeDialog.as:1061, inc_trading.js:473-479), from
//     data/trade.json (tools/build-realtime-trade.mjs).
//
// Ours: an accept names the offer versions it accepts, so nobody accepts an
// offer they have not seen; a re-join within tradeSettle (a new outfit) keeps
// the trade; a new socket for a character ends its open trade (the old page's
// escrow comes back through trade_check); rates and caps.
//
// The ledger (G335, ledger.go): the Groddle site holds every multiplayer
// character's currants and tradeable things. When both sides have accepted,
// the trade is settling: it is journalled, the site is asked to move both
// ledgers (refusing when a giver's ledger lacks what it gives), and only a
// settled trade becomes a trade_done. While it settles neither side can
// change, cancel or start a trade, and leaving or going offline does not end
// it. With no answer the server voids it at the site; until the site has said
// settled or void (it records exactly one), both players stay unsettled, and a
// restart asks again when either one connects. The client's hold, done and
// ack are unchanged: the site already counts a settled trade, and holds a
// save that has not applied it yet to the ledger as it was before the trade.
// A tool's points r are clamped to the class's capacity (trade.json pts).
//
// -trade-ledger off brings back the client-trusted swap (development only):
// the server cannot see packs then, so a modified client can offer what it
// does not have, or never apply a done. Without -ledger-url and with the
// ledger on, trades are refused. Either way an offer is only ever swapped
// once, both sides get the same record, and a swap is never both completed
// and voided.
//
// Server to client while settling: trade_state carries "settling":true.
//
// Trade requests (requests.go, register G329, players/inc_requests.js), part of this module:
//
//	{"t":"trade_request"}                    client: look for someone to trade with on this street (5 minutes)
//	{"t":"trade_request_cancel"}             client: End trade
//	{"t":"trade_request_accept","from":7}    client: Start negotiation! (a trade_start with the requester)
//	{"t":"trade_requested","from":{"id":7,"name":"Ada"},"text":"…","timeout":300,"mine":false}  server: to the street and arrivals
//	{"t":"trade_unrequested","from":7,"text":"…"}  server: it ended (accepted, End trade, timed out, the requester left)

import (
	"bufio"
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

//go:embed data/trade.json
var tradeJSON []byte

const (
	tradeSlots       = 6             // TradeDialog.as:50 MAX_TRADE_SLOTS
	tradeSlotMax     = 9999          // MakingSlot.as:25 MAX_COUNT
	tradeMaxCurrants = 1_000_000_000 // ours: far above any purse
	tradeMaxPoints   = 1_000_000     // ours: a tool's points left, passed on as sent
	tradeSettle      = 1500 * time.Millisecond
	tradeStartBurst  = 3
	tradeStartEvery  = 3 * time.Second
	tradeEditBurst   = 20
	tradeEditEvery   = 150 * time.Millisecond
	tradeMaxName     = 64
	tradeMaxID       = 40
	tradeCompactAt   = 2000 // journal lines before it is rewritten
)

// Words players read: inc_trading.js unless marked ours.
const (
	tradeTextBusySelf     = "You are already trading with someone else. Finish that up first."                                                      // 91
	tradeTextUnsettled    = "You have unsettled items from a previous trade. Make some room in your pack for them before attempting another trade." // 102
	tradeTextSelf         = "No trading with yourself."                                                                                             // 113
	tradeTextNoPlayer     = "Not a valid target player."                                                                                            // 121
	tradeTextOffline      = "That player is not online."                                                                                            // 135
	tradeTextElsewhere    = "Oh come on, they're not even in the same location as you!"                                                             // 142
	tradeTextTheyBusy     = "That player is already trading with someone else. Please wait until they are done."                                    // 154
	tradeTextUnavailable  = "That player is not available for trading right now."                                                                   // 166
	tradeTextNotTrading   = "You are not trading with that player."                                                                                 // 225
	tradeTextCantTrade    = "You can't trade this item!"                                                                                            // TradeDialog.as:1063
	tradeTextSoulbound    = "That item is locked to you, and can't be traded."                                                                      // 477
	tradeTextTooMany      = "You don't have enough of that item."                                                                                   // 456
	tradeTextSlot         = "That won't fit in the trade window."                                                                                   // ours
	tradeTextCurrants     = "You don't have enough currants for that."                                                                              // 846
	tradeTextSeenStale    = "Their offer just changed. Have another look before you accept."                                                        // ours
	tradeTextNotFinished  = "The trade could not be finished, so nothing changed hands."                                                            // ours
	tradeTextSettling     = "The trade is being finished."                                                                                          // ours
	tradeTextNoLedger     = "Trading is not set up on this server."                                                                                 // ours
	tradeTextBusyHeard    = " wanted to trade with you, but you are busy."                                                                          // 151
	tradeTextUnsettledHrd = " wanted to trade with you, but you have an unsettled previous trade."                                                  // 163
)

// tradeJournalPath is where finished trades wait for both acks. Empty: beside
// the -secret-file (realtime-trades.jsonl), or memory only without one;
// "off": memory only.
var tradeJournalPath = flag.String("trade-journal", "", "file that keeps finished trades until both players have applied them (default: realtime-trades.jsonl beside -secret-file; off: memory only)")

// tradeJournalForTest lets a test give the module a journal; under go test the flag is ignored.
var tradeJournalForTest string

func init() { modules = append(modules, newTrades) }

type tradeClass struct {
	Max    int    `json:"max"`
	Name   string `json:"name"`
	Plural string `json:"plural"`
	Pts    int    `json:"pts,omitempty"`   // a tool's points capacity
	Food   bool   `json:"food,omitempty"`  // include/food.js is_food: a street Piggy eats it off the ground (drops.go)
	Sates  bool   `json:"sates,omitempty"` // food of base cost 5 or more: feeding it sates a hungry Piggy (npc_piggy.js 672-676)
	Cost   int    `json:"cost,omitempty"`  // a food's base_cost: what it adds to a Batterfly's food counter (npc_batterfly.js 796-797)
	Tag    string `json:"tag,omitempty"`   // the kind of words a copy carries as t (copytags.go): name, phrases, giant, still, script, plop
	Seed   string `json:"seed,omitempty"`  // a crop's seed class (crop_base produced_by_class): fed to a street Piggy it counts toward a Plop (objects_pigs_plops.go)
	Float  bool   `json:"float,omitempty"` // #764: itemDef obey_physics false, it stays where it is dropped, mid-air included (drops.go dropFloatAt)
	Rare   bool   `json:"rare,omitempty"`  // R64: a rare_item (antique_spigot.js 326-334 canPickup): off the shared ground only its dropper takes it (drops.go)
}

type tradeTable struct {
	Slots       int                   `json:"slots"`
	Tags        copyTagRules          `json:"tags"`
	Items       map[string]tradeClass `json:"items"`
	Untradeable map[string]string     `json:"untradeable"`
	// #891: note.js canPickup 200-207: these classes never come up off these streets (the greeting
	// locations: Gentle Island and the Start streets; the game's js/ground-rules.js), drops.go.
	Greeting struct {
		Classes []string `json:"classes"`
		Streets []string `json:"streets"`
	} `json:"greeting"`
}

type tradeItem struct {
	C string          `json:"c"`
	N int             `json:"n"`
	R *int            `json:"r,omitempty"`
	T json.RawMessage `json:"t,omitempty"` // a one-copy stack's own words (copytags.go), checked before it goes anywhere
}

// tradeGoods is what one side puts in: items and currants.
type tradeGoods struct {
	Items    []tradeItem `json:"items"`
	Currants int64       `json:"currants"`
}

func (g tradeGoods) empty() bool { return len(g.Items) == 0 && g.Currants == 0 }

func (g tradeGoods) same(o tradeGoods) bool {
	if g.Currants != o.Currants || len(g.Items) != len(o.Items) {
		return false
	}
	for i := range g.Items {
		a, b := g.Items[i], o.Items[i]
		if a.C != b.C || a.N != b.N || (a.R == nil) != (b.R == nil) || (a.R != nil && *a.R != *b.R) || !bytes.Equal(a.T, b.T) {
			return false
		}
	}
	return true
}

type tradeSide struct {
	id       int64
	name     string
	v        int64
	goods    tradeGoods
	accepted bool
}

type openTrade struct {
	id       string
	street   string
	by       int64
	sides    [2]*tradeSide
	settle   func() bool
	settling bool // both accepted: the site's ledger is deciding
}

// settleWait is a trade waiting for the site's ledger: t is the open trade
// (nil for one replayed from the journal after a restart).
type settleWait struct {
	rec   *tradeRecord
	t     *openTrade
	busy  bool // a call is out
	tries int  // void calls that got no answer
}

func (t *openTrade) side(id int64) (me, them *tradeSide) {
	if t.sides[0].id == id {
		return t.sides[0], t.sides[1]
	}
	if t.sides[1].id == id {
		return t.sides[1], t.sides[0]
	}
	return nil, nil
}

// tradeRecord is a finished trade until both sides ack it (journalled).
type tradeRecord struct {
	Trade string        `json:"trade"`
	At    int64         `json:"at"`
	IDs   [2]int64      `json:"ids"`
	Names [2]string     `json:"names"`
	Gave  [2]tradeGoods `json:"gave"`
	Acked [2]bool       `json:"acked"`
}

func (r *tradeRecord) index(id int64) int {
	if r.IDs[0] == id && !r.Acked[0] {
		return 0
	}
	if r.IDs[1] == id && !r.Acked[1] {
		return 1
	}
	return -1
}

type trades struct {
	h        *Hub
	table    tradeTable
	boot     string
	seq      int64
	of       map[int64]*openTrade
	byID     map[string]*openTrade
	done     map[string]*tradeRecord
	starts   map[int64]*bucket
	edits    map[int64]*bucket
	journal  *tradeJournal
	ledger   ledgerSite             // nil: the client-trusted swap
	noLedger bool                   // the ledger is on but not set up: trades are refused
	settling map[string]*settleWait // by trade id
	spawn    func(func())           // runs a ledger call off the hub lock (tests run it in place)
	req      *tradeRequests         // trade requests (requests.go)
}

func newTrades(h *Hub) Module {
	var table tradeTable
	if err := json.Unmarshal(tradeJSON, &table); err != nil || len(table.Items) == 0 {
		panic(fmt.Sprintf("realtime: data/trade.json: %v", err))
	}
	path := tradeJournalForTest
	if !testing.Testing() && tradeJournalForTest == "" {
		path = *tradeJournalPath
		if path == "" {
			if f := flag.Lookup("secret-file"); f != nil && f.Value.String() != "" {
				path = filepath.Join(filepath.Dir(expandHome(f.Value.String())), "realtime-trades.jsonl")
			}
		}
	}
	if path == "off" {
		path = ""
	}
	m := newTradesWith(h, table, path)
	if !testing.Testing() {
		m.ledger, m.noLedger = newLedgerFromFlags()
	}
	return m
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

func newTradesWith(h *Hub, table tradeTable, journalPath string) *trades {
	if table.Slots <= 0 || table.Slots > tradeSlots {
		table.Slots = tradeSlots
	}
	m := &trades{h: h, table: table, boot: strconv.FormatInt(h.Now().UnixMilli(), 36),
		of: map[int64]*openTrade{}, byID: map[string]*openTrade{}, done: map[string]*tradeRecord{},
		starts: map[int64]*bucket{}, edits: map[int64]*bucket{}, settling: map[string]*settleWait{},
		spawn: func(fn func()) { go fn() }}
	if journalPath != "" && journalPath != "off" { // "off": memory only, as the flag says
		j, pending, settles, err := openTradeJournal(journalPath)
		if err != nil {
			log.Printf("trade journal %s: %v (finished trades are kept in memory only)", journalPath, err)
		} else {
			m.journal = j
			for _, r := range pending {
				m.done[r.Trade] = r
			}
			for _, r := range settles {
				m.settling[r.Trade] = &settleWait{rec: r}
			}
			log.Printf("trade journal %s: %d finished trades waiting for an ack, %d waiting for the ledger", journalPath, len(pending), len(settles))
		}
	}
	return m
}

func (m *trades) Register(r *Registry) {
	r.Handle("trade_start", m.start)
	r.Handle("trade_offer", m.offer)
	r.Handle("trade_accept", m.accept)
	r.Handle("trade_unlock", m.unlock)
	r.Handle("trade_cancel", m.cancelMsg)
	r.Handle("trade_check", m.check)
	r.Handle("trade_ack", m.ack)
	// Trade requests (requests.go, players/inc_requests.js): the player who accepts one starts a
	// trade with the requester (inc_requests.js:117 from.trading_request_start), with start's checks.
	m.req = newTradeRequests(m.h, func(cl *Client, id int64) {
		m.start(cl, json.RawMessage(`{"id":`+strconv.FormatInt(id, 10)+`}`))
	})
	r.Handle("trade_request", m.req.post)
	r.Handle("trade_request_cancel", m.req.cancelMsg)
	r.Handle("trade_request_accept", m.req.accept)
	r.OnJoin(m.req.joined)
	r.OnLeave(m.req.left)
	r.OnDisconnect(m.req.offline)
	r.OnConnect(m.connected)
	r.OnJoin(m.joined)
	r.OnLeave(func(cl *Client, _ string) { m.left(cl) })
	r.OnDisconnect(func(cl *Client) {
		if t := m.of[cl.ID()]; t != nil && !t.settling {
			m.cancel(t, cl.ID())
		}
	})
	r.OnShutdown(func() {
		if m.journal != nil {
			m.journal.flush()
		}
	})
}

// —— Sending ——

func (m *trades) to(id int64, msg any) {
	if cl := m.h.ClientLocked(id); cl != nil {
		m.h.SendLocked(cl, msg)
	}
}

func (m *trades) refuse(cl *Client, text string) { m.h.ErrorLocked(cl, "trade", text) }

func sideJSON(s *tradeSide) map[string]any {
	items := s.goods.Items
	if items == nil {
		items = []tradeItem{}
	}
	return map[string]any{"v": s.v, "items": items, "currants": s.goods.Currants, "accepted": s.accepted}
}

// theirsJSON is the other side's offer as one player sees it: a note's words without the writer its
// giver's game names, which nobody has checked yet (notes2: the site names the writer once it settles).
func theirsJSON(s *tradeSide) map[string]any {
	out := sideJSON(s)
	items := make([]tradeItem, len(s.goods.Items))
	copy(items, s.goods.Items)
	for i := range items {
		if items[i].C == noteClass && len(items[i].T) > 0 {
			var c noteClaim
			_ = json.Unmarshal(items[i].T, &c)
			items[i].T, _ = json.Marshal(noteWordsOnly{Title: c.Title, Body: c.Body, Remake: c.Remake})
		}
	}
	out["items"] = items
	return out
}

// noteWordsOnly is a note's words with no writer named (an offer not yet settled).
type noteWordsOnly struct {
	Title  string `json:"title"`
	Body   string `json:"body"`
	Remake bool   `json:"remake,omitempty"`
}

// waiting: a trade replayed from the journal this character is in, still waiting for the ledger.
func (m *trades) waiting(id int64) *settleWait {
	for _, st := range m.settling {
		if st.t == nil && (st.rec.IDs[0] == id || st.rec.IDs[1] == id) {
			return st
		}
	}
	return nil
}

func goodsJSON(g tradeGoods) map[string]any {
	items := g.Items
	if items == nil {
		items = []tradeItem{}
	}
	return map[string]any{"items": items, "currants": g.Currants}
}

// pushState sends both sides the trade as each sees it.
func (m *trades) pushState(t *openTrade) {
	for _, s := range t.sides {
		m.stateTo(t, s.id, 0)
	}
}

// stateTo sends one side the trade; rejected names an offer version of theirs that was refused.
func (m *trades) stateTo(t *openTrade, id int64, rejected int64) {
	me, them := t.side(id)
	msg := map[string]any{"t": "trade_state", "trade": t.id, "mine": sideJSON(me), "theirs": theirsJSON(them)}
	if t.settling {
		msg["settling"] = true
	}
	if rejected > 0 {
		msg["rejected"] = rejected
	}
	m.to(id, msg)
}

func (m *trades) sendOpen(t *openTrade, id int64) {
	_, them := t.side(id)
	m.to(id, map[string]any{"t": "trade_open", "trade": t.id, "with": map[string]any{"id": them.id, "name": them.name}, "by": t.by})
}

func (m *trades) sendDone(r *tradeRecord, i int) {
	o := 1 - i
	m.to(r.IDs[i], map[string]any{"t": "trade_done", "trade": r.Trade, "with": map[string]any{"id": r.IDs[o], "name": r.Names[o]},
		"gave": goodsJSON(r.Gave[i]), "got": goodsJSON(r.Gave[o])})
}

// unsettled: a finished trade this character has not acked yet, or one still waiting for the ledger.
func (m *trades) unsettled(id int64) bool {
	if m.waiting(id) != nil {
		return true
	}
	for _, r := range m.done {
		if r.index(id) >= 0 {
			return true
		}
	}
	return false
}

func (m *trades) pendingFor(id int64) []*tradeRecord {
	var out []*tradeRecord
	for _, r := range m.done {
		if r.index(id) >= 0 {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].At < out[b].At })
	return out
}

// —— Rates ——

func (m *trades) allow(set map[int64]*bucket, cl *Client, burst float64, every time.Duration) bool {
	b := set[cl.ID()]
	if b == nil {
		b = &bucket{}
		set[cl.ID()] = b
	}
	if b.take(m.h.Now(), burst, every) {
		return true
	}
	m.h.ErrorLocked(cl, "slow_down", "Slow down a little.")
	return false
}

// —— Handlers ——

func (m *trades) start(cl *Client, frame json.RawMessage) {
	var msg struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	if json.Unmarshal(frame, &msg) != nil || (msg.ID <= 0 && strings.TrimSpace(msg.Name) == "") {
		m.refuse(cl, tradeTextNoPlayer)
		return
	}
	if !m.allow(m.starts, cl, tradeStartBurst, tradeStartEvery) {
		return
	}
	if m.noLedger {
		m.refuse(cl, tradeTextNoLedger)
		return
	}
	if held := m.h.restartHoldLocked(); held != "" { // restart_notice.go
		m.refuse(cl, held)
		return
	}
	if m.of[cl.ID()] != nil {
		m.refuse(cl, tradeTextBusySelf)
		return
	}
	if m.unsettled(cl.ID()) {
		m.refuse(cl, tradeTextUnsettled)
		return
	}
	var target *Client
	if msg.ID > 0 {
		if msg.ID == cl.ID() {
			m.refuse(cl, tradeTextSelf)
			return
		}
		target = m.h.ClientLocked(msg.ID)
		if target == nil {
			m.refuse(cl, tradeTextOffline)
			return
		}
	} else {
		name := cleanChat(msg.Name)
		if r := []rune(name); len(r) > tradeMaxName {
			name = string(r[:tradeMaxName])
		}
		if strings.EqualFold(name, cl.Name()) {
			m.refuse(cl, tradeTextSelf)
			return
		}
		if cl.Street() != "" {
			for _, o := range m.h.StreetLocked(cl.Street()) {
				if o.ID() != cl.ID() && strings.EqualFold(o.Name(), name) {
					target = o
					break
				}
			}
		}
		if target == nil {
			m.refuse(cl, tradeTextNoPlayer)
			return
		}
	}
	if blockedBetween(m.h, cl.ID(), target.ID()) {
		m.refuse(cl, "You are blocking or blocked by that player.") // inc_trading.js:125-130
		return
	}
	if cl.Street() == "" || target.Street() != cl.Street() {
		m.refuse(cl, tradeTextElsewhere)
		return
	}
	if m.of[target.ID()] != nil {
		m.to(target.ID(), map[string]any{"t": "trade_activity", "text": cl.Name() + tradeTextBusyHeard})
		m.refuse(cl, tradeTextTheyBusy)
		return
	}
	if m.unsettled(target.ID()) {
		m.to(target.ID(), map[string]any{"t": "trade_activity", "text": cl.Name() + tradeTextUnsettledHrd})
		m.refuse(cl, tradeTextUnavailable)
		return
	}
	m.seq++
	t := &openTrade{id: m.boot + "-" + strconv.FormatInt(m.seq, 36), street: cl.Street(), by: cl.ID(),
		sides: [2]*tradeSide{{id: cl.ID(), name: cl.Name()}, {id: target.ID(), name: target.Name()}}}
	m.of[cl.ID()] = t
	m.of[target.ID()] = t
	m.byID[t.id] = t
	m.sendOpen(t, cl.ID())
	m.sendOpen(t, target.ID())
	m.pushState(t)
}

// mine finds the open trade a message names, for a character in it.
func (m *trades) mine(cl *Client, id string) (*openTrade, *tradeSide, *tradeSide) {
	t := m.of[cl.ID()]
	if t == nil || t.id != id {
		return nil, nil, nil
	}
	me, them := t.side(cl.ID())
	return t, me, them
}

func tradeIDOK(id string) bool {
	if id == "" || len(id) > tradeMaxID {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return true
}

// checkGoods validates an offer against the trade table; "" when it is fine.
func (m *trades) checkGoods(g *tradeGoods) string {
	if len(g.Items) > m.table.Slots {
		return tradeTextSlot
	}
	for i := range g.Items {
		it := &g.Items[i]
		cls, ok := m.table.Items[it.C]
		if !ok {
			if m.table.Untradeable[it.C] == "soulbound" {
				return tradeTextSoulbound
			}
			return tradeTextCantTrade
		}
		if it.N < 1 {
			return tradeTextTooMany
		}
		if it.N > cls.Max || it.N > tradeSlotMax {
			return tradeTextSlot
		}
		if it.R != nil && (*it.R < 0 || *it.R > tradeMaxPoints) {
			return tradeTextCantTrade
		}
		if it.R != nil && cls.Pts > 0 && *it.R > cls.Pts {
			r := cls.Pts // a tool never holds more than its capacity (tools.js capacity)
			it.R = &r
		}
		m.table.cleanTag(it, m.h.Now()) // the offering side's own copy: its words, checked (copytags.go)
	}
	if g.Currants < 0 || g.Currants > tradeMaxCurrants {
		return tradeTextCurrants
	}
	return ""
}

func (m *trades) offer(cl *Client, frame json.RawMessage) {
	var msg struct {
		Trade    string      `json:"trade"`
		V        int64       `json:"v"`
		Items    []tradeItem `json:"items"`
		Currants int64       `json:"currants"`
	}
	if json.Unmarshal(frame, &msg) != nil || !tradeIDOK(msg.Trade) {
		m.refuse(cl, tradeTextNotTrading)
		return
	}
	if !m.allow(m.edits, cl, tradeEditBurst, tradeEditEvery) {
		if t, me, _ := m.mine(cl, msg.Trade); t != nil && msg.V > me.v {
			m.stateTo(t, cl.ID(), msg.V)
		}
		return
	}
	t, me, them := m.mine(cl, msg.Trade)
	if t == nil {
		m.refuse(cl, tradeTextNotTrading)
		return
	}
	if t.settling {
		m.refuse(cl, tradeTextSettling)
		return
	}
	if msg.V <= me.v || msg.V > 1<<40 {
		return // a stale or repeated version: the newer one already stands
	}
	goods := tradeGoods{Items: msg.Items, Currants: msg.Currants}
	if why := m.checkGoods(&goods); why != "" {
		m.refuse(cl, why)
		m.stateTo(t, cl.ID(), msg.V)
		return
	}
	m.notesFromGiver(&goods, cl)
	changed := !goods.same(me.goods)
	me.v = msg.V
	me.goods = goods
	if changed {
		me.accepted = false
		them.accepted = false
	}
	m.pushState(t)
}

// notesFromGiver (R63, notes2): a note offered keeps its words (checked and filtered by copytags.go) and
// the writer the giver's game names, as a claim {title, body, author, remake?} (drops_notes.go noteClaim:
// author 0 for the giver; remake set here, boards.go). Glitch moved the note itself with its last_editor
// (note.js 228-260), so a note Ada wrote reads "Ada" in Cy's hands after Bo trades it: who wrote it is the
// site's to say from its own records once the trade settles (the site's NoteTrail, as for a note on the
// ground), never the giver's word (notesSettled). Until then the other side sees the words alone (theirsJSON).
func (m *trades) notesFromGiver(g *tradeGoods, cl *Client) {
	remake, _ := m.h.ProvidedLocked("boards.remake").(func(string) bool)
	for i := range g.Items {
		it := &g.Items[i]
		if it.C != noteClass || it.N != 1 || len(it.T) == 0 {
			continue
		}
		c := cleanNoteClaim(it.T, cl.ID(), remake)
		if c.Title == "" && c.Body == "" {
			it.T = nil
			continue
		}
		it.T, _ = json.Marshal(c)
	}
}

// notesSettled (notes2): every note in a settled trade takes the words and writer the site found
// (a.Gave, the site's NoteTrail: its giver, unless the named writer's very words reached them). A site
// that names none (one from before, or a ledger off) leaves the giver as the writer, as on the ground
// (drops_notes.go noteDropTag). Words already settled (a journalled done) stay as they are.
func notesSettled(r *tradeRecord, a *ledgerAnswer) {
	for i := range r.Gave {
		items := make([]tradeItem, len(r.Gave[i].Items))
		copy(items, r.Gave[i].Items)
		for j := range items {
			it := &items[j]
			if it.C != noteClass || len(it.T) == 0 {
				continue
			}
			var site json.RawMessage
			if a != nil && len(a.Gave) == len(r.Gave) && j < len(a.Gave[i].Items) && a.Gave[i].Items[j].C == noteClass {
				site = cleanNoteTag(a.Gave[i].Items[j].T)
			}
			if site != nil {
				it.T = site
				continue
			}
			var probe struct {
				Author json.RawMessage `json:"author"`
			}
			_ = json.Unmarshal(it.T, &probe)
			if (len(probe.Author) > 0 && probe.Author[0] == '{') || string(probe.Author) == "null" {
				it.T = cleanNoteTag(it.T) // settled already (a done from the journal)
				continue
			}
			var c noteClaim
			_ = json.Unmarshal(it.T, &c)
			name := r.Names[i]
			if name == "" {
				name = unnamedPlayer
			}
			it.T = noteDropTag(c, r.IDs[i], name)
		}
		r.Gave[i].Items = items
	}
}

func (m *trades) accept(cl *Client, frame json.RawMessage) {
	var msg struct {
		Trade string `json:"trade"`
		Mine  int64  `json:"mine"`
		Seen  int64  `json:"seen"`
	}
	if json.Unmarshal(frame, &msg) != nil || !tradeIDOK(msg.Trade) {
		m.refuse(cl, tradeTextNotTrading)
		return
	}
	if !m.allow(m.edits, cl, tradeEditBurst, tradeEditEvery) {
		return
	}
	t, me, them := m.mine(cl, msg.Trade)
	if t == nil {
		m.refuse(cl, tradeTextNotTrading)
		return
	}
	if t.settling {
		return // already accepted by both
	}
	if msg.Mine != me.v || msg.Seen != them.v {
		m.refuse(cl, tradeTextSeenStale)
		m.pushState(t)
		return
	}
	me.accepted = true
	if them.accepted {
		m.complete(t)
		return
	}
	m.pushState(t)
}

func (m *trades) unlock(cl *Client, frame json.RawMessage) {
	var msg struct {
		Trade string `json:"trade"`
	}
	if json.Unmarshal(frame, &msg) != nil || !tradeIDOK(msg.Trade) {
		return
	}
	if !m.allow(m.edits, cl, tradeEditBurst, tradeEditEvery) {
		return
	}
	t, me, _ := m.mine(cl, msg.Trade)
	if t == nil {
		m.refuse(cl, tradeTextNotTrading)
		return
	}
	if t.settling {
		m.refuse(cl, tradeTextSettling)
		return
	}
	me.accepted = false
	m.pushState(t)
}

func (m *trades) cancelMsg(cl *Client, frame json.RawMessage) {
	var msg struct {
		Trade string `json:"trade"`
	}
	if json.Unmarshal(frame, &msg) != nil || !tradeIDOK(msg.Trade) {
		return
	}
	if t, _, _ := m.mine(cl, msg.Trade); t != nil {
		if t.settling {
			m.refuse(cl, tradeTextSettling)
			return
		}
		m.cancel(t, cl.ID())
		return
	}
	m.answer(cl, msg.Trade)
}

func (m *trades) check(cl *Client, frame json.RawMessage) {
	var msg struct {
		Trade string `json:"trade"`
	}
	if json.Unmarshal(frame, &msg) != nil || !tradeIDOK(msg.Trade) {
		return
	}
	if t, _, _ := m.mine(cl, msg.Trade); t != nil {
		m.sendOpen(t, cl.ID())
		m.pushState(t)
		return
	}
	m.answer(cl, msg.Trade)
}

// answer says what became of a trade that is not open for cl: done (until
// acked) or void.
func (m *trades) answer(cl *Client, id string) {
	if st := m.settling[id]; st != nil && (st.rec.IDs[0] == cl.ID() || st.rec.IDs[1] == cl.ID()) {
		return // the ledger has not said yet: the done or the void comes when it does
	}
	if r := m.done[id]; r != nil {
		if i := r.index(cl.ID()); i >= 0 {
			m.sendDone(r, i)
			return
		}
	}
	m.h.SendLocked(cl, map[string]any{"t": "trade_void", "trade": id})
}

func (m *trades) ack(cl *Client, frame json.RawMessage) {
	var msg struct {
		Trade string `json:"trade"`
	}
	if json.Unmarshal(frame, &msg) != nil || !tradeIDOK(msg.Trade) {
		return
	}
	r := m.done[msg.Trade]
	if r == nil {
		return
	}
	i := r.index(cl.ID())
	if i < 0 {
		return
	}
	r.Acked[i] = true
	if m.journal != nil {
		if err := m.journal.writeAsync(tradeEntry{Ack: msg.Trade, Who: cl.ID()}); err != nil {
			log.Printf("trade journal: %v", err)
		}
	}
	if r.Acked[0] && r.Acked[1] {
		delete(m.done, msg.Trade)
		m.compact()
	}
}

// —— Endings ——

func (m *trades) drop(t *openTrade) {
	if t.settle != nil {
		t.settle()
		t.settle = nil
	}
	for _, s := range t.sides {
		if m.of[s.id] == t {
			delete(m.of, s.id)
		}
	}
	delete(m.byID, t.id)
}

// cancel ends a trade with no swap (trading_cancel 216-286): both escrows go
// back; the other side is told who ended it.
func (m *trades) cancel(t *openTrade, by int64) {
	m.drop(t)
	var byName string
	if s, _ := t.side(by); s != nil {
		byName = s.name
	}
	for _, s := range t.sides {
		msg := map[string]any{"t": "trade_cancel", "trade": t.id}
		if s.id != by && byName != "" {
			msg["by"] = map[string]any{"id": by, "name": byName}
		}
		m.to(s.id, msg)
	}
}

// complete swaps the offers (trading_complete 968-1058): the record is
// journalled before anyone hears of it.
func (m *trades) complete(t *openTrade) {
	r := &tradeRecord{Trade: t.id, At: m.h.Now().UnixMilli(),
		IDs: [2]int64{t.sides[0].id, t.sides[1].id}, Names: [2]string{t.sides[0].name, t.sides[1].name},
		Gave: [2]tradeGoods{t.sides[0].goods, t.sides[1].goods}}
	if m.ledger != nil {
		m.startSettle(t, r)
		return
	}
	notesSettled(r, nil)
	if m.journal != nil {
		if err := m.journal.writeSynced(tradeEntry{Done: r}); err != nil {
			log.Printf("trade journal: %v (trade %s cancelled)", err, t.id)
			for _, s := range t.sides {
				m.to(s.id, map[string]any{"t": "trade_activity", "text": tradeTextNotFinished})
			}
			m.cancel(t, 0)
			return
		}
	}
	m.drop(t)
	m.done[r.Trade] = r
	m.sendDone(r, 0)
	m.sendDone(r, 1)
}

// —— Settling in the site's ledger (ledger.go) ——

// startSettle: both accepted. Both sides see the trade locked, and the worker
// journals it as settling (off h.mu) before asking the site's ledger.
func (m *trades) startSettle(t *openTrade, r *tradeRecord) {
	if t.settle != nil {
		t.settle()
		t.settle = nil
	}
	t.settling = true
	st := &settleWait{rec: r, t: t}
	m.settling[r.Trade] = st
	m.pushState(t)
	m.ask(st, false, true)
}

// ask makes one ledger call (and its synced journal writes) off the hub lock; the answer comes back under it.
func (m *trades) ask(st *settleWait, void, writeSettle bool) {
	st.busy = true
	rec := *st.rec
	site := m.ledger
	journal := m.journal
	m.spawn(func() {
		if writeSettle && journal != nil {
			if err := journal.writeSynced(tradeEntry{Settle: &rec}); err != nil {
				m.h.After(0, func() { m.settleJournalFailed(st, err) })
				return
			}
		}
		var a ledgerAnswer
		if site != nil {
			if void {
				a = site.void(&rec)
			} else {
				a = site.settle(&rec)
			}
		}
		var settledRec *tradeRecord
		switch a.Status {
		case "settled":
			notesSettled(&rec, &a)
			settledRec = &rec
			if journal != nil {
				if err := journal.writeSynced(tradeEntry{Done: settledRec}); err != nil {
					log.Printf("trade journal: %v (settled trade %s kept in memory)", err, rec.Trade)
				}
			}
		case "refused", "void":
			if journal != nil {
				if err := journal.writeSynced(tradeEntry{Unsettle: rec.Trade}); err != nil {
					log.Printf("trade journal: %v", err)
				}
			}
		}
		m.h.After(0, func() { m.answered(st, a, void, settledRec) })
	})
}

func (m *trades) askVoid(st *settleWait) { m.ask(st, true, false) }

func (m *trades) settleJournalFailed(st *settleWait, err error) {
	st.busy = false
	if m.settling[st.rec.Trade] != st {
		return
	}
	delete(m.settling, st.rec.Trade)
	log.Printf("trade journal: %v (trade %s cancelled)", err, st.rec.Trade)
	if st.t != nil {
		for _, s := range st.t.sides {
			m.to(s.id, map[string]any{"t": "trade_activity", "text": tradeTextNotFinished})
		}
		m.cancel(st.t, 0)
	}
}

// answered: the site's word (or its silence) on a settling trade.
func (m *trades) answered(st *settleWait, a ledgerAnswer, void bool, settledRec *tradeRecord) {
	st.busy = false
	if m.settling[st.rec.Trade] != st {
		return
	}
	switch a.Status {
	case "settled":
		m.settled(st, &a, settledRec)
	case "refused":
		m.unsettle(st, &a)
	case "void":
		m.unsettle(st, nil)
	default:
		if !void {
			log.Printf("trade ledger: no answer for %s: voiding it", st.rec.Trade)
			m.askVoid(st)
			return
		}
		st.tries++
		wait := min(time.Minute, time.Second<<min(st.tries, 6))
		log.Printf("trade ledger: no answer voiding %s (try %d): again in %s", st.rec.Trade, st.tries, wait)
		m.h.After(wait, func() {
			if m.settling[st.rec.Trade] == st && !st.busy {
				m.askVoid(st)
			}
		})
	}
}

// settled: the site moved both ledgers. From here it is today's done: journalled off-lock, sent until acked.
// Each note takes the writer the site found (notesSettled).
func (m *trades) settled(st *settleWait, a *ledgerAnswer, settledRec *tradeRecord) {
	r := settledRec
	if r == nil {
		r = st.rec
		notesSettled(r, a)
	}
	delete(m.settling, r.Trade)
	if st.t != nil {
		m.drop(st.t)
	}
	m.done[r.Trade] = r
	log.Printf("trade %s settled in the ledger", r.Trade)
	m.sendDone(r, 0)
	m.sendDone(r, 1)
}

// unsettle: the site refused it (a giver's ledger lacks what it gives) or voided it: nothing changed hands.
func (m *trades) unsettle(st *settleWait, a *ledgerAnswer) {
	r := st.rec
	var short *ledgerShort
	if a != nil {
		short = a.Short
	}
	delete(m.settling, r.Trade)
	log.Printf("trade %s not settled (short %+v)", r.Trade, short)
	if st.t != nil {
		m.cancel(st.t, 0)
	} else {
		for _, id := range r.IDs {
			m.to(id, map[string]any{"t": "trade_void", "trade": r.Trade})
		}
	}
	// After the window closes, so the words land in the activity log (inc_trading.js:456, 846).
	for _, id := range r.IDs {
		text := tradeTextNotFinished
		if short != nil && short.ID == id {
			text = tradeTextTooMany
			if short.Currants {
				text = tradeTextCurrants
			}
			// #691: it is in their pack but waits past today's limit: the site's words say when it clears.
			text = refusedText(a, text)
		}
		if cl := m.h.ClientLocked(id); cl != nil {
			m.refuse(cl, text)
		}
	}
	m.compact()
}

// —— Hooks ——

// connected: a new socket ends any open trade (its page starts afresh) and
// hears every done it has not acked.
func (m *trades) connected(cl *Client) {
	if t := m.of[cl.ID()]; t != nil && !t.settling {
		m.cancel(t, cl.ID())
	}
	for _, r := range m.pendingFor(cl.ID()) {
		m.sendDone(r, r.index(cl.ID()))
	}
	// A trade the journal kept from before a restart: ask the site what became of it.
	for _, st := range m.settling {
		if st.t == nil && !st.busy && (st.rec.IDs[0] == cl.ID() || st.rec.IDs[1] == cl.ID()) {
			m.askVoid(st)
		}
	}
}

func (m *trades) joined(cl *Client) {
	t := m.of[cl.ID()]
	if t == nil || t.settling {
		return
	}
	if cl.Street() != t.street {
		m.cancel(t, cl.ID())
	}
}

// left: off the street. A join back within tradeSettle (a new outfit joins
// again) keeps the trade; anything else ends it (player.js:611).
func (m *trades) left(cl *Client) {
	t := m.of[cl.ID()]
	if t == nil || t.settle != nil || t.settling {
		return
	}
	id := cl.ID()
	t.settle = m.h.After(tradeSettle, func() {
		t.settle = nil
		if m.byID[t.id] != t {
			return
		}
		for _, s := range t.sides {
			o := m.h.ClientLocked(s.id)
			if o == nil || o.Street() != t.street {
				m.cancel(t, id)
				return
			}
		}
	})
}

// —— Journal ——

type tradeEntry struct {
	Done     *tradeRecord `json:"done,omitempty"`
	Ack      string       `json:"ack,omitempty"`
	Who      int64        `json:"who,omitempty"`
	Settle   *tradeRecord `json:"settle,omitempty"`   // asked of the ledger, not answered yet
	Unsettle string       `json:"unsettle,omitempty"` // the ledger refused or voided it
}

// tradeJournal is an append-only file of finished trades and acks; settle/done/unsettle writes
// are synced off the hub lock, acks append without blocking h.mu on fsync, and compaction runs
// off both h.mu and j.mu.
type tradeJournal struct {
	path        string
	syncMu      sync.Mutex // serializes off-lock fsync and compaction; never taken under h.mu
	mu          sync.Mutex // protects f, lines, compacting, compactAdds; never held across fsync
	f           *os.File
	lines       int
	compacting  bool
	compactAdds []tradeEntry
}

func openTradeJournal(path string) (*tradeJournal, []*tradeRecord, []*tradeRecord, error) {
	pending := map[string]*tradeRecord{}
	settles := map[string]*tradeRecord{}
	if f, err := os.Open(path); err == nil {
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64*1024), 1<<20)
		for sc.Scan() {
			var e tradeEntry
			if json.Unmarshal(sc.Bytes(), &e) != nil {
				continue // a torn last line from a crash
			}
			if e.Settle != nil && tradeIDOK(e.Settle.Trade) {
				settles[e.Settle.Trade] = e.Settle
				continue
			}
			if e.Unsettle != "" {
				delete(settles, e.Unsettle)
				continue
			}
			if e.Done != nil && tradeIDOK(e.Done.Trade) {
				delete(settles, e.Done.Trade)
				if old := pending[e.Done.Trade]; old != nil {
					e.Done.Acked[0] = e.Done.Acked[0] || old.Acked[0]
					e.Done.Acked[1] = e.Done.Acked[1] || old.Acked[1]
				}
				pending[e.Done.Trade] = e.Done
			} else if r := pending[e.Ack]; r != nil {
				if r.IDs[0] == e.Who {
					r.Acked[0] = true
				}
				if r.IDs[1] == e.Who {
					r.Acked[1] = true
				}
			}
		}
		f.Close()
		if err := sc.Err(); err != nil {
			return nil, nil, nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil, err
	}
	var list []*tradeRecord
	for id, r := range pending {
		if r.Acked[0] && r.Acked[1] {
			delete(pending, id)
			continue
		}
		list = append(list, r)
	}
	sort.Slice(list, func(a, b int) bool { return list[a].At < list[b].At })
	var waiting []*tradeRecord
	for _, r := range settles {
		waiting = append(waiting, r)
	}
	sort.Slice(waiting, func(a, b int) bool { return waiting[a].At < waiting[b].At })
	j := &tradeJournal{path: path}
	if err := j.rewrite(list, waiting); err != nil {
		return nil, nil, nil, err
	}
	return j, list, waiting, nil
}

// rewrite replaces the file with one done line per record and one settle line per trade
// still waiting for the ledger (through a temp file and a rename).
func (j *tradeJournal) rewrite(list, waiting []*tradeRecord) error {
	if err := os.MkdirAll(filepath.Dir(j.path), 0o700); err != nil {
		return err
	}
	tmp := j.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	for _, r := range list {
		b, _ := json.Marshal(tradeEntry{Done: r})
		w.Write(append(b, '\n'))
	}
	for _, r := range waiting {
		b, _ := json.Marshal(tradeEntry{Settle: r})
		w.Write(append(b, '\n'))
	}
	if err := w.Flush(); err == nil {
		err = f.Sync()
	}
	f.Close()
	if err := os.Rename(tmp, j.path); err != nil {
		return err
	}
	if j.f != nil {
		j.f.Close()
	}
	j.f, err = os.OpenFile(j.path, os.O_APPEND|os.O_WRONLY, 0o600)
	j.lines = len(list) + len(waiting)
	return err
}

func (j *tradeJournal) flush() {
	j.syncMu.Lock()
	j.syncMu.Unlock()
}

// writeSynced appends e and fsyncs without holding j.mu during fsync (called off h.mu).
func (j *tradeJournal) writeSynced(e tradeEntry) error {
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	j.syncMu.Lock()
	defer j.syncMu.Unlock()
	j.mu.Lock()
	if j.f == nil {
		j.mu.Unlock()
		return errors.New("journal closed")
	}
	if _, err := j.f.Write(append(b, '\n')); err != nil {
		j.mu.Unlock()
		return err
	}
	j.lines++
	// compact() may have taken its snapshot and set compacting before compactAsync holds syncMu: this line
	// goes to the old file, so the rewrite must copy it too, as writeAsync's do (release red team, v0.83.1).
	if j.compacting {
		j.compactAdds = append(j.compactAdds, e)
	}
	f := j.f
	j.mu.Unlock()
	return f.Sync()
}

// writeAsync appends e without fsync (safe under h.mu; records delta if compaction is running).
func (j *tradeJournal) writeAsync(e tradeEntry) error {
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.f == nil {
		return errors.New("journal closed")
	}
	if _, err := j.f.Write(append(b, '\n')); err != nil {
		return err
	}
	j.lines++
	if j.compacting {
		j.compactAdds = append(j.compactAdds, e)
	}
	return nil
}

func (j *tradeJournal) needsCompact() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.compacting || j.lines < tradeCompactAt {
		return false
	}
	j.compacting = true
	j.compactAdds = nil
	return true
}

// compactAsync writes list and waiting to a temp file and fsyncs off j.mu and h.mu, then briefly
// takes j.mu to append entries written during compaction and atomically swap the journal file.
func (j *tradeJournal) compactAsync(list, waiting []*tradeRecord) error {
	j.syncMu.Lock()
	defer j.syncMu.Unlock()
	clearCompacting := func() {
		j.mu.Lock()
		j.compacting = false
		j.compactAdds = nil
		j.mu.Unlock()
	}
	if err := os.MkdirAll(filepath.Dir(j.path), 0o700); err != nil {
		clearCompacting()
		return err
	}
	tmp := j.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		clearCompacting()
		return err
	}
	w := bufio.NewWriter(f)
	for _, r := range list {
		b, _ := json.Marshal(tradeEntry{Done: r})
		if _, werr := w.Write(append(b, '\n')); werr != nil && err == nil {
			err = werr
		}
	}
	for _, r := range waiting {
		b, _ := json.Marshal(tradeEntry{Settle: r})
		if _, werr := w.Write(append(b, '\n')); werr != nil && err == nil {
			err = werr
		}
	}
	if err == nil {
		err = w.Flush()
	}
	if err == nil {
		err = f.Sync()
	}
	if err != nil {
		f.Close()
		os.Remove(tmp)
		clearCompacting()
		return err
	}
	j.mu.Lock()
	delta := j.compactAdds
	for _, e := range delta {
		b, _ := json.Marshal(e)
		if _, werr := f.Write(append(b, '\n')); werr != nil && err == nil {
			err = werr
		}
	}
	if err == nil {
		err = os.Rename(tmp, j.path)
	}
	var oldF *os.File
	if err == nil {
		oldF = j.f
		j.f = f
		j.lines = len(list) + len(waiting) + len(delta)
	}
	j.compacting = false
	j.compactAdds = nil
	j.mu.Unlock()
	if err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if oldF != nil {
		oldF.Close()
	}
	return nil
}

// compact rewrites a long journal down to what is still pending, off h.mu.
func (m *trades) compact() {
	if m.journal == nil || !m.journal.needsCompact() {
		return
	}
	var list, waiting []*tradeRecord
	for _, r := range m.done {
		cp := *r
		list = append(list, &cp)
	}
	for _, st := range m.settling {
		cp := *st.rec
		waiting = append(waiting, &cp)
	}
	sort.Slice(list, func(a, b int) bool { return list[a].At < list[b].At })
	sort.Slice(waiting, func(a, b int) bool { return waiting[a].At < waiting[b].At })
	j := m.journal
	m.spawn(func() {
		if err := j.compactAsync(list, waiting); err != nil {
			log.Printf("trade journal: %v", err)
		}
	})
}

package main

// The Quarter's house lots (register G1186, Austin 2026-11-23): a shared block street of lots,
// each claimed by one player and showing their house (the game's js/quarter.js and
// features/quarter-feature.js). In Glitch a quarter's houses were ordinary locations bought
// through the familiar (GameServerJS players/inc_houses.js houses_familiar_no_owner 318-430,
// locations/inc_pols.js pols_canBuy 15-63): a house with an owner could not be bought
// ("owned", 24-29), and a player who owned one could not buy another ("has_other", 31-36: "This
// location is for sale. You already own a location, which you'll need to sell before you can
// buy a new one."). A lot costs currants as Glitch's did (Austin 2026-11-30: pols_canBuy no_money,
// pols_buyHouse "Not enough currants!", pols_sellHouse paying 80% back): the price, the purse and the
// refund are all the site's (its ledger and the game's street JSON), never this module's; it passes
// the site's refusal ("currants", with its words) and the currants each op moved through to the
// player. Giving it up puts it back on sale.
//
// One of each kind (Austin 2026-11-30, treehouses 2026-12-06): a player may hold one Quarter lot, one
// apartment and one treehouse at once (Glitch: one location in all, has_other). A block's kind comes
// with its data (data/quarters.json `kind`: "apartment" for a tower floor, "treehouse" for a block of
// Doon Way Treehouses, "model" for a street of model homes, "lot" or none for a Quarter's lots; a block of any
// other kind has nothing for sale and is nobody's home, kindOf); has_other is judged per kind, and a give-up
// names the kind it gives up (or the block the sender stands on names it; with one home held, that one; with
// several and none named, "which").
//
// Model homes (ours, Austin 2026-12-26, own-a-model-home): a street of them is a block like any other. One takes
// the abode slot a Quarter lot takes (home_kinds.go `slot`; the site judges it), has a room number from 1, and is
// not moved out of or into (moveFrame).
//
// Treehouses (ours, Austin 2026-12-06): every treehouse lot nobody holds is for sale (Austin 2026-12-07: no
// daily limit; treehouse_listing.go), and a claim of one is judged as any other lot's. The site sends each
// row's claim time (`at`, unix seconds), so the listing can name the lots sold today.
//
// The site keeps the claims (groddle-afternoon-site src/Quarter.php, table groddle_quarter_lots,
// one row per lot, one lot per player by its keys); this module holds the same table for the
// players online, checks a claim against it before asking the site, and tells everyone on the
// block when an owner changes. It loads the table from the site when it starts (POST
// groddle/v1/ledger/quarter/lots), so a restart loses nothing. Every claim and give-up asks the
// site (POST groddle/v1/ledger/quarter/claim, .../release, signed as ledger.go signs), whose
// answer carries the whole table: that answer is the truth, here and for the players.
//
// Client to server:
//
//	{"t":"quarter_claim","lot":1105}   on the block, a lot it has
//	{"t":"quarter_release","kind"?:"lot"|"apartment"|"treehouse"|"model"}   the sender's home of that kind, wherever it is
//	                                   (no kind: the kind of the block the sender stands on, else the only home held)
//	{"t":"quarter_move","lot":1115,"fromStreet":"GQR…","fromLot":1105}   on the block, a free lot it has, and the sender's
//	                                   home to move there from (moving house, Austin 2026-12-21: moveFrame)
//	{"t":"treehouse_listing"}          the treehouse listing (treehouse_listing.go)
//
// Server to client:
//
//	{"t":"quarter_lots","street":"GQR…","lots":[{"lot":1105,"owner":{"id":7,"name":"Ada"},"room"?:1}]}   after each join of a block, and to the block after each change
//	{"t":"quarter_claimed","op":"quarter-…","lot":1105,"status":"settled"|"refused","why":"lot|taken|have|currants|no_home|newxp|busy|off","text":"…","currants":4000}
//	{"t":"quarter_released","op":"quarter-…","lot":1105,"status":"settled"|"refused","why":"none|which|busy|off","text":"…","currants":3200}
//	{"t":"quarter_moved","op":"quarter-…","street":"GQR…","lot":1115,"fromStreet":"GQR…","fromLot":1105,"status":"settled"|"refused","why":"lot|closed|taken|none|shape|currants|no_home|newxp|busy|off","text":"…","currants":800}
//	                                   (currants: what the move cost; below 0, what it brought back)
//	{"t":"treehouse_listing","day":D,"listed":[{"street":"GTRDW…","lot":1105}],"sold":[…],"endsIn":ms}   asked, on joining a
//	                                   treehouse block, and to every treehouse block after a treehouse lot's owner changes
//
// `room` (R99, every home its own room): which of the owner's apartments, treehouses or model homes this one is,
// 1 to 99, left out for 0 (the first apartment or treehouse, and every lot). The site gives it out and sends it
// with each row; a row without one (an older site) is room 0. A settled quarter_claimed, quarter_released or
// quarter_moved has "room" as the site's answer does, 0 included (none sent: left out).
//
// `currants` (settled only, as the site said it): what the claim took out of the player's ledger or
// the release put back, under `op`; the game applies it to its purse once by that op. A settled answer
// carries "oid" and is owed until owed_ack (owe.go): sent again on each connect and join until saved.
//
// Ours: one claim or give-up at a time per player and per lot; a lot the site is weighing a
// claim on is refused to everyone else as taken.
//
// Several blocks (the 1100 block, the 1200 block from 2026-11-27, ...): data/quarters.json names
// each block street, its kind and its lots, and nothing here names one, so a new block is the game's
// data rebuilt. One home of each kind per player across every block (lotOf looks at all of them; the
// site's (user_id, kind) key holds it too). A row written on the site directly reaches this table with the next claim or
// give-up answer (each carries the whole table) or the load at start.

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"slices"
	"sort"
	"testing"
	"time"
)

//go:embed data/quarters.json
var quartersJSON []byte

const (
	ledgerRouteQuarterLots    = "/groddle/v1/ledger/quarter/lots"
	ledgerRouteQuarterClaim   = "/groddle/v1/ledger/quarter/claim"
	ledgerRouteQuarterRelease = "/groddle/v1/ledger/quarter/release"
	ledgerRouteQuarterMove    = "/groddle/v1/ledger/quarter/move"

	quarterLoadRetry = 15 * time.Second
	quarterBurst     = 4
	quarterEvery     = 2 * time.Second

	quarterTextTaken         = "Someone else has just claimed that lot."                                                                           // ours
	quarterTextHave          = "This location is for sale. You already own a Quarter lot, which you'll need to sell before you can buy a new one." // inc_houses.js:344, the kind named (one of each)
	quarterTextHaveApartment = "This location is for sale. You already own an apartment, which you'll need to sell before you can buy a new one."  // inc_houses.js:344, the kind named
	quarterTextHaveTreehouse = "This location is for sale. You already own a treehouse, which you'll need to sell before you can buy a new one."   // inc_houses.js:344, the kind named
	quarterTextHaveModel     = "This location is for sale. You already own an estate, which you'll need to sell before you can buy a new one."  // inc_houses.js:344, the kind named
	quarterTextNeedSlotModel = "This location is for sale. You already have a house, so you'll need an extra abode slot before you can buy an estate." // ours (Austin 2026-12-27)
	quarterTextWhich         = "Say which home to give up: your Quarter lot, your apartment or your treehouse."                                    // ours
	quarterTextWhichModel    = "Say which home to give up: your Quarter lot, your apartment, your treehouse or your estate."                   // ours
	quarterTextCurrants      = "Not enough currants!"                                                                                              // inc_pols.js:83 (the site's refusal; the site sends its own words)
	quarterTextLot           = "There is no lot like that here."                                                                                   // ours
	quarterTextNone          = "You don't have a lot in the Quarter."                                                                              // ours
	quarterTextNoneTreehouse = "You don't have a treehouse."                                                                                       // ours
	quarterTextNoneModel     = "You don't have an estate."                                                                                      // ours
	quarterTextNoMove        = "You can't move house into or out of an estate."                                                                 // ours
	quarterTextBusy          = "Wait a moment, the Quarter is still answering."                                                                    // ours
	quarterTextOff           = "The Quarter can not be reached right now."                                                                         // ours
	quarterTextHome          = "You need a home street first."                                                                                     // ours (Neighbours TEXT_NO_HOME)
	quarterTextNewxp         = "You can't do that until you finish the tutorial."                                                                  // inc_houses.js admin_houses_visit newxp_us
	quarterTextSoon          = "This floor is not for sale. Something new is coming soon."                                                         // ours: a floor kept for something new (the game's SOON_TEXT.refusal)
	quarterTextSoonStreet    = "Nothing on this street is for sale right now."                                                                     // ours: a street of homes with `soon` set, its sales stopped
)

func init() { modules = append(modules, newQuarter) }

// quarterData is data/quarters.json (the game's tools/build-realtime-quarters.mjs).
type quarterData struct {
	Streets map[string]quarterBlockData `json:"streets"`
}

// quarterBlockData is one block street of data/quarters.json.
type quarterBlockData struct {
	Label string `json:"label"`
	Kind  string `json:"kind"` // lot | apartment | treehouse | model (homes.go knows the door of a knock by it, quarter.heldOn)
	Lots  []int  `json:"lots"`
	// The block's parent street (its QUARTER signpost's), its label and the quarter's: closedBlock.
	Parent       string `json:"parent,omitempty"`
	ParentLabel  string `json:"parentLabel,omitempty"`
	QuarterLabel string `json:"quarterLabel,omitempty"`
	// Soon: a floor kept for something new (Austin 2026-12-12: Sabudana Drama Towers' floor 1, a coffee shop to
	// come; the game's js/quarter.js apartmentQuarter `soon`). Its doors stay, none is for sale: closedBlock.
	Soon bool `json:"soon,omitempty"`
	// Waiting: a street that is not open yet (waiting.go). Never kept from this server's own data.
	Waiting bool `json:"waiting,omitempty"`
}

func parseQuarterData(raw []byte) quarterData {
	var d quarterData
	if err := json.Unmarshal(raw, &d); err != nil || len(d.Streets) == 0 {
		panic(fmt.Sprintf("realtime: data/quarters.json: %v", err))
	}
	for tsid, b := range d.Streets {
		if b.Waiting {
			delete(d.Streets, tsid)
		}
	}
	return d
}

// quarterRow is one claimed lot as the site sends it.
type quarterRow struct {
	Street string `json:"street"`
	Lot    int    `json:"lot"`
	Owner  int64  `json:"owner"`
	Name   string `json:"name"`
	At     int64  `json:"at"`   // when it was claimed, unix seconds (0: not sent; the listing reads a lot sold today by it)
	Room   int    `json:"room"` // which of the owner's homes of that kind it is (0: the first, or not sent)
}

// quarterCall is a claim or a give-up as the site is asked it.
type quarterCall struct {
	Op     string `json:"op"`
	ID     int64  `json:"id"`
	Street string `json:"street,omitempty"`
	Lot    int    `json:"lot,omitempty"`
	Kind   string `json:"kind,omitempty"` // a give-up: the kind given up
	// A move: the home moved out of.
	FromStreet string `json:"fromStreet,omitempty"`
	FromLot    int    `json:"fromLot,omitempty"`
	// room is a give-up's room as this server knew it when it asked (never sent; the site's answer wins).
	room int
}

// quarterAnswer is the site's word. Status "" means no answer came.
type quarterAnswer struct {
	Status   string       `json:"status"` // settled | refused
	Why      string       `json:"why,omitempty"`
	Text     string       `json:"text,omitempty"`
	Street   string       `json:"street,omitempty"`
	Lot      int          `json:"lot,omitempty"`
	Currants int          `json:"currants,omitempty"` // settled: what the op moved in the player's ledger
	Room     *int         `json:"room,omitempty"`     // settled: the home's room (nil: none sent)
	Lots     []quarterRow `json:"lots"`               // the whole table after it (nil: none sent)
}

// quarterSite is the site's ledger (httpLedger). Calls block; the module makes them off the hub lock.
type quarterSite interface {
	quarterClaim(c quarterCall) quarterAnswer
	quarterRelease(c quarterCall) quarterAnswer
	quarterMove(c quarterCall) quarterAnswer
	quarterLoad() ([]quarterRow, error)
}

func (l *httpLedger) quarterAsk(route string, c quarterCall) quarterAnswer {
	body, _ := json.Marshal(c)
	for try := 0; try < ledgerTries; try++ {
		if try > 0 {
			l.pause(time.Duration(try) * ledgerPauseStep)
		}
		var a quarterAnswer
		err := l.dropPost(route, body, &a)
		if err == nil && (a.Status == "settled" || a.Status == "refused") {
			return a
		}
		if err == nil {
			err = fmt.Errorf("status %q", a.Status)
		}
		log.Printf("quarter: %s: %v", route, err)
	}
	return quarterAnswer{}
}

func (l *httpLedger) quarterClaim(c quarterCall) quarterAnswer {
	return l.quarterAsk(ledgerRouteQuarterClaim, c)
}

func (l *httpLedger) quarterRelease(c quarterCall) quarterAnswer {
	return l.quarterAsk(ledgerRouteQuarterRelease, c)
}

func (l *httpLedger) quarterMove(c quarterCall) quarterAnswer {
	return l.quarterAsk(ledgerRouteQuarterMove, c)
}

func (l *httpLedger) quarterLoad() ([]quarterRow, error) {
	var out struct {
		Lots []quarterRow `json:"lots"`
	}
	if err := l.dropPost(ledgerRouteQuarterLots, []byte(`{}`), &out); err != nil {
		return nil, err
	}
	return out.Lots, nil
}

// quarterHold is one claimed lot here.
type quarterHold struct {
	owner int64
	name  string
	at    int64 // claimed at, unix seconds (quarterRow.At)
	room  int   // quarterRow.Room
}

// quarterHolding indexes one holding owned by a player across all blocks (I502: a player may hold multiple of any kind).
type quarterHolding struct {
	Street string
	Lot    int
	Kind   string
	Room   int
}

type quarter struct {
	h        *Hub
	data     quarterData
	site     quarterSite // nil: claims are off (no -ledger-url)
	spawn    func(func())
	newID    func() string
	loaded   bool
	loading  bool
	lots     map[string]map[int]*quarterHold // street -> lot -> owner
	byOwner  map[int64][]quarterHolding      // owner -> all holdings across all kinds, sorted by street, lot
	asking   map[int64]string                // player -> the op the site is weighing
	claiming map[string]int64                // "street#lot" -> the player whose claim the site is weighing
	rates    map[int64]*bucket
}

func newQuarter(h *Hub) Module {
	m := &quarter{h: h, data: withWaitingBlocks(parseQuarterData(quartersJSON), waitingHomes), spawn: func(fn func()) { go fn() },
		lots: map[string]map[int]*quarterHold{}, byOwner: map[int64][]quarterHolding{}, asking: map[int64]string{}, claiming: map[string]int64{}, rates: map[int64]*bucket{},
		newID: func() string {
			b := make([]byte, 8)
			rand.Read(b)
			return hex.EncodeToString(b)
		}}
	if !testing.Testing() {
		if site, _ := newLedgerFromFlags(); site != nil {
			if l, ok := site.(*httpLedger); ok {
				m.site = l
				m.load()
			}
		}
	}
	return m
}

func (m *quarter) Register(r *Registry) {
	r.Handle("quarter_claim", m.claimFrame)
	r.Handle("quarter_release", m.releaseFrame)
	r.Handle("quarter_move", m.moveFrame)
	r.Handle("treehouse_listing", m.listingFrame)
	r.OnJoin(m.sendLots)
	r.OnDisconnect(func(cl *Client) { delete(m.rates, cl.ID()) })
	// Who holds a lot (for other modules and tests): 0 when nobody.
	r.Provide("quarter.owner", func(street string, lot int) int64 {
		if h := m.lots[street][lot]; h != nil {
			return h.owner
		}
		return 0
	})
	r.Provide("quarter.look", m.look) // quarter_hidden.go: an owner showed or hid their name
	// homes_smoke.go: who holds each lot of a block whose homes have a street front (Quarter lots and
	// treehouses), or false for any other street, an apartment floor among them.
	r.Provide("quarter.chimneys", func(street string) (map[int]int64, bool) {
		if kind := m.kindOf(street); kind != quarterKindLot && kind != quarterKindTreehouse {
			return nil, false // no chimney on a model home either
		}
		out := make(map[int]int64, len(m.lots[street]))
		for lot, h := range m.lots[street] {
			out[lot] = h.owner
		}
		return out, true
	})
	// homes.go knockPlace: the door owner holds on this street (0, "", 0: none here), the street's kind
	// (kindOf: lot | apartment | treehouse | model) and the home's room, so a knock in an apartment hall is known
	// to be on that owner's apartment door, and one on a treehouse block on their treehouse's. lot: the one asked
	// about, and no other; 0 is the lowest they hold there (byOwner is sorted).
	r.Provide("quarter.heldOn", func(street string, owner int64, lot int) (int, string, int) {
		for _, h := range m.byOwner[owner] {
			if h.Street == street && (lot == 0 || h.Lot == lot) {
				return h.Lot, h.Kind, h.Room
			}
		}
		return 0, "", 0
	})
	// homes.go gate: owner holds no home of that kind with that room, by the table as it is here. A player
	// with no home of the kind at all says nothing about room 0 (as before rooms had numbers); false until the
	// table is in.
	r.Provide("quarter.roomGone", func(owner int64, kind string, room int) bool {
		if !m.loaded || (kind == quarterKindLot && room == 0) {
			return false
		}
		held := m.holdingsOf(owner, kind)
		for _, h := range held {
			if h.Room == room {
				return false
			}
		}
		return room > 0 || len(held) > 0
	})
	// drops.go: nobody's home is behind that room, by the table once it is in, room 0 of a player with no home of
	// the kind too (roomGone leaves that one open). Starter house (lot room 0) is never sold.
	r.Provide("quarter.roomSold", func(owner int64, kind string, room int) bool {
		if !m.loaded || (kind == quarterKindLot && room == 0) {
			return false
		}
		for _, h := range m.holdingsOf(owner, kind) {
			if h.Room == room {
				return false
			}
		}
		return true
	})
}

// homeRoom is a row's room: only a kind with rooms (home_kinds.go) has one past 0. A model home's is never 0: a
// row without one (a site from before them) is a home nobody has an inside for yet, placeName answers "".
func homeRoom(kind string, room int) int {
	if k := homeKindOf(kind); k == nil || !k.hasRoom(room) {
		return 0
	}
	return room
}

// isBlock: a quarter block street.
func (m *quarter) isBlock(street string) bool {
	_, ok := m.data.Streets[street]
	return ok
}

func (m *quarter) hasLot(street string, lot int) bool {
	for _, n := range m.data.Streets[street].Lots {
		if n == lot {
			return true
		}
	}
	return false
}

// The kinds of home on a block. All but the lot, which has no inside, are home_kinds.go's.
const (
	quarterKindLot       = "lot"
	quarterKindApartment = "apartment"
	quarterKindTreehouse = "treehouse"
	quarterKindModel     = "model"
)

// quarterKinds is every kind, in the order a "which" names them.
var quarterKinds = []string{quarterKindLot, quarterKindApartment, quarterKindTreehouse, quarterKindModel}

// kindOf is a block's kind of home: "apartment" for a tower floor, "treehouse" for a treehouse block, "model"
// for a street of model homes, "lot" for a Quarter's (which may name none); "" for a street that is no block and
// for a block of a kind this server does not know, where nothing is claimed or held.
func (m *quarter) kindOf(street string) string {
	b, ok := m.data.Streets[street]
	switch {
	case !ok:
		return ""
	case b.Kind == "":
		return quarterKindLot
	case slices.Contains(quarterKinds, b.Kind):
		return b.Kind
	}
	return ""
}

// quarterSlot is the abode slot a kind takes: a lot's own, else its row's (home_kinds.go: a model home takes the
// lot's); "" for none.
func quarterSlot(kind string) string {
	if kind == quarterKindLot {
		return quarterKindLot
	}
	if k := homeKindOf(kind); k != nil {
		return k.Slot
	}
	return ""
}

// quarterHaveText is has_other (inc_houses.js:344) with the kind named.
func quarterHaveText(kind string) string {
	switch kind {
	case quarterKindApartment:
		return quarterTextHaveApartment
	case quarterKindTreehouse:
		return quarterTextHaveTreehouse
	case quarterKindModel:
		return quarterTextHaveModel
	}
	return quarterTextHave
}

// haveText is quarterHaveText for what a player holds of `kind`: everyone starts with 1 house (their home
// street), so an estate refused when none is held asks for an extra abode slot; a Quarter lot and an estate
// never block each other's base slot.
func (m *quarter) haveText(id int64, kind string) string {
	for _, h := range m.byOwner[id] {
		if h.Kind == kind {
			return quarterHaveText(kind)
		}
	}
	if kind == quarterKindModel {
		return quarterTextNeedSlotModel
	}
	return quarterHaveText(kind)
}

// holdingsOf lists every holding a player owns (filtered by kind when kind != "").
func (m *quarter) holdingsOf(id int64, kind string) []quarterHolding {
	all := m.byOwner[id]
	if len(all) == 0 {
		return nil
	}
	if kind == "" {
		out := make([]quarterHolding, len(all))
		copy(out, all)
		return out
	}
	out := []quarterHolding{}
	for _, h := range all {
		if h.Kind == kind {
			out = append(out, h)
		}
	}
	return out
}

// lotOf is the first home of a kind a player holds: its street and number, or "", 0.
func (m *quarter) lotOf(id int64, kind string) (string, int) {
	for _, h := range m.byOwner[id] {
		if h.Kind == kind {
			return h.Street, h.Lot
		}
	}
	return "", 0
}

// setTable takes the site's whole table; it answers the blocks whose owners changed. A row without its
// claim time keeps the one held here for the same owner, else (live: a change seen as it happened, not
// the load) is taken as claimed now, so a treehouse sold here shows as sold today in the listing.
// I502: a player may hold multiple lots of the same kind (the site's Quarter::claim enforces slot limits).
func (m *quarter) setTable(rows []quarterRow, live bool) []string {
	next := map[string]map[int]*quarterHold{}
	byOwner := map[int64][]quarterHolding{}
	for _, r := range rows {
		if !m.hasLot(r.Street, r.Lot) || r.Owner <= 0 || m.kindOf(r.Street) == "" {
			continue
		}
		if next[r.Street] == nil {
			next[r.Street] = map[int]*quarterHold{}
		}
		if next[r.Street][r.Lot] != nil {
			continue
		}
		name := r.Name
		if name == "" {
			name = unnamedPlayer
		}
		at := r.At
		if prev := m.lots[r.Street][r.Lot]; at <= 0 && prev != nil && prev.owner == r.Owner {
			at = prev.at
		} else if at <= 0 && live {
			at = m.h.Now().Unix()
		}
		kind := m.kindOf(r.Street)
		room := homeRoom(kind, r.Room)
		next[r.Street][r.Lot] = &quarterHold{owner: r.Owner, name: name, at: at, room: room}
		byOwner[r.Owner] = append(byOwner[r.Owner], quarterHolding{Street: r.Street, Lot: r.Lot, Kind: kind, Room: room})
	}
	for id, list := range byOwner {
		sort.Slice(list, func(i, j int) bool {
			if list[i].Street != list[j].Street {
				return list[i].Street < list[j].Street
			}
			return list[i].Lot < list[j].Lot
		})
		byOwner[id] = list
	}
	changed := []string{}
	for street := range m.data.Streets {
		if quarterKey(m.lots[street]) != quarterKey(next[street]) {
			changed = append(changed, street)
		}
	}
	sort.Strings(changed)
	m.lots = next
	m.byOwner = byOwner
	return changed
}

// ownersChanged has the chimneys looked at again (homes_smoke.go, through presence.go's flush).
func (m *quarter) ownersChanged() {
	if fn, ok := m.h.ProvidedLocked("presence.changed").(func()); ok {
		fn()
	}
}

func quarterKey(lots map[int]*quarterHold) string {
	keys := make([]int, 0, len(lots))
	for lot := range lots {
		keys = append(keys, lot)
	}
	sort.Ints(keys)
	out := ""
	for _, lot := range keys {
		out += fmt.Sprintf("%d:%d:%d:%s,", lot, lots[lot].owner, lots[lot].room, lots[lot].name)
	}
	return out
}

// load asks the site for every claimed lot, again until it answers.
func (m *quarter) load() {
	if m.site == nil || m.loading || m.loaded {
		return
	}
	m.loading = true
	site := m.site
	m.spawn(func() {
		rows, err := site.quarterLoad()
		m.h.After(0, func() {
			m.loading = false
			if err != nil {
				log.Printf("quarter: loading the lots: %v (again in %s)", err, quarterLoadRetry)
				m.h.After(quarterLoadRetry, m.load)
				return
			}
			m.loaded = true
			m.setTable(rows, false)
			log.Printf("quarter: %d lots claimed", len(rows))
			for street := range m.data.Streets {
				m.h.BroadcastStreetLocked(street, m.lotsMsg(street), 0)
			}
			m.ownersChanged()
			m.broadcastListing()
		})
	})
}

func (m *quarter) lotsMsg(street string) map[string]any {
	keys := []int{}
	for lot := range m.lots[street] {
		keys = append(keys, lot)
	}
	sort.Ints(keys)
	rows := []map[string]any{}
	for _, lot := range keys {
		h := m.lots[street][lot]
		row := map[string]any{"lot": lot, "owner": h.told(street, lot)}
		if h.room > 0 {
			row["room"] = h.room
		}
		rows = append(rows, row)
	}
	return map[string]any{"t": "quarter_lots", "street": street, "lots": rows}
}

func (m *quarter) sendLots(cl *Client) {
	if m.site == nil || !m.loaded || !m.isBlock(cl.Street()) {
		return
	}
	m.h.SendLocked(cl, m.lotsMsg(cl.Street()))
	if m.kindOf(cl.Street()) == quarterKindTreehouse {
		m.h.SendLocked(cl, m.listingMsg())
	}
}

func (m *quarter) allow(cl *Client) bool {
	b := m.rates[cl.ID()]
	if b == nil {
		b = &bucket{}
		m.rates[cl.ID()] = b
	}
	if !b.take(m.h.Now(), quarterBurst, quarterEvery) {
		m.h.ErrorLocked(cl, "slow_down", "Slow down a little.")
		return false
	}
	return true
}

// closedBlock: Austin 2026-12-09, a home quarter closes with its parent street's project. A block (a treehouse
// quarter's or a Quarter's, one rule) whose parent street is a street project not built (Fairgower Lane job 43,
// Isalan Interval 284, Mien Evoke 300; the projects module's projects.locked, the open-road rule) is closed with
// it: none of its lots is listed and a claim there is refused, as the game offers none (js/home-quarter-road.js).
// Glitch locked every way onto a street still being built (locations/inc_jobs.js jobs_modify_connections). Giving
// up a home there is never refused. False without a projects module. A block kept for something new (Soon) is
// closed too, whatever its parent street, with its own words (closedText).
func (m *quarter) closedBlock(street string) bool {
	b := m.data.Streets[street]
	if b.Soon {
		return true
	}
	if b.Parent == "" || m.h == nil {
		return false
	}
	locked, _ := m.h.ProvidedLocked("projects.locked").(func(string) bool)
	return locked != nil && locked(b.Parent)
}

// closedText is the game's closedRoadText (js/home-quarter-road.js) for a closed block (ours): a treehouse
// quarter's name is plural ("Fairgower Lane Treehouses are"), and so is one of model homes; a Quarter's is
// singular ("Mien Evoke Quarter is").
func (m *quarter) closedText(street string) string {
	b := m.data.Streets[street]
	if b.Soon && b.Kind == quarterKindApartment {
		return quarterTextSoon
	}
	if b.Soon {
		return quarterTextSoonStreet
	}
	if b.Kind == quarterKindTreehouse || b.Kind == quarterKindModel {
		return fmt.Sprintf("The road to %s is still under construction, so %s are not open yet. They open when the road is built.", b.ParentLabel, b.QuarterLabel)
	}
	return fmt.Sprintf("The road to %s is still under construction, so %s is not open yet. It opens when the road is built.", b.ParentLabel, b.QuarterLabel)
}

func quarterText(why string) string {
	switch why {
	case "taken":
		return quarterTextTaken
	case "have":
		return quarterTextHave
	case "currants":
		return quarterTextCurrants
	case "which":
		return quarterTextWhich
	case "lot":
		return quarterTextLot
	case "none":
		return quarterTextNone
	case "busy":
		return quarterTextBusy
	case "no_home":
		return quarterTextHome
	case "newxp":
		return quarterTextNewxp
	}
	return quarterTextOff
}

func (m *quarter) answer(cl *Client, kind, op string, lot int, status, why, text string, currants ...int) {
	if text == "" && status == "refused" {
		text = quarterText(why)
	}
	msg := map[string]any{"t": kind, "op": op, "lot": lot, "status": status, "why": why, "text": text}
	if len(currants) > 0 && status == "settled" {
		msg["currants"] = currants[0]
	}
	m.h.SendLocked(cl, msg)
}

// sitesToJudge: a claim on a lot the table here says owner holds is put to the site all the same. Only a model
// home's (ours, Austin 2026-12-26: a deleted character's goes back on sale after 30 days): the site gives it back
// when it is next asked and tells nobody, so this table may be behind. The site's transaction decides, and its
// answer's table replaces this one (settle). Never while its owner is online: a character in use is not deleted.
func (m *quarter) sitesToJudge(street string, owner int64) bool {
	return m.kindOf(street) == quarterKindModel && m.h.ClientLocked(owner) == nil
}

// judgeClaim checks block/lot validity, closed blocks, and whether someone else owns or is claiming
// the lot. Slot ownership limits (base 1+1+1 plus hard-earned bonus abode slots, I502) are enforced
// authoritatively by the site's Quarter::claim so unlocked players are never blocked here.
func (m *quarter) judgeClaim(id int64, street string, lot int) string {
	if m.kindOf(street) == "" || !m.hasLot(street, lot) {
		return "lot"
	}
	if m.closedBlock(street) {
		return "closed"
	}
	if h := m.lots[street][lot]; h != nil && h.owner != id && !m.sitesToJudge(street, h.owner) {
		return "taken" // inc_pols.js 24-29 'owned'
	}
	if by, ok := m.claiming[fmt.Sprintf("%s#%d", street, lot)]; ok && by != id {
		return "taken"
	}
	return ""
}

// claimFrame claims a lot on the block the sender stands on.
func (m *quarter) claimFrame(cl *Client, frame json.RawMessage) {
	if !m.allow(cl) {
		return
	}
	var msg struct {
		Lot int `json:"lot"`
	}
	_ = json.Unmarshal(frame, &msg)
	street, id := cl.Street(), cl.ID()
	if m.site == nil || !m.loaded {
		m.answer(cl, "quarter_claimed", "", msg.Lot, "refused", "off", "")
		if m.site != nil {
			m.load()
		}
		return
	}
	if _, busy := m.asking[id]; busy {
		m.answer(cl, "quarter_claimed", "", msg.Lot, "refused", "busy", "")
		return
	}
	if why := m.judgeClaim(id, street, msg.Lot); why != "" {
		text := ""
		if why == "have" {
			text = m.haveText(id, m.kindOf(street))
		}
		if why == "closed" {
			text = m.closedText(street)
		}
		m.answer(cl, "quarter_claimed", "", msg.Lot, "refused", why, text)
		return
	}
	call := quarterCall{Op: "quarter-" + m.newID(), ID: id, Street: street, Lot: msg.Lot}
	key := fmt.Sprintf("%s#%d", street, msg.Lot)
	m.asking[id] = call.Op
	m.claiming[key] = id
	site := m.site
	m.spawn(func() {
		a := site.quarterClaim(call)
		m.h.After(0, func() {
			if m.asking[id] == call.Op {
				delete(m.asking, id)
			}
			if m.claiming[key] == id {
				delete(m.claiming, key)
			}
			m.settle(id, "quarter_claimed", call, a)
		})
	})
}

// releaseFrame gives up the sender's lot (accepting optional street+lot for multi-abode holdings, I502).
func (m *quarter) releaseFrame(cl *Client, frame json.RawMessage) {
	if !m.allow(cl) {
		return
	}
	var msg struct {
		Kind   string `json:"kind"`
		Street string `json:"street"`
		Lot    int    `json:"lot"`
	}
	_ = json.Unmarshal(frame, &msg)
	id := cl.ID()
	if m.site == nil || !m.loaded {
		m.answer(cl, "quarter_released", "", 0, "refused", "off", "")
		return
	}
	if _, busy := m.asking[id]; busy {
		m.answer(cl, "quarter_released", "", 0, "refused", "busy", "")
		return
	}
	street, lot, kind, why := m.releaseTarget(id, cl.Street(), msg.Kind, msg.Street, msg.Lot)
	if why != "" {
		text := ""
		switch {
		case why == "none" && (msg.Kind == quarterKindTreehouse || kind == quarterKindTreehouse):
			text = quarterTextNoneTreehouse
		case why == "none" && (msg.Kind == quarterKindModel || kind == quarterKindModel):
			text = quarterTextNoneModel
		case why == "which" && len(m.holdingsOf(id, quarterKindModel)) > 0:
			text = quarterTextWhichModel
		}
		m.answer(cl, "quarter_released", "", 0, "refused", why, text)
		return
	}
	call := quarterCall{Op: "quarter-" + m.newID(), ID: id, Street: street, Lot: lot, Kind: kind, room: m.lots[street][lot].room}
	m.asking[id] = call.Op
	site := m.site
	m.spawn(func() {
		a := site.quarterRelease(call)
		m.h.After(0, func() {
			if m.asking[id] == call.Op {
				delete(m.asking, id)
			}
			m.settle(id, "quarter_released", call, a)
		})
	})
}

// moveFrame moves the sender's home at (fromStreet, fromLot) to a free lot on the block they stand on
// (Austin 2026-12-21: moving house with everything in it left as it is). The site swaps the address in one
// step, so the home is never given up here: no apartmentGone, no keys taken back. Which homes fit each
// other (a tower's apartment, a Bottletree's) is the site's to say ("shape").
func (m *quarter) moveFrame(cl *Client, frame json.RawMessage) {
	if !m.allow(cl) {
		return
	}
	var msg struct {
		Lot        int    `json:"lot"`
		FromStreet string `json:"fromStreet"`
		FromLot    int    `json:"fromLot"`
	}
	_ = json.Unmarshal(frame, &msg)
	street, id := cl.Street(), cl.ID()
	refuse := func(why, text string) { m.answer(cl, "quarter_moved", "", msg.Lot, "refused", why, text) }
	if m.site == nil || !m.loaded {
		refuse("off", "")
		if m.site != nil {
			m.load()
		}
		return
	}
	if _, busy := m.asking[id]; busy {
		refuse("busy", "")
		return
	}
	if why := m.judgeClaim(id, street, msg.Lot); why != "" {
		text := ""
		if why == "closed" {
			text = m.closedText(street)
		}
		refuse(why, text)
		return
	}
	if m.lots[street][msg.Lot] != nil {
		refuse("taken", "") // their own other home
		return
	}
	if h := m.lots[msg.FromStreet][msg.FromLot]; h == nil || h.owner != id {
		refuse("none", "")
		return
	}
	// A model home's rooms fit no other home's, and a large one's no medium's: nobody moves house with one (the
	// site refuses it too).
	if m.kindOf(street) == quarterKindModel || m.kindOf(msg.FromStreet) == quarterKindModel {
		refuse("shape", quarterTextNoMove)
		return
	}
	call := quarterCall{Op: "quarter-" + m.newID(), ID: id, Street: street, Lot: msg.Lot, FromStreet: msg.FromStreet, FromLot: msg.FromLot}
	key := fmt.Sprintf("%s#%d", street, msg.Lot)
	m.asking[id] = call.Op
	m.claiming[key] = id
	site := m.site
	m.spawn(func() {
		a := site.quarterMove(call)
		m.h.After(0, func() {
			if m.asking[id] == call.Op {
				delete(m.asking, id)
			}
			if m.claiming[key] == id {
				delete(m.claiming, key)
			}
			m.settle(id, "quarter_moved", call, a)
		})
	})
}

// releaseTarget resolves which holding a give-up gives up: an explicit (street, lot) when named,
// else the single holding of the named kind, else the single holding of the block's kind the sender
// stands on, else the only home held; multiple matches without (street, lot) are refused "which". A kind this
// server does not know gives nothing up, nor does an address whose home is a model home and not the kind named
// (or the other way round); and a model home is given up only when its kind or its address is said ("which").
// Half of what one cost is gone with it, and an older page asks with the words for a lot.
func (m *quarter) releaseTarget(id int64, at, namedKind, namedStreet string, namedLot int) (string, int, string, string) {
	if namedKind != "" && !slices.Contains(quarterKinds, namedKind) {
		return "", 0, "", "none"
	}
	if namedLot > 0 {
		street := namedStreet
		if street == "" && m.isBlock(at) {
			street = at
		}
		k := namedKind
		if street != "" && m.isBlock(street) {
			k = m.kindOf(street)
		}
		if namedKind != "" && namedKind != k && (namedKind == quarterKindModel || k == quarterKindModel) {
			return "", 0, namedKind, "none"
		}
		if h := m.lots[street][namedLot]; h != nil && h.owner == id {
			return street, namedLot, m.kindOf(street), ""
		}
		return "", 0, k, "none"
	}
	for _, k := range quarterKinds {
		if namedKind != k {
			continue
		}
		matches := m.holdingsOf(id, namedKind)
		switch len(matches) {
		case 0:
			return "", 0, namedKind, "none"
		case 1:
			return matches[0].Street, matches[0].Lot, namedKind, ""
		default:
			return "", 0, namedKind, "which"
		}
	}
	if m.kindOf(at) != "" {
		matches := m.holdingsOf(id, m.kindOf(at))
		if len(matches) == 1 && matches[0].Kind != quarterKindModel {
			return matches[0].Street, matches[0].Lot, matches[0].Kind, ""
		}
		if len(matches) > 0 {
			return "", 0, "", "which"
		}
	}
	all := m.holdingsOf(id, "")
	switch len(all) {
	case 0:
		return "", 0, "", "none"
	case 1:
		if all[0].Kind != quarterKindModel {
			return all[0].Street, all[0].Lot, all[0].Kind, ""
		}
	}
	return "", 0, "", "which"
}

// roomFreed: the home in call was given up, and its room with it (R99): everyone in that room walks out and
// its door is as new, the owner's other homes of that kind left alone. The last apartment takes its keys
// with it (homes.go apartmentGone, treehouseGone, modelGone). Nothing while another home of theirs still has that room
// (an older site, which gives them all room 0). fresh: the table here is from after the give-up.
func (m *quarter) roomFreed(id int64, call quarterCall, fresh bool) {
	if call.Kind == quarterKindLot && call.room == 0 {
		return
	}
	provided := map[string]string{quarterKindApartment: "homes.apartmentGone", quarterKindTreehouse: "homes.treehouseGone", quarterKindModel: "homes.modelGone", quarterKindLot: "homes.lotGone"}[call.Kind]
	if provided == "" {
		return
	}
	last := true
	for _, h := range m.holdingsOf(id, call.Kind) {
		if !fresh && h.Street == call.Street && h.Lot == call.Lot {
			continue
		}
		if h.Room == call.room {
			return
		}
		last = false
	}
	if gone, ok := m.h.ProvidedLocked(provided).(func(owner int64, room int, last bool)); ok {
		gone(id, call.room, last)
	}
}

// settle tells the asker and, when the site sent the table, every block whose owners changed.
func (m *quarter) settle(id int64, kind string, call quarterCall, a quarterAnswer) {
	if a.Status == "" {
		a.Status, a.Why = "refused", "off"
	}
	if a.Status == "refused" && a.Text == "" && a.Why == "have" {
		a.Text = m.haveText(id, m.kindOf(call.Street))
	}
	lot := call.Lot
	if a.Lot != 0 {
		lot = a.Lot
	}
	if a.Status == "settled" {
		// Settled at the site: owed until the page saves it (owe.go, R3), so a socket that dropped or
		// was replaced while the site answered still moves the currants (the page applies them once by op).
		msg := map[string]any{"op": call.Op, "lot": lot, "status": a.Status, "why": a.Why, "text": a.Text, "currants": a.Currants}
		if kind == "quarter_moved" {
			// Which home went where: a page that missed the answer tells it from the message alone.
			msg["street"], msg["fromStreet"], msg["fromLot"] = call.Street, call.FromStreet, call.FromLot
		}
		if a.Room != nil {
			// Which room the home is, 0 too: the page knows the door's room before the block is read again.
			room := homeRoom(m.kindOf(call.Street), *a.Room)
			msg["room"] = room
			if kind == "quarter_released" {
				call.room = room
			}
		}
		m.h.OweLocked(id, kind, call.Op, msg)
	} else if c := m.h.ClientLocked(id); c != nil {
		m.answer(c, kind, call.Op, lot, a.Status, a.Why, a.Text, a.Currants)
	}
	var changed []string
	if a.Lots != nil {
		changed = m.setTable(a.Lots, true)
	}
	if kind == "quarter_released" && a.Status == "settled" {
		m.roomFreed(id, call, a.Lots != nil)
	}
	if a.Lots == nil {
		return
	}
	trees := false
	for _, street := range changed {
		log.Printf("quarter: %s %d on %s: %s", kind, id, street, a.Status)
		m.h.BroadcastStreetLocked(street, m.lotsMsg(street), 0)
		trees = trees || m.kindOf(street) == quarterKindTreehouse
	}
	if len(changed) > 0 {
		m.ownersChanged()
	}
	// A treehouse's owner changed: every treehouse block hears the listing again.
	if trees {
		m.broadcastListing()
	}
}

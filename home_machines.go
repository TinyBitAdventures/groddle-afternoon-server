package main

// Machines set down on a home street (lane MACHINES; Austin 2026-11-01: "Let
// owners set an assembled machine down on their street, as the original
// did."). A Fuelmaker, Blockmaker, Metal Machine or Woodworker an owner puts
// down stands there for everyone on the street: anyone may use it, refuel it
// and collect what they made, only the owner or a key-holder may pick it up
// (GameServerJS machine_base, fuelmaker.js verbs.use 633-684, refuel
// 442-558, collect 560-631, disassemble 296-349), and a job finished by
// someone who is not the owner adds 7 to the owner's Magic Rock pool
// (players/inc_making.js:836).
//
// This module checks what the site cannot see: that the actor stands in the
// owner's home, on HOME_<owner>, in HOUSE_<owner> (an upper floor of the house is
// HOUSE_<owner>_<floor>, G1249, which homes.go opens as it opens the house: R5, G1313) or on a floor of their
// Tower, TOWER_<owner>_<floor> (the verbs' ok_states "in_location"; homes.go
// lets only the owner, holders of the site's pass and, in the house, a
// key-holder or someone let in), that only the owner sets one down, and that
// neither blocks the other. It names the place to the site ("street",
// "house", "house:<floor>", "tower:<floor>", and I1277 "apartment", "treehouse:1", "lot:1"; lane HOMES2, Austin 2026-11-01: "Machines may
// stand on the home street, in the house and in the Tower"), so a machine is
// used only by someone standing where it stands. The site decides the rest from the
// machine's row, the recipe data and the actor's ledger and stored save
// (groddle-afternoon-site src/HomeMachines.php, POST groddle/v1/homes/machines,
// signed as ledger.go signs): whether it is free, the fuel, the ingredients
// and Fuel Cells it takes from the actor's ledger, the output it hands over,
// the pool. The actor is answered; everyone else on that home street and the
// owner (online anywhere) are told how the machine stands now.
//
// The Community Machine Rooms (lane machines, report #152; Austin 2026-11-08:
// "Allow machines in the community machine rooms only."): anyone standing in
// the Meadow, Besara or Forest room (config_prod.js:1332 machine_rooms) acts
// there on any player's machine, named by its owner, and sets their own down
// (place "mr:meadow", "mr:besara", "mr:forest"). A room is no one's home, so
// no pass and no key: the site keeps the rows (the same table, owner the one
// who set it down) and decides the rest; everyone in the room and the owner,
// online anywhere, are told. A machine stays there while its owner is away.
//
// Client to server:
//
//	{"t":"home_machine","req":3,"owner":7,"verb":"place","class":"fuelmaker","rx":120,"fuel":50,"ox":640,"oy":570}
//	{"t":"home_machine","req":4,"owner":7,"verb":"use","id":"hm-…","key":"fuel_cell","qty":2}
//	{"t":"home_machine","req":5,"owner":7,"verb":"refuel|collect|take|music|check|disassemble|disassemble_full|pickup","id":"hm-…","all":true,"force":true,"on":false}
//	{"t":"home_machine","req":6,"owner":7,"verb":"move","id":"hm-…","rx":460}
//	{"t":"home_machine","req":7,"owner":7,"verb":"stand_assemble|install","id":"hm-…"}
//	{"t":"home_machine","req":8,"owner":7,"verb":"add","id":"hm-…","class":"fuelmaker_core"}
//	{"t":"home_machine","req":9,"owner":7,"verb":"assemble_full","id":"hm-…","class":"fuelmaker"}
//
// Server to client:
//
//	{"t":"home_machine_done","req":3,"owner":7,"verb":"use","op":"hm-…","status":"settled|refused","why":"…","text":"…","machine":{…},"gone":"hm-…","receipt":{…},"taken":{…},"now":ms}
//	{"t":"home_machine_changed","owner":7,"verb":"use","by":{"id":9,"name":"Bo"},"machine":{…},"gone":"hm-…","paid":[…],"now":ms}
//
// Where the one setting it down stands (G1303, report #669; Austin 2026-11-25: machines drop at the
// pointer in Decoration Mode, as Glitch, the 200 px rule kept). Glitch's canDrop measured the 200 px
// from the player (machine_stand.js 775-783 pc.findCloseStack; players/player.js 1152-1186 takes the
// distance from this.x / this.y), while a stack dragged in Decoration Mode landed at the pointer
// (takeable.js 164-170 drop_x / drop_y). So a place carries "from" to the site: where the player
// stands, in the place's x and above or below its walk line. It is this server's own position for
// the player (the last move), never the game's word for it; the game sends only where its place's
// x 0 and walk line are as it draws them ("ox", "oy": the house's x moves with the home's yards, as
// drops.go's "ox"; a room's left end; a floor's line), and the player's position is read against
// them. Without them no "from" goes, and the site measures from where the machine goes.
//
// The owner slides a placed machine along its floor (report #730, G1333; Austin 2026-11-27: "slide them
// as Glitch: drag to move, no 200 px rule on a move"): "move" with the new rx, the owner only (Glitch's
// itemstackModify, main.js doModifyItem 4852-4867, asked only that you were at home), named to the site
// with the place the owner stands in, so it stays on its floor; the site keeps it between the walls and
// everyone there is told how it stands now, as for any act.
//
// Ours: an act the site has not answered in time is refused to the actor;
// the site settles each op once, so asking again never counts twice.

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	ledgerRouteHomeMachines = "/groddle/v1/homes/machines"
	machineBurst            = 10
	machineEvery            = time.Second
	machineRxMax            = 20000 // HomeMachines::RX_MAX

	machineTextAway = "You need to be in their home or a Community Machine Room to do that."
	machineTextOwn  = "Only the owner can set a machine down here."
	machineTextMove = "Only the owner can move a machine."
	machineTextOff  = "That can't be done right now."
	machineTextBad  = "Nothing to do here."
)

var (
	machineIDRe       = regexp.MustCompile(`^hm-[0-9a-f]{16}$`)
	machineFixedIDRe  = regexp.MustCompile(`^rm-[A-Za-z0-9_-]{1,32}$`)
	machineClassRe    = regexp.MustCompile(`^(fuelmaker|blockmaker|metalmaker|woodworker)$`)
	// #781 (reopened): what may be set down from the pack: a machine, or the folded Machine Stand
	// (machine_stand.js place 507-650: takeable_drop where canDrop allows, to be assembled there). The
	// stand has no tank; the site takes it from the owner's ledger and refuses it in a machine room.
	machinePlaceRe = regexp.MustCompile(`^(fuelmaker|blockmaker|metalmaker|woodworker|machine_stand)$`)
	machineKeyRe   = regexp.MustCompile(`^[a-z][a-z0-9_]{1,47}$`)
	// #781: disassemble, disassemble_full and pickup take a placed machine apart where it stands, as
	// Glitch did (fuelmaker.js 46-420, machine_stand.js 114-505); the site does each (HomeMachines::apart).
	// Lane partsback: stand_assemble, add, install and assemble_full put parts back on a placed stand or
	// machine where it stands, as Glitch did (machine_stand.js 31-400, 652-740; fuelmaker.js 107-294);
	// the site does each (HomeMachines::build), and refuses a part out of order or for another machine.
	machineVerbs = map[string]bool{"place": true, "take": true, "use": true, "collect": true, "refuel": true, "music": true, "check": true, "move": true,
		"disassemble": true, "disassemble_full": true, "pickup": true,
		"stand_assemble": true, "add": true, "install": true, "assemble_full": true}
	// #1507: built-in Community Machine Room machines (owner 0, id rm-...) can never be placed, moved,
	// picked up, or disassembled.
	machineFixedVerbs = map[string]bool{"use": true, "collect": true, "refuel": true, "music": true, "check": true}
)

func init() { modules = append(modules, newHomeMachines) }

// machineAnswer is the site's word on an act. Status "" means no answer came.
type machineAnswer struct {
	Status  string          `json:"status"` // settled | refused
	Why     string          `json:"why,omitempty"`
	Text    string          `json:"text,omitempty"`
	Machine json.RawMessage `json:"machine,omitempty"`
	Gone    string          `json:"gone,omitempty"`
	Receipt json.RawMessage `json:"receipt,omitempty"`
	Taken   json.RawMessage `json:"taken,omitempty"`
	Paid    json.RawMessage `json:"paid,omitempty"`
	Cells   int             `json:"cells,omitempty"`
	Now     int64           `json:"now,omitempty"`
}

type machineAct struct {
	Op    string       `json:"op"`
	Owner int64        `json:"owner"`
	Actor int64        `json:"actor"`
	Place string       `json:"place"`
	Verb  string       `json:"verb"`
	ID    string       `json:"id,omitempty"`
	Class string       `json:"class,omitempty"`
	Rx    *int         `json:"rx,omitempty"`
	From  *machineFrom `json:"from,omitempty"`
	Fuel  *int         `json:"fuel,omitempty"`
	Key   string       `json:"key,omitempty"`
	Qty   int          `json:"qty,omitempty"`
	All   bool         `json:"all,omitempty"`
	Force bool         `json:"force,omitempty"`
	On    *bool        `json:"on,omitempty"`
}

// machineFrom is where the player stands for a place: x in the place's x, dy from its walk line.
type machineFrom struct {
	Rx int `json:"rx"`
	Dy int `json:"dy"`
}

// machineFromPos is the player's position (this server's) read against the game's origin for the
// place, or nil when the game sent none fit to read.
func machineFromPos(px, py float64, ox, oy *float64) *machineFrom {
	fit := func(v *float64) bool { return v != nil && !math.IsNaN(*v) && !math.IsInf(*v, 0) && math.Abs(*v) <= 1e6 }
	if !fit(ox) || !fit(oy) {
		return nil
	}
	return &machineFrom{Rx: int(math.Round(px - *ox)), Dy: int(math.Round(py - *oy))}
}

// machineSite is the site's machines (httpLedger). Calls block; the module makes them off the hub lock.
type machineSite interface {
	homeMachine(a machineAct) machineAnswer
}

func (l *httpLedger) homeMachine(a machineAct) machineAnswer {
	body, _ := json.Marshal(a)
	for try := 0; try < ledgerTries; try++ {
		if try > 0 {
			l.pause(time.Duration(try) * ledgerPauseStep)
		}
		out, err := l.homeMachineOnce(body)
		if err == nil {
			return out
		}
		log.Printf("home machines: %s: %v", ledgerRouteHomeMachines, err)
	}
	return machineAnswer{}
}

func (l *httpLedger) homeMachineOnce(body []byte) (machineAnswer, error) {
	var nb [8]byte
	rand.Read(nb[:])
	req, err := http.NewRequest(http.MethodPost, l.base+"/wp-json"+ledgerRouteHomeMachines, bytes.NewReader(body))
	if err != nil {
		return machineAnswer{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Groddle-Service", signService(l.secret, http.MethodPost, ledgerRouteHomeMachines, l.now().Unix(), hex.EncodeToString(nb[:]), body))
	res, err := l.client.Do(req)
	if err != nil {
		return machineAnswer{}, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<16))
	var a machineAnswer
	if (res.StatusCode == http.StatusOK || res.StatusCode == http.StatusConflict) && json.Unmarshal(raw, &a) == nil && (a.Status == "settled" || a.Status == "refused") {
		return a, nil
	}
	return machineAnswer{}, fmt.Errorf("HTTP %d: %.200s", res.StatusCode, raw)
}

type homeMachines struct {
	h     *Hub
	site  machineSite // nil: no machines (no -ledger-url, or -trade-ledger off)
	spawn func(func())
	newID func() string
	rates map[int64]*bucket
}

func newHomeMachines(h *Hub) Module {
	m := &homeMachines{h: h, spawn: func(fn func()) { go fn() }, rates: map[int64]*bucket{},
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

func (m *homeMachines) Register(r *Registry) {
	r.Handle("home_machine", m.act)
	r.OnDisconnect(func(cl *Client) { delete(m.rates, cl.ID()) })
}

func (m *homeMachines) refuse(cl *Client, req any, owner int64, verb, why, text string) {
	m.h.SendLocked(cl, map[string]any{"t": "home_machine_done", "req": req, "owner": owner, "verb": verb, "status": "refused", "why": why, "text": text})
}

func (m *homeMachines) blocked(owner, actor int64) bool {
	fn, _ := m.h.ProvidedLocked("buddies.ignoring").(func(int64, int64) bool)
	return fn != nil && (fn(owner, actor) || fn(actor, owner))
}

// act is one verb on a machine on the owner's home street.
func (m *homeMachines) act(cl *Client, frame json.RawMessage) {
	b := m.rates[cl.ID()]
	if b == nil {
		b = &bucket{}
		m.rates[cl.ID()] = b
	}
	if !b.take(m.h.Now(), machineBurst, machineEvery) {
		m.h.ErrorLocked(cl, "slow_down", "Slow down a little.")
		return
	}
	var msg struct {
		Req   any      `json:"req"`
		Owner int64    `json:"owner"`
		Verb  string   `json:"verb"`
		ID    string   `json:"id"`
		Class string   `json:"class"`
		Rx    *int     `json:"rx"`
		Ox    *float64 `json:"ox"`
		Oy    *float64 `json:"oy"`
		Fuel  *int     `json:"fuel"`
		Key   string   `json:"key"`
		Qty   int      `json:"qty"`
		All   bool     `json:"all"`
		Force bool     `json:"force"`
		On    *bool    `json:"on"`
	}
	_ = json.Unmarshal(frame, &msg)
	owner, actor := msg.Owner, cl.ID()
	req := msg.Req
	if f, ok := req.(float64); !ok || f < 0 || f > 1e9 {
		req = nil
	}
	fixed := owner == 0
	var ok bool
	if fixed {
		ok = machineFixedVerbs[msg.Verb] && machineFixedIDRe.MatchString(msg.ID)
		if msg.Verb == "use" {
			ok = ok && machineKeyRe.MatchString(msg.Key) && msg.Qty >= 1 && msg.Qty <= 999
		}
	} else {
		ok = owner > 0 && machineVerbs[msg.Verb]
		switch msg.Verb {
		case "place":
			ok = ok && machinePlaceRe.MatchString(msg.Class) && msg.Rx != nil && *msg.Rx >= -machineRxMax && *msg.Rx <= machineRxMax && (msg.Fuel == nil || (*msg.Fuel >= 0 && *msg.Fuel <= 200))
		case "move":
			ok = ok && machineIDRe.MatchString(msg.ID) && msg.Rx != nil && *msg.Rx >= -machineRxMax && *msg.Rx <= machineRxMax
		case "use":
			ok = ok && machineIDRe.MatchString(msg.ID) && machineKeyRe.MatchString(msg.Key) && msg.Qty >= 1 && msg.Qty <= 999
		case "add":
			// The part: any class name; the site says whether it goes on next.
			ok = ok && machineIDRe.MatchString(msg.ID) && machineKeyRe.MatchString(msg.Class)
		case "assemble_full":
			ok = ok && machineIDRe.MatchString(msg.ID) && machineClassRe.MatchString(msg.Class)
		default:
			ok = ok && machineIDRe.MatchString(msg.ID)
		}
	}
	if !ok {
		m.refuse(cl, req, owner, msg.Verb, "bad", machineTextBad)
		return
	}
	place, street := machinePlace(cl.Street(), owner)
	if place == "" {
		m.refuse(cl, req, owner, msg.Verb, "away", machineTextAway)
		return
	}
	// #730: only the owner slides one along the floor, as only the owner sets one down (Glitch's
	// doModifyItem, main.js 4853: "You are not at home"); a key-holder or a visitor never.
	if (msg.Verb == "place" || msg.Verb == "move") && owner != actor {
		text := machineTextOwn
		if msg.Verb == "move" {
			text = machineTextMove
		}
		m.refuse(cl, req, owner, msg.Verb, "own", text)
		return
	}
	if owner > 0 && owner != actor && m.blocked(owner, actor) {
		m.refuse(cl, req, owner, msg.Verb, "blocked", homeTextBlocked)
		return
	}
	if m.site == nil {
		m.refuse(cl, req, owner, msg.Verb, "off", machineTextOff)
		return
	}
	a := machineAct{Op: "hm-" + m.newID(), Owner: owner, Actor: actor, Place: place, Verb: msg.Verb, ID: msg.ID, Class: msg.Class, Rx: msg.Rx, Fuel: msg.Fuel, Key: msg.Key, Qty: msg.Qty, All: msg.All, Force: msg.Force, On: msg.On}
	// Each verb carries only what it needs.
	if msg.Verb == "place" {
		px, py := cl.Pos()
		a.From = machineFromPos(px, py, msg.Ox, msg.Oy)
		if msg.Class == "machine_stand" {
			a.Fuel = nil
		}
	} else if msg.Verb == "move" {
		a.Class, a.Fuel = "", nil
	} else if msg.Verb == "add" || msg.Verb == "assemble_full" {
		a.Rx, a.Fuel = nil, nil
	} else {
		a.Class, a.Rx, a.Fuel = "", nil, nil
	}
	if msg.Verb != "use" {
		a.Key, a.Qty = "", 0
	}
	if msg.Verb != "refuel" {
		a.All = false
	}
	// verifyDisassemble (fuelmaker.js 1570-1585): taking it apart with others' output in it asks first, as a pick up does.
	if msg.Verb != "take" && msg.Verb != "disassemble" && msg.Verb != "disassemble_full" {
		a.Force = false
	}
	if msg.Verb != "music" {
		a.On = nil
	}
	site := m.site
	name := cl.Name()
	m.spawn(func() {
		ans := site.homeMachine(a)
		m.h.After(0, func() { m.answered(a, street, req, name, ans) })
	})
}

// machineRooms are the three Community Machine Rooms (config_prod.js:1332, as built: G prefix) and their places.
var machineRooms = map[string]string{
	"GCR101Q98A12EHH": "mr:meadow",
	"GA9MU59GB792T80": "mr:besara",
	"GIF16EM56A12FSB": "mr:forest",
}

// machineHallRooms are the ten built Group Halls' Community Machine Rooms (#1507; group_hall_streets.go
// hallRoomPrefix, js/group-hall-room.js HALL_ROOM_TSIDS) and their places. Only fixed room machines
// (owner 0) stand in these rooms; membership/open-house access is gated by group_hall_streets.go on join.
var machineHallRooms = map[string]string{
	"GHALLROOM00689": "mr:h689",
	"GHALLROOM00690": "mr:h690",
	"GHALLROOM00691": "mr:h691",
	"GHALLROOM00692": "mr:h692",
	"GHALLROOM00693": "mr:h693",
	"GHALLROOM00694": "mr:h694",
	"GHALLROOM00695": "mr:h695",
	"GHALLROOM00696": "mr:h696",
	"GHALLROOM00697": "mr:h697",
	"GHALLROOM00698": "mr:h698",
}

// machineHomeKinds are the owner's other homes a machine may stand in (I1277, Austin 2026-12-30; the site's
// HomeMachines::HOME_ROOMS, the game's MACHINE_HOMES). An Alakol estate is left out: its rooms are on several
// levels, and a machine remembers only its x. So are a Bottletree apartment's, which the site refuses (this
// server's street is APT_ for both).
var machineHomeKinds = map[string]bool{"apartment": true, "treehouse": true, "lot": true}

// machinePlace names where in owner's home a street is: "street" (HOME_<owner>), "house"
// (HOUSE_<owner>, the ground floor), "house:<floor>" (HOUSE_<owner>_<floor>, an upper floor),
// "tower:<floor>" (TOWER_<owner>_<floor>), or another home of theirs by its place ("apartment",
// "treehouse:1", "lot:1": APT_<owner>, TREE_<owner>_1, LOT_<owner>_1); in a public machine room its place, whoever the owner;
// in a Group Hall machine room its place for fixed room machines (owner 0); "" anywhere else.
func machinePlace(street string, owner int64) (string, string) {
	if p := machineRooms[street]; p != "" {
		return p, street
	}
	if owner == 0 {
		if p := machineHallRooms[street]; p != "" {
			return p, street
		}
		return "", ""
	}
	if t := towerOwner(street); t > 0 {
		if t != owner {
			return "", ""
		}
		_, floor, _ := strings.Cut(strings.TrimPrefix(street, towerStreetPrefix), "_")
		return "tower:" + floor, street
	}
	// G1249 (#669): an upper floor of the house, HOUSE_<owner>_<floor> ("house:<floor>"). Glitch's
	// house was one location, so a machine stood on any floor of it (machine_stand.js canDrop
	// 770-794 refuses only near another, near the ends and in an instance).
	if o, f := houseFloorOwner(street); o > 0 && f > 0 {
		if o != owner {
			return "", ""
		}
		return "house:" + strconv.Itoa(f), street
	}
	// I1277: another home of theirs (home_kinds.go), by its place's name. Not an Alakol estate.
	if o, kind, room := homeRoomOf(street); o > 0 {
		if o != owner || !machineHomeKinds[kind] {
			return "", ""
		}
		return placeName(kind, room), street
	}
	o, house := homeOwner(street)
	if o != owner || o == 0 {
		return "", ""
	}
	if house {
		return "house", street
	}
	return "street", street
}

func machineRaw(j json.RawMessage) any {
	if len(j) == 0 || string(j) == "null" {
		return nil
	}
	return j
}

func (m *homeMachines) answered(a machineAct, street string, req any, name string, ans machineAnswer) {
	if ans.Status == "" {
		ans = machineAnswer{Status: "refused", Why: "off", Text: machineTextOff}
	}
	if c := m.h.ClientLocked(a.Actor); c != nil {
		out := map[string]any{"t": "home_machine_done", "req": req, "owner": a.Owner, "verb": a.Verb, "op": a.Op, "status": ans.Status,
			"why": ans.Why, "text": ans.Text, "machine": machineRaw(ans.Machine), "receipt": machineRaw(ans.Receipt), "taken": machineRaw(ans.Taken), "now": ans.Now}
		if ans.Gone != "" {
			out["gone"] = ans.Gone
		}
		if ans.Cells > 0 {
			out["cells"] = ans.Cells
		}
		m.h.SendLocked(c, out)
	}
	paid := machineRaw(ans.Paid)
	if string(ans.Paid) == "[]" {
		paid = nil
	}
	// A refusal changes nothing anyone sees, unless the site settled a finished job on the way.
	if ans.Status != "settled" && paid == nil {
		return
	}
	if ans.Status == "settled" {
		if a.Owner == 0 {
			log.Printf("home machines: %d %s %s in %s (%s)", a.Actor, a.Verb, a.ID, a.Place, a.Op)
		} else {
			log.Printf("home machines: %d %s %s in %d's home, %s (%s)", a.Actor, a.Verb, a.ID, a.Owner, a.Place, a.Op)
		}
	}
	out := map[string]any{"t": "home_machine_changed", "owner": a.Owner, "verb": a.Verb, "by": map[string]any{"id": a.Actor, "name": name}, "machine": machineRaw(ans.Machine), "paid": paid, "now": ans.Now}
	if ans.Status != "settled" {
		out["verb"] = "check"
	}
	if ans.Gone != "" {
		out["gone"] = ans.Gone
	}
	told := map[int64]bool{a.Actor: true}
	if a.Owner > 0 {
		if o := m.h.ClientLocked(a.Owner); o != nil && !told[a.Owner] {
			told[a.Owner] = true
			m.h.SendLocked(o, out)
		}
	}
	for _, o := range m.h.StreetLocked(street) {
		if !told[o.ID()] {
			told[o.ID()] = true
			m.h.SendLocked(o, out)
		}
	}
}

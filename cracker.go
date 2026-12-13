package main

// Glitchmas Crackers pulled between players (#1257, G947). The rules are GameServerJS's
// items/glitchmas_cracker.js:
//   - verbs.pull 146-222: the puller sees their cracker over their head (pc_overlay
//     glitchmas_cracker, state waiting, delta_y -140); everyone else on the street sees a
//     clickable copy, "Click to help pull the Glitchmas Cracker." (apiSendAnnouncementX, 192-215),
//     and the puller hears "You are waiting for somebody to help pull your Glitchmas Cracker."
//     (217). One pull at a time ('!pulling', 150-152: "You are already pulling a Glitchmas
//     Cracker!"). Nothing times a pull out: it waits until the puller stops waiting (verbs.stop_waiting
//     107-144), leaves the street (onPlayerExit 369-372, from locations/location.js 878-883) or
//     logs out (cancelPulling 244-246, from players/player.js 302-307).
//   - onOverlayClicked 330-351: a click from another player switches the cracker to grab for the
//     whole street (overlay_state), plays GLITCHMAS_CRACKER to the helper and the puller, and
//     crackerPull runs 3167 ms later (apiSetTimerX 350). Only players click: no critter helps.
//   - crackerPull 248-281: the helper gets a joke or a fun fact on randInt(0, 1) (259-264) and
//     "You got a joke from the Glitchmas Cracker. Happy Glitchmas!" (266), the puller the toy
//     (giveToy 289-326: the glitchmas_cracker drop table, data/cracker.json); "<puller> got a prize
//     from the Glitchmas Cracker!" to the helper (270), "<helper> got a joke from the Glitchmas
//     Cracker!" to the puller (271); both count glitchmas_cracker opened (273-274, Pop Idol at
//     13); the overlay goes for everyone (overlay_dismiss 277) and the cracker is deleted (280).
//     A grab pops even if either player walks away meanwhile (the timer is the item's).
//
// Ours:
//   - The first click wins (the source's allow_multiple_clicks false was per client; two helpers
//     would each have started a timer). A later click hears cracker_no "taken".
//   - A player who arrives while a cracker waits sees it too (the source's announcement reached
//     only those already there), so an arrival can help.
//   - The cracker is the ledger's to confirm and use up, once (POST groddle/v1/ledger/use, whole
//     items, objects_uses.go): asked at the click, before the pop; a ledger that holds none
//     ends the pull with nothing given. The prizes are credits (credits.go, why "cracker"), so
//     the site takes them as exact, and owed (owe.go) until each page saves them.
//
// Client to server:
//
//	{"t":"cracker_pull"}               the puller's Pull
//	{"t":"cracker_stop"}               Stop waiting
//	{"t":"cracker_help","owner":7}     a click on someone's cracker
//
// Server to client:
//
//	{"t":"cracker_waiting","owner":{"id","name"}}                       to the puller: the street sees it
//	{"t":"cracker_offer","owner":{"id","name"}}                         to everyone else (and to arrivals)
//	{"t":"cracker_grab","owner":{…},"helper":{…},"ms":3167}             to the street
//	{"t":"cracker_end","owner":7,"why":"popped|stopped|left|failed"}    to the street (the puller too)
//	{"t":"cracker_no","code":"…","text":"…"}                             a pull or a click refused
//	owed cracker_toy {"id","items":[{"c","n"}],"helper":{…},"use":{op,c,n,left,spent}?,"text"}    the puller's prize
//	owed cracker_note {"id","c":"glitchmas_cracker_joke|…_factoid","owner":{…},"text","prize"}  the helper's prize

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"log"
	mrand "math/rand/v2"
	"strconv"
	"time"
)

//go:embed data/cracker.json
var crackerJSON []byte

const (
	crackerClass   = "glitchmas_cracker"
	crackerJoke    = "glitchmas_cracker_joke"
	crackerFactoid = "glitchmas_cracker_factoid"
	crackerPullMs  = 3167 * time.Millisecond // glitchmas_cracker.js:350 apiSetTimerX('crackerPull', 3167)

	crackerTextAlready = "You are already pulling a Glitchmas Cracker!"                     // glitchmas_cracker.js:151
	crackerTextHelper  = "You got a joke from the Glitchmas Cracker. Happy Glitchmas!"      // :266 (a fun fact too)
	crackerTextFailed  = "That Glitchmas Cracker could not be pulled, so nothing happened." // ours: the ledger held none
)

// crackerRow is one row of the toy table.
type crackerRow struct {
	At    int         `json:"at"`
	Items []tradeItem `json:"items"`
}

// crackerOffer is one cracker waiting for a helper, or grabbed and about to pop.
type crackerOffer struct {
	id     string
	owner  int64
	name   string
	street string
	since  time.Time
	// After the click:
	helper     int64
	helperName string
	grabbed    bool
	asked      bool           // the ledger has answered the use
	use        map[string]any // its word (nil: no ledger, the page's own cracker)
	failCode   string         // the ledger refused, or gave no answer
	failText   string
	due        bool // the 3167 ms are up
}

type crackers struct {
	h      *Hub
	rows   []crackerRow
	offers map[int64]*crackerOffer // by owner
	uses   *useAsker
	boot   string
	seq    uint64
	pick   func(n int) int // randInt(0, n-1)
}

func init() { modules = append(modules, newCrackers) }

func newCrackers(h *Hub) Module {
	var data struct {
		Rows []crackerRow `json:"rows"`
	}
	if err := json.Unmarshal(crackerJSON, &data); err != nil || len(data.Rows) == 0 {
		panic("realtime: data/cracker.json: bad or empty")
	}
	b := make([]byte, 4)
	rand.Read(b)
	return &crackers{h: h, rows: data.Rows, offers: map[int64]*crackerOffer{}, uses: newUseAsker(h, "crackers: Glitchmas Crackers"),
		boot: hex.EncodeToString(b), pick: func(n int) int { return mrand.IntN(n) }}
}

func (m *crackers) Register(r *Registry) {
	r.Handle("cracker_pull", m.pull)
	r.Handle("cracker_stop", m.stop)
	r.Handle("cracker_help", m.help)
	r.OnJoin(m.joined)
	r.OnLeave(m.left)
}

func crackerWho(id int64, name string) map[string]any { return map[string]any{"id": id, "name": name} }

func (m *crackers) refuse(cl *Client, code, text string) {
	msg := map[string]any{"t": "cracker_no", "code": code}
	if text != "" {
		msg["text"] = text
	}
	m.h.SendLocked(cl, msg)
}

// pull is verbs.pull: the cracker over the puller, a clickable copy for everyone else.
func (m *crackers) pull(cl *Client, _ json.RawMessage) {
	street := cl.Street()
	if street == "" {
		m.refuse(cl, "street", "")
		return
	}
	id := cl.ID()
	if m.offers[id] != nil {
		m.refuse(cl, "already", crackerTextAlready)
		return
	}
	m.seq++
	o := &crackerOffer{id: m.boot + "-" + strconv.FormatUint(m.seq, 36), owner: id, name: cl.Name(), street: street, since: m.h.Now()}
	m.offers[id] = o
	who := crackerWho(id, o.name)
	m.h.SendLocked(cl, map[string]any{"t": "cracker_waiting", "owner": who})
	m.h.BroadcastStreetLocked(street, map[string]any{"t": "cracker_offer", "owner": who}, id)
	log.Printf("crackers: %d pulls a cracker on %s (%s)", id, street, o.id)
}

// stop is verbs.stop_waiting. A grabbed cracker pops all the same (the source's timer is the item's).
func (m *crackers) stop(cl *Client, _ json.RawMessage) {
	if o := m.offers[cl.ID()]; o != nil && !o.grabbed {
		m.end(o, "stopped")
	}
}

// left is onPlayerExit and cancelPulling: the puller left the street or went offline.
func (m *crackers) left(cl *Client, street string) {
	if o := m.offers[cl.ID()]; o != nil && !o.grabbed && o.street == street {
		m.end(o, "left")
	}
}

// joined shows an arrival the crackers waiting on the street.
func (m *crackers) joined(cl *Client) {
	street := cl.Street()
	for _, o := range m.offers {
		if o.street == street && !o.grabbed && o.owner != cl.ID() {
			m.h.SendLocked(cl, map[string]any{"t": "cracker_offer", "owner": crackerWho(o.owner, o.name)})
		}
	}
}

// end takes a cracker down for the street (overlay_dismiss) and forgets it.
func (m *crackers) end(o *crackerOffer, why string) {
	if m.offers[o.owner] == o {
		delete(m.offers, o.owner)
	}
	msg := map[string]any{"t": "cracker_end", "owner": o.owner, "why": why}
	m.h.BroadcastStreetLocked(o.street, msg, 0)
	if oc := m.h.ClientLocked(o.owner); oc != nil && oc.Street() != o.street {
		m.h.SendLocked(oc, msg) // the puller who walked away mid-grab hears it too
	}
	log.Printf("crackers: %d's cracker %s on %s (%s)", o.owner, why, o.street, o.id)
}

// help is onOverlayClicked: the first click from another player on the street grabs it.
func (m *crackers) help(cl *Client, frame json.RawMessage) {
	var msg struct {
		Owner int64 `json:"owner"`
	}
	json.Unmarshal(frame, &msg)
	o := m.offers[msg.Owner]
	switch {
	case o == nil:
		m.refuse(cl, "gone", "")
		return
	case o.owner == cl.ID():
		return // the puller's own copy is not clickable
	case cl.Street() != o.street:
		m.refuse(cl, "gone", "")
		return
	case o.grabbed:
		m.refuse(cl, "taken", "")
		return
	case blockedBetween(m.h, o.owner, cl.ID()):
		m.refuse(cl, "blocked", "")
		return
	}
	owner := m.h.ClientLocked(o.owner)
	if owner == nil {
		m.end(o, "left")
		return
	}
	o.grabbed, o.helper, o.helperName = true, cl.ID(), cl.Name()
	m.h.BroadcastStreetLocked(o.street, map[string]any{"t": "cracker_grab", "owner": crackerWho(o.owner, o.name),
		"helper": crackerWho(o.helper, o.helperName), "ms": crackerPullMs.Milliseconds()}, 0)
	log.Printf("crackers: %d helps pull %d's cracker on %s (%s)", o.helper, o.owner, o.street, o.id)
	m.h.After(crackerPullMs, func() {
		o.due = true
		m.settle(o)
	})
	m.uses.ask(owner, crackerClass, 1, func(use map[string]any, code, text string) {
		o.asked, o.use, o.failCode, o.failText = true, use, code, text
		m.settle(o)
	})
}

// settle is crackerPull, once the 3167 ms are up and the ledger has answered.
func (m *crackers) settle(o *crackerOffer) {
	if !o.due || !o.asked || m.offers[o.owner] != o {
		return
	}
	delete(m.offers, o.owner)
	if o.failCode != "" {
		m.end(o, "failed")
		if oc := m.h.ClientLocked(o.owner); oc != nil {
			m.refuse(oc, o.failCode, o.failText)
		}
		if hc := m.h.ClientLocked(o.helper); hc != nil {
			m.refuse(hc, "failed", crackerTextFailed)
		}
		return
	}
	note := crackerJoke
	if m.pick(2) != 0 { // randInt(0, 1) == 0: a joke
		note = crackerFactoid
	}
	toy := m.roll(m.pick(101)) // giveToy: randInt(0, 100)
	owner, helper := crackerWho(o.owner, o.name), crackerWho(o.helper, o.helperName)
	creditLocked(m.h, o.helper, "cracker", creditItem(note, 1))
	creditLocked(m.h, o.owner, "cracker", tradeGoods{Items: toy})
	m.h.OweLocked(o.helper, "cracker_note", o.id, map[string]any{"id": o.id, "c": note, "owner": owner,
		"text": crackerTextHelper, "prize": o.name + " got a prize from the Glitchmas Cracker!"}) // :266, :270
	toyMsg := map[string]any{"id": o.id, "items": toy, "helper": helper, "text": o.helperName + " got a joke from the Glitchmas Cracker!"} // :271
	if o.use != nil {
		toyMsg["use"] = o.use
	}
	m.h.OweLocked(o.owner, "cracker_toy", o.id, toyMsg)
	m.end(o, "popped")
}

// roll is giveToy's loop over the drop table: the first row whose threshold the chance does not exceed.
func (m *crackers) roll(chance int) []tradeItem {
	for _, r := range m.rows {
		if chance <= r.At {
			return append([]tradeItem(nil), r.Items...)
		}
	}
	return []tradeItem{}
}

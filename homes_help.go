package main

// Helping out at a real player's home (register G328, slice 2; homes.go is
// slice 1, the visiting itself):
//
//   - The owner's Butler takes a visitor's package and message
//     (GameServerJS items/bag_butler.js: leave_package 991-1144 and
//     onLeavePackage 3776-3845, leave_message 1146-1195 and takeMessage
//     5833-5873). Only a visitor standing on the owner's home street (which
//     homes.go only lets a holder of the site's pass onto) may leave one,
//     one visitor at a time ("The Butler is talking to somebody else right
//     now.", include/butler_strings.js:165). The package moves through the
//     site's ledger (groddle-afternoon-site src/ButlerParcels.php, POST
//     groddle/v1/ledger/butler, signed as ledger.go signs): it leaves the
//     visitor's ledger at once and waits with the Butler for the owner, who
//     is told now if online (the source's Butler IMed an owner away from
//     home, bag_butler.js sendIM).
//   - The owner's gift for visitors and the visit log (bag_butler.js giveGift
//     2482-2540 from greetPlayer 2841/2867/2898; onPlayerEnter 4119-4166;
//     include/butler_data.js getVisitors 927-1025): when a visitor comes onto
//     the owner's home street (not the house), the site
//     (groddle-afternoon-site src/ButlerGifts.php, POST
//     groddle/v1/ledger/butler/visit, signed) notes the visit and hands the
//     visitor one of the gift the owner left with the Butler, once per
//     visitor while the gift is that class, owner online or not. The visitor
//     is told what came (a ledger credit, applied once), the owner, online,
//     that someone came, so "who visited?" is current.
//   - A key-holder's tending of the owner's gardens is the site's to check
//     and keep (src/HomeTending.php); its signed proof brings the owner and
//     everyone else on that street the change at once (home_tend_tell).
//   - A use of a Giant Icon placed in a home (#697: ruminate, revere,
//     reflect, a tithe, a tither's bestowment) is the site's to check and keep
//     (src/HomeIcons.php: one action counter and one last tither on the Icon
//     for everyone, items/include/icon.js); its signed proof brings the owner
//     and everyone in that home the Icon's new count at once (home_icon_tell).
//   - Hosting (locations/home.js:55-66): whenever someone comes into a house
//     while its owner is in it, four or more players there counts the owner
//     a hosted party of three guests (crowded_house), eighteen or more one of
//     seventeen (house_party). The owner's game counts the badge.
//
// Client to server:
//
//	{"t":"butler_leave","owner":7,"item":{"c":"apple","n":3},"text":"…"}   item or text or both
//	        a copy of its own (G974): "item":{"c":"npc_cubimal_butler","n":1,"t":"Rufus"} or {"c":"pick","n":1,"r":40}
//	        a wrapped Gift Box: "item":{"c":"bag_gift_box_wrapped","n":1,"box":[{"c":"apple","n":3}],"ref":"w2"}
//	{"t":"home_tend_tell","token":"…"}                                    the site's proof of tending done
//	{"t":"home_icon_tell","token":"…"}                                    the site's proof of a use of a home's Icon
//
// Server to client:
//
//	{"t":"butler_left","owner":7,"op":"butler-…","status":"settled|refused","why":"busy|full|type|blocked|no_butler|short|off","text":"…","item":{…}|null,"message":true}
//	{"t":"butler_parcel","from":{"id":9,"name":"Bo"},"item":true,"message":true}   to the owner, online
//	{"t":"butler_gift","owner":7,"op":"bvisit-…","item":{"c":"apple","n":1}}       to a visitor the Butler gave the owner's gift (r, t: its copy's own)
//	{"t":"butler_visit","from":{"id":9,"name":"Bo"},"gift":true}                   to the owner, online: a visit noted
//	{"t":"home_tended","owner":7,"from":{"id":9,"name":"Bo"},"acts":[{"y":"street","g":"…","p":"1-2","a":"water","s":"","at":…}]}
//	{"t":"home_iconed","owner":7,"from":{"id":9,"name":"Bo"},"act":{"id":"icon-…","i":"icon3","pl":"street","a":"tithe","n":15,"t":9,"at":…}}
//	{"t":"home_hosted","guests":3}                                        to the owner in the house
//
// A tend proof is base64url(JSON) "." base64url(HMAC-SHA256(secret, the first
// part)), JSON {"k":"home_tend","sub":visitor,"o":owner,"acts":[…],"iat",
// "exp","n"}, good once (n).
//
// A wrapped Gift Box (G332): leave_package lets bag_gift_box_wrapped through
// though it is no_trade (bag_butler.js:1013, 1059); it goes as a give's box
// does (gifts.go): the box and the one to three stacks inside it leave the
// visitor's ledger, and the owner's Butler hands over the box with them in it.
//
// A copy's own wear and words (G974, R18): a package, each stack in a wrapped box and
// the owner's gift for visitors carry them as a trade's stack does ("r", "t": trade.go
// checkGoods, copytags.go), so a named Cubimal left with a Butler arrives named and a
// worn pick arrives worn (bag_butler.js leave_package and giveGift moved the itemstack
// itself, its instance props with it). Checked here and again at the site.
//
// Ours: a visitor may leave a parcel only from the owner's home street (the
// source's Butler stood there and took drops in reach, proximity_override
// 550); a parcel the site has not answered in time is refused, so nothing
// moves twice (the site's op is idempotent). A visit is asked about at most
// once per visitor and home in butlerVisitGap (walking in and out of the
// house comes back onto the street each time; the site keeps 5 of a
// visitor's visits anyway), one at a time.

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	ledgerRouteButler = "/groddle/v1/ledger/butler"
	ledgerRouteVisit  = "/groddle/v1/ledger/butler/visit"
	butlerVisitGap    = 20 * time.Second
	butlerMessageMax  = 431  // bag_butler.js:3762 input_max_chars, 5850 slice(0, 431)
	butlerCountMax    = 9999 // a stack
	butlerBurst       = 4
	butlerEvery       = 6 * time.Second
	tendBurst         = 20
	tendEvery         = 2 * time.Second
	homeTendLife      = 2 * time.Minute
	iconBurst         = 20
	iconEvery         = 2 * time.Second
	hostedThree       = 4  // locations/home.js:59 activePlayers.length >= 4
	hostedSeventeen   = 18 // locations/home.js:63 activePlayers.length >= 18

	butlerTextBusy = "The Butler is talking to somebody else right now." // include/butler_strings.js:165
	butlerTextOff  = "The Butler can't take anything right now."         // ours: no ledger to carry it
	butlerTextAway = "You need to be on their home street to leave something with their Butler."
	butlerTextBad  = "Leave a package or a message."

	giftBoxClass     = "bag_gift_box"         // the box a wrapped box is, in the ledger (gifts.go)
	giftWrappedClass = "bag_gift_box_wrapped" // bag_butler.js:1013: the one no_trade class leave_package takes
)

var butlerClassRe = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)

func init() { modules = append(modules, newHomeHelp) }

// butlerAnswer is the site's word on a parcel. Status "" means no answer came.
type butlerAnswer struct {
	Status string `json:"status"` // settled | refused
	Why    string `json:"why,omitempty"`
	Text   string `json:"text,omitempty"`
}

// butlerSite is the site's Butler (httpLedger). Calls block; the module makes them off the hub lock.
type butlerSite interface {
	butler(op string, from, to int64, gave tradeGoods, box []tradeItem, text string) butlerAnswer
}

// butlerVisitAnswer is the site's word on a visit. Status "" means no answer came.
type butlerVisitAnswer struct {
	Status string     `json:"status"` // visited | refused
	Why    string     `json:"why,omitempty"`
	Gift   *tradeItem `json:"gift,omitempty"`
	Credit string     `json:"credit,omitempty"`
}

// butlerVisitSite notes a visit and hands out the owner's gift (httpLedger). Calls block.
type butlerVisitSite interface {
	butlerVisit(op string, owner, visitor int64) butlerVisitAnswer
}

func (l *httpLedger) butlerVisit(op string, owner, visitor int64) butlerVisitAnswer {
	body, _ := json.Marshal(map[string]any{"op": op, "owner": owner, "visitor": visitor})
	for try := 0; try < ledgerTries; try++ {
		if try > 0 {
			l.pause(time.Duration(try) * ledgerPauseStep)
		}
		a, err := l.butlerVisitOnce(body)
		if err == nil {
			return a
		}
		log.Printf("butler: %s: %v", ledgerRouteVisit, err)
	}
	return butlerVisitAnswer{}
}

func (l *httpLedger) butlerVisitOnce(body []byte) (butlerVisitAnswer, error) {
	var nb [8]byte
	rand.Read(nb[:])
	req, err := http.NewRequest(http.MethodPost, l.base+"/wp-json"+ledgerRouteVisit, bytes.NewReader(body))
	if err != nil {
		return butlerVisitAnswer{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Groddle-Service", signService(l.secret, http.MethodPost, ledgerRouteVisit, l.now().Unix(), hex.EncodeToString(nb[:]), body))
	res, err := l.client.Do(req)
	if err != nil {
		return butlerVisitAnswer{}, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<16))
	var a butlerVisitAnswer
	if (res.StatusCode == http.StatusOK || res.StatusCode == http.StatusConflict) && json.Unmarshal(raw, &a) == nil && (a.Status == "visited" || a.Status == "refused") {
		return a, nil
	}
	return butlerVisitAnswer{}, fmt.Errorf("HTTP %d: %.200s", res.StatusCode, raw)
}

func (l *httpLedger) butler(op string, from, to int64, gave tradeGoods, box []tradeItem, text string) butlerAnswer {
	call := map[string]any{"op": op, "from": from, "to": to, "gave": goodsJSON(gave), "text": text}
	if len(box) > 0 {
		call["box"] = box // ButlerParcels::boxOf: the stacks inside, checked against gave
	}
	body, _ := json.Marshal(call)
	for try := 0; try < ledgerTries; try++ {
		if try > 0 {
			l.pause(time.Duration(try) * ledgerPauseStep)
		}
		a, err := l.butlerOnce(body)
		if err == nil {
			return a
		}
		log.Printf("butler: %s: %v", ledgerRouteButler, err)
	}
	return butlerAnswer{}
}

func (l *httpLedger) butlerOnce(body []byte) (butlerAnswer, error) {
	var nb [8]byte
	rand.Read(nb[:])
	req, err := http.NewRequest(http.MethodPost, l.base+"/wp-json"+ledgerRouteButler, bytes.NewReader(body))
	if err != nil {
		return butlerAnswer{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Groddle-Service", signService(l.secret, http.MethodPost, ledgerRouteButler, l.now().Unix(), hex.EncodeToString(nb[:]), body))
	res, err := l.client.Do(req)
	if err != nil {
		return butlerAnswer{}, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<16))
	var a butlerAnswer
	if (res.StatusCode == http.StatusOK || res.StatusCode == http.StatusConflict) && json.Unmarshal(raw, &a) == nil && (a.Status == "settled" || a.Status == "refused") {
		return a, nil
	}
	return butlerAnswer{}, fmt.Errorf("HTTP %d: %.200s", res.StatusCode, raw)
}

// homeHelpSecretForTest is the secret in tests (the flag is not parsed there).
var homeHelpSecretForTest []byte

type homeHelp struct {
	h      *Hub
	table  tradeTable // data/trade.json: a copy's wear and words are checked as a trade's (G974)
	secret []byte
	site   butlerSite             // nil: the Butler takes nothing (no -ledger-url, or -trade-ledger off)
	visits butlerVisitSite        // nil: no visits noted, no gifts handed out (as site)
	seen   map[[2]int64]time.Time // [owner, visitor] -> when the site was last asked about a visit
	asking map[[2]int64]bool      // a visit the site is weighing
	spawn  func(func())
	newID  func() string
	busy   map[int64]int64 // owner -> the visitor whose parcel the site is weighing
	spent  *proofJournal   // proofs used until they expire (proofs.go: kept across a restart)
	rates  map[string]*bucket
}

func newHomeHelp(h *Hub) Module {
	var table tradeTable
	if err := json.Unmarshal(tradeJSON, &table); err != nil || len(table.Items) == 0 {
		panic(fmt.Sprintf("realtime: data/trade.json: %v", err))
	}
	m := &homeHelp{h: h, table: table, secret: homeHelpSecretForTest, spawn: func(fn func()) { go fn() }, busy: map[int64]int64{}, seen: map[[2]int64]time.Time{}, asking: map[[2]int64]bool{}, spent: sharedProofs(), rates: map[string]*bucket{},
		newID: func() string {
			b := make([]byte, 8)
			rand.Read(b)
			return hex.EncodeToString(b)
		}}
	if !testing.Testing() {
		path := ""
		if f := flag.Lookup("secret-file"); f != nil {
			path = expandHome(f.Value.String())
		}
		m.secret, _ = readSecret(path)
		if site, _ := newLedgerFromFlags(); site != nil {
			if l, ok := site.(*httpLedger); ok {
				m.site = l
				m.visits = l
			}
		}
	}
	return m
}

func (m *homeHelp) Register(r *Registry) {
	r.Handle("butler_leave", m.leave)
	r.Handle("home_tend_tell", m.tendTell)
	r.Handle("home_icon_tell", m.iconTell)
	r.OnJoin(m.joined)
	r.OnDisconnect(m.disconnected)
}

func (m *homeHelp) allow(kind string, cl *Client, burst float64, every time.Duration) bool {
	key := kind + ":" + strconv.FormatInt(cl.ID(), 10)
	b := m.rates[key]
	if b == nil {
		b = &bucket{}
		m.rates[key] = b
	}
	if !b.take(m.h.Now(), burst, every) {
		m.h.ErrorLocked(cl, "slow_down", "Slow down a little.")
		return false
	}
	return true
}

func (m *homeHelp) blocked(owner, visitor int64) bool {
	fn, _ := m.h.ProvidedLocked("buddies.ignoring").(func(int64, int64) bool)
	return fn != nil && fn(owner, visitor)
}

// cleanButlerText is takeMessage's text: no tags ("<3" is not one, untag) or control characters, one line, at most 431 characters.
func cleanButlerText(s string) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "")
	}
	var b strings.Builder
	for _, r := range untag(s) {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			r = ' '
		}
		b.WriteRune(r)
	}
	out := strings.Join(strings.Fields(b.String()), " ")
	if utf8.RuneCountInString(out) > butlerMessageMax {
		out = string([]rune(out)[:butlerMessageMax])
	}
	return out
}

// —— The Butler ——

func (m *homeHelp) refuse(cl *Client, owner int64, why, text string, item any, message bool) {
	m.h.SendLocked(cl, map[string]any{"t": "butler_left", "owner": owner, "status": "refused", "why": why, "text": text, "item": item, "message": message})
}

// leave is leave_package / leave_message from a visitor on the owner's home street.
func (m *homeHelp) leave(cl *Client, frame json.RawMessage) {
	if !m.allow("butler", cl, butlerBurst, butlerEvery) {
		return
	}
	var msg struct {
		Owner int64 `json:"owner"`
		Item  *struct {
			C   string          `json:"c"`
			N   int             `json:"n"`
			R   *int            `json:"r"`
			T   json.RawMessage `json:"t"`
			Box []tradeItem     `json:"box"`
			Ref string          `json:"ref"`
		} `json:"item"`
		Text string `json:"text"`
	}
	_ = json.Unmarshal(frame, &msg)
	owner, visitor := msg.Owner, cl.ID()
	text := filterWords(cleanButlerText(msg.Text)) // wordfilter.go: the owner reads the message filtered
	var item any
	gave := tradeGoods{Items: []tradeItem{}}
	var box []tradeItem
	if msg.Item != nil {
		if !butlerClassRe.MatchString(msg.Item.C) || msg.Item.N < 1 || msg.Item.N > butlerCountMax {
			m.refuse(cl, owner, "bad", butlerTextBad, nil, text != "")
			return
		}
		if msg.Item.C == giftWrappedClass {
			box = butlerBox(msg.Item.Box)
			if box == nil || msg.Item.N != 1 {
				m.refuse(cl, owner, "bad", butlerTextBad, nil, text != "")
				return
			}
			for i := range box {
				m.copyOf(&box[i])
			}
			gave.Items = append([]tradeItem{{C: giftBoxClass, N: 1}}, box...)
			it := map[string]any{"c": msg.Item.C, "n": 1, "box": box}
			if verbRefRe.MatchString(msg.Item.Ref) {
				it["ref"] = msg.Item.Ref
			}
			item = it
		} else {
			it := tradeItem{C: msg.Item.C, N: msg.Item.N, R: msg.Item.R, T: msg.Item.T}
			m.copyOf(&it)
			gave.Items = []tradeItem{it}
			item = map[string]any{"c": msg.Item.C, "n": msg.Item.N}
		}
	}
	if owner <= 0 || owner == visitor || (item == nil && text == "") {
		m.refuse(cl, owner, "bad", butlerTextBad, item, text != "")
		return
	}
	if cl.Street() != homeStreetPrefix+strconv.FormatInt(owner, 10) {
		m.refuse(cl, owner, "away", butlerTextAway, item, text != "")
		return
	}
	if m.blocked(owner, visitor) {
		m.refuse(cl, owner, "blocked", homeTextBlocked, item, text != "")
		return
	}
	if who := m.busy[owner]; who != 0 {
		m.refuse(cl, owner, "busy", butlerTextBusy, item, text != "")
		return
	}
	if m.site == nil {
		m.refuse(cl, owner, "off", butlerTextOff, item, text != "")
		return
	}
	op := "butler-" + m.newID()
	m.busy[owner] = visitor
	site := m.site
	name := cl.Name()
	m.spawn(func() {
		a := site.butler(op, visitor, owner, gave, box, text)
		m.h.After(0, func() {
			if m.busy[owner] == visitor {
				delete(m.busy, owner)
			}
			status := a.Status
			if status == "" {
				// No answer: the op is idempotent at the site, but nobody here will ask again; say no.
				status, a.Why, a.Text = "refused", "off", butlerTextOff
			}
			if c := m.h.ClientLocked(visitor); c != nil {
				m.h.SendLocked(c, map[string]any{"t": "butler_left", "owner": owner, "op": op, "status": status, "why": a.Why, "text": a.Text, "item": item, "message": text != ""})
			}
			if status == "settled" {
				log.Printf("butler: %d left %s with %d's Butler (item %v, message %v)", visitor, op, owner, item != nil, text != "")
				if o := m.h.ClientLocked(owner); o != nil {
					m.h.SendLocked(o, map[string]any{"t": "butler_parcel", "from": map[string]any{"id": visitor, "name": name}, "item": item != nil, "message": text != ""})
				}
			}
		})
	})
}

// —— Tending ——

type tendClaims struct {
	K    string           `json:"k"`
	Sub  int64            `json:"sub"`
	O    int64            `json:"o"`
	Acts []map[string]any `json:"acts"`
	N    string           `json:"n"`
	Exp  int64            `json:"exp"`
}

// tendTell passes the site's word that a key-holder tended the owner's gardens to the owner and everyone there.
func (m *homeHelp) tendTell(cl *Client, frame json.RawMessage) {
	if !m.allow("tend", cl, tendBurst, tendEvery) {
		return
	}
	var msg struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(frame, &msg)
	var c tendClaims
	err := errBuddyOff
	if len(m.secret) > 0 {
		err = errBuddyToken
		if raw, e := signedBody(m.secret, msg.Token); e == nil && json.Unmarshal(raw, &c) == nil && c.K == "home_tend" && c.O > 0 && c.N != "" && len(c.Acts) > 0 && len(c.Acts) <= 8 {
			switch {
			case c.Sub != cl.ID():
				err = errBuddyOwner
			case c.Exp < m.h.Now().Unix():
				err = errBuddyExpired
			default:
				err = nil
			}
		}
	}
	if err != nil {
		m.h.ErrorLocked(cl, "homes", err.Error())
		return
	}
	now := m.h.Now().Unix()
	exp := c.Exp
	if most := now + int64(homeTendLife.Seconds()); exp > most {
		exp = most
	}
	if !m.spent.spend("home_tend", c.N, exp, now) {
		return
	}
	acts := make([]map[string]any, 0, len(c.Acts))
	for _, a := range c.Acts {
		act := map[string]any{}
		for _, k := range []string{"y", "g", "p", "a", "s", "at"} {
			if v, ok := a[k]; ok {
				act[k] = v
			}
		}
		acts = append(acts, act)
	}
	tended := func(acts []map[string]any) map[string]any {
		return map[string]any{"t": "home_tended", "owner": c.O, "from": map[string]any{"id": cl.ID(), "name": cl.Name()}, "acts": acts}
	}
	told := map[int64]bool{cl.ID(): true}
	if o := m.h.ClientLocked(c.O); o != nil {
		m.h.SendLocked(o, tended(acts))
		told[c.O] = true
	}
	id := strconv.FormatInt(c.O, 10)
	// The apartment too: its balcony's gardens are tended by its key-holders (src/HomeTending.php yard "balcony").
	streets := []string{homeStreetPrefix + id, houseStreetPrefix + id, apartmentStreet(c.O, 0)}
	home, rooms := []map[string]any{}, map[string][]map[string]any{}
	for _, act := range acts {
		// What is tended in a treehouse, or in a room past the first (R99), is for those in it, and nobody outside
		// hears there is one. A yard that is no home's here (a newer site's) is told to the owner alone.
		street := tendRoomStreet(c.O, act["y"])
		if y, _ := act["y"].(string); y != "" && y != "street" {
			if kind, _ := homeYardOf(y); kind == "" {
				continue
			}
		}
		if street != "" {
			if rooms[street] == nil {
				streets = append(streets, street)
			}
			rooms[street] = append(rooms[street], act)
			continue
		}
		home = append(home, act)
	}
	for _, street := range streets {
		those := home
		if rooms[street] != nil {
			those = rooms[street]
		}
		if len(those) == 0 {
			continue
		}
		for _, o := range m.h.StreetLocked(street) {
			if !told[o.ID()] {
				told[o.ID()] = true
				m.h.SendLocked(o, tended(those))
			}
		}
	}
}

// tendRoomStreet is the street of the home a tended yard is told in alone: "balcony:<n>" or "bog_cellar:<n>" an
// apartment's past room 0, "tree", "tree:<n>" a treehouse's, "model:<n>" a model home's (homeYardOf;
// src/HomeTending.php); "" for every other yard, told where the home street's are.
func tendRoomStreet(owner int64, yard any) string {
	s, _ := yard.(string)
	if kind, room := homeYardOf(s); room > 0 || kind == placeTreehouse {
		return homeRoomStreet(kind, owner, room)
	}
	return ""
}

// —— Giant Icons at home (#697) ——

type iconClaims struct {
	K   string         `json:"k"`
	Sub int64          `json:"sub"`
	O   int64          `json:"o"`
	Act map[string]any `json:"act"`
	N   string         `json:"n"`
	Exp int64          `json:"exp"`
}

// iconTell passes the site's word that someone used a Giant Icon placed in a home (src/HomeIcons.php)
// to its owner and everyone in that home (the home street, the house, the Tower floors), but not to
// the one who used it: their game has the site's answer.
func (m *homeHelp) iconTell(cl *Client, frame json.RawMessage) {
	if !m.allow("icon", cl, iconBurst, iconEvery) {
		return
	}
	var msg struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(frame, &msg)
	var c iconClaims
	err := errBuddyOff
	if len(m.secret) > 0 {
		err = errBuddyToken
		if raw, e := signedBody(m.secret, msg.Token); e == nil && json.Unmarshal(raw, &c) == nil && c.K == "home_icon" && c.O > 0 && c.N != "" && c.Act != nil {
			switch {
			case c.Sub != cl.ID():
				err = errBuddyOwner
			case c.Exp < m.h.Now().Unix():
				err = errBuddyExpired
			default:
				err = nil
			}
		}
	}
	if err != nil {
		m.h.ErrorLocked(cl, "homes", err.Error())
		return
	}
	now := m.h.Now().Unix()
	exp := c.Exp
	if most := now + int64(homeTendLife.Seconds()); exp > most {
		exp = most
	}
	if !m.spent.spend("home_icon", c.N, exp, now) {
		return
	}
	act := map[string]any{}
	for _, k := range []string{"id", "i", "pl", "a", "n", "t", "at"} {
		if v, ok := c.Act[k]; ok {
			act[k] = v
		}
	}
	out := map[string]any{"t": "home_iconed", "owner": c.O, "from": map[string]any{"id": cl.ID(), "name": cl.Name()}, "act": act}
	told := map[int64]bool{cl.ID(): true}
	if o := m.h.ClientLocked(c.O); o != nil && !told[c.O] {
		m.h.SendLocked(o, out)
		told[c.O] = true
	}
	id := strconv.FormatInt(c.O, 10)
	// R5 (G1313): an Icon may stand on any floor of the house.
	streets := append([]string{homeStreetPrefix + id}, houseStreets(c.O)...)
	for f := 0; f <= towerFloorsMax; f++ {
		streets = append(streets, towerStreetPrefix+id+"_"+strconv.Itoa(f))
	}
	for _, street := range streets {
		for _, o := range m.h.StreetLocked(street) {
			if !told[o.ID()] {
				told[o.ID()] = true
				m.h.SendLocked(o, out)
			}
		}
	}
}

// —— Hosting ——

// joined is locations/home.js:55-66: someone came into a house with its owner in it.
func (m *homeHelp) joined(cl *Client) {
	m.visited(cl)
	owner, inside := homeOwner(cl.Street())
	if !inside {
		return
	}
	o := m.h.ClientLocked(owner)
	if o == nil || o.Street() != cl.Street() {
		return
	}
	if n := len(m.h.StreetLocked(cl.Street())); n >= hostedThree {
		m.h.SendLocked(o, map[string]any{"t": "home_hosted", "guests": n - 1, "three": true, "seventeen": n >= hostedSeventeen})
	}
}

// visited is onPlayerEnter and greetPlayer's giveGift for a visitor on the owner's home street:
// the site notes the visit and may hand over one of the owner's gift.
func (m *homeHelp) visited(cl *Client) {
	owner, inside := homeOwner(cl.Street())
	visitor := cl.ID()
	if m.visits == nil || owner == 0 || inside || owner == visitor || m.blocked(owner, visitor) {
		return
	}
	key := [2]int64{owner, visitor}
	now := m.h.Now()
	if m.asking[key] || (!m.seen[key].IsZero() && now.Sub(m.seen[key]) < butlerVisitGap) {
		return
	}
	m.asking[key] = true
	m.seen[key] = now
	for k, at := range m.seen {
		if now.Sub(at) >= butlerVisitGap && !m.asking[k] {
			delete(m.seen, k)
		}
	}
	op := "bvisit-" + m.newID()
	site := m.visits
	name := cl.Name()
	m.spawn(func() {
		a := site.butlerVisit(op, owner, visitor)
		m.h.After(0, func() {
			delete(m.asking, key)
			if a.Status != "visited" {
				return
			}
			given := a.Gift != nil && a.Credit != "" && butlerClassRe.MatchString(a.Gift.C) && a.Gift.N > 0
			if given {
				log.Printf("butler: %d's Butler gave %d one %s (%s)", owner, visitor, a.Gift.C, a.Credit)
				if c := m.h.ClientLocked(visitor); c != nil {
					gift := *a.Gift
					m.copyOf(&gift)
					out := map[string]any{"c": gift.C, "n": gift.N}
					if gift.R != nil {
						out["r"] = *gift.R
					}
					if gift.T != nil {
						out["t"] = gift.T
					}
					m.h.SendLocked(c, map[string]any{"t": "butler_gift", "owner": owner, "op": a.Credit, "item": out})
				}
			}
			if o := m.h.ClientLocked(owner); o != nil {
				m.h.SendLocked(o, map[string]any{"t": "butler_visit", "from": map[string]any{"id": visitor, "name": name}, "gift": given})
			}
		})
	})
}

func (m *homeHelp) disconnected(cl *Client) {
	for owner, who := range m.busy {
		if who == cl.ID() {
			// The site still answers; the answer finds nobody to tell. Free the Butler now.
			delete(m.busy, owner)
		}
	}
}

// copyOf checks one copy's own wear and words in place as a trade's stack is checked
// (trade.go checkGoods, copytags.go cleanTag): wear out of range is dropped, more than a
// tool holds comes down to its capacity, and words a class does not keep (or on more than
// one copy) go. A stack without them goes as before.
func (m *homeHelp) copyOf(it *tradeItem) {
	cls := m.table.Items[it.C]
	if it.R != nil && (*it.R < 0 || *it.R > tradeMaxPoints) {
		it.R = nil
	} else if it.R != nil && cls.Pts > 0 && *it.R > cls.Pts {
		r := cls.Pts
		it.R = &r
	}
	m.table.cleanTag(it, m.h.Now())
}

// butlerBox checks the stacks inside a wrapped box left with a Butler (gifts.go's
// rules: one to three stacks, one of each class, never a box): nil when they are not.
func butlerBox(in []tradeItem) []tradeItem {
	if len(in) < 1 || len(in) > giftBoxSlots {
		return nil
	}
	seen := map[string]bool{}
	out := make([]tradeItem, 0, len(in))
	for _, it := range in {
		if !butlerClassRe.MatchString(it.C) || giftNoBoxRe.MatchString(it.C) || seen[it.C] || it.N < 1 || it.N > butlerCountMax {
			return nil
		}
		seen[it.C] = true
		row := tradeItem{C: it.C, N: it.N, T: it.T} // T: checked by copyOf
		if it.R != nil && *it.R >= 0 && *it.R <= 1_000_000 {
			r := *it.R
			row.R = &r
		}
		out = append(out, row)
	}
	return out
}

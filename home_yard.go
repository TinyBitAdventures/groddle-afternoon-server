package main

// Visitors' verbs on what grows and walks on a real player's home street
// (registers G328 and G201; homes.go is the visiting itself). In the original
// a home street was public: anyone standing on it could pet and nibble its
// Piggies, massage and milk its Butterflies, squeeze its Chickens, dig and
// tend its Patches and pet, water and harvest the trees in them (the
// ordinary verbs of those items: GameServerJS items/npc_piggy.js 818-960,
// npc_butterfly.js 695-800, npc_chicken.js 739, patch.js 120-380,
// trant_base 463-600, wood_tree.js 474-560; none of them asks for the owner
// or a key). Each act by someone who is not the owner added a fixed amount
// to the owner's Magic Rock pool (locations/inc_cultivation.js
// cultivation_add_img_rewards 168-178).
//
// This module checks the one thing the site cannot see: that the visitor
// stands on HOME_<owner> (the verbs' ok_states "in_location"; homes.go only
// lets a holder of the site's pass onto that street). The site decides the
// rest from the owner's stored save and its own tables (groddle-afternoon-site
// src/HomeYard.php, POST groddle/v1/homes/yard, signed as ledger.go signs):
// whether the thing is there and in a state for the verb, the visitor's
// daily limits, the pool's amount, the fruit a harvest takes. The visitor is
// answered; the owner (online anywhere) and everyone else at that home are
// told, so the owner's game applies it at once.
//
// Client to server:
//
//	{"t":"home_yard","req":3,"owner":7,"kind":"animal|plot|tree","id":"a3|patch:0","verb":"pet"}
//	{"t":"home_yard","req":4,"owner":7,"kind":"rock","id":"rock:0","verb":"mine"}
//	{"t":"home_yard","req":5,"owner":7,"kind":"node","id":"node:peat_1:0","verb":"harvest"}
//
// Server to client:
//
//	{"t":"home_yard_done","req":3,"owner":7,"status":"settled|refused","why":"…","text":"…","act":{…},"added":4}
//	   (a rock's or node's act carries "took": the chunks the site rolled, or the uses it took;
//	   a swing or dig a home crew helped (home_crew.go) also "help": {"bonus","by"} or
//	   {"n","items","class","loam","by"}, which the site took and credited with it)
//	{"t":"home_yard_acted","owner":7,"from":{"id":9,"name":"Bo"},"act":{"id":"yd-…","kind":"tree","target":"patch:1","verb":"water","took":0,"at":…}}
//
// Rocks and resource nodes the owner cultivated on the street (MPVISIT): a
// visitor's mining swing and a node's harvest, dig, scrape or scoop are just
// as open (items/include/mining.js verbs.mine asks for a pick and the skill,
// peat_1.js, dirt_pile.js, mortar_barnacle.js, jellisac.js ask for the tool;
// none asks for the owner or a key), and what they yield is the actor's
// (mining.js:344 pc.createItemFromSource). The site rolls a swing's chunks
// and keeps the rock's chunks, the node's stock and each cultivation's wear,
// so they are the same for every visitor and for the owner, online or not.
//
// G1018 (M28): the back yard is the house's (Austin 2026-11-25: only key holders
// and visitors let in see inside), and whoever homes.go lets into HOUSE_<owner>
// may use the same verbs there: ids "b:rock:<n>", "b:node:<class>:<n>",
// "b:patch:<n>" (the back yard's own cultivations, homes.backYard, keyed as the
// street's are), checked as standing in the house, answered by the same site
// route, and told only to the owner and those in the house. Wine of the Dead's
// pour (dirt_pile.js 67, pour_wine: container.owner == pc) is no visitor verb.
//
// #1258 (Austin 2026-12-13: visitors see a player's animals wherever the owner keeps them): the
// owner's animals in the back yard ("b:a3", the house's ground floor herd), in the treehouse and its
// yard ("t:a3", TREE_<owner>) and in the apartment with its balcony ("p:a3", APT_<owner>) take the
// visitor's animal verbs the home street's take (pet, nibble, massage, milk, squeeze), checked as
// standing in that place, answered by the same site route, and told only to the owner and those there.
// In room n of their treehouses or apartments (R99) the prefix has its number: "t2:a3", "p1:a3".
//
// #1820 (Austin 2026-12-24: any visitor allowed inside a treehouse may tend its trees, by the home
// street's rules): the trees in a treehouse yard's Patches take pet, water and harvest, and a Seedling
// there its pet, the same way: "t:patch:0", "t2:patch:0". Digging, tending and planting a Patch there
// stay the owner's (yardOwnersPatch; the site refuses them too).
// W148 (Austin 2026-12-25): so do an apartment's, from whoever stands in it: "p:patch:0", "p1:patch:0".
//
// A model home of the owner's (ours, Austin 2026-12-26, own-a-model-home) has animals and trees of its own by
// the same rules, told only there: "m1:a3", "m1:patch:0", MODEL_<owner>_1. Its number is always said ("m:a3" is
// nothing). The letters are home_kinds.go's (homeThingPrefix).
//
// Ours: an act the site has not answered in time is refused to the visitor,
// and its op is idempotent at the site, so nothing counts twice.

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
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	ledgerRouteHomeYard = "/groddle/v1/homes/yard"
	yardBurst           = 12
	yardEvery           = time.Second

	yardTextAway      = "You need to be on their home street to do that."
	yardTextAwayHouse = "You need to be in their house to do that." // the remake's line: the back yard is the house's (G1018)
	yardTextAwayTree  = "You need to be in their treehouse to do that."
	yardTextAwayApt   = "You need to be in their apartment to do that."
	yardTextAwayModel = "You need to be in their estate to do that."
	// yardBackPrefix names a thing in the owner's back yard (G1018): "b:rock:0", "b:node:dirt_pile:0", "b:patch:1".
	yardBackPrefix = "b:"
	yardTextOff    = "That can't be done right now."
	yardTextBad    = "Nothing to do here."
)

var (
	// #1258, R99: a thing in one of the owner's homes starts with its letter and number (home_kinds.go homeThing).
	yardAnimalRe = regexp.MustCompile(`^` + homeThingPrefix + `?a[0-9]{1,6}$`)
	yardPlotRe   = regexp.MustCompile(`^` + homeThingPrefix + `?patch(_dark)?:[0-9]{1,2}$`)
	yardVerbRe   = regexp.MustCompile(`^(pet|nibble|massage|milk|squeeze|sing_to|dig|tend|water|harvest|mine|scrape|scoop|plant|open)$`)
	// HOMES2: a planting names the visitor's Seasoned Bean (patch.js verbs.plant 216-310).
	yardBeanRe = regexp.MustCompile(`^bean_[a-z]{2,12}$`)
	yardRockRe = regexp.MustCompile(`^` + homeThingPrefix + `?rock:[0-9]{1,2}$`)
	yardNodeRe = regexp.MustCompile(`^` + homeThingPrefix + `?node:[a-z][a-z0-9_]{2,19}:[0-9]{1,2}$`)
)

func init() { modules = append(modules, newHomeYard) }

// yardAnswer is the site's word on an act. Status "" means no answer came.
type yardAnswer struct {
	Status string          `json:"status"` // settled | refused
	Why    string          `json:"why,omitempty"`
	Text   string          `json:"text,omitempty"`
	Added  int             `json:"added,omitempty"`
	Today  int             `json:"today,omitempty"`
	Again  bool            `json:"again,omitempty"`
	Act    json.RawMessage `json:"act,omitempty"`
	// Receipt is a planting's spend (the bean that left the visitor's ledger), applied once by their save.
	Receipt json.RawMessage `json:"receipt,omitempty"`
}

type yardAct struct {
	Op      string `json:"op"`
	Owner   int64  `json:"owner"`
	Visitor int64  `json:"visitor"`
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	Verb    string `json:"verb"`
	What    string `json:"what,omitempty"`
	// Help is the crew's help a visitor's landed swing or dig had (home_crew.go): the site takes a
	// rock's bonus chunks from the rock with the swing's own and credits them, and a dig's bonus items.
	Help *yardHelp `json:"help,omitempty"`
	// Started is when the visitor's swing at a crew's rock started (Unix ms; home_crew.go): the site
	// pays a swing that started while the rock had chunks, though another has emptied it since.
	Started int64 `json:"started,omitempty"`
}

// yardHelp is home_crew.go land's answer, as the site reads it.
type yardHelp struct {
	Bonus int    `json:"bonus,omitempty"`
	Items int    `json:"items,omitempty"`
	Class string `json:"class,omitempty"`
	Loam  bool   `json:"loam,omitempty"`
}

// yardSite is the site's yard (httpLedger). Calls block; the module makes them off the hub lock.
type yardSite interface {
	homeYard(a yardAct) yardAnswer
}

func (l *httpLedger) homeYard(a yardAct) yardAnswer {
	body, _ := json.Marshal(a)
	for try := 0; try < ledgerTries; try++ {
		if try > 0 {
			l.pause(time.Duration(try) * ledgerPauseStep)
		}
		out, err := l.homeYardOnce(body)
		if err == nil {
			return out
		}
		log.Printf("home yard: %s: %v", ledgerRouteHomeYard, err)
	}
	return yardAnswer{}
}

func (l *httpLedger) homeYardOnce(body []byte) (yardAnswer, error) {
	var nb [8]byte
	rand.Read(nb[:])
	req, err := http.NewRequest(http.MethodPost, l.base+"/wp-json"+ledgerRouteHomeYard, bytes.NewReader(body))
	if err != nil {
		return yardAnswer{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Groddle-Service", signService(l.secret, http.MethodPost, ledgerRouteHomeYard, l.now().Unix(), hex.EncodeToString(nb[:]), body))
	res, err := l.client.Do(req)
	if err != nil {
		return yardAnswer{}, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<16))
	var a yardAnswer
	if (res.StatusCode == http.StatusOK || res.StatusCode == http.StatusConflict) && json.Unmarshal(raw, &a) == nil && (a.Status == "settled" || a.Status == "refused") {
		return a, nil
	}
	return yardAnswer{}, fmt.Errorf("HTTP %d: %.200s", res.StatusCode, raw)
}

type homeYard struct {
	h     *Hub
	site  yardSite // nil: no visitor verbs (no -ledger-url, or -trade-ledger off)
	spawn func(func())
	newID func() string
	rates map[int64]*bucket
}

func newHomeYard(h *Hub) Module {
	m := &homeYard{h: h, spawn: func(fn func()) { go fn() }, rates: map[int64]*bucket{},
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

func (m *homeYard) Register(r *Registry) {
	r.Handle("home_yard", m.act)
	r.OnDisconnect(func(cl *Client) { delete(m.rates, cl.ID()) })
}

func (m *homeYard) refuse(cl *Client, req any, owner int64, why, text string) {
	m.h.SendLocked(cl, map[string]any{"t": "home_yard_done", "req": req, "owner": owner, "status": "refused", "why": why, "text": text})
}

func (m *homeYard) blocked(owner, visitor int64) bool {
	fn, _ := m.h.ProvidedLocked("buddies.ignoring").(func(int64, int64) bool)
	return fn != nil && (fn(owner, visitor) || fn(visitor, owner))
}

// act is one verb by a visitor on the owner's home street.
func (m *homeYard) act(cl *Client, frame json.RawMessage) {
	b := m.rates[cl.ID()]
	if b == nil {
		b = &bucket{}
		m.rates[cl.ID()] = b
	}
	if !b.take(m.h.Now(), yardBurst, yardEvery) {
		m.h.ErrorLocked(cl, "slow_down", "Slow down a little.")
		return
	}
	var msg struct {
		Req   any    `json:"req"`
		Owner int64  `json:"owner"`
		Kind  string `json:"kind"`
		ID    string `json:"id"`
		Verb  string `json:"verb"`
		What  string `json:"what"`
	}
	_ = json.Unmarshal(frame, &msg)
	owner, visitor := msg.Owner, cl.ID()
	req := msg.Req
	if f, ok := req.(float64); !ok || f < 0 || f > 1e9 {
		req = nil
	}
	okID := (msg.Kind == "animal" && yardAnimalRe.MatchString(msg.ID)) || ((msg.Kind == "plot" || msg.Kind == "tree") && yardPlotRe.MatchString(msg.ID)) ||
		(msg.Kind == "rock" && yardRockRe.MatchString(msg.ID) && msg.Verb == "mine") || (msg.Kind == "node" && yardNodeRe.MatchString(msg.ID) && msg.Verb != "mine")
	okWhat := (msg.Verb == "plant") == (msg.What != "") && (msg.What == "" || (msg.Kind == "plot" && yardBeanRe.MatchString(msg.What)))
	if owner <= 0 || owner == visitor || !okID || !yardVerbRe.MatchString(msg.Verb) || !okWhat || yardOwnersPatch(msg.Kind, msg.ID, msg.Verb) {
		m.refuse(cl, req, owner, "bad", yardTextBad)
		return
	}
	// G1018 (M28): the back yard is the house's (homes.go lets only the owner, a key-holder or someone
	// let in or summoned in onto HOUSE_<owner>), and in it anyone inside may use the same verbs.
	// #1258: so are their treehouses (TREE_), apartments (APT_) and model homes (MODEL_), for the animals in each
	// (#1820, W148: and their trees).
	place, away := yardPlaceStreet(msg.ID, owner)
	if cl.Street() != place {
		m.refuse(cl, req, owner, "away", away)
		return
	}
	if m.blocked(owner, visitor) {
		// The back yard is the house's: there it is said as the house's door says it (inc_houses.js:453),
		// and so in the treehouse and the apartment, behind doors of their own.
		text := homeTextBlocked
		if place != homeStreetPrefix+strconv.FormatInt(owner, 10) {
			text = homeBlocking(m.h, visitor, owner)
		}
		m.refuse(cl, req, owner, "blocked", text)
		return
	}
	if m.site == nil {
		m.refuse(cl, req, owner, "off", yardTextOff)
		return
	}
	a := yardAct{Op: "yd-" + m.newID(), Owner: owner, Visitor: visitor, Kind: msg.Kind, ID: msg.ID, Verb: msg.Verb, What: msg.What}
	// G947 (M3): a swing or dig landing at a home crew's rock or Dirt Pile takes the crew's help with it
	// (mining.js 327-342, dirt_pile.js 345-358), and the visitor is off the crew.
	var help map[string]any
	if land, _ := m.h.ProvidedLocked("homecrew.land").(func(int64, string, int64) map[string]any); land != nil &&
		((msg.Kind == "rock" && msg.Verb == "mine") || (msg.Kind == "node" && msg.Verb == "dig")) {
		if started, _ := m.h.ProvidedLocked("homecrew.started").(func(int64, string, int64) int64); started != nil && msg.Kind == "rock" {
			a.Started = started(owner, msg.ID, visitor)
		}
		help = land(owner, msg.ID, visitor)
		if help != nil {
			a.Help = &yardHelp{}
			a.Help.Bonus, _ = help["bonus"].(int)
			a.Help.Items, _ = help["items"].(int)
			a.Help.Class, _ = help["class"].(string)
			a.Help.Loam, _ = help["loam"].(bool)
		}
	}
	site := m.site
	name := cl.Name()
	m.spawn(func() {
		ans := site.homeYard(a)
		m.h.After(0, func() {
			if ans.Status == "" {
				ans = yardAnswer{Status: "refused", Why: "off", Text: yardTextOff}
			}
			var act any
			if len(ans.Act) > 0 && string(ans.Act) != "null" {
				act = ans.Act
			}
			if c := m.h.ClientLocked(visitor); c != nil {
				done := map[string]any{"t": "home_yard_done", "req": req, "owner": owner, "status": ans.Status, "why": ans.Why, "text": ans.Text, "act": act, "added": ans.Added}
				if len(ans.Receipt) > 0 && string(ans.Receipt) != "null" {
					done["receipt"] = ans.Receipt
				}
				if help != nil && ans.Status == "settled" {
					done["help"] = help
				}
				m.h.SendLocked(c, done)
			}
			if ans.Status != "settled" || act == nil {
				return
			}
			log.Printf("home yard: %d %s %s %s on %d's home street (%s, pool +%d)", visitor, a.Verb, a.Kind, a.ID, owner, a.Op, ans.Added)
			out := map[string]any{"t": "home_yard_acted", "owner": owner, "from": map[string]any{"id": visitor, "name": name}, "act": act}
			told := map[int64]bool{visitor: true}
			if o := m.h.ClientLocked(owner); o != nil {
				told[owner] = true
				m.h.SendLocked(o, out)
			}
			id := strconv.FormatInt(owner, 10)
			streets := []string{homeStreetPrefix + id, houseStreetPrefix + id}
			if strings.HasPrefix(a.ID, yardBackPrefix) {
				// G1018: what happens in the back yard is for those inside, not the street.
				streets = streets[1:]
			} else if p, _ := yardPlaceStreet(a.ID, owner); p != streets[0] {
				// #1258: in the treehouse, the apartment or the model home, for those there.
				streets = []string{p}
			}
			for _, street := range streets {
				for _, o := range m.h.StreetLocked(street) {
					if !told[o.ID()] {
						told[o.ID()] = true
						m.h.SendLocked(o, out)
					}
				}
			}
		})
	})
}

// yardOwnersPatch: a Patch in a treehouse's yard, an apartment (W148) or a model home is its owner's to dig,
// tend and plant (#1820); a visitor pets a Seedling in it. Its tree's verbs are kind "tree".
func yardOwnersPatch(kind, id, verb string) bool {
	in, _ := homeThing(id)
	return kind == "plot" && verb != "pet" && in != "" && in != placeHouse && in != placeLot
}

// yardPlaceStreet is the street a visitor stands on for a thing's id, and the line for one who does
// not: the home street, the house (the back yard's "b:"), a treehouse ("t:", "t<n>:"), an apartment
// ("p:", "p<n>:") or a model home ("m<n>:").
func yardPlaceStreet(id string, owner int64) (street, away string) {
	kind, room := homeThing(id)
	switch kind {
	case "":
		return homeStreetPrefix + strconv.FormatInt(owner, 10), yardTextAway
	case placeHouse:
		away = yardTextAwayHouse
	case placeTreehouse:
		away = yardTextAwayTree
	case placeApartment:
		away = yardTextAwayApt
	case placeModel:
		away = yardTextAwayModel
	case placeLot:
		away = yardTextAwayHouse
	default:
		away = yardTextBad
	}
	return homeRoomStreet(kind, owner, room), away
}

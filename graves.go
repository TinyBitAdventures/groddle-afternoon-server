package main

// Graves (register G1022, report #505): the Graveside Marker a croak leaves is the street's, so
// another player walking past can mourn or celebrate it, as in Glitch.
//
// What the source does (tinyspeck/glitch-GameServerJS, CC0):
//
//   - players/player.js croak() 1305-1309: location.createItemStack('graveside_marker', 1, x, y-29)
//     on the street where the player croaked, owned by them (setOwner). An item on the location:
//     everyone there sees it.
//   - items/graveside_marker.js celebrate 37-86 and mourn 88-137: any player there may run either
//     verb once per grave; the first one wins ("Someone else has already recognized the passing of
//     this Glitch.", or "You have already recognized the passing of this Glitch." to the one who
//     did). The recognizer gets 5 favor with the grave's Giant unless it is the generic one
//     (pc.stats_add_favor_points(giant, 5), the activity line names the favor); the grave shows
//     the verb's state to everyone (setAndBroadcastState); the owner gets recognizeDeath(type, pc).
//   - inspect 139-180: "<owner> croaked at this spot, on <game time>. R.I.P." and who mourned or
//     celebrated it.
//   - onCreate 199-202, onFade 211-213, onDisappear: it fades after 45 minutes and is gone 15 minutes
//     later; resurrect() 1338 removes it at once.
//   - player.js recognizeDeath 1430-1477: an online owner is offered a Hell quest or handed a
//     Diabolical Drink Ticket at once; an offline one keeps the record (death_recognized) and it
//     runs at the next login (200-204).
//
// Here the server keeps each dead player's grave and decides who recognized it first; the games
// draw it and run the owner's recognizeDeath (the game's js/hell.js, through
// features/graves-mp-feature.js):
//
//   - The owner's game sends grave_set when it croaks on a street others share, and again after each
//     reconnect while still dead (a restart of this server forgets graves). R3 (2026-12-13, as
//     croak() 1305: the marker goes on whatever location you are on, home exterior included): a
//     shared place counts as a street, any place others can be in with you that this server gates
//     itself (streetgate.go moduleInstance: a home street, every house floor and its back yard, a
//     Tower floor, an apartment, a treehouse, a Party Space, a hall's rooms, a race or arena), under
//     the key players join it by (HOME_<id>, HOUSE_<id>_<floor>, PARTY_<id> ...). Never a home scene
//     key (RH_HOME_*: nobody else's), never Naraka. A new grave is taken only from a player standing
//     there, or in Naraka or on no street yet (a reconnect); from there a shared place only when it
//     is the last one this server let them join, or their own home: a living player elsewhere
//     cannot place one, nor anyone in a place they never stood in. One grave a
//     player; the same croak again keeps the grave and its state. A state the owner's game reports
//     (its solo companion mourned first, js/hell-tickets.js) is kept; it can only close the grave.
//   - grave_act from another player on the grave's street runs mourn or celebrate. The first wins;
//     the owner must still be dead (offline, or online in Naraka or on no street). The recognizer
//     is told the favor the source gives (graveFavor, 0 for the generic Giant) and their game adds
//     it; favor is not the ledger's (credits.go: rook_you favor), nor is the Drink Ticket (a
//     no_trade class, outside the site's economy), so nothing goes to the site: the owner's game
//     grants the ticket only on this server's grave_mourned.
//   - grave_mourned is owed to the owner (owe.go): sent at once, and again on each connect and street
//     join until their page acks it after saving, so a dropped socket or a reload loses nothing (R3).
//   - R3 (2026-12-13): the graves and each player's last shared place are kept in -graves-file
//     (realtime-graves.json beside -secret-file), so a restart (a deploy) keeps a grave that only
//     its place's key could bring back: a visitor's croak in someone's home or a Party Space, whose
//     owner's resend from Naraka is taken only for the last place they joined. Each grave's
//     hour still runs from its croak.
//   - A grave goes when its owner sends grave_clear (resurrected), joins a street outside Naraka
//     (alive again, a clear that never came), or graveLife after it was made.
//
// Client to server:
//
//	{"t":"grave_set","croak":3,"street":"G…","x":120,"y":-80,"giant":"alph","age":1200,"state":"none|mourn|celebrate","by":"Amp"}
//	{"t":"grave_clear"}
//	{"t":"grave_act","owner":7,"verb":"mourn|celebrate"}
//
// Server to client:
//
//	{"t":"graves","street":"G…","graves":[Grave,…]}   after a join on a street with graves
//	{"t":"grave","street":"G…","grave":Grave}          to the street: a grave made or recognized
//	{"t":"grave_gone","street":"G…","owner":7}         to the street: a grave removed
//	{"t":"grave_done","owner":7,"verb":"mourn","ok":true,"name":"Ada","giant":"alph","favor":5}
//	{"t":"grave_done","owner":7,"verb":"mourn","ok":false,"text":"Someone else has already …"}
//	{"t":"grave_mourned","verb":"mourn","by":"Bo","croak":3}   to the owner
//
// Grave: {"owner":7,"name":"Ada","x":120,"y":-80,"giant":"alph","state":"none","by":"","age":1200}
// (age: milliseconds since the croak, so each game fades it on its own clock).

import (
	"encoding/json"
	"flag"
	"log"
	"math"
	"strconv"
	"strings"
	"time"
)

const (
	graveFade    = 45 * time.Minute // graveside_marker.js onCreate 201 (each game fades it from age)
	graveLife    = 60 * time.Minute // onFade then 15 minutes to onDisappear
	graveFavor   = 5                // graveside_marker.js 70, 121: stats_add_favor_points(giant, 5)
	graveNameMax = 80

	graveTextOther = "Someone else has already recognized the passing of this Glitch." // graveside_marker.js 52, 64
	graveTextSelf  = "You have already recognized the passing of this Glitch."         // graveside_marker.js 50
	graveTextGone  = "Whoops, this gravestone ain't hooked up right."                  // graveside_marker.js 81
)

// graveGiants: js/hell.js HELL_SPRITES.graveside.giants (graveside_marker.js instancePropsChoices).
var graveGiants = map[string]bool{
	"alph": true, "cosma": true, "friendly": true, "generic": true, "grendaline": true, "humbaba": true,
	"lem": true, "mab": true, "pot": true, "spriggan": true, "tii": true, "zille": true,
}

type grave struct {
	owner  int64
	name   string
	croak  int64
	street string
	x, y   float64
	giant  string
	made   time.Time
	state  string // none | mourn | celebrate
	by     string
	byID   int64
}

var gravesFileFlag = flag.String("graves-file", "", "file that keeps the graves and each player's last shared place across a restart (default: realtime-graves.json beside -secret-file; off: memory only)")

// gravesFileForTest names the state file under go test ("" there: memory only).
var gravesFileForTest string

// graveSaved is one grave in -graves-file (Made in Unix milliseconds).
type graveSaved struct {
	Owner  int64   `json:"owner"`
	Name   string  `json:"name"`
	Croak  int64   `json:"croak"`
	Street string  `json:"street"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Giant  string  `json:"giant"`
	Made   int64   `json:"made"`
	State  string  `json:"state"`
	By     string  `json:"by"`
	ByID   int64   `json:"byId"`
}

type gravesSaved struct {
	Graves    []graveSaved     `json:"graves"`
	LastPlace map[int64]string `json:"lastPlace"`
}

type graves struct {
	h     *Hub
	path  string
	armed bool // the loaded graves' hour timers (armed at the first connect after a start)
	byOwn map[int64]*grave
	// lastPlace: the shared place (a key with "_") each player last joined, until they join a public
	// street: a grave_set from Naraka names it (a croak whose set waited on a reconnect).
	lastPlace map[int64]string
}

func init() { modules = append(modules, newGraves) }

func newGraves(h *Hub) Module {
	m := &graves{h: h, byOwn: map[int64]*grave{}, lastPlace: map[int64]string{}, armed: true}
	if m.path = statePath(gravesFileForTest, gravesFileFlag, "realtime-graves.json"); m.path != "" {
		var s gravesSaved
		if ok, err := readStateFile("graves", m.path, &s); err != nil {
			log.Printf("graves %s: %v (graves are kept in memory only)", m.path, err)
			m.path = ""
		} else if ok {
			m.load(s)
		}
	}
	return m
}

// load takes the saved graves still within their hour, well formed, and the last places.
func (m *graves) load(s gravesSaved) {
	now := m.h.Now()
	for _, v := range s.Graves {
		made := time.UnixMilli(v.Made)
		if v.Owner <= 0 || v.Croak <= 0 || !graveStreetOK(v.Street) || now.Sub(made) >= graveLife || made.After(now) {
			continue
		}
		giant := strings.ToLower(v.Giant)
		if !graveGiants[giant] {
			giant = "generic"
		}
		g := &grave{owner: v.Owner, name: cleanGraveName(v.Name), croak: v.Croak, street: v.Street, x: v.X, y: v.Y, giant: giant, made: made, state: "none"}
		if v.State == "mourn" || v.State == "celebrate" {
			g.state, g.by, g.byID = v.State, cleanGraveName(v.By), v.ByID
		}
		m.byOwn[g.owner] = g
		m.armed = false
	}
	for id, place := range s.LastPlace {
		if id > 0 && strings.Contains(place, "_") && graveStreetOK(place) {
			m.lastPlace[id] = place
		}
	}
}

// arm starts the loaded graves' hour timers, once, under the hub lock (the first connect).
func (m *graves) arm() {
	if m.armed {
		return
	}
	m.armed = true
	for _, g := range m.byOwn {
		m.expire(g)
	}
}

// expire drops g when its hour from the croak is up.
func (m *graves) expire(g *grave) {
	m.h.After(max(0, graveLife-m.h.Now().Sub(g.made)), func() {
		if m.byOwn[g.owner] == g {
			m.drop(g)
		}
	})
}

func (m *graves) saved() gravesSaved {
	s := gravesSaved{Graves: []graveSaved{}, LastPlace: map[int64]string{}}
	for _, g := range m.byOwn {
		if m.live(g) {
			s.Graves = append(s.Graves, graveSaved{Owner: g.owner, Name: g.name, Croak: g.croak, Street: g.street, X: g.x, Y: g.y, Giant: g.giant, Made: g.made.UnixMilli(), State: g.state, By: g.by, ByID: g.byID})
		}
	}
	for id, place := range m.lastPlace {
		s.LastPlace[id] = place
	}
	return s
}

func (m *graves) saveSoon() {
	if m.path == "" {
		return
	}
	b, _ := json.Marshal(m.saved())
	if err := writeStateSoon(m.path, b); err != nil {
		log.Printf("graves %s: %v", m.path, err)
	}
}

func (m *graves) Register(r *Registry) {
	r.Handle("grave_set", m.set)
	r.Handle("grave_clear", func(cl *Client, _ json.RawMessage) { m.remove(cl.ID()) })
	r.Handle("grave_act", m.act)
	r.OnJoin(m.joined)
	r.OnConnect(func(*Client) { m.arm() })
	r.OnShutdown(func() { m.saveSoon() })
}

// streetKey: a street's id with the hub's G prefix (the source's L ids name the same street).
func streetKey(s string) string {
	if strings.HasPrefix(s, "L") {
		return "G" + s[1:]
	}
	return s
}

// graveStreetOK: a street or shared place others can be in where a grave may stand: a public street,
// or a place this server gates itself (moduleInstance), well formed; no home scene key, no Naraka.
func graveStreetOK(s string) bool {
	if s == "" || len(s) > 64 || inNaraka(s) {
		return false
	}
	return !strings.Contains(s, "_") || (moduleInstance(s) && !homeSceneRe.MatchString(s))
}

// passingThrough: a home scene key (RH_HOME_*), which a page names between leaving a home and arriving
// elsewhere, as a croak at home does on its way to Naraka: for a grave's owner it is neither alive
// again nor a place (found by the two-player check, 2026-12-13: the grave went at once).
func passingThrough(s string) bool { return homeSceneRe.MatchString(s) }

// gravePlaceOwn: a home place (any room or floor) of player id's own.
func gravePlaceOwn(s string, id int64) bool {
	if o, _ := doorOwner(s); o > 0 {
		return o == id
	}
	return towerOwner(s) == id
}

func (m *graves) view(g *grave) map[string]any {
	return map[string]any{
		"owner": g.owner, "name": g.name, "x": g.x, "y": g.y, "giant": g.giant,
		"state": g.state, "by": g.by, "age": m.h.Now().Sub(g.made).Milliseconds(),
	}
}

// toStreet sends msg to everyone on the grave's street, under either id prefix (a place: its one key).
func (m *graves) toStreet(street string, msg any) {
	key := streetKey(street)
	m.h.BroadcastStreetLocked(key, msg, 0)
	if strings.Contains(key, "_") {
		return
	}
	if alt := "L" + key[1:]; alt != key {
		m.h.BroadcastStreetLocked(alt, msg, 0)
	}
}

func (m *graves) live(g *grave) bool {
	return g != nil && m.h.Now().Sub(g.made) < graveLife
}

func (m *graves) set(cl *Client, frame json.RawMessage) {
	var f struct {
		Croak  int64   `json:"croak"`
		Street string  `json:"street"`
		X      float64 `json:"x"`
		Y      float64 `json:"y"`
		Giant  string  `json:"giant"`
		Age    int64   `json:"age"`
		State  string  `json:"state"`
		By     string  `json:"by"`
	}
	if json.Unmarshal(frame, &f) != nil || f.Croak <= 0 || !graveStreetOK(f.Street) ||
		math.IsNaN(f.X) || math.IsInf(f.X, 0) || math.IsNaN(f.Y) || math.IsInf(f.Y, 0) {
		return
	}
	id := cl.ID()
	recognized := f.State == "mourn" || f.State == "celebrate"
	if g := m.byOwn[id]; m.live(g) && g.croak == f.Croak {
		// The same croak again (a reconnect, or the owner's companion mourned first): only closes it.
		if recognized && g.state == "none" {
			g.state = f.State
			g.by = cleanGraveName(f.By)
			m.saveSoon()
			m.toStreet(g.street, map[string]any{"t": "grave", "street": g.street, "grave": m.view(g)})
		}
		return
	}
	here := cl.Street()
	if here != "" && streetKey(here) != streetKey(f.Street) && !inNaraka(here) && !passingThrough(here) {
		return // a living player elsewhere places no grave
	}
	if strings.Contains(f.Street, "_") && streetKey(here) != streetKey(f.Street) && m.lastPlace[id] != f.Street && !gravePlaceOwn(f.Street, id) {
		return // from Naraka: only the shared place they last stood in, or their own home
	}
	age := time.Duration(max(0, f.Age)) * time.Millisecond
	if age >= graveLife {
		return
	}
	if old := m.byOwn[id]; old != nil {
		m.drop(old)
	}
	giant := strings.ToLower(f.Giant)
	if !graveGiants[giant] {
		giant = "generic"
	}
	g := &grave{owner: id, name: cl.Name(), croak: f.Croak, street: f.Street, x: f.X, y: f.Y, giant: giant, made: m.h.Now().Add(-age), state: "none"}
	if recognized {
		g.state = f.State
		g.by = cleanGraveName(f.By)
	}
	m.byOwn[id] = g
	m.expire(g)
	m.saveSoon()
	m.toStreet(g.street, map[string]any{"t": "grave", "street": g.street, "grave": m.view(g)})
}

func cleanGraveName(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > graveNameMax {
		s = string(r[:graveNameMax])
	}
	return s
}

// drop removes a grave and tells its street.
func (m *graves) drop(g *grave) {
	if m.byOwn[g.owner] == g {
		delete(m.byOwn, g.owner)
		m.saveSoon()
	}
	m.toStreet(g.street, map[string]any{"t": "grave_gone", "street": g.street, "owner": g.owner})
}

func (m *graves) remove(owner int64) {
	if g := m.byOwn[owner]; g != nil {
		m.drop(g)
	}
}

// joined sends the street's graves (none: nothing); an owner who walks onto a street outside Naraka is alive again.
func (m *graves) joined(cl *Client) {
	street := cl.Street()
	switch {
	case street == "" || inNaraka(street) || passingThrough(street):
	case strings.Contains(street, "_"):
		m.lastPlace[cl.ID()] = street
	default:
		delete(m.lastPlace, cl.ID())
	}
	if g := m.byOwn[cl.ID()]; g != nil && street != "" && !inNaraka(street) && !passingThrough(street) {
		m.drop(g)
	}
	key := streetKey(street)
	list := []map[string]any{}
	for _, g := range m.byOwn {
		if streetKey(g.street) == key && m.live(g) {
			list = append(list, m.view(g))
		}
	}
	if len(list) > 0 {
		m.h.SendLocked(cl, map[string]any{"t": "graves", "street": street, "graves": list})
	}
}

// stillDead: the owner is offline, or online in Naraka, on no street (a private place) or passing through a home scene.
func (m *graves) stillDead(owner int64) bool {
	o := m.h.ClientLocked(owner)
	if o == nil || !o.Online() {
		return true
	}
	s := o.Street()
	return s == "" || inNaraka(s) || passingThrough(s)
}

func (m *graves) act(cl *Client, frame json.RawMessage) {
	var f struct {
		Owner int64  `json:"owner"`
		Verb  string `json:"verb"`
	}
	if json.Unmarshal(frame, &f) != nil || (f.Verb != "mourn" && f.Verb != "celebrate") {
		return
	}
	refuse := func(text string) {
		m.h.SendLocked(cl, map[string]any{"t": "grave_done", "owner": f.Owner, "verb": f.Verb, "ok": false, "text": text})
	}
	g := m.byOwn[f.Owner]
	if g == nil || !m.live(g) || f.Owner == cl.ID() || streetKey(cl.Street()) != streetKey(g.street) {
		refuse(graveTextGone)
		return
	}
	if g.state != "none" {
		if g.byID == cl.ID() {
			refuse(graveTextSelf)
		} else {
			refuse(graveTextOther)
		}
		return
	}
	if !m.stillDead(g.owner) {
		// Alive again and the clear never came: the grave is gone (resurrect 1338).
		m.drop(g)
		refuse(graveTextGone)
		return
	}
	g.state, g.by, g.byID = f.Verb, cl.Name(), cl.ID()
	m.saveSoon()
	favor := graveFavor
	if g.giant == "generic" {
		favor = 0
	}
	m.h.SendLocked(cl, map[string]any{"t": "grave_done", "owner": g.owner, "verb": f.Verb, "ok": true, "name": g.name, "giant": g.giant, "favor": favor})
	m.toStreet(g.street, map[string]any{"t": "grave", "street": g.street, "grave": m.view(g)})
	// One recognition a death: the grave takes one mourn or celebrate (state above), so owner and croak name it.
	m.h.OweLocked(g.owner, "grave_mourned", strconv.FormatInt(g.owner, 10)+"-"+strconv.FormatInt(g.croak, 10), map[string]any{"verb": f.Verb, "by": cl.Name(), "croak": g.croak})
}

package main

// The street gate (lane tphard, Austin 2026-12-09: "Players shouldn't be able to use the teleport
// command to teleport where the game wouldn't normally let them. The one exception being
// administrators."). A join names any street the game sends; a modified game could name one a
// normal game never offers and stand there with others. This gate (GateJoin) takes a join only to:
//
//   - a street of the game's street index (data/streets.json, written by the game repo's
//     tools/build-realtime-streets.mjs), less the ones the game never shares: an instance's
//     template ("template": Glitch's one-player instances, js/private-streets.js, and the location
//     events held as instances), the Testers' Lab's Weird Door rooms ("lab": tester_lab.go) and its
//     arcade cottages ("lab_home": in only for a tester), a quest room's street ("quest": the server has no part in a quest
//     run, and the game holds the room as its own instance) and a Level Builder zone's ("held":
//     solo only);
//   - a Party Space template (party_spaces.go partyTemplates) only for a player whose party has that
//     space running ("party");
//   - a home scene key the game moves through between homes (RH_HOME_INT, RH_HOME_EXT, RH_HOME_TREE ...);
//   - an instance a module names and gates itself: a home (homes.go HOME_, HOUSE_, TOWER_, APT_,
//     TREE_, MODEL_: home_kinds.go), a Party Space or the birthday room (PARTY_), a race (RACE_), a Game of Crowns
//     (CROWNS_), Math Mayhem (MAYHEM_), a train (TRAIN_), a hall's club room (HALLCLUB_), its Library (HALLLIB_),
//     the Testers' Lab (LAB_TESTERS) and a Bureaucratic Hall's scene (data/halls.json).
//
// Anything else is "unknown". A street still being built (a street project's) is never refused: a
// player who stood on one before it closed may still be there, and the server can't tell (the
// game's travel gate keeps the rest out, js/open-roads.js). Homes, halls, races and parties keep
// their own gates, which run as well.
//
// Never refused: a site administrator (Claims.Adm, the ticket's word, as birthday.go reads it), and
// the street an administrator's teleport sent a player to (teleport.go Hub.Teleport, the site's
// signed call), for that one join.
//
// A refused join is every gate's refusal (modules.go GateJoin): the player stays where the server
// had them and hears {"t":"error","code":"street_unavailable","message":"Your teleportation target is
// unavailable."} (players/inc_teleportation.js 228, Glitch's word for a place you can't go), and the
// game takes them back to the street they came from (js/features/realtime-feature.js). Every other
// arrival the server sends (summon_go, follow_go, greeter_go) names a street someone already joined,
// so it went through here. Refusals are logged at most once a minute per player, with the count.

import (
	_ "embed"
	"encoding/json"
	"log"
	"regexp"
	"strings"
	"testing"
	"time"
)

//go:embed data/streets.json
var streetsJSON []byte

const (
	streetGateCode = "street_unavailable"
	streetGateText = "Your teleportation target is unavailable." // inc_teleportation.js:228
	streetGateLog  = time.Minute                                 // ours: one log line a minute per player
)

type streetTable struct {
	Streets []string          `json:"streets"`
	Refused map[string]string `json:"refused"`
	Places  map[string]string `json:"places"` // crowd_quests.go: "Hechey Track in Groddle Forest"
	Hubs    map[string]string `json:"hubs"`   // crowd_quests.go: the region's id, for a link to the street
}

// streetIndex is every street of the game's index; streetRefused the ones it never shares, and why;
// streetPlaces the shared ones' names with their region, for words said to players, streetHubs their regions' ids.
var streetIndex, streetRefused, streetPlaces, streetHubs = func() (map[string]bool, map[string]string, map[string]string, map[string]string) {
	var t streetTable
	if err := json.Unmarshal(streetsJSON, &t); err != nil || len(t.Streets) == 0 {
		panic("realtime: data/streets.json: not a street table")
	}
	idx := make(map[string]bool, len(t.Streets))
	for _, s := range t.Streets {
		idx[s] = true
	}
	return withWaitingStreets(idx, waitingHomes), withWaitingLabHomes(t.Refused, waitingHomes), t.Places, t.Hubs
}()

// instanceIDRe is a module's instance id after its prefix (PARTY_, RACE_, CROWNS_, MAYHEM_, TRAIN_).
var instanceIDRe = regexp.MustCompile(`^[0-9A-Z]{1,24}$`)

var (
	hallClubIDRe = regexp.MustCompile(`^[0-9]{1,12}$`)
	// homeSceneRe is the game's own home scene keys (js/features/homes-feature.js and home-tower-feature.js:
	// RH_HOME_INT, RH_HOME_EXT, RH_HOME_APT, RH_HOME_TREE, RH_HOME_MODEL_<n>, RH_HOME_TOWER, RH_HOME_TOWER_<n>, RH_HOME_FLOOR_<n>),
	// which a player passes through between homes. They hold no one else's home, so they were never gated.
	homeSceneRe         = regexp.MustCompile(`^RH_HOME_[0-9A-Z_]{1,24}$`)
	gatedInstancePrefix = []string{eventStreetPrefix, partySpaceStreet, "RACE_", "CROWNS_", "MAYHEM_", "TRAIN_"}
)

// streetGateForTest switches the gate on in tests (most tests stand players on made-up streets).
var streetGateForTest bool

func init() { modules = append(modules, newStreetGate) }

type streetGate struct {
	h       *Hub
	on      bool
	logOnly bool
	logged  map[int64]*streetGateNote
}

// streetGateNote is a player's refusals since their last log line.
type streetGateNote struct {
	at time.Time
	n  int
}

func newStreetGate(h *Hub) Module {
	return &streetGate{h: h, on: !testing.Testing() || streetGateForTest, logOnly: gateIsLogOnly("street"), logged: map[int64]*streetGateNote{}}
}

func (g *streetGate) Register(r *Registry) {
	r.GateJoin(g.gate)
	r.OnDisconnect(func(cl *Client) {
		cl.tpTo = ""
		delete(g.logged, cl.ID())
	})
}

func (g *streetGate) gate(cl *Client, street string) (bool, string, string) {
	if !g.on || cl.adm {
		return true, "", ""
	}
	if cl.tpTo != "" && gStreet(cl.tpTo) == gStreet(street) {
		cl.tpTo = "" // the administrator's teleport: this one arrival
		return true, "", ""
	}
	why := g.refusal(cl, street)
	if why == "" {
		return true, "", ""
	}
	g.note(cl, street, why)
	if g.logOnly {
		return true, "", ""
	}
	return false, streetGateCode, streetGateText
}

// refusal is why cl may not join street ("" when they may): unknown, template, quest, held, lab, lab_home or party.
func (g *streetGate) refusal(cl *Client, street string) string {
	if moduleInstance(street) {
		return ""
	}
	key := gStreet(street)
	if !streetIndex[key] {
		return "unknown"
	}
	if why := streetRefused[key]; why != "" {
		if labWeirdDoorStreets[key] && (cl.labTier >= 4 || cl.adm) {
			return ""
		}
		if why == labHomeClass && testerLabMay(cl) {
			return ""
		}
		return why
	}
	for _, tpl := range partyTemplates {
		if tpl.street != key {
			continue
		}
		if running, ok := g.h.ProvidedLocked("party.templateRunning").(func(id int64, street string) bool); ok && running(cl.ID(), key) {
			return ""
		}
		return "party"
	}
	return ""
}

// moduleInstance is a street a module names and gates itself (the header's list), well formed.
func moduleInstance(street string) bool {
	if homeSceneRe.MatchString(street) {
		return true
	}
	if o, _ := doorOwner(street); o > 0 {
		return true
	}
	if towerOwner(street) > 0 {
		return true
	}
	for _, p := range gatedInstancePrefix {
		if id, ok := strings.CutPrefix(street, p); ok {
			return instanceIDRe.MatchString(id)
		}
	}
	if id, ok := strings.CutPrefix(street, hallClubPrefix); ok {
		return hallClubIDRe.MatchString(id)
	}
	if id, ok := strings.CutPrefix(street, hallLibPrefix); ok { // group_hall_library.go
		return hallClubIDRe.MatchString(id)
	}
	if street == testerLabStreet { // tester_lab.go
		return true
	}
	return hallScenes[street]
}

// hallScenes are the Bureaucratic Halls' scene streets (data/halls.json, halls.go: HALL_ and the hall's L id).
var hallScenes = func() map[string]bool {
	var d hallsData
	_ = json.Unmarshal(hallsJSON, &d)
	out := map[string]bool{}
	for _, hl := range d.Halls {
		out[hl.Street] = true
	}
	return out
}()

// note logs a refusal, at most once a streetGateLog per player (with how many since the last line).
func (g *streetGate) note(cl *Client, street, why string) {
	n := g.logged[cl.ID()]
	if n == nil {
		n = &streetGateNote{}
		g.logged[cl.ID()] = n
	}
	n.n++
	now := g.h.Now()
	if !n.at.IsZero() && now.Sub(n.at) < streetGateLog {
		return
	}
	if !testing.Testing() {
		if g.logOnly {
			log.Printf("street gate (log-only): would refuse %d onto %s (%s); %d since the last line", cl.ID(), street, why, n.n)
		} else {
			log.Printf("street gate: refused %d onto %s (%s); %d refused since the last line", cl.ID(), street, why, n.n)
		}
	}
	n.at, n.n = now, 0
}

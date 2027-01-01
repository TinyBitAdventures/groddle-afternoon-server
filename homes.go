package main

// Visiting real players' homes (register G328): a player's home street and
// house are places others can stand in together, as in the original. The
// rules are GameServerJS locations/inc_pols.js pols_canEnter 278-532 (a home
// street is public unless its owner blocks you, 448-455; the house lets in
// a key-holder, 461-476, or anyone the owner, online, has let in, 478-532),
// players/inc_houses.js (knocking: houses_familiar_knock 446-495,
// houses_auth_request 119-152, houses_auth_req 154-165, house_set_auth
// 77-96; houses_logout 6-58 sends everyone without a key out of the house
// of an owner who goes offline), players/inc_acl_keys.js (acl_keys_grant_receive
// 44-65 tells the new key-holder; acl_keys_remove 67-81 walks a holder whose
// key is taken back out of the house, pols_kickPlayer). The copy players
// read is theirs.
//
// What a home looks like is the site's: groddle/v1/homes/<id>
// (groddle-afternoon-site src/Neighbours.php) reads the owner's save, checks
// houses_visit (blocked, tutorial, no house) and signs a pass the game hands
// over here. Nobody but the owner joins HOME_<owner> (the home street) or
// HOUSE_<owner> (the house) without one (GateJoin), so the server never
// takes a client's word for whose home it may stand in. Every floor of the
// house is the house (R5, G1313; houseFloorOwner): HOUSE_<owner>_<floor> opens
// to whoever the ground floor opens to. So is the owner's apartment (the game's
// js/apartment.js, Austin 2026-11-30): APT_<owner> (homeRoomOf) opens as the house's
// door does, to a holder of its key or one let in after a knock at its door, as Glitch's
// apartment door did (inc_houses.js 434-489, inc_pols.js pols_canEnter 461-532); a knock
// reaches an owner standing in it, and the owner going offline or taking its key back walks
// visitors out of it too. Keys are per place (Austin 2026-11-30, apartment keys: Glitch kept
// a location's own keys, locations/inc_acl_keys.js acl_keys_player_has_key): a house key
// opens the house, an apartment key the apartment, never the other (the pass's "key" and
// "aptKey", a key proof's "at"). Giving the apartment up takes its keys back and walks
// everyone out of it (homes.apartmentGone, from quarter.go; inc_pols.js 161, 178-191).
// Nothing else here counts it as the house (no shared drops, machines or summons there).
//
// The owner's treehouse (ours, Austin 2026-12-06: a lot on a Doon Way Treehouses block) is TREE_<owner>
// (homeRoomOf) and reuses the house's door, keys and permissions: the owner, a holder of the house's
// key, or one let in after a knock at the treehouse's door ("treehouse") goes in. The knock is on its
// door when the knocker stands on a treehouse block where the owner holds a lot (quarter.heldOn gives
// the block's kind) or inside it, and reaches an owner standing in it. The owner going offline walks
// keyless visitors out of it; giving it up (homes.treehouseGone, from quarter.go) walks everyone out ("gone").
// Since I772 (below) its keys are its own.
//
// Every home its own room (R99, #1746, #1747; Austin 2026-12-23): a player may hold several apartments and
// several treehouses, each holding with a room number of its kind (the site's, sent with each quarter row;
// quarter.go). Room 0 is the one there always was: APT_<owner>, TREE_<owner>, the places "apartment" and
// "treehouse". Room n (1 to 99) is APT_<owner>_<n>, TREE_<owner>_<n>, the places "apartment:<n>" and
// "treehouse:<n>" (placeParse). A door setting, a let-in and (I772) a key are one room's. Giving one up
// walks out that room only (apartmentGone, treehouseGone), and a room its owner does not hold opens to no visitor, in the words
// a locked door says (gate). No number anywhere is room 0, as an older game or site means it.
//
// A key to one home (I772, ours, Austin 2026-12-24): the pass's "keys" names each place its visitor has a key
// to, and a key opens those and nothing else (keyFor). A key proof with "one":1 is about the one place its
// "at" names; keys to a home end when it is given up (homeGone), noted so a pass from before then does not
// open the next home with that room number. A pass without "keys" and a proof without "one" are from a site
// before it, whose keys were the kind's: the house's opens the house and every treehouse, the apartment's
// every apartment (keyPlace). A holder with an older game is told of a key by its kind ("at"), "place" names
// the home.
//
// A model home of the owner's (ours, Austin 2026-12-26, own-a-model-home) is MODEL_<owner>_<n>, the place
// "model:<n>", n from 1: a bare MODEL_<owner> or "model" is no home. It has the door, knocks, let-ins, keys and
// door setting every home has, all its own; no key from before each home had its own opens one (keyPlace), and
// giving it up (homes.modelGone, from quarter.go) ends its keys and walks everyone out. The kinds and their
// names are home_kinds.go's table, and an unknown one is no home here, never the house.
//
// Client to server:
//
//	{"t":"home_pass","token":"…"}            the site's pass for one home (again after each fetch, and on a new socket)
//	{"t":"home_knock","owner":7,"lot"?:220}  knock on the door (houses_familiar_knock 'knock'): the door is where the
//	                                         knocker stands, the owner's home street (the house), the hall of their
//	                                         apartment or the treehouse block of their treehouse (quarter.go
//	                                         quarter.heldOn); anywhere else is refused ("door"). lot: which of the
//	                                         owner's doors on that floor or block, taken only when they hold it there
//	                                         (none: an older game, the lowest they hold there)
//	{"t":"home_answer","id":9,"allow":true}  the owner's answer (houses_auth_req)
//	{"t":"home_key_tell","token":"…"}        the site's proof of a key given or taken back (its "at": a place)
//	{"t":"home_access_tell","token":"…"}     the site's proof of one place's new door setting (open, knock, locked; ours)
//
// Server to client:
//
//	{"t":"home_pass_ok","owner":7,"key":true,"aptKey":false,"inside":"…","insideApt":"…","insideTree":"…","insideRooms":{"apartment:1":"…"},"keys":["apartment:1"]}   (keys: the places they have a key to, from
//	                                         a pass that says; key: the house's; aptKey: one to every apartment; inside*: while let into that place, the proof below, fresh;
//	                                         insideRooms: the rooms past room 0, only when let into one)
//	                                         ("at" here and below is a place: house, apartment, treehouse, apartment:<n>, treehouse:<n> or model:<n>)
//	{"t":"home_knocked","id":9,"name":"Bo","at":"house|apartment|treehouse","text":"Bo is knocking on your door and would like to enter your house..."}   to the owner, for knockWait (the treehouse's: "…enter your treehouse...")
//	{"t":"home_knock_sent","owner":7,"text":"Ok! We'll let you know if they answer the door"}
//	{"t":"home_open","owner":7,"why":"key|let_in|owner|open","at":"house|apartment|treehouse","inside":"…"}   the door is open to you: go in
//	{"t":"home_let_in","owner":{"id":7,"name":"Ada"},"at":"house|apartment|treehouse","text":"Ada has let you into their house.","inside":"…"}   (the treehouse's: "…into their treehouse.")
//	{"t":"home_inside","owner":7,"inside":"…"}                      summoned into the house (G668): the proof for this arrival
//	{"t":"home_answered","owner":7,"allow":false}                   no answer, or no (the source says nothing)
//	{"t":"home_access_ok","at":"house","access":"open"}            to the owner: the door setting is in force here
//	{"t":"home_refused","owner":7,"why":"offline|away|asked|blocked|private|knocks|door|locked","text":"…"}   knocks: homeKnocksMax knocks reached this owner, resting homeKnockRest
//	{"t":"home_entered","id":9,"name":"Bo","text":"Bo just entered your house."}   to the owner, a key-holder came in (the treehouse's: "…your treehouse.")
//	{"t":"home_key","from":{"id":7,"name":"Ada"},"at":"house|apartment|model","place":"apartment:1","on":true,"text":"Ada sent you a key to their house! (Keys can be found at your Magic Rock.)"}
//	{"t":"home_out","owner":7,"at":"house|apartment|treehouse","why":"revoked|owner_left|gone|locked"}   you are out of that place (gone: the apartment or treehouse was given up)
//	{"t":"error","code":"home_private|home_blocked|home_locked|homes","message":"…"}
//
// A pass is base64url(JSON) "." base64url(HMAC-SHA256(secret, the first
// part)), JSON {"k":"home","sub":visitor,"o":owner,"n":"owner's name",
// "key":0|1,"aptKey":0|1,"keys":["house","apartment:1"],"iat","exp"}; a key proof {"k":"house_key","sub":owner,
// "to":holder,"on":0|1,"at":place,"one":0|1,"iat","exp","n"} is good once (n); one without
// "at" (a site from before apartment keys) is the house's. Neither has a
// jti, so neither opens a socket as a realtime ticket does.
//
// G1018 (Austin 2026-11-25: "Only key holders should be able to see
// inside/backyard. Well and also visitors who knock and are let in."): the
// site sends the house and the back yard only to the owner, a key-holder, or
// someone this server has let in. Being let in lives here (house_auth), so the
// one let in (or summoned in) is handed a proof signed with the same secret,
// {"k":"house_in","sub":visitor,"o":owner,"at":"house|apartment|treehouse","iat","exp"} (homeInLife), which
// the game hands the site when it reads the home (groddle/v1/homes/<id>?in=).
// The site signs no "house_in" and this server signs nothing else, so neither
// side's tokens pass for the other's. A fresh one comes with each pass taken
// while the visitor is still let in, so it lasts as long as being let in does
// (to within homeInLife).
//
// Ours: a pass is good for homePassLife at most whatever it says; a knock
// nobody answers in knockWait is told to the knocker (the source said
// nothing, and the knocker could not knock again until the owner logged
// out); being let in lasts while the owner is online (house_auth lives
// until houses_logout).

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"flag"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	homeStreetPrefix  = "HOME_"
	houseStreetPrefix = "HOUSE_"
	towerStreetPrefix = "TOWER_"
	towerFloorsMax    = 9                // config_base.js towers MAX_FLOORS (the floor under construction is index 8 at most)
	houseFloorsMax    = 3                // config_base.js home_limits MAX_FLOORS ("R2: 2, R3: 3"): upper floors 1 and 2
	homeKnockWait     = 20 * time.Second // inc_houses.js:146 the knock prompt's timeout 20
	homePassLife      = time.Hour        // ours: the longest a pass is honoured, whatever it says
	homeSummonLife    = 2 * time.Minute  // ours: how long a summons into the owner's house waits for its arrival
	homeTellLife      = 2 * time.Minute  // the longest a key proof is honoured
	homeInLife        = 10 * time.Minute // G1018: how long the site honours a let-in proof (renewed with each pass)
	homePassBurst     = 12
	homePassEvery     = 2 * time.Second
	homeKnockBurst    = 4
	homeKnockEvery    = 5 * time.Second
	homeKnocksMax     = 2         // ours (Austin 2026-12-08): knocks one visitor's reach one owner...
	homeKnockRest     = time.Hour // ...before the visitor waits this long from the last of them
	homeTellBurst     = 10
	homeTellEvery     = 3 * time.Second

	homeTextKnocking     = " is knocking on your door and would like to enter your house..."         // inc_houses.js:142
	homeTextSent         = "Ok! We'll let you know if they answer the door"                          // inc_houses.js:488
	homeTextLetIn        = " has let you into their house."                                          // inc_houses.js:89
	homeTextEntered      = " just entered your house."                                               // inc_pols.js:466
	homeTextKey          = " sent you a key to their house! (Keys can be found at your Magic Rock.)" // inc_acl_keys.js:57
	homeTextPrivate      = "Visit their home street from the game first."                            // ours: the source never let anyone try
	homeTextBlocked      = "You are blocked by that player."                                         // inc_houses.js:941 (a home street; a house or apartment says homeBlocking)
	homeTextBlocking     = " is blocking you."                                                       // inc_houses.js:453 "<Name> is blocking you."
	homeTextLocked       = "That house is locked."                                                   // ours
	homeTextNoDoor       = "Knock at their door."                                                    // ours: a knock not standing at the owner's door
	homeTextKnockedTwice = "You've knocked twice. Try again later."                                  // ours (Austin 2026-12-08): homeKnocksMax reached
)

// homesSecretForTest is the secret in tests (the flag is not parsed there).
var homesSecretForTest []byte

func init() { modules = append(modules, newHomes) }

// homePass is one visitor's pass to one home.
type homePass struct {
	name   string            // the owner's name, as the site signed it
	keys   map[string]bool   // I772: the places the visitor has a key to; nil from a site that names none:
	key    bool              //   then, a key to the house (every floor) and every treehouse
	aptKey bool              //   then, a key to every apartment
	acc    map[string]string // the owner's door settings when the site signed it (none: every place knock)
	iat    int64             // when the site signed it (a door setting told since then wins: accessOf)
	exp    time.Time
}

// keyFor: the pass holds a key to place, that very home; by a pass that names none, its kind's (keyPlace).
func (p *homePass) keyFor(place string) bool {
	if p == nil {
		return false
	}
	if p.keys != nil {
		return p.keys[place]
	}
	switch keyPlace(place) {
	case placeApartment:
		return p.aptKey
	case placeHouse:
		return p.key
	}
	return false
}

type homes struct {
	h      *Hub
	secret []byte
	passes map[int64]map[int64]*homePass       // visitor -> owner -> pass
	authed map[int64]map[int64]map[string]bool // owner -> visitor -> places let into (house_auth: a place name, placeParse), while the owner is online
	asked  map[int64]map[int64]func() bool     // owner -> visitors knocking now (house_auth_req) -> stop the wait
	askAt  map[[2]int64]string                 // {owner, visitor} -> the door knocked on, read from where the knocker stood
	knocks map[[2]int64]*knockCount            // {owner, visitor} -> knocks that reached the owner lately (homeKnocksMax)
	called map[int64]map[int64]map[string]time.Time // visitor -> owner -> place -> until: summoned/followed into owner's place, one arrival (G668)
	left   map[int64]string                    // a player's last street, while it was a floor of a house (joined: a walk between floors)
	spent  *proofJournal                       // proofs used until they expire (proofs.go: kept across a restart)
	told   map[int64]map[string]accessNote     // owner -> place -> the last door setting told here (accessOf)
	rates  map[string]*bucket
}

func newHomes(h *Hub) Module {
	secret := homesSecretForTest
	if !testing.Testing() {
		path := ""
		if f := flag.Lookup("secret-file"); f != nil {
			path = expandHome(f.Value.String())
		}
		// No secret leaves visiting off: every pass is refused, and only owners stand in their homes.
		secret, _ = readSecret(path)
	}
	return &homes{h: h, secret: secret, passes: map[int64]map[int64]*homePass{}, authed: map[int64]map[int64]map[string]bool{},
		asked: map[int64]map[int64]func() bool{}, askAt: map[[2]int64]string{}, knocks: map[[2]int64]*knockCount{}, called: map[int64]map[int64]map[string]time.Time{}, left: map[int64]string{}, spent: sharedProofs(), told: map[int64]map[string]accessNote{}, rates: map[string]*bucket{}}
}

func (m *homes) Register(r *Registry) {
	r.Handle("home_pass", m.passMsg)
	r.Handle("home_knock", m.knock)
	r.Handle("home_answer", m.answer)
	r.Handle("home_key_tell", m.keyTell)
	r.Handle("home_access_tell", m.accessTell)
	r.GateJoin(m.gate)
	// G668, summon.go: the owner summoned visitor into their house (or apartment/treehouse/model/lot); the next join lets them in.
	r.Provide("homes.summoned", func(visitor, owner int64) {
		m.grantCall(visitor, owner, placeHouse)
	})
	r.Provide("homes.summonedPlace", func(visitor, owner int64, place string) {
		if place == "" {
			place = placeHouse
		}
		m.grantCall(visitor, owner, place)
	})
	// summon.go: check whether `from` may summon `to` into an apartment, treehouse, model home, or extra Quarter lot.
	r.Provide("homes.canSummonRoom", func(from, to *Client, street string) (string, string) {
		owner, kind, room := homeRoomOf(street)
		if owner <= 0 {
			return "here", summonTextHere
		}
		place := placeName(kind, room)
		if m.roomGone(owner, place) {
			return "here", summonTextHere
		}
		if owner == from.ID() || owner == to.ID() {
			return "", ""
		}
		if m.blocked(owner, to.ID()) {
			return "them", summonTextThem
		}
		if m.accessOf(owner, place, m.pass(from.ID(), owner)) == accessOpen {
			return "", ""
		}
		return "here", summonTextHere
	})
	// follow.go: check whether `follower` may follow `leader` into a home street, Tower, house, apartment, treehouse, model home, or Quarter lot.
	r.Provide("homes.canFollow", func(leader, follower *Client, street string) bool {
		if leader == nil || follower == nil {
			return false
		}
		if owner := towerOwner(street); owner > 0 {
			return follower.ID() == owner || !m.blocked(owner, follower.ID())
		}
		owner, house := doorOwner(street)
		if owner <= 0 {
			return false
		}
		if !house {
			// Public home street unless owner blocks the follower.
			return follower.ID() == owner || !m.blocked(owner, follower.ID())
		}
		place := placeOf(street)
		if place == "" || m.roomGone(owner, place) {
			return false
		}
		if follower.ID() == owner {
			return true
		}
		if m.blocked(owner, follower.ID()) {
			return false
		}
		// OG Glitch main.js:1290: owner walking into their own place brings followers in for that arrival.
		if leader.ID() == owner {
			m.grantCall(follower.ID(), owner, place)
			return true
		}
		p := m.pass(follower.ID(), owner)
		return p.keyFor(place) || m.accessOf(owner, place, p) == accessOpen || m.letIn(owner, follower.ID(), place)
	})
	// summon.go door: whose house the summoner stands in, by the site's word (their pass) or the owner's socket.
	r.Provide("homes.ownerName", func(visitor, owner int64) string {
		if cl := m.h.ClientLocked(owner); cl != nil {
			return cl.Name()
		}
		if p := m.pass(visitor, owner); p != nil {
			return p.name
		}
		return ""
	})
	// quarter.go: owner gave an apartment, a treehouse or a model home up. Its keys go and everyone in it walks out
	// (inc_pols.js pols_sellHouse: acl_keys_remove_all_keys 161, everyone inside to the door 178-191).
	r.Provide("homes.apartmentGone", m.apartmentGone)
	r.Provide("homes.treehouseGone", m.treehouseGone)
	r.Provide("homes.modelGone", m.modelGone)
	r.Provide("homes.lotGone", m.lotGone)
	// The name a blocked visitor hears (homeBlocking), for the modules that refuse in the house.
	r.Provide("homes.blocking", func(visitor, owner int64) string { return m.blocking(owner, m.pass(visitor, owner)) })
	// buddies.go / admin.go: owner blocked visitor — clear their access and evict them immediately.
	r.Provide("homes.blocked", m.evictBlocked)
	// admin.go: offline PlaceAccess change pushed from site via RealtimeCall("home_access").
	r.Provide("homes.access", m.applyAccess)
	r.OnJoin(m.joined)
	r.OnLeave(m.leftStreet)
	r.OnDisconnect(m.disconnected)
}

// towerOwner reads the owner's id from a TOWER_<id>_<floor> street (a floor of the Tower on their
// home street, 0..towerFloorsMax), or 0. MPVISIT: the source's Tower is a home location created
// is_public (locations/tower.js:2-22), so pols_canEnter lets anyone in but those the owner blocks
// (locations/inc_pols.js:452-458), as on the home street; its elevator signposts lead to every
// floor with no further check (tower.js:584-620). The remake's floors are rooms of their own, so
// each floor is a street of its own; the same pass that opens the home street opens them.
func towerOwner(street string) int64 {
	rest, ok := strings.CutPrefix(street, towerStreetPrefix)
	if !ok {
		return 0
	}
	id, floor, ok := strings.Cut(rest, "_")
	if !ok {
		return 0
	}
	n, err := strconv.ParseInt(id, 10, 64)
	f, ferr := strconv.Atoi(floor)
	if err != nil || ferr != nil || n <= 0 || strconv.FormatInt(n, 10) != id || f < 0 || f > towerFloorsMax || strconv.Itoa(f) != floor {
		return 0
	}
	return n
}

// houseFloorOwner reads the owner's id and floor from a house street: HOUSE_<id> is the ground floor
// (0), HOUSE_<id>_<floor> an upper floor (1 is the second floor, up to houseFloorsMax-1); 0, 0 for any
// other street. The remake's floors are rooms of their own (G153), so each upper floor is a street of
// its own, which lets acts there (home_machines.go "house:<floor>") be the server's word for where the
// player stands (G1249, #669).
//
// R5, the house is every floor of it (G1313, Austin 2026-11-25: "as Glitch: key holders and let-in
// visitors go upstairs; upper floors shared like the ground floor"). Glitch's house was one location,
// every floor of it (locations/inc_homes.js homes_add_floor_at 189-219 stacks the floors in it and
// joins them with Doors, items/furniture_door.js, which no verb guards), so whoever pols_canEnter
// let into the house stood on every floor. homeOwner therefore answers "the house" for every floor,
// and everything keyed on the house (who may enter, walk-outs, drops, machines, summons) holds on
// each floor alike. houseStreets lists them.
func houseFloorOwner(street string) (int64, int) {
	rest, ok := strings.CutPrefix(street, houseStreetPrefix)
	if !ok {
		return 0, 0
	}
	id, floor, upper := strings.Cut(rest, "_")
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil || n <= 0 || strconv.FormatInt(n, 10) != id {
		return 0, 0
	}
	if !upper {
		return n, 0
	}
	f, ferr := strconv.Atoi(floor)
	if ferr != nil || f < 1 || f >= houseFloorsMax || strconv.Itoa(f) != floor {
		return 0, 0
	}
	return n, f
}

// houseStreet is the street of floor `floor` of owner's house: HOUSE_<owner> (0), HOUSE_<owner>_<floor>.
func houseStreet(owner int64, floor int) string {
	if floor <= 0 {
		return houseStreetPrefix + strconv.FormatInt(owner, 10)
	}
	return houseStreetPrefix + strconv.FormatInt(owner, 10) + "_" + strconv.Itoa(floor)
}

// houseStreets is every floor of owner's house (R5): the ground floor first.
func houseStreets(owner int64) []string {
	out := make([]string, 0, houseFloorsMax)
	for f := 0; f < houseFloorsMax; f++ {
		out = append(out, houseStreet(owner, f))
	}
	return out
}

// homeOwner reads the owner's id from a HOME_<id> street (the home street) or any floor of their
// house (HOUSE_<id>, HOUSE_<id>_<floor>: R5, houseFloorOwner); 0 for any other street.
func homeOwner(street string) (owner int64, house bool) {
	if o, _ := houseFloorOwner(street); o > 0 {
		return o, true
	}
	rest, ok := strings.CutPrefix(street, homeStreetPrefix)
	if !ok {
		return 0, false
	}
	id, err := strconv.ParseInt(rest, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != rest {
		return 0, false
	}
	return id, false
}

// apartmentStreet is an apartment of owner's: APT_<owner>, APT_<owner>_<room>.
func apartmentStreet(owner int64, room int) string {
	return homeRoomStreet(placeApartment, owner, room)
}

// The kinds of door a knock can be on, and of place a let-in opens: the house (with every floor of it; its door
// is on the home street), an apartment of the owner's (its door in its hall), a treehouse of theirs (its door
// on its treehouse block) and a model home of theirs (its front door on its street). Each is a row of
// home_kinds.go's table, which names a place from it (placeName).
const (
	placeHouse     = "house"
	placeApartment = "apartment"
	placeTreehouse = "treehouse"
	placeModel     = "model"
	placeLot       = "lot"
)

// doorOwner is homeOwner with the owner's apartments, treehouses and model homes as the house: the places the
// house's door rules keep (who may enter, knocks reaching the owner, walk-outs, a key-holder's coming in).
func doorOwner(street string) (owner int64, house bool) {
	if o, _, _ := homeRoomOf(street); o > 0 {
		return o, true
	}
	return homeOwner(street)
}

// —— Tokens ——

type homeClaims struct {
	At  string            `json:"at"` // a let-in proof's place (insideProof); a key proof's
	K   string            `json:"k"`
	V   string            `json:"v"`   // a door setting proof's setting (accessOpen, accessKnock, accessLocked)
	Acc map[string]string `json:"acc"` // a home pass: the owner's places not set to knock (the site's PlaceAccess::passClaim)
	Acx string            `json:"acx"` // the settings the visitor is not told, sealed (home_access_seal.go)
	Sub int64             `json:"sub"`
	O   int64             `json:"o"`
	Nm  string            `json:"name"`
	Key int               `json:"key"`
	Apt int               `json:"aptKey"` // a home pass: a key to the apartment
	Ks  []string          `json:"keys"`   // a home pass: the places the visitor has a key to (I772)
	One int               `json:"one"`    // a key proof: its place alone, not the kind (I772)
	N   string            `json:"n"`
	To  int64             `json:"to"`
	On  int               `json:"on"`
	Iat int64             `json:"iat"`
	Exp int64             `json:"exp"`
}

// verify checks a token the site signed: signature, kind, the sender, expiry (buddies.go's signing).
func (m *homes) verify(token, kind string, sender int64) (homeClaims, error) {
	var c homeClaims
	if len(m.secret) == 0 {
		return c, errBuddyOff
	}
	raw, err := signedBody(m.secret, token)
	if err != nil || json.Unmarshal(raw, &c) != nil || c.K != kind || c.Sub <= 0 {
		return homeClaims{}, errBuddyToken
	}
	if c.Sub != sender {
		return homeClaims{}, errBuddyOwner
	}
	if c.Exp < m.h.Now().Unix() {
		return homeClaims{}, errBuddyExpired
	}
	return c, nil
}

// signedBody is the JSON a token signed with secret carries, or an error.
func signedBody(secret []byte, token string) ([]byte, error) {
	body, sig, ok := strings.Cut(token, ".")
	if !ok || body == "" || sig == "" {
		return nil, errBuddyToken
	}
	want := hmac.New(sha256.New, secret)
	want.Write([]byte(body))
	got, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil || !hmac.Equal(got, want.Sum(nil)) {
		return nil, errBuddyToken
	}
	return base64.RawURLEncoding.DecodeString(body)
}

// pass is visitor's live pass to owner's home, or nil.
func (m *homes) pass(visitor, owner int64) *homePass {
	p := m.passes[visitor][owner]
	if p == nil || p.exp.Before(m.h.Now()) {
		return nil
	}
	return p
}

func (m *homes) blocked(owner, visitor int64) bool {
	fn, _ := m.h.ProvidedLocked("buddies.ignoring").(func(int64, int64) bool)
	return fn != nil && fn(owner, visitor)
}

// ownerName is the owner's name: when the site's signed pass explicitly hid it (p.name == ""),
// never fall back to the online socket's name (#2321).
func (m *homes) ownerName(owner int64, p *homePass) string {
	if p != nil && p.name == "" {
		return ""
	}
	if cl := m.h.ClientLocked(owner); cl != nil {
		return cl.Name()
	}
	if p != nil && p.name != "" {
		return p.name
	}
	return "The owner"
}

// blocking is inc_houses.js:453, what a blocked visitor hears at a house or apartment: "<Name> is
// blocking you." (the name the pass signed, or the owner's socket's), else the plain refusal.
func (m *homes) blocking(owner int64, p *homePass) string {
	if p != nil && p.name == "" {
		return homeTextBlocked
	}
	name := ""
	if cl := m.h.ClientLocked(owner); cl != nil {
		name = cl.Name()
	} else if p != nil {
		name = p.name
	}
	if name == "" {
		return homeTextBlocked
	}
	return name + homeTextBlocking
}

// homeBlocking is what a blocked visitor hears in owner's house or apartment, for another module
// (homes.blocking), else the plain refusal.
func homeBlocking(h *Hub, visitor, owner int64) string {
	if fn, ok := h.ProvidedLocked("homes.blocking").(func(int64, int64) string); ok {
		return fn(visitor, owner)
	}
	return homeTextBlocked
}

// insideProof is the let-in proof for the site (G1018) for one place, or "" with no secret: "at" names
// it (placeHouse: the house and its back yard; else one apartment or treehouse), so the site shows the
// visitor what stands in the place they were let into and nothing else (Neighbours::insidePlace).
func (m *homes) insideProof(visitor, owner int64, place string) string {
	if len(m.secret) == 0 {
		return ""
	}
	now := m.h.Now()
	raw, _ := json.Marshal(map[string]any{"k": "house_in", "sub": visitor, "o": owner, "at": place, "iat": now.Unix(), "exp": now.Add(homeInLife).Unix()})
	body := base64.RawURLEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, m.secret)
	mac.Write([]byte(body))
	return body + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// letIn: the owner, online, let visitor into place this session (house_auth).
func (m *homes) letIn(owner, visitor int64, place string) bool {
	return m.authed[owner][visitor][place] && m.h.ClientLocked(owner) != nil
}

// knockPlace is the door a knock is on, read from where the knocker stands on this server, never from
// what the knock says: the owner's home street (the house's door) or their house, their apartment, their
// treehouse, their model home, the hall of an apartment floor on which the owner holds a door, or a block of
// treehouses or model homes on which the owner holds one (quarter.go quarter.heldOn gives its kind and room). An
// owner may hold two on one floor: lot is the one the knock names, taken only when that owner holds it there; 0
// (an older game) is the lowest they hold there. "" anywhere else: the knock is refused.
func (m *homes) knockPlace(cl *Client, owner int64, lot int) string {
	street := cl.Street()
	// On the home street at the house's door, or already in the house (any floor) or another of their homes.
	if o, _ := homeOwner(street); o == owner {
		return placeHouse
	}
	if o, _ := doorOwner(street); o == owner {
		return placeOf(street)
	}
	if heldOn, ok := m.h.ProvidedLocked("quarter.heldOn").(func(string, int64, int) (int, string, int)); ok {
		if held, kind, room := heldOn(street, owner, lot); held > 0 {
			return placeName(kind, room) // "" at a Quarter lot, which has no inside
		}
	}
	return ""
}

// atHome is houses_is_at_home: on their home street or in their house (not their apartment: a knock
// on the house's door finds nobody home while its owner is away in the apartment).
func atHome(cl *Client) bool {
	if cl == nil {
		return false
	}
	o, _ := homeOwner(cl.Street())
	return o == cl.ID()
}

// inPlace is place's "at home": its owner standing in it, for an apartment or a treehouse in that very
// room (one apartment's door finds nobody home while its owner is in another). Glitch's knock asked
// whether the owner was in the place knocked on (houses_is_at_home: this.location.homes_belongs_to),
// so a knock on the apartment door finds nobody home while its owner is out on the home street or in
// the house. It is asked when the knock comes; the owner's answer is not checked again (a yes given
// after walking out of the apartment still lets the knocker into it, as houses_auth_req 154-165 did).
func inPlace(cl *Client, place string) bool {
	if place == placeHouse {
		return atHome(cl)
	}
	if cl == nil {
		return false
	}
	o, _ := doorOwner(cl.Street())
	return o == cl.ID() && placeOf(cl.Street()) == place
}

// roomGone: the quarter table is in and says owner does not hold the apartment, treehouse or model home place names
// (quarter.go quarter.roomGone).
func (m *homes) roomGone(owner int64, place string) bool {
	kind, room := placeParse(place)
	if kind == "" || kind == placeHouse {
		return false
	}
	gone, _ := m.h.ProvidedLocked("quarter.roomGone").(func(int64, string, int) bool)
	return gone != nil && gone(owner, kind, room)
}

func (m *homes) allow(kind string, cl *Client, burst float64, every time.Duration) bool {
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

func (m *homes) send(id int64, msg any) {
	if cl := m.h.ClientLocked(id); cl != nil {
		m.h.SendLocked(cl, msg)
	}
}

// —— Who may stand where (pols_canEnter) ——

func (m *homes) gate(cl *Client, street string) (bool, string, string) {
	// R5 (G1313): every floor of the house is the house (homeOwner), so the same rule opens each;
	// and the apartment (doorOwner).
	owner, house := doorOwner(street)
	if t := towerOwner(street); t > 0 {
		owner, house = t, false
	}
	if owner == 0 || owner == cl.ID() {
		return true, "", ""
	}
	p := m.pass(cl.ID(), owner)
	if p == nil {
		return false, "home_private", homeTextPrivate
	}
	// inc_pols.js:448-455 blocked_by_owner: a block made since the pass still keeps them out. At a house
	// or apartment it is said as Glitch's door said it (inc_houses.js:453).
	if m.blocked(owner, cl.ID()) {
		if house {
			return false, "home_blocked", m.blocking(owner, p)
		}
		return false, "home_blocked", homeTextBlocked
	}
	// A let-in opens the place knocked on only: the house's, the house; the apartment's, the apartment;
	// the treehouse's, the treehouse.
	place := placeOf(street)
	// R99: a room the owner does not hold opens to nobody but them, a key or an open door or not; it is said
	// as a locked one is, so asking tells nothing of which rooms there are.
	if m.roomGone(owner, place) {
		return false, "home_locked", homeLockedText(place)
	}
	// A key opens its own place only: Glitch kept keys per place (inc_acl_keys.js acl_keys_player_has_key
	// reads this location's own keys).
	if !house || p.keyFor(place) {
		return true, "", ""
	}
	// Each place's own door setting (accessOf, ours 2026-12-13): open lets anyone in (the blocked are out
	// above), knock a let-in at its door, locked nothing more (a let-in from before the lock is no way in).
	switch m.accessOf(owner, place, p) {
	case accessOpen:
		return true, "", ""
	case accessKnock:
		if m.letIn(owner, cl.ID(), place) {
			return true, "", ""
		}
	}
	// G668: summoned or brought in via follow by the owner (online): this one arrival to that exact place, never a key.
	if places := m.called[cl.ID()][owner]; places != nil {
		if until, ok := places[place]; ok {
			delete(places, place)
			if len(places) == 0 {
				delete(m.called[cl.ID()], owner)
				if len(m.called[cl.ID()]) == 0 {
					delete(m.called, cl.ID())
				}
			}
			if !until.Before(m.h.Now()) && m.h.ClientLocked(owner) != nil {
				return true, "", ""
			}
		}
	}
	// Nothing else opens an apartment, a treehouse or a model home: no walk between floors (those are the house's).
	if place != placeHouse {
		return false, "home_locked", homeLockedText(place)
	}
	// R5: from one floor of the house to another (Glitch's floors were one location joined by Doors,
	// items/furniture_door.js, which no verb guards): someone the owner summoned in stays in.
	if o, in := homeOwner(cl.Street()); in && o == owner && m.h.ClientLocked(owner) != nil {
		return true, "", ""
	}
	return false, "home_locked", homeTextLocked
}

// grantCall records a one-arrival pass for visitor into owner's place and sends a signed home_inside proof.
func (m *homes) grantCall(visitor, owner int64, place string) {
	if m.called[visitor] == nil {
		m.called[visitor] = map[int64]map[string]time.Time{}
	}
	if m.called[visitor][owner] == nil {
		m.called[visitor][owner] = map[string]time.Time{}
	}
	m.called[visitor][owner][place] = m.h.Now().Add(homeSummonLife)
	if proof := m.insideProof(visitor, owner, place); proof != "" {
		m.send(visitor, map[string]any{"t": "home_inside", "owner": owner, "inside": proof})
	}
}

// leftStreet notes the street a player just left, so joined can tell a walk upstairs from coming in.
func (m *homes) leftStreet(cl *Client, street string) {
	if _, house := doorOwner(street); house {
		m.left[cl.ID()] = street
		return
	}
	delete(m.left, cl.ID())
}

// joined: a key-holder coming into the house is told to the owner (inc_pols.js:463-473); going from
// one floor to another is no coming in (R5: one location in Glitch, so onPlayerEnter never ran).
func (m *homes) joined(cl *Client) {
	from := m.left[cl.ID()]
	delete(m.left, cl.ID())
	owner, house := doorOwner(cl.Street())
	if !house || owner == cl.ID() {
		return
	}
	if o, in := doorOwner(from); in && o == owner && placeOf(from) == placeOf(cl.Street()) {
		return
	}
	// Ours: someone who came in through an open door (accessOf) is told as a key-holder is: nobody knocked.
	if place := placeOf(cl.Street()); m.pass(cl.ID(), owner).keyFor(place) || m.accessOf(owner, place, m.pass(cl.ID(), owner)) == accessOpen {
		m.send(owner, map[string]any{"t": "home_entered", "id": cl.ID(), "name": cl.Name(), "text": cl.Name() + homeDoorText(homeTextEntered, place)})
	}
}

// disconnected is houses_logout 6-58 for the owner, and the end of a visitor's passes and knocks.
func (m *homes) disconnected(cl *Client) {
	id := cl.ID()
	delete(m.passes, id)
	delete(m.called, id)
	for _, stop := range m.asked[id] {
		stop()
	}
	delete(m.asked, id)
	for owner, waiting := range m.asked {
		if stop := waiting[id]; stop != nil {
			stop()
			delete(waiting, id)
			if len(waiting) == 0 {
				delete(m.asked, owner)
			}
		}
	}
	delete(m.authed, id)
	delete(m.left, id)
	for k := range m.askAt {
		if k[0] == id || k[1] == id {
			delete(m.askAt, k)
		}
	}
	// R5: every floor of the house ("<name> went offline, so you are outside again" upstairs too), and every
	// apartment, treehouse and model home.
	for _, street := range append(houseStreets(id), homeRoomStreets(m.h, id)...) {
		for _, o := range m.h.StreetLocked(street) {
			// A key keeps its holder in its place (houses_logout 6-58 walks out only those without one), and an
			// open place stays open with its owner gone (accessOf).
			if p := m.pass(o.ID(), id); p.keyFor(placeOf(street)) || m.accessOf(id, placeOf(street), p) == accessOpen {
				continue
			}
			m.out(o, id, "owner_left")
		}
	}
}

// placeOf is the place a street of the house's door rules is: an apartment (APT_<owner>, APT_<owner>_<n>),
// a treehouse (TREE_<owner>, TREE_<owner>_<n>), a model home (MODEL_<owner>_<n>), or the house for its floors,
// the home street and the Tower's floors; "" for any other street.
func placeOf(street string) string {
	if o, kind, room := homeRoomOf(street); o > 0 {
		return placeName(kind, room)
	}
	if o, _ := homeOwner(street); o > 0 || towerOwner(street) > 0 {
		return placeHouse
	}
	return ""
}

// keyPlace is the kind of key that opened place before each home had its own (I772): one apartment key every
// apartment, the house's the house and every treehouse. A pass or a proof from a site before that still means
// it, and it is what an older game is told. A model home had none: its kind is no key's, and opens nothing
// (keyFor, keyKinds). "" for no place.
func keyPlace(place string) string {
	kind := placeKind(place)
	if kind == placeTreehouse {
		return placeHouse
	}
	return kind
}

// out walks a visitor out of owner's house or another home of theirs (pols_kickPlayer: to the entrance outside).
func (m *homes) out(cl *Client, owner int64, why string) {
	place := placeOf(cl.Street())
	m.h.leaveLocked(cl)
	m.h.SendLocked(cl, map[string]any{"t": "home_out", "owner": owner, "at": place, "why": why})
}

// evictBlocked clears visitor's let-ins, passes, pending summons/knocks for owner and immediately
// evicts visitor if they currently stand on any street owned by owner (HOME_, HOUSE_, APT_, TREE_, MODEL_, TOWER_).
func (m *homes) evictBlocked(owner, visitor int64) {
	if owner <= 0 || visitor <= 0 || owner == visitor {
		return
	}
	if a := m.authed[owner]; a != nil {
		delete(a, visitor)
		if len(a) == 0 {
			delete(m.authed, owner)
		}
	}
	if ps := m.passes[visitor]; ps != nil {
		delete(ps, owner)
		if len(ps) == 0 {
			delete(m.passes, visitor)
		}
	}
	if cs := m.called[visitor]; cs != nil {
		delete(cs, owner)
		if len(cs) == 0 {
			delete(m.called, visitor)
		}
	}
	if waiting := m.asked[owner]; waiting != nil {
		if stop := waiting[visitor]; stop != nil {
			stop()
			delete(waiting, visitor)
			delete(m.askAt, [2]int64{owner, visitor})
			if len(waiting) == 0 {
				delete(m.asked, owner)
			}
			m.send(visitor, map[string]any{"t": "home_answered", "owner": owner, "allow": false})
			m.send(owner, map[string]any{"t": "home_knock_over", "id": visitor})
		}
	}
	cl := m.h.ClientLocked(visitor)
	if cl == nil || cl.closed {
		return
	}
	street := cl.Street()
	if o, _ := doorOwner(street); o == owner {
		m.out(cl, owner, "blocked")
		return
	}
	if towerOwner(street) == owner {
		m.out(cl, owner, "blocked")
	}
}

// —— Handlers ——

func (m *homes) passMsg(cl *Client, frame json.RawMessage) {
	if !m.allow("pass", cl, homePassBurst, homePassEvery) {
		return
	}
	var msg struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(frame, &msg)
	c, err := m.verify(msg.Token, "home", cl.ID())
	if err != nil || c.O <= 0 {
		if err == nil {
			err = errBuddyToken
		}
		m.h.ErrorLocked(cl, "homes", err.Error())
		return
	}
	exp := time.Unix(c.Exp, 0)
	if most := m.h.Now().Add(homePassLife); exp.After(most) {
		exp = most
	}
	if m.passes[cl.ID()] == nil {
		m.passes[cl.ID()] = map[int64]*homePass{}
	}
	// A pass says "key" as the site saw it when it signed it, good for up to homePassLife: a key taken
	// back since (keyTell) is gone at once, whatever an older pass says.
	acc := homeAccessSealed(m.secret, c.Acx)
	for place, setting := range c.Acc {
		if acc == nil {
			acc = map[string]string{}
		}
		acc[place] = setting
	}
	p := &homePass{name: cleanName(c.Nm), acc: cleanAccess(acc), iat: c.Iat, exp: exp}
	m.passes[cl.ID()][c.O] = p
	key := c.Key == 1 && !m.keyTakenBack(c.O, cl.ID(), placeHouse, c.Iat)
	aptKey := c.Apt == 1 && !m.keyTakenBack(c.O, cl.ID(), placeApartment, c.Iat)
	if c.Ks == nil {
		p.key, p.aptKey = key, aptKey
	} else {
		p.keys = map[string]bool{}
		for _, place := range c.Ks {
			if !validPlace(place) {
				continue
			}
			if m.keyTakenBack(c.O, cl.ID(), place, c.Iat) {
				aptKey = aptKey && placeKind(place) != placeApartment // no longer one to every apartment
				continue
			}
			p.keys[place] = true
		}
		key = p.keys[placeHouse]
	}
	ok := map[string]any{"t": "home_pass_ok", "owner": c.O, "key": key, "aptKey": aptKey}
	if p.keys != nil {
		ok["keys"] = append([]string{}, slices.Sorted(maps.Keys(p.keys))...) // none is [], not null
	}
	// Each place they are let into has its own proof: the house's as "inside", the apartment's as "insideApt",
	// the treehouse's as "insideTree" (a key needs none: the site knows its keys).
	if !p.keyFor(placeHouse) && m.letIn(c.O, cl.ID(), placeHouse) {
		ok["inside"] = m.insideProof(cl.ID(), c.O, placeHouse)
	}
	if !p.keyFor(placeTreehouse) && m.letIn(c.O, cl.ID(), placeTreehouse) {
		ok["insideTree"] = m.insideProof(cl.ID(), c.O, placeTreehouse)
	}
	if !p.keyFor(placeApartment) && m.letIn(c.O, cl.ID(), placeApartment) {
		ok["insideApt"] = m.insideProof(cl.ID(), c.O, placeApartment)
	}
	// R99: the same for each room past room 0, by its place name.
	rooms := map[string]string{}
	for place := range m.authed[c.O][cl.ID()] {
		if _, room := placeParse(place); room > 0 && m.letIn(c.O, cl.ID(), place) && !p.keyFor(place) {
			rooms[place] = m.insideProof(cl.ID(), c.O, place)
		}
	}
	if len(rooms) > 0 {
		ok["insideRooms"] = rooms
	}
	m.h.SendLocked(cl, ok)
}

func (m *homes) refuse(cl *Client, owner int64, why, text string) {
	m.h.SendLocked(cl, map[string]any{"t": "home_refused", "owner": owner, "why": why, "text": text})
}

// knockCount is one visitor's knocks that reached one owner within homeKnockRest, and the end of the
// rest they earned (zero while under homeKnocksMax).
type knockCount struct {
	at    []time.Time
	until time.Time
}

// knockResting is the knock limit (ours, Austin 2026-12-08: "Can we add a limit on door knocks. Maybe 2
// knocks then a message to ask them to try again later (like a hour cooldown?)"). Glitch had none: a
// visitor could ask again as soon as the last request was answered or ran out (inc_houses.js
// houses_auth_request 126-128 refuses only while one is waiting, "request already sent?"; houses_auth_req
// 164 drops it on dismiss and on the 20 s timeout). Here homeKnocksMax knocks that reach one owner
// (house, apartment and treehouse doors together) start a rest of homeKnockRest from the last; a yes
// clears it. In memory, like the knocks themselves (a restart forgets it).
func (m *homes) knockResting(owner, visitor int64) bool {
	now := m.h.Now()
	if len(m.knocks) > 4096 {
		for k, c := range m.knocks {
			if !now.Before(c.until) && (len(c.at) == 0 || now.Sub(c.at[len(c.at)-1]) >= homeKnockRest) {
				delete(m.knocks, k)
			}
		}
	}
	c := m.knocks[[2]int64{owner, visitor}]
	return c != nil && now.Before(c.until)
}

// knockCounted records a knock that reached the owner; the homeKnocksMax-th within homeKnockRest starts the rest.
func (m *homes) knockCounted(owner, visitor int64) {
	now := m.h.Now()
	key := [2]int64{owner, visitor}
	c := m.knocks[key]
	if c == nil {
		c = &knockCount{}
		m.knocks[key] = c
	}
	keep := c.at[:0]
	for _, t := range c.at {
		if now.Sub(t) < homeKnockRest {
			keep = append(keep, t)
		}
	}
	c.at = append(keep, now)
	if len(c.at) >= homeKnocksMax {
		c.until = now.Add(homeKnockRest)
		c.at = c.at[:0]
	}
}

// knock is houses_familiar_knock 446-495 and houses_auth_request 119-152.
func (m *homes) knock(cl *Client, frame json.RawMessage) {
	if !m.allow("knock", cl, homeKnockBurst, homeKnockEvery) {
		return
	}
	var msg struct {
		Owner int64 `json:"owner"`
		Lot   int   `json:"lot"` // the door knocked on (0: an older game names none)
	}
	_ = json.Unmarshal(frame, &msg)
	o := msg.Owner
	if o == cl.ID() {
		m.h.SendLocked(cl, map[string]any{"t": "home_open", "owner": o, "why": "owner"})
		return
	}
	p := m.pass(cl.ID(), o)
	if p == nil {
		m.refuse(cl, o, "private", homeTextPrivate)
		return
	}
	name := m.ownerName(o, p)
	if m.blocked(o, cl.ID()) {
		m.h.signalKnockLocked(cl.ID(), cl.Name(), o, m.knockPlace(cl, o, msg.Lot), "blocked")
		m.refuse(cl, o, "blocked", m.blocking(o, p)) // inc_houses.js:453
		return
	}
	// The door: where the knocker stands (a client's "at" is never trusted, its lot only as one the owner holds there). Nowhere near one: refused.
	place := m.knockPlace(cl, o, msg.Lot)
	if place == "" {
		m.refuse(cl, o, "door", homeTextNoDoor)
		return
	}
	owner := m.h.ClientLocked(o)
	// A key opens its own door only: at another its holder knocks like anyone.
	key := p.keyFor(place)
	access := m.accessOf(o, place, p)
	if key || (access == accessKnock && owner != nil && m.authed[o][cl.ID()][place]) {
		open := map[string]any{"t": "home_open", "owner": o, "why": "key", "at": place}
		if !key {
			open["why"] = "let_in"
			open["inside"] = m.insideProof(cl.ID(), o, place)
		}
		m.h.SendLocked(cl, open)
		return
	}
	// Ours (2026-12-13): an open door needs no knock (the site shows the inside of an open place itself);
	// a locked one takes none.
	if access == accessOpen {
		m.h.SendLocked(cl, map[string]any{"t": "home_open", "owner": o, "why": "open", "at": place})
		return
	}
	if access == accessLocked {
		m.h.signalKnockLocked(cl.ID(), cl.Name(), o, place, "locked")
		m.refuse(cl, o, "locked", homeLockedText(place))
		return
	}
	if m.knockResting(o, cl.ID()) {
		m.h.signalKnockLocked(cl.ID(), cl.Name(), o, place, "cooldown")
		m.refuse(cl, o, "knocks", homeTextKnockedTwice)
		return
	}
	if owner == nil || m.h.OffLocked(o) {
		m.h.signalKnockLocked(cl.ID(), cl.Name(), o, place, "offline")
		offlineText := "The owner of this location is currently offline"
		if name != "" {
			offlineText = "The owner of this location (" + name + ") is currently offline" // inc_houses.js:434
		}
		m.refuse(cl, o, "offline", offlineText)
		return
	}
	// The owner in the place knocked on (houses_is_at_home): the house's door, the home street or the house;
	// an apartment's door, inside that apartment; a treehouse's, inside that treehouse.
	if !inPlace(owner, place) {
		m.h.signalKnockLocked(cl.ID(), cl.Name(), o, place, "away")
		awayText := "The owner of this location is not at home right now"
		if name != "" {
			awayText = "The owner of this location (" + name + ") is not at home right now" // inc_houses.js:441
		}
		m.refuse(cl, o, "away", awayText)
		return
	}
	if m.asked[o][cl.ID()] != nil {
		askedText := "You've already asked if you can enter - be patient!"
		if name != "" {
			askedText = "You've already asked " + name + " if you can enter - be patient!" // inc_houses.js:462
		}
		m.refuse(cl, o, "asked", askedText)
		return
	}
	if m.asked[o] == nil {
		m.asked[o] = map[int64]func() bool{}
	}
	visitor := cl.ID()
	m.askAt[[2]int64{o, visitor}] = place
	m.asked[o][visitor] = m.h.After(homeKnockWait, func() {
		// timeout_value 'dismiss' (inc_houses.js:147): the request goes, unanswered.
		if waiting := m.asked[o]; waiting != nil && waiting[visitor] != nil {
			delete(waiting, visitor)
			delete(m.askAt, [2]int64{o, visitor})
			if len(waiting) == 0 {
				delete(m.asked, o)
			}
			m.h.signalKnockLocked(visitor, "", o, place, "timeout")
			m.send(visitor, map[string]any{"t": "home_answered", "owner": o, "allow": false})
			m.send(o, map[string]any{"t": "home_knock_over", "id": visitor})
		}
	})
	m.knockCounted(o, visitor)
	m.h.signalKnockLocked(visitor, cl.Name(), o, place, "sent")
	m.h.SendLocked(owner, map[string]any{"t": "home_knocked", "id": visitor, "name": cl.Name(), "at": place, "text": cl.Name() + homeDoorText(homeTextKnocking, place)})
	m.h.SendLocked(cl, map[string]any{"t": "home_knock_sent", "owner": o, "text": homeTextSent})
}

// answer is houses_auth_req 154-165: allow sets house_auth (house_set_auth 77-96), anything else drops the request.
func (m *homes) answer(cl *Client, frame json.RawMessage) {
	var msg struct {
		ID    int64 `json:"id"`
		Allow bool  `json:"allow"`
	}
	_ = json.Unmarshal(frame, &msg)
	waiting := m.asked[cl.ID()]
	stop := waiting[msg.ID]
	if stop == nil {
		return
	}
	stop()
	delete(waiting, msg.ID)
	// The place knocked on, and only it, is what a yes opens (house_auth, per door).
	place := m.askAt[[2]int64{cl.ID(), msg.ID}]
	delete(m.askAt, [2]int64{cl.ID(), msg.ID})
	if len(waiting) == 0 {
		delete(m.asked, cl.ID())
	}
	if !msg.Allow {
		m.h.signalKnockLocked(msg.ID, "", cl.ID(), place, "deny")
		m.send(msg.ID, map[string]any{"t": "home_answered", "owner": cl.ID(), "allow": false})
		return
	}
	if place == "" {
		return
	}
	m.h.signalKnockLocked(msg.ID, "", cl.ID(), place, "allow")
	// Let in: the knock limit starts over (ours, knockResting).
	delete(m.knocks, [2]int64{cl.ID(), msg.ID})
	if m.authed[cl.ID()] == nil {
		m.authed[cl.ID()] = map[int64]map[string]bool{}
	}
	if m.authed[cl.ID()][msg.ID] == nil {
		m.authed[cl.ID()][msg.ID] = map[string]bool{}
	}
	m.authed[cl.ID()][msg.ID][place] = true
	m.send(msg.ID, map[string]any{"t": "home_let_in", "owner": map[string]any{"id": cl.ID(), "name": cl.Name()}, "at": place, "text": cl.Name() + homeDoorText(homeTextLetIn, place), "inside": m.insideProof(msg.ID, cl.ID(), place)})
}

// keyKinds are the proof-journal kinds that keep when a key of place's kind was given and taken back (the
// house's keep their names from before apartment keys, so a journal from then still counts); "", "" for a
// kind that never had one key for all of it (a model home).
func keyKinds(place string) (on, off string) {
	switch keyPlace(place) {
	case placeApartment:
		return "aptkey_on", "aptkey_off"
	case placeHouse:
		return "key_on", "key_off"
	}
	return "", ""
}

// noteKey keeps when owner last gave holder a key or took it back, in the proof journal (proofs.go: it
// outlives a restart), for as long as a pass can be honoured (homePassLife): one, the key to place alone
// (I772), else the kind's.
func (m *homes) noteKey(owner, holder int64, place string, one, on bool) {
	now := m.h.Now().Unix()
	kOn, kOff := keyKinds(place)
	id := strconv.FormatInt(owner, 10) + ":" + strconv.FormatInt(holder, 10) + ":"
	if one {
		kOn, kOff = "homekey_on", "homekey_off"
		id += place + ":"
	}
	kind := kOff
	if on {
		kind = kOn
	}
	if kind == "" {
		return
	}
	m.spent.spend(kind, id+strconv.FormatInt(now, 10), now+int64(homePassLife.Seconds()), now)
}

// noteHomeGone keeps when owner gave place up: every key to it went then (homeGone).
func (m *homes) noteHomeGone(owner int64, place string) {
	now := m.h.Now().Unix()
	m.spent.spend("homekeys_gone", strconv.FormatInt(owner, 10)+":"+place+":"+strconv.FormatInt(now, 10), now+int64(homePassLife.Seconds()), now)
}

// noteAptGone keeps when owner gave their last apartment up: a pass that names no places opens none of the kind since.
func (m *homes) noteAptGone(owner int64) {
	now := m.h.Now().Unix()
	m.spent.spend("aptkeys_gone", strconv.FormatInt(owner, 10)+":"+strconv.FormatInt(now, 10), now+int64(homePassLife.Seconds()), now)
}

// latestNote is the newest time kept under kind for ids starting pre, or 0.
func (m *homes) latestNote(kind, pre string) int64 {
	var at int64
	for _, id := range m.spent.liveIDs(kind, m.h.Now().Unix()) {
		if t, ok := strings.CutPrefix(id, pre); ok {
			if n, err := strconv.ParseInt(t, 10, 64); err == nil && n > at {
				at = n
			}
		}
	}
	return at
}

// keyTakenBack: owner took holder's key to place back at or after iat (a pass's signing time), or gave
// that home up then, and has not given it again since, so a pass that says so from before then
// opens nothing.
func (m *homes) keyTakenBack(owner, holder int64, place string, iat int64) bool {
	kOn, kOff := keyKinds(place)
	of := strconv.FormatInt(owner, 10) + ":"
	pre := of + strconv.FormatInt(holder, 10) + ":"
	off := max(m.latestNote(kOff, pre), m.latestNote("homekey_off", pre+place+":"), m.latestNote("homekeys_gone", of+place+":"))
	if keyPlace(place) == placeApartment {
		off = max(off, m.latestNote("aptkeys_gone", of))
	}
	return off > 0 && off >= iat && off >= max(m.latestNote(kOn, pre), m.latestNote("homekey_on", pre+place+":"))
}

// keyTell is acl_keys_grant_receive 44-65 (a key given) and acl_keys_remove 67-81 (taken back), for
// the place the proof names (no "at": the house's), that home alone with "one" (I772) and its kind's without.
func (m *homes) keyTell(cl *Client, frame json.RawMessage) {
	if !m.allow("key", cl, homeTellBurst, homeTellEvery) {
		return
	}
	var msg struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(frame, &msg)
	c, err := m.verify(msg.Token, "house_key", cl.ID())
	if err == nil && (c.To <= 0 || c.To == cl.ID()) {
		err = errBuddyToken
	}
	if err == nil && c.N == "" {
		err = errBuddyToken
	}
	at, one := c.At, c.One == 1
	if at == "" {
		at = placeHouse
	}
	// Any home by name with "one"; a kind's key is the house's or the apartment's.
	if err == nil && (!validPlace(at) || (!one && at != placeHouse && at != placeApartment)) {
		err = errBuddyToken
	}
	if err != nil {
		m.h.ErrorLocked(cl, "homes", err.Error())
		return
	}
	now := m.h.Now().Unix()
	if c.Exp > now+int64(homeTellLife.Seconds()) {
		c.Exp = now + int64(homeTellLife.Seconds())
	}
	if !m.spent.spend("home_key", c.N, c.Exp, now) {
		return
	}
	// The places it is about.
	about := func(place string) bool {
		if one {
			return place == at
		}
		return keyPlace(place) == at
	}
	owner, holder, on := cl.ID(), c.To, c.On == 1
	if p := m.passes[holder][owner]; p != nil {
		switch {
		case p.keys != nil && on:
			p.keys[at] = true
		case p.keys != nil:
			maps.DeleteFunc(p.keys, func(place string, _ bool) bool { return about(place) })
		case on && one:
			// A pass that knows kinds only would open every home of this one's: the holder's next pass says which.
		case !on && one && at != placeHouse && at != placeApartment:
			// #1939: revoking a single treehouse/estate key must not clear p.key on a legacy pass that only tracks kind.
		case keyPlace(at) == placeApartment:
			p.aptKey = on
		case keyPlace(at) == placeHouse:
			p.key = on
		}
	}
	m.noteKey(owner, holder, at, one, on)
	if on {
		m.sendKey(owner, holder, at, map[string]any{"on": true, "text": cl.Name() + homeNounText(homeTextKey, at)})
		return
	}
	// Taken back: the let-ins of the places it opens go with it, and its holder walks out of those if they
	// stand in one (acl_keys_remove 67-81, pols_kickPlayer).
	if a := m.authed[owner][holder]; a != nil {
		maps.DeleteFunc(a, func(place string, _ bool) bool { return about(place) })
		if len(a) == 0 {
			delete(m.authed[owner], holder)
		}
	}
	m.sendKey(owner, holder, at, map[string]any{"on": false})
	if h := m.h.ClientLocked(holder); h != nil {
		if o, house := doorOwner(h.Street()); house && o == owner && about(placeOf(h.Street())) {
			m.out(h, owner, "revoked")
		}
	}
}

// sendKey tells holder about a key of owner's to place: "at" is its kind, which an older game reads.
func (m *homes) sendKey(owner, holder int64, place string, msg map[string]any) {
	from := map[string]any{"id": owner, "name": m.ownerName(owner, nil)}
	out := map[string]any{"t": "home_key", "from": from, "at": keyPlace(place), "place": place}
	for k, v := range msg {
		out[k] = v
	}
	m.send(holder, out)
}

func (m *homes) apartmentGone(owner int64, room int, last bool) {
	m.homeGone(owner, placeName(placeApartment, room), last)
}

func (m *homes) treehouseGone(owner int64, room int, last bool) {
	m.homeGone(owner, placeName(placeTreehouse, room), last)
}

func (m *homes) modelGone(owner int64, room int, last bool) {
	m.homeGone(owner, placeName(placeModel, room), last)
}

func (m *homes) lotGone(owner int64, room int, last bool) {
	if room <= 0 {
		return
	}
	m.homeGone(owner, placeName(placeLot, room), last)
}

// homeGone: owner gave the home place names up, an apartment, a treehouse or a model home (quarter.go, after the
// site's release). Its keys and its let-ins go, whatever an older pass says, its holders hear the keyring
// changed, and everyone else standing in it walks out (inc_pols.js pols_sellHouse 161, 178-191); the owner's other homes stay as
// they are. Glitch backed keys up when a player moved house (inc_houses.js 762, 819 acl_keys_backup); here a
// new home starts with none (Austin 2026-11-30: giving it up clears its keys). last: they have no other of
// its kind. A pass that names no places keeps the rule of its time: the last apartment takes the kind's key,
// and the house's stays, with its holder, when the only treehouse there ever was (room 0) goes.
func (m *homes) homeGone(owner int64, place string, last bool) {
	kind, room := placeParse(place)
	if kind == "" || kind == placeHouse {
		return // no home that can be given up (a model home a site sent without its room)
	}
	m.noteHomeGone(owner, place)
	if kind == placeApartment && last {
		m.noteAptGone(owner)
	}
	// Its door setting goes with it (the site forgets it too: PlaceAccess::forget).
	m.noteAccess(owner, place, accessKnock)
	for holder, byOwner := range m.passes {
		p := byOwner[owner]
		if p == nil {
			continue
		}
		had := p.keys[place]
		delete(p.keys, place)
		if kind == placeApartment && last && p.aptKey {
			had, p.aptKey = true, false
		}
		if had {
			m.sendKey(owner, holder, place, map[string]any{"on": false})
		}
	}
	m.dropLetIns(owner, place)
	for _, o := range m.h.StreetLocked(homeRoomStreet(kind, owner, room)) {
		if o.ID() == owner || (kind == placeTreehouse && last && room == 0 && m.pass(o.ID(), owner).keyFor(place)) {
			continue
		}
		m.out(o, owner, "gone")
	}
	// What lies on its floor goes back to whoever dropped it (drops.go homeGone).
	if back, ok := m.h.ProvidedLocked("drops.homeGone").(func(string)); ok {
		back(homeRoomStreet(kind, owner, room))
	}
}

// dropLetIns: nobody is let into owner's place any more, and a knock still waiting at its door is over (a
// yes to it would let someone into whatever takes the room next).
func (m *homes) dropLetIns(owner int64, place string) {
	for _, a := range m.authed[owner] {
		delete(a, place)
	}
	for visitor, stop := range m.asked[owner] {
		key := [2]int64{owner, visitor}
		if m.askAt[key] != place {
			continue
		}
		stop()
		delete(m.asked[owner], visitor)
		delete(m.askAt, key)
		m.send(visitor, map[string]any{"t": "home_answered", "owner": owner, "allow": false})
		m.send(owner, map[string]any{"t": "home_knock_over", "id": visitor})
	}
	if len(m.asked[owner]) == 0 {
		delete(m.asked, owner)
	}
}

// —— Each place's door setting (ours, Austin 2026-12-13) ——
//
// "With all of the extra livable spaces, it would be nice if each one could be uniquely managed, whether
// locked or open." The house (every floor), each apartment, treehouse and model home have their own setting,
// kept by the site (groddle-afternoon-site src/PlaceAccess.php, table groddle_place_access):
//   - knock (the default, and every place before): the owner and key-holders go in; anyone else knocks and
//     the owner, online and in that place, lets them in (Glitch's house: inc_pols.js pols_canEnter 461-532);
//   - open: anyone the owner does not block goes in, the owner online or not, as Glitch's public places
//     (pols_canEnter 448-457, is_public);
//   - locked: the owner and key-holders only; a knock is refused with homeLockedText.
// Keys stay per place, and blocking beats every setting. The site puts the places not set to knock in each pass ("acc"); a change is
// told here at once with a proof the site signs ({"k":"home_access","sub":owner,"at":place,"v":setting,
// "iat","exp","n"}, home_access_tell from the owner's socket), noted in the proof journal so a pass signed
// before the change follows it (accessOf), and whoever the new setting no longer lets in walks out of that
// place ("locked"). Going from open to knock counts those standing inside as let in (the owner, online,
// sent the change), so nobody already in is walked out by it.

// accessNote is one door setting told here and when (seconds).
type accessNote struct {
	v  string
	at int64
}

const (
	accessOpen   = "open"
	accessKnock  = "knock"
	accessLocked = "locked"
)

// homeLockedText is what a visitor hears at a place that will not open to them: "That <place> is locked."
func homeLockedText(place string) string { return homeNounText(homeTextLocked, place) }

// homeNounText is one of the source's lines about a house with the kind of home named in its place
// ("apartment", "treehouse", "model home": the table's noun).
func homeNounText(text, place string) string {
	if k := homeKindOf(placeKind(place)); k != nil {
		return strings.Replace(text, "house", k.Noun, 1)
	}
	return text
}

// homeDoorText is homeNounText for a knock, a let-in and a coming in, which say "house" at an apartment's door
// as at the house's.
func homeDoorText(text, place string) string {
	if placeKind(place) == placeApartment || placeKind(place) == placeLot {
		return text
	}
	return homeNounText(text, place)
}

func validAccess(s string) bool {
	return s == accessOpen || s == accessKnock || s == accessLocked
}

func validPlace(s string) bool {
	return placeKind(s) != ""
}

// cleanAccess keeps a pass's settings for places there can be, and only good ones.
func cleanAccess(in map[string]string) map[string]string {
	var out map[string]string
	for place, s := range in {
		if validPlace(place) && validAccess(s) {
			if out == nil {
				out = map[string]string{}
			}
			out[place] = s
		}
	}
	return out
}

// noteAccess keeps when owner set place to setting, in the proof journal (it outlives a restart), for as
// long as a pass signed before then can be honoured (homePassLife).
func (m *homes) noteAccess(owner int64, place, setting string) {
	now := m.h.Now().Unix()
	if m.told[owner] == nil {
		m.told[owner] = map[string]accessNote{}
	}
	m.told[owner][place] = accessNote{v: setting, at: now}
	m.spent.spend("access", strconv.FormatInt(owner, 10)+":"+place+":"+setting+":"+strconv.FormatInt(now, 10), now+int64(homePassLife.Seconds()), now)
}

// accessOf is owner's setting for place as visitor's pass p reads it: a change told here at or after the
// pass was signed wins; else what the pass says; else knock (as every place was before).
func (m *homes) accessOf(owner int64, place string, p *homePass) string {
	// The last change told since this server started (two in one second: the later); after a restart, the
	// journal's newest (in one second: the shutting one, locked before knock before open).
	told, at := "", int64(0)
	if n, ok := m.told[owner][place]; ok {
		told, at = n.v, n.at
	} else {
		pre := strconv.FormatInt(owner, 10) + ":" + place + ":"
		for _, s := range []string{accessOpen, accessKnock, accessLocked} {
			if t := m.latestNote("access", pre+s+":"); t > 0 && t >= at {
				told, at = s, t
			}
		}
	}
	if told != "" && (p == nil || at >= p.iat) {
		return told
	}
	if p != nil && validAccess(p.acc[place]) {
		return p.acc[place]
	}
	return accessKnock
}

// accessStreets are the streets of owner's place; none for no place.
func accessStreets(owner int64, place string) []string {
	switch kind, room := placeParse(place); kind {
	case "":
		return nil
	case placeHouse:
		return houseStreets(owner)
	default:
		return []string{homeRoomStreet(kind, owner, room)}
	}
}

// accessTell: the owner changed one place's door setting (the site's proof). Passes follow it at once; the
// let-ins of that place go when it locks; going to knock keeps those standing inside as let in; and anyone
// in it the setting no longer lets in walks out ("locked").
func (m *homes) accessTell(cl *Client, frame json.RawMessage) {
	if !m.allow("access", cl, homeTellBurst, homeTellEvery) {
		return
	}
	var msg struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(frame, &msg)
	c, err := m.verify(msg.Token, "home_access", cl.ID())
	if err == nil && (c.N == "" || !validPlace(c.At) || !validAccess(c.V)) {
		err = errBuddyToken
	}
	if err != nil {
		m.h.ErrorLocked(cl, "homes", err.Error())
		return
	}
	now := m.h.Now().Unix()
	if c.Exp > now+int64(homeTellLife.Seconds()) {
		c.Exp = now + int64(homeTellLife.Seconds())
	}
	if !m.spent.spend("home_access", c.N, c.Exp, now) {
		return
	}
	owner, place, setting := cl.ID(), c.At, c.V
	m.applyAccess(owner, place, setting)
	m.h.SendLocked(cl, map[string]any{"t": "home_access_ok", "at": place, "access": setting})
}

// applyAccess records owner's door setting for place and updates/evicts visitors currently inside.
func (m *homes) applyAccess(owner int64, place, setting string) {
	if owner <= 0 || !validPlace(place) || !validAccess(setting) {
		return
	}
	m.noteAccess(owner, place, setting)
	for _, street := range accessStreets(owner, place) {
		for _, o := range m.h.StreetLocked(street) {
			if o.ID() == owner || m.pass(o.ID(), owner).keyFor(place) {
				continue
			}
			switch setting {
			case accessOpen:
				continue
			case accessKnock:
				// Already inside (through the open door, or let in): let in now, so the change walks nobody out.
				if m.authed[owner] == nil {
					m.authed[owner] = map[int64]map[string]bool{}
				}
				if m.authed[owner][o.ID()] == nil {
					m.authed[owner][o.ID()] = map[string]bool{}
				}
				m.authed[owner][o.ID()][place] = true
				continue
			}
			m.out(o, owner, "locked")
		}
	}
	if setting == accessLocked {
		for _, a := range m.authed[owner] {
			delete(a, place)
		}
	}
}

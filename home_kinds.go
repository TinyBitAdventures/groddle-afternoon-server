package main

// The kinds of home a player can stand in (data/home-kinds.json, written by the game repo's
// tools/build-home-kinds.mjs from public/js/home-kinds.js, which says what each field is; Austin 2026-12-26:
// "Every house needs a unique key and spaces. Doing something in one house shouldn't affect the other
// house."). The game and the site read the same rows, so the names, prefixes and numbers that keep one home
// apart from the next are said once. Ours: Glitch had one location a home and needed no table.
//
// A home is a kind and a room number: the kind's first room (0 for the kinds there were first; 1 for the
// model home, which never has a bare name) to homeRoomMax. Its names here:
//   - its place: "house", "apartment", "apartment:1", "model:1" (placeName, placeParse);
//   - its street: HOUSE_7, APT_7, APT_7_1, MODEL_7_1 (homeRoomStreet, homeRoomOf). HOUSE_7_1 is a floor of
//     the one house, not a room (homes.go houseFloorOwner);
//   - what is in it: "b:a3", "t:a3", "t1:a3", "m1:a3" (homeThing), its gardens "tree", "tree:1", "model:1"
//     (homeYardOf) and its cabinets' numbers (homeBoxPlace).
//
// Nothing here answers an unknown kind, prefix or number with another home: each says there is none.

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

//go:embed data/home-kinds.json
var homeKindsJSON []byte

// homeKind is one row (the fields this server reads).
type homeKind struct {
	Name      string            `json:"-"`
	Rooms     bool              `json:"rooms"`     // further homes of the kind have a room number
	FirstRoom int               `json:"firstRoom"` // the first one's
	Slot      string            `json:"slot"`      // the abode slot it takes ("": none)
	Realtime  string            `json:"realtime"`  // its street's prefix
	Yards     map[string]string `json:"yards"`     // its gardens' names
	Things    string            `json:"things"`    // the letter that names what is in it
	Boxes     int64             `json:"boxes"`     // where its cabinets' numbers start
	Noun      string            `json:"noun"`      // what the player's words call it
}

type homeKindTable struct {
	RoomMax   int                  `json:"roomMax"`
	RoomBoxes int64                `json:"roomBoxes"` // how far one room's cabinets are from the next's
	Kinds     map[string]*homeKind `json:"kinds"`
}

// parseHomeKinds reads the table and refuses one that would let two homes share a name.
func parseHomeKinds(raw []byte) (homeKindTable, error) {
	var t homeKindTable
	if err := json.Unmarshal(raw, &t); err != nil {
		return t, err
	}
	if t.RoomMax != homeRoomMax || t.RoomBoxes <= 0 || t.Kinds[placeHouse] == nil {
		return t, fmt.Errorf("rooms to %d, %d boxes a room, %d kinds", t.RoomMax, t.RoomBoxes, len(t.Kinds))
	}
	seen := map[string]string{"street " + homeStreetPrefix: "the home street", "street " + towerStreetPrefix: "the Tower"}
	span := t.RoomBoxes * int64(t.RoomMax+1) // a kind's cabinets' numbers
	for name, k := range t.Kinds {
		if k == nil {
			return t, fmt.Errorf("%s: no row", name)
		}
		k.Name = name
		names := []string{"street " + k.Realtime, "things " + k.Things, fmt.Sprintf("boxes %d", k.Boxes)}
		for y := range k.Yards {
			names = append(names, "yard "+y)
		}
		for _, n := range names {
			if other := seen[n]; other != "" {
				return t, fmt.Errorf("%s and %s share %q", other, name, n)
			}
			seen[n] = name
		}
		if len(k.Things) != 1 || strings.Index(k.Realtime, "_") != len(k.Realtime)-1 || len(k.Realtime) < 2 || k.Noun == "" || k.FirstRoom < 0 || k.FirstRoom > 1 ||
			(!k.Rooms && k.FirstRoom != 0) || (k.Rooms && k.Boxes < span) || k.Boxes%span != 0 {
			return t, fmt.Errorf("%s: %+v", name, *k)
		}
	}
	return t, nil
}

var homeKinds = func() homeKindTable {
	t, err := parseHomeKinds(homeKindsJSON)
	if err != nil {
		panic(fmt.Sprintf("realtime: data/home-kinds.json: %v", err))
	}
	return t
}()

// roomKinds is the kinds with a room number (apartment, model, treehouse), by name.
var roomKinds = func() []*homeKind {
	out := []*homeKind{}
	for _, k := range homeKinds.Kinds {
		if k.Rooms {
			out = append(out, k)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}()

// homeKindOf is kind's row, or nil: an unknown kind is never read as another.
func homeKindOf(kind string) *homeKind { return homeKinds.Kinds[kind] }

// hasRoom: n is a room of the kind (the house has only 0).
func (k *homeKind) hasRoom(n int) bool {
	if k == nil {
		return false
	}
	if !k.Rooms {
		return n == 0
	}
	return n >= k.FirstRoom && n <= homeRoomMax
}

// homeRoomMax is the highest room number (the table's roomMax).
const homeRoomMax = 99

// homeRoomNumber reads a room number past room 0 as it is written in a street or place name: 1 to
// homeRoomMax, digits only, no leading zero; 0 for anything else.
func homeRoomNumber(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > homeRoomMax || strconv.Itoa(n) != s {
		return 0
	}
	return n
}

// placeName is a home's place name: the kind alone for room 0, "<kind>:<room>" past it; "" for no home (an
// unknown kind, a room it can't have, a bare "model").
func placeName(kind string, room int) string {
	if !homeKindOf(kind).hasRoom(room) {
		return ""
	}
	if room == 0 {
		return kind
	}
	return kind + ":" + strconv.Itoa(room)
}

// placeParse reads a place's kind and room from its name, or "", 0 for no place's name.
func placeParse(place string) (kind string, room int) {
	kind, n, more := strings.Cut(place, ":")
	if more {
		if room = homeRoomNumber(n); room == 0 {
			return "", 0
		}
	}
	if !homeKindOf(kind).hasRoom(room) {
		return "", 0
	}
	return kind, room
}

// placeKind is what a place is (a kind of the table), whichever room; "" for no place.
func placeKind(place string) string {
	kind, _ := placeParse(place)
	return kind
}

// homeRoomOf reads whose home of a kind with rooms a street is, its kind and its room: <prefix><owner> (room
// 0), <prefix><owner>_<n>; 0, "", 0 for any other street, the house's among them (street names come from
// clients: only the one spelling of each room counts, and a bare MODEL_<owner> is no room).
func homeRoomOf(street string) (owner int64, kind string, room int) {
	for _, k := range roomKinds {
		rest, ok := strings.CutPrefix(street, k.Realtime)
		if !ok {
			continue
		}
		id, n, more := strings.Cut(rest, "_")
		owner, err := strconv.ParseInt(id, 10, 64)
		if err != nil || owner <= 0 || strconv.FormatInt(owner, 10) != id {
			return 0, "", 0
		}
		if more {
			if room = homeRoomNumber(n); room == 0 {
				return 0, "", 0
			}
		}
		if !k.hasRoom(room) {
			return 0, "", 0
		}
		return owner, k.Name, room
	}
	return 0, "", 0
}

// homeRoomStreet is a home's street: <prefix><owner>, <prefix><owner>_<room>; "" for no home. The house's is
// its ground floor.
func homeRoomStreet(kind string, owner int64, room int) string {
	k := homeKindOf(kind)
	if !k.hasRoom(room) || owner <= 0 {
		return ""
	}
	s := k.Realtime + strconv.FormatInt(owner, 10)
	if room > 0 {
		s += "_" + strconv.Itoa(room)
	}
	return s
}

// homeRoomStreets is every home of owner's past the house to tell something: each kind's street of room 0,
// where it has one, and every other room's that has somebody in it (whatever the quarter table says is held
// now).
func homeRoomStreets(h *Hub, owner int64) []string {
	out := []string{}
	for _, k := range roomKinds {
		for n := k.FirstRoom; n <= homeRoomMax; n++ {
			if s := homeRoomStreet(k.Name, owner, n); s != "" && (n == 0 || len(h.streets[s]) > 0) {
				out = append(out, s)
			}
		}
	}
	return out
}

// homePrivate: a street of someone's home, by its prefix alone (HOME_, HOUSE_, TOWER_, APT_, TREE_, MODEL_).
func homePrivate(street string) bool {
	if strings.HasPrefix(street, homeStreetPrefix) || strings.HasPrefix(street, towerStreetPrefix) {
		return true
	}
	for _, k := range homeKinds.Kinds {
		if strings.HasPrefix(street, k.Realtime) {
			return true
		}
	}
	return false
}

// homeThingPrefix is what an animal's, tree's or node's id may start with to name the home it is in: "b:" the
// house (its back yard), "t:", "t1:" a treehouse, "p:", "p1:" an apartment, "m1:" a model home (never "m:").
var homeThingPrefix = func() string {
	alts := []string{}
	for _, k := range homeKinds.Kinds {
		switch {
		case !k.Rooms:
			alts = append(alts, k.Things+":")
		case k.FirstRoom == 0:
			alts = append(alts, k.Things+"(?:[1-9][0-9]?)?:")
		default:
			alts = append(alts, k.Things+"[1-9][0-9]?:")
		}
	}
	sort.Strings(alts)
	return "(?:" + strings.Join(alts, "|") + ")"
}()

var homeThingRe = regexp.MustCompile(`^` + homeThingPrefix)

// homeThing is the home a thing's id names, or "", 0 for one with no home's letter (the home street's own).
func homeThing(id string) (kind string, room int) {
	at := homeThingRe.FindString(id)
	if at == "" {
		return "", 0
	}
	for _, k := range homeKinds.Kinds {
		if k.Things == at[:1] {
			return k.Name, homeRoomNumber(at[1 : len(at)-1]) // 0 with no number
		}
	}
	return "", 0
}

// homeYardOf is the home a garden's yard name is in ("back", "balcony", "bog_cellar:1", "tree:2", "model:1"),
// or "", 0 for no home's (the home street's "street", an unknown name, a bare "model").
func homeYardOf(yard string) (kind string, room int) {
	name, n, more := strings.Cut(yard, ":")
	if more {
		if room = homeRoomNumber(n); room == 0 {
			return "", 0
		}
	}
	for _, k := range homeKinds.Kinds {
		if _, ok := k.Yards[name]; ok && k.hasRoom(room) {
			return k.Name, room
		}
	}
	return "", 0
}

// homeBoxKind is the kind whose cabinets' numbers uid is among (the site's LedgerBoxes::place), or nil below
// the first of them: the house's own, and a Tower floor's boxes.
func homeBoxKind(uid int64) *homeKind {
	var in *homeKind
	for _, k := range roomKinds {
		if uid >= k.Boxes && (in == nil || k.Boxes > in.Boxes) {
			in = k
		}
	}
	return in
}

// homeBoxPlace is the home a cabinet past the house's numbers is in: its kind's base + its room x roomBoxes +
// its piece id. "", 0 for a number no such cabinet has.
func homeBoxPlace(uid int64) (kind string, room int) {
	k := homeBoxKind(uid)
	if k == nil {
		return "", 0
	}
	if (uid-k.Boxes)%homeKinds.RoomBoxes == 0 {
		return "", 0
	}
	n := (uid - k.Boxes) / homeKinds.RoomBoxes
	if n > homeRoomMax || !k.hasRoom(int(n)) {
		return "", 0
	}
	return k.Name, int(n)
}

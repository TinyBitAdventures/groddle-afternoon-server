package main

// Released animals on the Quarter's lot blocks, the same for everyone (idea I378 from report
// #1043, Austin 2026-12-06). In Glitch a released Piggy was one item on the location that every
// player there saw (GameServerJS items/hogtied_piggy.js 197 apiNewItem('npc_piggy'), 217
// root.location.apiPutItemIntoPosition), and a location item stayed while its owner was offline.
// In the remake an animal a player releases, hatches or grows lives in that player's save (the
// game's features/animal-husbandry-feature.js slot animals). On a home street visitors already see
// them from the stored save (the site's HomeYard.php, home_yard.go); on a Quarter lot block, a
// street many owners share, nobody but the owner did.
//
// This module keeps, per lot block, each player's released animals on it: id, class, spot, name
// and the owner. The owner's game sends all of its animals on a block whenever they change and at
// each connect (pets_put replaces that owner's set, so sending it again changes nothing: the
// save's animals reach the store at the first connect after the update and are never doubled).
// Everyone on the block is sent the whole block on arrival and after each change; each page draws
// an animal on its own walk from its id, class and spot (the game's js/yard-wander.js, the walk
// the owner's page draws too), so every viewer sees it in the same place. The set stays when the
// owner is offline (kept in -pets-file).
//
// What a visitor may do to someone else's animal (GameServerJS): pet, nibble, massage, milk and
// squeeze have no owner check (npc_piggy.js verbs.pet / nibble, npc_butterfly.js massage / milk,
// npc_chicken.js squeeze), and each is limited a day per player (inc_skill_packages.js 681-718
// package_intervals[class][day][pc]; npc_piggy.js:1744 petters[pc.tsid]). The visitor's page runs
// the verb on its own copy, which keeps that player's uses today, and pays that player (as the
// source paid pc). pets_act only tells the block, so other pages play the pet, nibble or squeeze.
// Set free is the owner's (npc_chicken.js:382, npc_butterfly.js:343). Ours (until the store is the
// animal's only home): feed, incubate, naming and capture stay the owner's too, and a visitor's
// pet does not move the owner's animal's mood; the source let a visitor feed, incubate, capture
// (npc_piggy.js 384, 459) and name a never-named animal (include/animal_naming.js:12-18).
//
// Client to server:
//
//	{"t":"pets_put","street":"GQRMM1100BLOCK1","rows":[{"id":"a3","class":"npc_piggy","x":812,"homeX":800,"name":"wilbur"}]}
//	   the sender's own animals on that lot block, all of them ([] clears); from anywhere
//	{"t":"pets_act","owner":7,"id":"a3","verb":"pet"}   on the block, at someone's animal there
//
// Server to client:
//
//	{"t":"pets","street":"GQR…","owners":[{"id":7,"name":"Ada","rows":[…]}]}   on joining a lot block, and to it after each change
//	{"t":"pets_put_ok","street":"GQR…","n":3}   to the sender: the store holds its n animals there
//	{"t":"pets_acted","street":"GQR…","owner":7,"id":"a3","verb":"pet","by":9}   to the block but the actor

import (
	"encoding/json"
	"flag"
	"log"
	"math"
	"regexp"
	"sort"
	"time"
)

var petsFileFlag = flag.String("pets-file", "", "file that keeps players' released animals on the Quarter's lot blocks (default: realtime-pets.json beside -secret-file; off: memory only)")

// petsFileForTest lets a test give the module a state file; under go test the flag is ignored.
var petsFileForTest string

const (
	// petsPerOwner: one player's animals kept on one block (the game's crowding sends a piggy away
	// long before: animal-crowding.js; this only bounds a hand-made frame).
	petsPerOwner = 40
	// petsOwnersPerStreet: players with animals kept on one block.
	petsOwnersPerStreet = 200
	petsNameMax         = 32
	petsPutEvery        = 200 * time.Millisecond
	petsActEvery        = 300 * time.Millisecond
	petsMaxX            = 50000
)

var (
	petIDRe = regexp.MustCompile(`^a\d{1,6}$`)
	// petClasses: what can be released, hatched or grown (animal-husbandry-feature ANIMAL_CLASSES).
	petClasses = map[string]bool{"npc_piggy": true, "npc_chicken": true, "npc_butterfly": true}
	// petVerbs: a visitor's verbs on someone else's animal (none asks for the owner in the source).
	petVerbs = map[string]string{"pet": "npc_piggy", "nibble": "npc_piggy", "massage": "npc_butterfly", "milk": "npc_butterfly", "squeeze": "npc_chicken"}
)

type petRow struct {
	ID    string  `json:"id"`
	Class string  `json:"class"`
	X     float64 `json:"x"`
	HomeX float64 `json:"homeX"`
	Name  string  `json:"name,omitempty"`
}

type petOwner struct {
	Name string   `json:"name"`
	Rows []petRow `json:"rows"`
	At   int64    `json:"at"` // unix ms of the last put
}

type homePets struct {
	h      *Hub
	blocks map[string]bool                // petBlocks
	kept   map[string]map[int64]*petOwner // block (G tsid) -> owner -> animals
	putAt  map[petPutKey]time.Time
	actAt  map[int64]time.Time
	path   string
	saveAt bool
}

// petPutKey: one player's puts on one block (a connect sends every block at once).
type petPutKey struct {
	id    int64
	block string
}

type petsFile struct {
	V       int                            `json:"v"`
	Streets map[string]map[int64]*petOwner `json:"streets"`
}

func init() { modules = append(modules, newHomePets) }

// petBlocks is the blocks that keep released animals, by their tsid without its first letter: the outside street
// of a Quarter's lots, where any player's animals stay for everyone, of treehouses (#1258) and of model homes (as
// the lots'). Never an apartment floor or a block of a kind this server does not know; and the inside of a home is
// no block, its animals being in its owner's save.
func petBlocks(d quarterData) map[string]bool {
	out := map[string]bool{}
	for street, b := range d.Streets {
		if len(street) < 2 {
			continue
		}
		switch b.Kind {
		case "", quarterKindLot, quarterKindTreehouse, quarterKindModel:
			out[street[1:]] = true
		}
	}
	return out
}

func newHomePets(h *Hub) Module {
	m := &homePets{h: h, blocks: petBlocks(parseQuarterData(quartersJSON)), kept: map[string]map[int64]*petOwner{}, putAt: map[petPutKey]time.Time{}, actAt: map[int64]time.Time{}}
	if m.path = statePath(petsFileForTest, petsFileFlag, "realtime-pets.json"); m.path != "" {
		if err := m.load(); err != nil {
			log.Printf("pets %s: %v (released animals are kept in memory only)", m.path, err)
			m.path = ""
		}
	}
	return m
}

func (m *homePets) Register(r *Registry) {
	r.Handle("pets_put", m.put)
	r.Handle("pets_act", m.act)
	r.OnJoin(func(cl *Client) {
		if block := m.blockOf(cl.Street()); block != "" {
			m.h.SendLocked(cl, m.streetMsg(block))
		}
	})
	r.OnDisconnect(func(cl *Client) {
		for k := range m.putAt {
			if k.id == cl.ID() {
				delete(m.putAt, k)
			}
		}
		delete(m.actAt, cl.ID())
	})
	r.OnShutdown(func() { m.save() })
	// For tests: one owner's animals kept on a block.
	r.Provide("pets.of", func(street string, owner int64) []petRow {
		if o := m.kept[m.blockOf(street)][owner]; o != nil {
			return append([]petRow(nil), o.Rows...)
		}
		return nil
	})
}

// blockOf is the block's G tsid for either tsid prefix of a lot block, else "".
func (m *homePets) blockOf(street string) string {
	if len(street) < 2 || !m.blocks[street[1:]] {
		return ""
	}
	return "G" + street[1:]
}

// cleanPetRows keeps the rows a page may send: known ids and classes, one row an id, finite spots, a
// name the game's naming allows (and no bad word: others read it); at most petsPerOwner, by id.
func cleanPetRows(in []petRow) []petRow {
	seen := map[string]bool{}
	out := make([]petRow, 0, len(in))
	for _, r := range in {
		if !petIDRe.MatchString(r.ID) || !petClasses[r.Class] || seen[r.ID] {
			continue
		}
		if math.IsNaN(r.X) || math.IsInf(r.X, 0) || math.Abs(r.X) > petsMaxX {
			continue
		}
		if math.IsNaN(r.HomeX) || math.IsInf(r.HomeX, 0) || math.Abs(r.HomeX) > petsMaxX {
			r.HomeX = r.X
		}
		r.X, r.HomeX = math.Round(r.X), math.Round(r.HomeX)
		r.Name = validObjectName(r.Name, petsNameMax)
		if r.Name != "" && hasBadWord(r.Name) {
			r.Name = ""
		}
		seen[r.ID] = true
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool { return petIDLess(out[i].ID, out[j].ID) })
	if len(out) > petsPerOwner {
		out = out[:petsPerOwner]
	}
	return out
}

// petIDLess orders "a2" before "a10" (the game's seq).
func petIDLess(a, b string) bool {
	if len(a) != len(b) {
		return len(a) < len(b)
	}
	return a < b
}

func (m *homePets) put(cl *Client, frame json.RawMessage) {
	var f struct {
		Street string   `json:"street"`
		Rows   []petRow `json:"rows"`
	}
	if json.Unmarshal(frame, &f) != nil {
		return
	}
	street := f.Street
	if street == "" {
		street = cl.Street()
	}
	block := m.blockOf(street)
	if block == "" {
		return
	}
	now := m.h.Now()
	key := petPutKey{cl.ID(), block}
	if last, ok := m.putAt[key]; ok && now.Sub(last) < petsPutEvery {
		// Too fast: the page sends its whole set again on its next change or connect, and an
		// unanswered put is sent again (no pets_put_ok).
		return
	}
	m.putAt[key] = now
	rows := cleanPetRows(f.Rows)
	owners := m.kept[block]
	if !m.store(block, cl.ID(), cl.Name(), rows, now) {
		m.h.SendLocked(cl, map[string]any{"t": "pets_put_ok", "street": block, "n": len(rowsOf(owners[cl.ID()]))})
		return
	}
	m.h.SendLocked(cl, map[string]any{"t": "pets_put_ok", "street": block, "n": len(rows)})
	m.tellBlock(block)
	m.saveSoon()
}

func rowsOf(o *petOwner) []petRow {
	if o == nil {
		return nil
	}
	return o.Rows
}

// store keeps an owner's set on a block (none: forgets it); false when nothing changed or the
// block is full of other owners.
func (m *homePets) store(block string, owner int64, name string, rows []petRow, now time.Time) bool {
	owners := m.kept[block]
	had := owners[owner]
	if len(rows) == 0 {
		if had == nil {
			return false
		}
		delete(owners, owner)
		if len(owners) == 0 {
			delete(m.kept, block)
		}
		return true
	}
	if had != nil && had.Name == name && samePetRows(had.Rows, rows) {
		return false
	}
	if owners == nil {
		owners = map[int64]*petOwner{}
		m.kept[block] = owners
	}
	if had == nil && len(owners) >= petsOwnersPerStreet {
		log.Printf("pets: %s is full (%d owners); %d's animals not kept", block, len(owners), owner)
		return false
	}
	owners[owner] = &petOwner{Name: name, Rows: rows, At: now.UnixMilli()}
	return true
}

func samePetRows(a, b []petRow) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// streetMsg is the whole block: every owner's animals, by owner id.
func (m *homePets) streetMsg(block string) map[string]any {
	owners := m.kept[block]
	ids := make([]int64, 0, len(owners))
	for id := range owners {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	list := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		o := owners[id]
		list = append(list, map[string]any{"id": id, "name": o.Name, "rows": o.Rows})
	}
	return map[string]any{"t": "pets", "street": block, "owners": list}
}

// tellBlock sends the block to everyone on it (under either tsid prefix).
func (m *homePets) tellBlock(block string) {
	msg := m.streetMsg(block)
	for _, p := range []string{"G", "L"} {
		m.h.BroadcastStreetLocked(p+block[1:], msg, 0)
	}
}

func (m *homePets) act(cl *Client, frame json.RawMessage) {
	var f struct {
		Owner int64  `json:"owner"`
		ID    string `json:"id"`
		Verb  string `json:"verb"`
	}
	if json.Unmarshal(frame, &f) != nil {
		return
	}
	block := m.blockOf(cl.Street())
	class, ok := petVerbs[f.Verb]
	if block == "" || !ok || f.Owner == cl.ID() {
		return
	}
	now := m.h.Now()
	if last, seen := m.actAt[cl.ID()]; seen && now.Sub(last) < petsActEvery {
		return
	}
	o := m.kept[block][f.Owner]
	if o == nil {
		return
	}
	for _, r := range o.Rows {
		if r.ID == f.ID && r.Class == class {
			m.actAt[cl.ID()] = now
			m.h.BroadcastStreetLocked(cl.Street(), map[string]any{"t": "pets_acted", "street": block, "owner": f.Owner, "id": f.ID, "verb": f.Verb, "by": cl.ID()}, cl.ID())
			return
		}
	}
}

func (m *homePets) load() error {
	var f petsFile
	ok, err := readStateFile("pets", m.path, &f)
	if err != nil || !ok {
		return err
	}
	n := 0
	for street, owners := range f.Streets {
		block := m.blockOf(street)
		if block == "" {
			continue
		}
		for id, o := range owners {
			if o == nil || id <= 0 {
				continue
			}
			if rows := cleanPetRows(o.Rows); len(rows) > 0 {
				if m.kept[block] == nil {
					m.kept[block] = map[int64]*petOwner{}
				}
				m.kept[block][id] = &petOwner{Name: o.Name, Rows: rows, At: o.At}
				n += len(rows)
			}
		}
	}
	log.Printf("pets %s: %d animals on %d blocks", m.path, n, len(m.kept))
	return nil
}

func (m *homePets) save() bool {
	if m.path == "" {
		return true
	}
	b, err := json.Marshal(petsFile{V: 1, Streets: m.kept})
	if err == nil {
		err = writeStateSoon(m.path, b)
	}
	if err != nil {
		log.Printf("pets %s: %v", m.path, err)
		return false
	}
	return true
}

func (m *homePets) saveSoon() {
	if m.path == "" || m.saveAt {
		return
	}
	m.saveAt = true
	m.h.After(time.Second, func() {
		m.saveAt = false
		m.save()
	})
}

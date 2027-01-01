package main

// The shared street objects' state file (objects.go, objects_pigs.go): what a
// street's objects are now outlives a restart of this server. A dead tree stays
// dead for everyone (a save that recorded the death keeps its Patch, so the
// world and the saves agree), a poison clock goes on running from where it
// was, a street Piggy keeps its mood, hunger and twice-daily clock (the ticks
// it missed while the server was down run when it is back, as the remake's
// replay of a tick nobody watched does), a street Chicken, Butterfly or
// Batterfly keeps its path's lag, today's uses by each player, a Chicken's egg
// (it hatches when due, for an owner on the street) and a Batterfly's food
// counter (objects_creatures.go) and the hourly Guano under it, with the clocks'
// start and each street's settled time (objects_guano.go), and rocks, resource nodes, trees and Wood
// Trees keep what was taken and when it comes back.
//
// -objects-file (default realtime-objects.json beside -secret-file; off:
// memory only) is the whole state, written through writeFileSynced within a
// second of a change, and at once when a tree is poisoned, cured or dies (a
// death credits a Wood Tree's planks, which must not happen twice). Who is
// swinging at a rock or digging a pile is not kept: those sessions end with
// the restart. An object whose street or id the layout (data/objects.json) no
// longer has, or whose kind changed, is dropped when the file is read.
//
// Timers are re-armed on the first connect after a start (resume), not when the
// module is built, so a death that came due while the server was down credits
// through the credits module, which is registered by then. Until someone
// connects nothing can see the objects, so nothing is different for anyone.

import (
	"encoding/json"
	"flag"
	"log"
	"maps"
	"math"
	"slices"
	"sort"
	"time"
)

var objectsFileFlag = flag.String("objects-file", "", "file that keeps the shared street objects: dead and poisoned trees, street Piggies, what was taken from rocks, nodes and trees (default: realtime-objects.json beside -secret-file; off: memory only)")

// objectsFileForTest lets a test give the module a state file; under go test the flag is ignored.
var objectsFileForTest string

// objRec is one touched object as the file keeps it. Times are Unix ms (0: none).
type objRec struct {
	Kind      string  `json:"k"`
	Chunks    int     `json:"chunks,omitempty"`
	Mega      bool    `json:"mega,omitempty"`
	NextMega  bool    `json:"nextMega,omitempty"`
	Units     int     `json:"units,omitempty"`
	ReadyAt   int64   `json:"readyAt,omitempty"`  // a Dust Trap's ready_time (objects_dust_trap.go)
	SprungAt  int64   `json:"sprungAt,omitempty"` // when it went down
	Petted    bool    `json:"petted,omitempty"`
	Watered   bool    `json:"watered,omitempty"`
	ResetAt   int64   `json:"resetAt,omitempty"`
	Fruit     int     `json:"fruit,omitempty"`
	Health    int     `json:"health,omitempty"`
	Maturity  int     `json:"maturity,omitempty"`
	Day       int64   `json:"day,omitempty"`
	WoodCount int     `json:"woodCount,omitempty"`
	WoodBy    []int64 `json:"woodBy,omitempty"`
	// A Wood Tree's care (trees.go woodCare): its counts, when its marks clear, each player's clocks.
	WoodPets    int             `json:"woodPets,omitempty"`
	WoodWaters  int             `json:"woodWaters,omitempty"`
	WoodReset   int64           `json:"woodReset,omitempty"`
	WoodPetAt   map[int64]int64 `json:"woodPetAt,omitempty"`
	WoodWaterAt map[int64]int64 `json:"woodWaterAt,omitempty"`
	PoisonEnd   int64           `json:"poisonEnd,omitempty"`
	PoisonBy    int64           `json:"poisonBy,omitempty"`
	Dead        bool            `json:"dead,omitempty"`
	DeadBy      int64           `json:"deadBy,omitempty"`
	Mood        int             `json:"mood,omitempty"`
	Hunger      int             `json:"hunger,omitempty"`
	Daily       bool            `json:"daily,omitempty"`
	Croak       bool            `json:"croak,omitempty"`
	TickAt      int64           `json:"tickAt,omitempty"`
	Petters     map[int64]int64 `json:"petters,omitempty"`
	Due         int64           `json:"due,omitempty"`
	// Street animals (objects_creatures.go) and a Piggy's nibbles: each player's uses on UsesDay,
	// today's tally, the path's lag and hold, a Chicken's egg, a Batterfly's food counter.
	Uses    map[int64]map[string]int `json:"uses,omitempty"`
	UsesDay int64                    `json:"usesDay,omitempty"`
	Tally   map[string]int           `json:"tally,omitempty"`
	Lag     int64                    `json:"lag,omitempty"`
	HoldEnd int64                    `json:"holdEnd,omitempty"`
	IncEgg  string                   `json:"incEgg,omitempty"`
	IncBy   int64                    `json:"incBy,omitempty"`
	IncEnd  int64                    `json:"incEnd,omitempty"`
	// G982: a Chicken's Pot Luck Day costume (objects_costumes.go).
	Costume string `json:"cos,omitempty"`
	Food    int    `json:"food,omitempty"`
	// The hourly Guano a Batterfly dropped (objects_guano.go), and where: [x, count, path clock].
	Guano int          `json:"guano,omitempty"`
	Piles [][3]float64 `json:"piles,omitempty"`
	// A street Piggy on its way to food (objects_pigs.go pigTrip), on its path's clock.
	Trip *pigTrip `json:"trip,omitempty"`
	// A street animal's name, who gave it and when (objects_pigs.go nameAnimal).
	Name    string `json:"name,omitempty"`
	Namer   int64  `json:"namer,omitempty"`
	NamedAt int64  `json:"namedAt,omitempty"`
	// G605: a Piggy off the street (objects_pigs_gone.go), its crops toward a Plop and the Plops to come.
	GoneDay int64 `json:"goneDay,omitempty"`
	// W147 (objects_life.go): life used up, and the songs that gave some back.
	LifeUsed int            `json:"lifeUsed,omitempty"`
	Sung     int            `json:"sung,omitempty"`
	GoneWhy  string         `json:"goneWhy,omitempty"`
	Crops    map[string]int `json:"crops,omitempty"`
	Plops    []plopEntry    `json:"plops,omitempty"`
}

type objFile struct {
	V       int                           `json:"v"`
	Streets map[string]map[string]*objRec `json:"streets"`
	// G605: each player's last capture per street (Unix ms), for the 42 "game days" (objects_pigs_gone.go).
	Captures map[string]map[int64]int64 `json:"captures,omitempty"`
	// The Batterflies' hourly Guano (objects_guano.go): when the clocks started and the time each
	// street's piles were last settled to (Unix ms). A file from before has neither: the clocks
	// start when it is first read.
	GuanoStart int64            `json:"guanoStart,omitempty"`
	GuanoAt    map[string]int64 `json:"guanoAt,omitempty"`
	// Each player's harvests of each street tree today (objects_harvests.go); another day's are dropped on load.
	Harvests *harvestRec `json:"harvests,omitempty"`
	// #930: each street's Fireflies let out of a jar (objects_fireflies.go).
	Flies map[string]*streetFlies `json:"flies,omitempty"`
	// I554: each street's Bog Sac Powder daily use & active 15-minute window (objects_bogsac.go).
	BogSac map[string]*bogSacRec `json:"bogSac,omitempty"`
}

func msOf(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func timeOf(ms int64) time.Time {
	if ms <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms)
}

func (o *objects) record(ob *liveObj) *objRec {
	r := &objRec{Kind: ob.spot.kind, Chunks: ob.chunks, Mega: ob.mega, NextMega: ob.nextMega, Units: ob.units,
		ReadyAt: msOf(ob.readyAt), SprungAt: msOf(ob.sprungAt),
		Petted: ob.petted, Watered: ob.watered, ResetAt: msOf(ob.resetAt), Fruit: ob.fruit, Health: ob.health,
		Maturity: ob.maturity, Day: ob.day, WoodCount: ob.woodCount, PoisonEnd: msOf(ob.poisonEnd), PoisonBy: ob.poisonBy,
		Dead: ob.dead, DeadBy: ob.deadBy, Mood: ob.mood, Hunger: ob.hunger, Daily: ob.daily, Croak: ob.croak,
		TickAt: msOf(ob.tickAt), Due: msOf(ob.due), UsesDay: ob.usesDay, Lag: ob.lag, HoldEnd: msOf(ob.holdEnd),
		IncEgg: ob.incEgg, IncBy: ob.incBy, IncEnd: msOf(ob.incEnd), Costume: ob.costume, Food: ob.food, Guano: ob.guano, Piles: pilesRecord(ob),
		Name: ob.userName, Namer: ob.namer, NamedAt: msOf(ob.namedAt), GoneDay: ob.goneDay, GoneWhy: ob.goneWhy, LifeUsed: ob.lifeUsed, Sung: ob.sung,
		Crops: maps.Clone(ob.crops), Plops: slices.Clone(ob.plops)}
	if ob.spot.kind == "tree" {
		r.ResetAt = ob.tendEnd // when its pet and water open again (trees.go)
	}
	if ob.trip != nil {
		t := *ob.trip
		r.Trip = &t
	}
	if len(ob.uses) > 0 {
		r.Uses = make(map[int64]map[string]int, len(ob.uses))
		for id, verbs := range ob.uses {
			r.Uses[id] = make(map[string]int, len(verbs))
			for verb, n := range verbs {
				r.Uses[id][verb] = n
			}
		}
	}
	if len(ob.tally) > 0 {
		r.Tally = make(map[string]int, len(ob.tally))
		for verb, n := range ob.tally {
			r.Tally[verb] = n
		}
	}
	for id := range ob.woodBy {
		r.WoodBy = append(r.WoodBy, id)
	}
	if ob.spot.kind == "wood" {
		c := ob.woodCare
		r.WoodPets, r.WoodWaters, r.WoodReset = c.pets, c.waters, c.resetAt
		r.WoodPetAt, r.WoodWaterAt = copyClocks(c.petAt), copyClocks(c.waterAt)
	}
	sort.Slice(r.WoodBy, func(i, j int) bool { return r.WoodBy[i] < r.WoodBy[j] })
	if len(ob.petters) > 0 {
		r.Petters = make(map[int64]int64, len(ob.petters))
		for id, day := range ob.petters {
			r.Petters[id] = day
		}
	}
	return r
}

// revive is a record back as a live object (no timers yet; resume arms them), or nil when it
// does not fit the spot any more.
func (o *objects) revive(spot *objSpot, r *objRec) *liveObj {
	if r == nil || r.Kind != spot.kind {
		return nil
	}
	clamp := func(v, lo, hi int) int { return min(hi, max(lo, v)) }
	ob := &liveObj{spot: spot, due: timeOf(r.Due)}
	switch spot.kind {
	case "rock":
		rule := o.w.rules.Rocks[spot.class]
		ob.chunks = clamp(r.Chunks, 0, max(rule.Chunks, o.w.rules.Mega.Chunks))
		ob.mega, ob.nextMega = r.Mega, r.NextMega
	case "node":
		rule := o.w.rules.Nodes[spot.class]
		ob.units = clamp(r.Units, rule.Min, rule.Max)
		ob.petted, ob.watered, ob.resetAt = r.Petted, r.Watered, timeOf(r.ResetAt)
		ob.readyAt, ob.sprungAt = timeOf(r.ReadyAt), timeOf(r.SprungAt)
	case "tree":
		ob.maturity = clamp(r.Maturity, 1, len(o.w.rules.Trants[spot.class]))
		ob.health = clamp(r.Health, 1, 10)
		ob.cap = o.w.capAt(spot.class, ob.maturity, ob.health)
		ob.fruit = clamp(r.Fruit, 0, ob.cap)
		ob.petted, ob.watered, ob.tendEnd, ob.day = r.Petted, r.Watered, r.ResetAt, r.Day
	case "wood":
		ob.maturity = clamp(r.Maturity, 0, 6)
		ob.woodCount = clamp(r.WoodCount, 0, 1)
		ob.day = r.Day
		// A file from before Wood Tree care had none: nothing counted, nobody waiting.
		ob.petted, ob.watered = r.Petted, r.Watered
		ob.woodCare = woodCare{pets: max(0, r.WoodPets), waters: max(0, r.WoodWaters), resetAt: max(0, r.WoodReset),
			petAt: copyClocks(r.WoodPetAt), waterAt: copyClocks(r.WoodWaterAt)}
		if ob.petted && ob.watered && ob.woodCare.resetAt == 0 {
			ob.petted, ob.watered = false, false
		}
		for _, id := range r.WoodBy {
			if ob.woodBy == nil {
				ob.woodBy = map[int64]bool{}
			}
			ob.woodBy[id] = true
		}
	case "pig":
		ob.lag, ob.holdEnd = max(0, r.Lag), timeOf(r.HoldEnd) // its shared path (G334)
		ob.mood = clamp(r.Mood, 0, pigMoodMax)
		ob.hunger = clamp(r.Hunger, 0, pigHungerMax)
		ob.petted, ob.daily, ob.croak = r.Petted, r.Daily, r.Croak
		ob.tickAt = timeOf(r.TickAt)
		if ob.tickAt.IsZero() {
			ob.tickAt = o.h.Now().Add(pigTick)
		}
		for id, day := range r.Petters {
			if ob.petters == nil {
				ob.petters = map[int64]int64{}
			}
			ob.petters[id] = day
		}
		if name := sanitizeAnimalName(r.Name); animalNameOK(name) {
			ob.userName, ob.namer, ob.namedAt = name, r.Namer, timeOf(r.NamedAt)
		}
		if r.GoneDay > 0 && (r.GoneWhy == "capture" || r.GoneWhy == "youth") {
			ob.goneDay, ob.goneWhy = r.GoneDay, r.GoneWhy
		}
		ob.crops, ob.plops = o.plopsFromRecord(r.Crops, r.Plops)
		if t := r.Trip; t != nil && t.Leg >= 0 && t.Eat >= 0 && t.Leg < 3_600_000 && t.Eat < 3_600_000 && spot.holds(t.X0) && spot.holds(t.X1) {
			// A walk that set out before its pen's walls held it is dropped: it is back on its path.
			trip := *t
			ob.trip = &trip
			ob.eatingFood = trip.Stack
		}
	case "chicken", "butterfly", "batterfly", "kitty", "crab", "dragon":
		ob.lag, ob.holdEnd = max(0, r.Lag), timeOf(r.HoldEnd)
		ob.food = max(0, r.Food)
		if spot.kind == "batterfly" {
			ob.guano = clamp(r.Guano, 0, guanoCap)
			ob.guanoPiles = pilesFromRecord(r.Piles, ob.guano, spot.x)
		}
		if name := sanitizeAnimalName(r.Name); animalNameOK(name) && nameSingle[spot.kind] != "" {
			ob.userName, ob.namer, ob.namedAt = name, r.Namer, timeOf(r.NamedAt)
		}
		if _, egg := o.w.rules.Incubate.Hatches[r.IncEgg]; egg && spot.kind == "chicken" && r.IncBy > 0 && r.IncEnd > 0 {
			ob.incEgg, ob.incBy, ob.incEnd = r.IncEgg, r.IncBy, timeOf(r.IncEnd)
		}
		if whole := animalLife[spot.kind]; whole > 0 {
			ob.lifeUsed, ob.sung = clamp(r.LifeUsed, 0, whole), max(0, r.Sung)
			if r.GoneDay > 0 && r.GoneWhy == "ascend" {
				ob.goneDay, ob.goneWhy = r.GoneDay, r.GoneWhy // its goodbye was over long ago
			}
		}
		if spot.kind == "chicken" && chickenCostumes[r.Costume] {
			ob.costume = r.Costume
		}
		ob.due = time.Time{}
	default:
		return nil
	}
	if spot.kind == "pig" || isCreature(spot.kind) {
		ob.usesDay = r.UsesDay
		for id, verbs := range r.Uses {
			for verb, n := range verbs {
				if n > 0 {
					if ob.uses == nil {
						ob.uses = map[int64]map[string]int{}
					}
					if ob.uses[id] == nil {
						ob.uses[id] = map[string]int{}
					}
					ob.uses[id][verb] = n
				}
			}
		}
		for verb, n := range r.Tally {
			if n > 0 {
				if ob.tally == nil {
					ob.tally = map[string]int{}
				}
				ob.tally[verb] = n
			}
		}
	}
	if spot.kind == "tree" || spot.kind == "wood" {
		ob.dead, ob.deadBy = r.Dead, r.DeadBy
		if ob.dead {
			ob.fruit, ob.petted, ob.watered, ob.tendEnd = 0, false, false, 0
		} else {
			ob.poisonEnd, ob.poisonBy = timeOf(r.PoisonEnd), r.PoisonBy
		}
		ob.due = time.Time{}
	}
	if spot.kind == "pig" {
		ob.due = time.Time{}
	}
	return ob
}

// load reads the state file into o.streets; resume arms the timers later.
func (o *objects) load() error {
	var f objFile
	ok, err := readStateFile("objects", o.path, &f)
	if err != nil || !ok {
		return err
	}
	n, dead, dropped := 0, 0, 0
	o.capturesLoad(f.Captures)
	o.harvestsLoad(f.Harvests)
	o.fliesLoad(f.Flies)
	o.bogSacLoad(f.BogSac)
	if f.GuanoStart > 0 {
		o.guanoStart = timeOf(f.GuanoStart)
		for street, at := range f.GuanoAt {
			if at > 0 && len(o.guanoSpots(street)) > 0 {
				if o.guanoAt == nil {
					o.guanoAt = map[string]time.Time{}
				}
				o.guanoAt[street] = timeOf(at)
			}
		}
	}
	for street, recs := range f.Streets {
		if partyInstance(street) {
			continue
		}
		if o.w.upgrades[street] != nil {
			// Its layout is the built upgrade's or its own: the first look settles it (objects_upgrades.go).
			o.laidFor[street] = laidUnknown
		}
		for id, r := range recs {
			spot := o.anySpot(street, id)
			if spot == nil {
				dropped++
				continue
			}
			ob := o.revive(spot, r)
			if ob == nil {
				dropped++
				continue
			}
			room := o.streets[street]
			if room == nil {
				room = map[string]*liveObj{}
				o.streets[street] = room
			}
			room[id] = ob
			n++
			if ob.dead {
				dead++
			}
		}
	}
	o.resumed = false
	log.Printf("objects %s: %d objects on %d streets (%d dead trees), %d dropped (not in the layout)", o.path, n, len(o.streets), dead, dropped)
	return nil
}

// resume re-arms what the file's objects were waiting for, once, on the first connect (or hook)
// after a start: a rock's respawn, a node's regrowth (the steps missed while the server was down
// are caught up), a Paper Tree's flag reset, a poison clock (a tree whose clock ran out dies now),
// the Piggies' tick (the missed ticks run) and the trees' new day.
func (o *objects) resume() {
	if o.resumed {
		return
	}
	o.resumed = true
	now := o.h.Now()
	streets := make([]string, 0, len(o.streets))
	for street := range o.streets {
		streets = append(streets, street)
	}
	sort.Strings(streets)
	trees, pigs := false, false
	for _, street := range streets {
		room := o.streets[street]
		ids := make([]string, 0, len(room))
		for id := range room {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			ob := room[id]
			switch ob.spot.kind {
			case "rock":
				if !ob.due.IsZero() {
					if d := ob.due.Sub(now); d > 0 {
						o.schedule(street, ob, d, o.respawnRock)
					} else {
						ob.due = time.Time{}
						o.respawnRock(street, ob)
					}
				}
			case "node":
				rule := o.w.rules.Nodes[ob.spot.class]
				if ob.spot.class == dustTrapClass {
					o.resumeTrap(street, ob, now)
					break
				}
				if !ob.due.IsZero() {
					due := ob.due
					for !due.After(now) && ob.units < rule.Max {
						ob.units++
						due = due.Add(o.regrowDelay(rule))
					}
					ob.due = time.Time{}
					if ob.units < rule.Max {
						o.schedule(street, ob, due.Sub(now), o.regrowNode)
					}
				}
				if !ob.resetAt.IsZero() {
					if d := ob.resetAt.Sub(now); d > 0 {
						o.armReset(street, ob, d)
					} else {
						ob.resetAt, ob.petted, ob.watered = time.Time{}, false, false
					}
				}
			case "tree", "wood":
				trees = trees || ob.spot.kind == "tree"
				if ob.spot.kind == "tree" && !ob.dead && !treeTendExpire(&ob.treeCore, now.UnixMilli()) && ob.tendEnd > 0 {
					o.armTend(street, ob)
				}
				if !ob.dead && !ob.poisonEnd.IsZero() {
					if d := ob.poisonEnd.Sub(now); d > 0 {
						o.armPoison(street, ob, d)
					} else {
						o.killTree(street, ob, ob.poisonBy)
					}
				}
				if ob.spot.kind == "wood" && !ob.dead && ob.maturity <= 0 && ob.poisonEnd.IsZero() {
					// Chopped to 0 before a restart: onDie still owed.
					o.armWoodDie(street, ob, 0)
				}
			case "pig":
				pigs = true
				// On its way to food when the server stopped: the trip carries on from its clock
				// (a step it missed while the server was down runs now).
				if ob.trip != nil {
					o.armTrip(street, ob)
				}
				// G605: Plops still to come carry on; a Piggy away keeps the day timer armed.
				o.resumePlops(street, ob)
				if ob.pigGone() {
					trees = true
				}
			case "butterfly":
				trees = trees || ob.ascended() // W147: the day timer brings it back
			case "chicken":
				trees = trees || ob.ascended()
				if ob.costume != "" {
					o.armCostumes() // G982: its costume falls off when Pot Luck Day ends
				}
				// A Chicken on an egg: it hatches when it was due (its owner is not here after a
				// restart until they connect again, so an egg due while the server was down is lost).
				if ob.incEgg != "" {
					if d := ob.incEnd.Sub(now); d > 0 {
						o.armIncubation(street, ob, d)
					} else {
						o.hatch(street, ob)
					}
				}
			}
		}
		for _, id := range ids {
			if ob := room[id]; ob != nil {
				o.forget(street, ob)
			}
		}
	}
	if trees {
		o.armDay()
	}
	if pigs {
		o.armPigs()
	}
}

// save writes the whole state now; false when it could not (it stays in memory).
func (o *objects) save() bool {
	if o.path == "" {
		return true
	}
	f := objFile{V: 1, Streets: map[string]map[string]*objRec{}, Captures: o.capturesRecord(), GuanoStart: msOf(o.guanoStart), Harvests: o.harvestsRecord(), Flies: o.fliesRecord(), BogSac: o.bogSacRecord()}
	for street, at := range o.guanoAt {
		if partyInstance(street) {
			continue
		}
		if f.GuanoAt == nil {
			f.GuanoAt = map[string]int64{}
		}
		f.GuanoAt[street] = msOf(at)
	}
	for street, room := range o.streets {
		if len(room) == 0 || partyInstance(street) {
			// A Party Space's objects live as long as the space, in memory only (objects_upgrades.go).
			continue
		}
		recs := make(map[string]*objRec, len(room))
		for id, ob := range room {
			recs[id] = o.record(ob)
		}
		f.Streets[street] = recs
	}
	if err := writeStateFuncSoon(o.path, func() ([]byte, error) {
		return json.Marshal(f)
	}); err != nil {
		log.Printf("objects %s: %v", o.path, err)
		return false
	}
	return true
}

// saveSoon writes within a second (a busy street changes often; one write a second is plenty).
func (o *objects) saveSoon() {
	if o.path == "" || o.saveAt {
		return
	}
	o.saveAt = true
	o.h.After(time.Second, func() {
		o.saveAt = false
		o.save()
	})
}

// saveNow writes at once (a poison, a cure, a death) and drops a write that was due.
func (o *objects) saveNow() {
	if o.path == "" {
		return
	}
	o.save()
}

// kept wraps a message handler: the file's timers are armed first, and a save follows.
func (o *objects) kept(fn func(cl *Client, frame json.RawMessage)) func(cl *Client, frame json.RawMessage) {
	return func(cl *Client, frame json.RawMessage) {
		o.resume()
		fn(cl, frame)
		o.saveSoon()
	}
}

// copyClocks copies a Wood Tree's per-player clocks (nil when empty).
func copyClocks(m map[int64]int64) map[int64]int64 {
	if len(m) == 0 {
		return nil
	}
	out := make(map[int64]int64, len(m))
	for id, at := range m {
		if id != 0 && at > 0 {
			out[id] = at
		}
	}
	return out
}

// pilesRecord is a Batterfly's Guano piles for the state file (nil with none).
func pilesRecord(ob *liveObj) [][3]float64 {
	if len(ob.guanoPiles) == 0 {
		return nil
	}
	return guanoPilesState(ob)
}

// pilesFromRecord reads a Batterfly's piles back, each whole and in bounds, so they hold its total
// Guano (guano): a state file from before the piles (one pile under its spot) lays the total at the
// spot, and piles that do not add up to it are laid there the same way.
func pilesFromRecord(rows [][3]float64, guano int, spotX float64) []guanoPile {
	var out []guanoPile
	sum := 0
	for _, r := range rows {
		n := int(r[1])
		if n <= 0 || math.IsNaN(r[0]) || math.IsInf(r[0], 0) || sum+n > guano {
			continue
		}
		out = append(out, guanoPile{x: r[0], n: n, c: max(0, int64(r[2]))})
		sum += n
	}
	if sum != guano {
		out = nil
		if guano > 0 {
			out = []guanoPile{{x: spotX, n: guano}}
		}
	}
	return out
}

package main

// A street's Chickens, Butterflies and Batterflies, part of the shared street objects (objects.go):
// in the original one npc_chicken, npc_butterfly or npc_batterfly item on the street was the same
// animal for everyone there, so where it is, what it is doing and what it remembers are shared.
// Ids are the client's spawn index on the street (data/objects.json from the game's
// tools/build-realtime-objects.mjs, the same index the Rook's keys use): chicken:<i> (game.js
// spawnChickens), butterfly:<i> (spawnButterflies: all flying since ticket 25; a resting spot still holds),
// batterfly:<i> (animal-husbandry-feature, batterfly:<i>), kitty:<i> (heli-kitties-feature) and
// crab:<i> (crabs-feature).
//
// Heli Kitties and Crabs (slice 2 of research/plans/street-animals-shared.md): in the original one
// npc_kitty_chicken or npc_crab item walked the street for everyone (npc_kitty_chicken.js
// startMoving, onPathing 1103-1113; npc_walkable roam). Now every page walks each on one path from
// the server's clock and its spot (the snapshot's "spots"), with the source's pauses rolled from a
// seed every page shares (the game's js/street-creatures.js kittyWalkAt, crabWalkAt), so the server
// keeps only lag and hold, as for a Chicken. A player at one holds it (wait), a pet holds a Heli
// Kitty for its sleep and a flatter, hug, insult or pinch holds a Crab for its menu wait (tendWalker),
// and the street sees it (obj_ev). What each verb gives stays the player's own, and so does a Crab's
// memory of the tunes it heard (Austin 2026-11-08: position only).
//
// Fire Dragons (dragon:<i>, slice 3) are walkers the same way (the game's dragonWalkAt), held by a
// pet; none is laid out yet (the made animal lives only in a draft zone, and zones are solo only).
//
// Where they are (the remake's own paths, shared): every client draws each animal on the same path
// from the same clock, so the server never moves them and an animal nobody touched costs nothing.
// A Chicken walks to and fro across its spot, a Butterfly or Batterfly flies at random over the
// whole street (the game's js/street-creatures.js has the paths). What the
// server keeps is when the path stood still: "lag", the ms the animal has spent held, and "hold",
// the ms it holds still from now, so path time is (now - lag), frozen while held. A verb that lands
// holds the animal for everyone, as the source stops it for the player at it (npc_chicken.js
// squeeze 774 stopMoving, onWaitStart 1630-1639; npc_butterfly.js onWaitStart 1513-1531, it hovers
// by the one player it waits for; npc_batterfly.js onWaitStart 1074-1081), and a Chicken sitting
// on an egg holds until it hatches (incubate 642-650: state 'sit'). Every "objs" frame carries
// "now" (server Unix ms) and the snapshot "creatures":true, so a client knows this server shares
// them and sets its clock.
//
// Departures from the source, on purpose: the source's Chicken walks edge to edge at 45 px/s
// (onCreate 1008-1023, onPathing 1168-1214); the remake keeps the 100 px patrol its solo game
// always drew, now on a shared clock. A Butterfly or Batterfly flies at random over the whole
// street in its band over the floor, as the source (flyAround 886-969; npc_batterfly.js
// 1039-1052), on a seeded path every page draws alike (lane flyk, 2026-11-24). Its pauses (onPause 1216-1277: every 6-14 s it stands or pecks 2-4 s and turns
// round half the time) are on that shared path too, rolled from a seed every page shares (the
// game's chickenWalkAt, lane CHICKWALK); its kicks into the air (onPlayerCollision 1299-1343) are
// each player's own decoration, not shared.
//
// What each animal remembers (shared) and what each player has (per player):
//   - Chicken (npc_chicken.js): one egg at a time, owned by the one player who asked (incubate
//     547-675: incubating, player_tsid, egg_class); while it sits it refuses squeeze ("What kind of
//     weirdo squeezes an incubating chicken?", 755-757), another egg ("Sorry, I've already got a bun
//     in the oven...", 605-613) and butter up (178-180, the client's). The egg is the ledger's to
//     take first (objects_uses.go, whole items), and at 60 s (onIncubationComplete 1049-1069) the
//     hatchling is credited to its owner if they are still on the street (else the egg is lost,
//     onPlayerExit 1365-1373), through credits.go ("take"). Twins (894-937, the upgrades) are the
//     owner's client's roll and go through the budget.
//   - Squeeze, massage and milk: each player's uses of each animal a game day
//     (inc_skill_packages.js package_intervals[class][day][pc.tsid] 695-719; the limits by Animal
//     Kinship rank, catalog_skill_packages.js ak_chicken_squeeze 222-334, ak_butterfly_massage
//     2-113, ak_butterfly_milk 114-221, the game's js/animal-kinship.js). The server keeps them per
//     player and animal and refuses past the limit, with the source's line. A missed success roll
//     uses nothing (finishSkillPackage 439-479: the roll comes first). Milk needs this player's own
//     massage of this Butterfly today (milk handler 734-735, massagers[pc.tsid]), or Animal Kinship
//     VI. The item each gives (Grain, Butterfly Milk: the package's bonus_amount at the player's
//     rank) is credited ("take"), so the save shows it outside the earning budget; a super harvest
//     and the AK V+ drop are the client's rolls and go through the budget, as a rock's bonus does.
//   - What everyone sees: how many times anyone squeezed, massaged or milked it today ("sq", "ms",
//     "mk"; the source has no flag for it, but everyone on the street saw the verb's animation, so
//     the street hears obj_ev "squeeze" | "massage" | "milk" with "by").
//   - Batterfly (npc_batterfly.js): its food counter is everyone's (feed 789-824: count x base_cost
//     from every feeder, reset when Guano drops; 15/50/100 make 1/2/3 Guano, the bonus cards 50 -> 3
//     and 80 -> 5). The food is the ledger's to take first (objects_uses.go), the server decides the
//     Guano from the shared counter, and the feeder is credited it ("take"). Feed has no limit
//     (707-851). Its hourly Guano (onInterval 1064-1072) is one pile under it for everyone
//     (objects_guano.go: "guano" in its state, the verb "pickup").
//   - Life points, and the end of them (W147): objects_life.go.
//   - Not kept: what a song gives the singer (its iMG and energy) and the crowding moods, which the
//     client runs as in solo.
//
// A street Piggy's nibble (objects_pigs.go) is held to the same per player daily limit
// (ak_piggy_nibble) and credits its Meat the same way.
// A street Piggy walks a shared path the same way (objects_pigs.go, G334): "lag" and "hold" on its
// state, "wait" while a player is at it, a landed verb holds it.
//
// Client to server (obj_act, as objects.go): verbs squeeze (chicken), massage, milk (butterfly),
// incubate with "c":"chicken_egg" (chicken), feed with "c" and "n" (batterfly, perks "guano1" /
// "guano2" for the bonus cards). "skill" is the player's Animal Kinship rank (animalkinship_<n>).
// "wait" (chicken, butterfly) holds it while the player is at it, with "at": the path's clock
// (server ms minus lag) where that player's screen stopped it (waitCreature).
//
// Server to client:
//
//	{"t":"objs","street":"GA5…","now":1730000000000,"objs":[{"id":"chicken:0","lag":3000,"hold":1200,"sq":2,
//	   "inc":{"egg":"chicken_egg","by":7,"in":41000}}]}
//	{"t":"obj_ok","req":4,"id":"butterfly:2","verb":"milk","roll":0.2,"success":true,"uses":1,"limit":1,…}
//	{"t":"obj_ok","req":5,"id":"batterfly:0","verb":"feed","guano":2,"use":{…},…}
//	{"t":"obj_ev","street":"GA5…","id":"chicken:0","ev":"squeeze","by":7}   (and "hatched", "lost")

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	// creatureHold is how long a landed verb holds the animal still for everyone (the verb's
	// pose: the source stops it while the player is at it, onWaitStart).
	creatureHold = 2500 * time.Millisecond
	// creatureWait is how long one "wait" holds a Chicken or Butterfly while a player is at it; the
	// page sends it again while its menu or a verb stays open (creatureWaitEvery in the game), so it
	// walks on a couple of seconds after the player leaves it (npc_chicken.js onWaitEnd 1621-1628),
	// wide enough to cover a slow connection's round trip without letting the animal snap ahead.
	creatureWait = 2500 * time.Millisecond
	// creatureWaitBack is how far back a "wait" or animal verb may set the path: the player's
	// screen stopped the animal when its menu opened, a trip to the server and a frame or two before
	// the message got here, so the hold starts where that screen stopped it (lane CHICKLOOP).
	creatureWaitBack = 4 * time.Second
	// batterflyChew: the Batterfly's chew sheet, 120 frames at 30 fps (animal-husbandry-feature).
	batterflyChew  = 4 * time.Second
	creatureReachX = pigReachX
	creatureReachY = pigReachY
)

// Copy from the source (refusals; the daily limit line is js/animal-kinship.js quoteAnimalKinship).
const (
	chickenSitting    = "What kind of weirdo squeezes an incubating chicken?"                                        // npc_chicken.js 756
	chickenBusy       = "Sorry, I've already got a bun in the oven. Come back when I have free space for more eggs." // 609
	chickenNotEgg     = "Chickens incubate eggs. That isn't one."
	butterflyNoWarmup = "What? No warmup? Massage this Butterfly first." // js/animal-kinship.js (npc_butterfly.js 743)
	batterflyNotFood  = "That isn't something a Batterfly eats."
)

// creatureVerbs is which verbs each kind takes, and the Animal Kinship package behind each.
var creatureVerbs = map[string]map[string]string{
	"chicken":   {"squeeze": "npc_chicken:squeeze", "incubate": ""},
	"butterfly": {"massage": "npc_butterfly:massage", "milk": "npc_butterfly:milk"},
	"batterfly": {"feed": ""},
}

// creatureItem is what a landed verb gives (js/animal-kinship.js performAnimalKinship).
var creatureItem = map[string]string{"squeeze": "grain", "milk": "milk_butterfly", "nibble": "meat"}

var creatureLabel = map[string]string{"chicken": "Chicken", "butterfly": "Butterfly", "batterfly": "Batterfly", "pig": "Piggy", "kitty": "Heli Kitty", "crab": "Crab", "dragon": "Fire Dragon"}

func isCreature(kind string) bool {
	return kind == "chicken" || kind == "butterfly" || kind == "batterfly" || kind == "kitty" || kind == "crab" || kind == "dragon"
}

// walker: a street animal that walks the whole run of its floor (a Heli Kitty, a Crab, a Fire
// Dragon), so a player may meet it anywhere along the street.
func walker(kind string) bool { return kind == "kitty" || kind == "crab" || kind == "dragon" }

// holdFor is a rule's hold (data/objects.json rules.holds), or def when the layout has none.
func (o *objects) holdFor(key string, def time.Duration) time.Duration {
	if ms := o.w.rules.Holds[key]; ms > 0 {
		return time.Duration(ms) * time.Millisecond
	}
	return def
}

// tendWalker is a verb on a Heli Kitty or a Crab (slice 2 of research/plans/street-animals-shared.md):
// what a player gets from it stays theirs (their client's rules, as in solo: a kitty's pet, a crab's
// flatter, hug, insult or pinch, and the crab's tune memory, which stays each player's own); the
// street sees it happen (obj_ev) and the animal stands still for everyone meanwhile, as the source
// stopped the one item for the player at it.
func (o *objects) tendWalker(ob *liveObj, m objAct) verdict {
	var hold time.Duration
	switch {
	case ob.spot.kind == "kitty" && m.Verb == "pet":
		hold = o.holdFor("kittyPet", 2810*time.Millisecond)
	case ob.spot.kind == "crab" && (m.Verb == "flatter" || m.Verb == "hug" || m.Verb == "insult" || m.Verb == "pinch"):
		hold = o.holdFor("crabVerb", 1500*time.Millisecond)
	case ob.spot.kind == "dragon" && m.Verb == "pet":
		// The made Fire Dragon (slice 3): a pet stops it 2 s to lean into your hand (js/fire-dragon.js).
		hold = o.holdFor("dragonPet", 2000*time.Millisecond)
	default:
		return refuse("bad_verb", "You can't do that to a "+creatureLabel[ob.spot.kind]+".")
	}
	// Rewind to the player's path clock when no hold is active (matching waitCreature), so a fast
	// click or a menu wait that expired in transit never shifts the walker forward when the verb lands.
	o.rewindCreature(ob, m.At)
	o.hold(ob, hold)
	return verdict{ok: true, ev: m.Verb}
}

// crabGift is a Crab's big gift, for its least recent tune once it knows 24 (the game's js/crabs.js "happy":
// 1000 iMG, 2,000 currants, full mood and energy). W316 (ours): once a game day for each Crab, for each player,
// by this server's day and kept through a restart (uses), so another device, an older save or a computer's
// clock put forward pays it no second time. The page asks before it pays and pays nothing on a refusal; the
// tunes themselves stay the page's rule. Nobody else sees anything and the Crab is not held.
func (o *objects) crabGift(ob *liveObj, user int64) verdict {
	o.creatureDay(ob)
	if ob.usesOf(user, "gift") >= 1 {
		return ob.overLimit(user, "gift", creatureLabel["crab"], 1)
	}
	ob.use(user, "gift")
	return verdict{ok: true, extra: map[string]any{"uses": 1, "limit": 1}}
}

// akRank is the Animal Kinship rank a skill string names (animalkinship_<n>, 0 for anything else).
func akRank(skill string) int {
	n, err := strconv.Atoi(strings.TrimPrefix(skill, "animalkinship_"))
	if err != nil || !strings.HasPrefix(skill, "animalkinship_") || n < 0 || n > 7 {
		return 0
	}
	return n
}

// akRow is the package's [interval_limit, success_rate, bonus_amount] at a rank.
func (o *objects) akRow(pkg string, rank int) (limit int, rate float64, amount int) {
	rows := o.w.rules.Ak[pkg]
	if len(rows) == 0 {
		return 1, 100, 0
	}
	row := rows[min(rank, len(rows)-1)]
	return int(row[0]), row[1], int(row[2])
}

// rollDay forgets the uses and tallies of an earlier game day.
func (o *objects) creatureDay(ob *liveObj) {
	if today := o.today(); ob.usesDay != today {
		ob.usesDay, ob.uses, ob.tally = today, nil, nil
	}
}

func (ob *liveObj) usesOf(user int64, verb string) int {
	return ob.uses[user][verb]
}

func (ob *liveObj) use(user int64, verb string) {
	if ob.uses == nil {
		ob.uses = map[int64]map[string]int{}
	}
	if ob.uses[user] == nil {
		ob.uses[user] = map[string]int{}
	}
	ob.uses[user][verb]++
	if ob.tally == nil {
		ob.tally = map[string]int{}
	}
	ob.tally[verb]++
}

// rewindCreature sets an unheld animal's path clock back to at (the server path clock where the
// player's screen stopped it), at most creatureWaitBack, never forward, and never while a hold is
// already active (someone else's hold, a verb, an egg). Call before hold so the hold freezes the
// animal where the player paused it even if a prior wait expired in transit on a slow connection.
func (o *objects) rewindCreature(ob *liveObj, at int64) {
	now := o.h.Now()
	if at > 0 && !ob.holdEnd.After(now) {
		if back := now.UnixMilli() - ob.lag - at; back > 0 && back <= creatureWaitBack.Milliseconds() {
			ob.lag += back
		}
	}
}

// hold stills the animal's path for d from now, for everyone (lag grows by the time held).
func (o *objects) hold(ob *liveObj, d time.Duration) {
	now := o.h.Now()
	end := now.Add(d)
	if ob.holdEnd.After(now) {
		if !end.After(ob.holdEnd) {
			return
		}
		ob.lag += end.Sub(ob.holdEnd).Milliseconds()
	} else {
		ob.lag += d.Milliseconds()
	}
	ob.holdEnd = end
}

// waitCreature is npc.js onInteractionStarting 1981-1990 and checkWaiting 1878-1900 for a shared
// Chicken, Butterfly or Piggy: while any player has it open (its menu, a verb on it) it stands still for
// everyone (npc_chicken.js onWaitStart 1630-1639 apiStopMoving; npc_butterfly.js onWaitStart
// 1513-1531; npc_batterfly.js onWaitStart 1074-1081), not only on that player's screen. Each "wait"
// holds it creatureWait from now and the street hears the new hold. A Batterfly too since it flies
// the whole street (lane flyk): before, its page never held it, and it flew on and jumped back.
//
// The source's Chicken stopped where it stood and walked on from there (npc_chicken.js onWaitStart
// 1635-1643, onWaitEnd 1626-1633 startMoving). The player's screen stopped it a trip earlier than
// the wait arrives, so "at" (the path's clock, server ms minus lag, when that screen stopped it)
// starts the hold there: the first wait of a hold moves the path's clock back to it, at most
// creatureWaitBack, never forward, and never while it is already held (someone else's hold, a verb,
// an egg: it already stands still for everyone). Then nobody's Chicken slides on when the menu
// closes (lane CHICKLOOP, Austin 2026-11-01: "I'm still seeing chickens jump around").
func (o *objects) waitCreature(street string, spot *objSpot, at int64) {
	ob := o.get(street, spot)
	before, lag := ob.holdEnd, ob.lag
	o.rewindCreature(ob, at)
	o.hold(ob, creatureWait)
	if !ob.holdEnd.Equal(before) || ob.lag != lag {
		o.broadcast(street, 0, ob)
	}
	o.forget(street, ob)
}

// rookedHold is how far ahead a rooked Chicken or Butterfly's hold runs: until it is revived, in
// practice (rookHoldCreature renews it long before it ends).
const rookedHold = 30 * 24 * time.Hour

// rookCreatureKey is the Rook's key for a shared street animal (js/rook-attack.js rookKeyFor: the
// class and the same spawn index), "" for an animal the Rook never rooks (a Batterfly).
func rookCreatureKey(spot *objSpot) string {
	switch spot.kind {
	case "chicken", "butterfly":
		_, n, _ := strings.Cut(spot.id, ":")
		return "npc_" + spot.kind + ":" + n
	case "pig":
		_, n, _ := strings.Cut(spot.id, ":")
		return "npc_piggy:" + n
	case "kitty":
		// A Heli Kitty (G593): npc_kitty_chicken includes items/include/rook.js (npc_kitty_chicken.js 1)
		// and lies rooked where it was struck like the others (onRooked 1239-1248, rookedCollision 1207-1210).
		_, n, _ := strings.Cut(spot.id, ":")
		return "npc_kitty_chicken:" + n
	}
	return ""
}

// rookHoldCreature keeps a shared Chicken, Butterfly, Piggy or Heli Kitty where the Rook struck it, for everyone, until
// it is revived, and lets it go on from that same point when it is. In the source a rooked animal is
// one item that stays where it is: include/rook.js rookAttack 53-63 fullStop, then the class's
// onRooked drops it to the platform line under it (npc_butterfly.js 1395-1404, npc_chicken.js
// 1397-1405 apiSetXY), and unRook 82-92 calls onRevived, which sets it off again from there
// (npc_butterfly.js 1390-1393 flyAround, npc_chicken.js 1393-1395 startMoving). Here every page
// draws the animal on its path from the server's clock, which ran on while the animal lay rooked,
// so a revived one turned up wherever its path had got to (Austin 2026-11-04: "when reviving
// animals, they seem to spawn randomly"). Now its path's clock stops when it is rooked (a hold
// rookedHold long, renewed while it stays rooked) and runs on from there when it is revived (or
// still holds for its egg). Asked of the Rook each time the object is read (get), so a restart, a
// state file or an older server's rooked animal settles too. Returns whether its path changed.
func (o *objects) rookHoldCreature(street string, ob *liveObj) bool {
	key := rookCreatureKey(ob.spot)
	if key == "" {
		return false
	}
	rooked := false
	if fn, ok := o.h.ProvidedLocked("rook.thingRooked").(func(string, string) bool); ok {
		rooked = fn(street, key)
	}
	now := o.h.Now()
	held := ob.holdEnd.Sub(now) > rookedHold/2
	if rooked == held {
		return false
	}
	// The path's clock now (server ms minus lag, frozen while held), kept across the change.
	at := now
	if ob.holdEnd.After(now) {
		at = ob.holdEnd
	}
	clock := at.UnixMilli() - ob.lag
	if rooked {
		ob.holdEnd = now.Add(rookedHold)
	} else {
		ob.holdEnd = now
		if ob.incEgg != "" && ob.incEnd.After(now) {
			ob.holdEnd = ob.incEnd
		}
	}
	ob.lag = max(0, ob.holdEnd.UnixMilli()-clock)
	return true
}

// rookCreature is the Rook's word that a shared animal was rooked or revived (rook.go wingBeat,
// revive): its path stops or runs on (rookHoldCreature) and everyone on the street is told. False
// when the id names no Chicken, Butterfly, Piggy or Heli Kitty there.
func (o *objects) rookCreature(street, id string) bool {
	o.resume()
	spot := o.spotOf(street, id)
	if spot == nil || rookCreatureKey(spot) == "" {
		return false
	}
	ob := o.get(street, spot) // settles the hold (rookHoldCreature)
	o.broadcast(street, 0, ob)
	o.forget(street, ob)
	o.saveSoon()
	return true
}

// rookedCreatures is the street's rooked animals (Chickens, Butterflies, Piggies, Heli Kitties) that nobody has touched yet (not in
// o.streets), sorted: a snapshot carries their stopped paths too.
func (o *objects) rookedCreatures(street string, spots map[string]*objSpot) []string {
	fn, ok := o.h.ProvidedLocked("rook.thingRooked").(func(string, string) bool)
	if !ok {
		return nil
	}
	var out []string
	for id, spot := range spots {
		if key := rookCreatureKey(spot); key != "" && o.streets[street][id] == nil && fn(street, key) {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

func (o *objects) creatureFresh(ob *liveObj) bool {
	return ob.lifeUsed == 0 && ob.goneDay == 0 && ob.lag == 0 && !ob.holdEnd.After(o.h.Now()) && ob.incEgg == "" && ob.costume == "" && ob.food == 0 && ob.guano == 0 && ob.userName == "" &&
		(ob.usesDay != o.today() || (len(ob.uses) == 0 && len(ob.tally) == 0))
}

func (o *objects) creatureState(ob *liveObj) map[string]any {
	now := o.h.Now()
	m := map[string]any{"id": ob.spot.id, "lag": ob.lag, "hold": int64(0)}
	if ob.holdEnd.After(now) {
		m["hold"] = ob.holdEnd.Sub(now).Milliseconds()
	}
	today := ob.usesDay == o.today()
	tally := func(key, verb string) {
		if today && ob.tally[verb] > 0 {
			m[key] = ob.tally[verb]
		}
	}
	switch ob.spot.kind {
	case "chicken":
		tally("sq", "squeeze")
		if ob.incEgg != "" {
			m["inc"] = map[string]any{"egg": ob.incEgg, "by": ob.incBy, "in": max(1, ob.incEnd.Sub(now).Milliseconds())}
		}
		if ob.costume != "" {
			m["cos"] = ob.costume // G982: its Pot Luck Day costume (objects_costumes.go)
		}
	case "butterfly":
		tally("ms", "massage")
		tally("mk", "milk")
	case "batterfly":
		m["food"] = ob.food
		if ob.guano > 0 {
			m["guano"] = ob.guano            // its Guano on the street (objects_guano.go)
			m["piles"] = guanoPilesState(ob) // where: [x, n, path clock]
		}
	}
	if ob.userName != "" {
		o.nameState(ob, m)
	}
	o.lifeState(ob, m) // W147 (objects_life.go)
	return m
}

// creatureReach is how far from its spot a player may act on it: a walker crosses the whole street;
// a flyer the whole street, up and down too (G755, #331). Its spot is the planner's point, but every
// page draws it along the flight floor, its lift (90 to 134 px) over the floor under it (the game's
// js/street-creatures.js flyerAt, game.js spawnButterflies): on Larceny Ladder (GCR12SD8J4K1PCV) the
// spots are 512 and 789 px down and the Butterflies fly at about 1,880 and 1,837, over a bottom floor
// near 1,970, so a player under the Butterfly they saw was "far" and the refused wait let it fly on:
// it jumped. The source measured from where the animal
// was (npc_butterfly.js checkWaiting 1588, distanceFromPlayer within config.verb_radius); the server
// keeps no flyer's place, so it takes the player's page for it, as it does sideways.
//
// A Batterfly the same (lane flyk, 2026-11-24): every page now flies it at random over the whole
// street in the 400 px over the floor (npc_batterfly.js flyAround 1039-1052, the game's
// js/street-creatures.js flierAt), so a player under it may be a street's width from its spot. A
// pickup is measured from the Guano pile asked for, where it fell (objects_guano.go, handleAct).
func creatureReach(spot *objSpot) (float64, float64) {
	if spot.fly || spot.kind == "batterfly" {
		return math.Inf(1), math.Inf(1)
	}
	if walker(spot.kind) || spot.penned {
		return math.Inf(1), math.Inf(1)
	}
	return creatureReachX, creatureReachY
}

// tendCreature decides squeeze, massage and milk (incubate and a Batterfly's feed ask the ledger
// first: askIncubate, askBatterfly).
func (o *objects) tendCreature(street string, ob *liveObj, m objAct, perks map[string]bool, user int64) verdict {
	kind := ob.spot.kind
	if kind == "crab" && m.Verb == "gift" {
		return o.crabGift(ob, user)
	}
	if walker(kind) {
		return o.tendWalker(ob, m)
	}
	if kind == "butterfly" && m.Verb == "sing_to" {
		return o.singTo(ob, m, user) // W147 (objects_life.go)
	}
	pkg, ok := creatureVerbs[kind][m.Verb]
	if !ok || pkg == "" {
		return refuse("bad_verb", "You can't do that to a "+creatureLabel[kind]+".")
	}
	o.creatureDay(ob)
	if kind == "chicken" && ob.incEgg != "" {
		return refuse("sitting", chickenSitting)
	}
	rank := akRank(m.Skill)
	limit, rate, amount := o.akRow(pkg, rank)
	if ob.usesOf(user, m.Verb) >= limit {
		return ob.overLimit(user, m.Verb, creatureLabel[kind], limit)
	}
	if m.Verb == "milk" && rank < 6 && !perks["ak6"] && ob.usesOf(user, "massage") < 1 {
		return refuse("needs_massage", butterflyNoWarmup)
	}
	roll := o.roll()
	o.rewindCreature(ob, m.At)
	o.hold(ob, creatureHold)
	if roll*100 >= rate {
		return verdict{ok: true, extra: map[string]any{"roll": roll, "success": false}}
	}
	ob.use(user, m.Verb)
	v := verdict{ok: true, extra: map[string]any{"roll": roll, "success": true, "uses": ob.usesOf(user, m.Verb), "limit": limit}}
	if c := creatureItem[m.Verb]; c != "" {
		v.got = creditItem(c, amount)
	}
	if o.useLife(street, ob, m.Verb) {
		v.extra["ascend"] = true // W147: its last (objects_life.go)
	}
	v.ev = m.Verb
	return v
}

// overLimit refuses a verb this player has had the day's limit of, and says the count ("uses",
// "limit"), so a page whose own count fell behind greys the verb (#1721).
func (ob *liveObj) overLimit(user int64, verb, label string, limit int) verdict {
	v := refuse("daily_limit", dailyLimitLine(verb, label, limit))
	v.extra = map[string]any{"uses": ob.usesOf(user, verb), "limit": limit}
	return v
}

// usesSnapshot puts this player's own uses today of the street's animals on their snapshot,
// "used": {"chicken:0": {"squeeze": 4}} with "usedDay": the menu's count after a reload or on
// another device (#1721; the trees' harvests do the same, harvestSnapshot).
func (o *objects) usesSnapshot(msg map[string]any, who int64, street string) {
	today := o.today()
	mine := map[string]map[string]int{}
	for id, ob := range o.streets[street] {
		if ob.usesDay != today || len(ob.uses[who]) == 0 {
			continue
		}
		verbs := make(map[string]int, len(ob.uses[who]))
		for verb, n := range ob.uses[who] {
			verbs[verb] = n
		}
		mine[id] = verbs
	}
	if len(mine) > 0 {
		msg["used"], msg["usedDay"] = mine, today
	}
}

// dailyLimitLine is js/animal-kinship.js quoteAnimalKinship's (npc_chicken.js 763, npc_butterfly.js 709-718).
func dailyLimitLine(verb, label string, limit int) string {
	times := "times"
	if limit == 1 {
		times = "time"
	}
	return "You can only " + verb + " this " + label + " " + strconv.Itoa(limit) + " " + times + " per game day."
}

// askIncubate is "request incubation" on a Chicken: its refusals first, then the ledger takes the
// egg, then the Chicken sits on it for everyone until it hatches (npc_chicken.js 547-675).
func (o *objects) askIncubate(cl *Client, m objAct, street string, spot *objSpot) {
	ob := o.get(street, spot)
	before := o.state(ob)
	hatch, isEgg := o.w.rules.Incubate.Hatches[m.C]
	switch {
	case ob.incEgg != "":
		o.finishAct(cl, m, street, ob, before, refuse("busy", chickenBusy))
		return
	case !isEgg || hatch == "":
		o.finishAct(cl, m, street, ob, before, refuse("not_egg", chickenNotEgg))
		return
	}
	o.uses.ask(cl, m.C, 1, func(use map[string]any, code, message string) {
		ob := o.get(street, spot)
		before := o.state(ob)
		if code != "" {
			o.finishAct(cl, m, street, ob, before, refuse(code, message))
			return
		}
		if ob.ascended() {
			// W147: its life ended while the ledger was asked: the egg goes back.
			if use != nil {
				o.uses.giveBack(use, cl.ID())
			}
			o.finishAct(cl, m, street, ob, before, refuse("gone", creatureTextGone))
			return
		}
		if ob.incEgg != "" {
			// "Too slow! Someone else got to me first." (636-640): the egg the ledger took stays used,
			// as the source took it only once it sat; here the ledger already has, so it is the player's
			// loss only if the race is lost in the instant the ledger answered.
			o.finishAct(cl, m, street, ob, before, refuse("busy", "Too slow! Someone else got to me first."))
			return
		}
		o.rewindCreature(ob, m.At)
		o.startIncubation(street, ob, m.C, cl.ID(), time.Duration(o.w.rules.Incubate.Ms)*time.Millisecond)
		v := verdict{ok: true, ev: "incubate"}
		if use != nil {
			v.extra = map[string]any{"use": use}
		}
		o.finishAct(cl, m, street, ob, before, v)
	})
}

func (o *objects) startIncubation(street string, ob *liveObj, egg string, by int64, d time.Duration) {
	ob.incEgg, ob.incBy, ob.incEnd = egg, by, o.h.Now().Add(d)
	o.hold(ob, d)
	o.armIncubation(street, ob, d)
}

func (o *objects) armIncubation(street string, ob *liveObj, d time.Duration) {
	if ob.incStop != nil {
		ob.incStop()
	}
	ob.incStop = o.h.After(max(0, d), func() {
		ob.incStop = nil
		o.hatch(street, ob)
		o.saveSoon()
	})
}

// hatch is onIncubationComplete (npc_chicken.js 1049-1069): the owner still on the street gets the
// hatchling (credited), else the egg is lost (onPlayerExit 1365-1373).
func (o *objects) hatch(street string, ob *liveObj) {
	if ob.incEgg == "" {
		return
	}
	egg, by := ob.incEgg, ob.incBy
	ob.incEgg, ob.incBy, ob.incEnd = "", 0, time.Time{}
	ev, last := "lost", false
	if cl := o.h.ClientLocked(by); cl != nil && cl.Online() && cl.Street() == street {
		ev = "hatched"
		creditLocked(o.h, by, "take", creditItem(o.w.rules.Incubate.Hatches[egg], 1))
		last = o.useLife(street, ob, "hatch") // W147: ten of its life (objects_life.go)
	}
	o.broadcast(street, 0, ob)
	msg := map[string]any{"t": "obj_ev", "street": street, "id": ob.spot.id, "ev": ev, "by": by, "c": egg}
	if last {
		msg["ascend"] = true
	}
	o.h.BroadcastStreetLocked(street, msg, 0)
	o.forget(street, ob)
}

// batterflyGuano is npc_batterfly.js feed 789-824: the Guano a food counter releases.
func batterflyGuano(counter int, perks map[string]bool) int {
	switch {
	case perks["guano2"] && counter >= 80:
		return 5
	case counter >= 100 || (perks["guano1"] && counter >= 50):
		return 3
	case counter >= 50:
		return 2
	case counter >= 15:
		return 1
	}
	return 0
}

// askBatterfly is feeding a Batterfly: the ledger takes the food, then the shared counter decides
// the Guano, which the feeder is credited.
func (o *objects) askBatterfly(cl *Client, m objAct, street string, spot *objSpot, perks map[string]bool) {
	ob := o.get(street, spot)
	before := o.state(ob)
	food, isFood := pigFoods[m.C]
	if !isFood || m.N < 1 || m.N > food.Max {
		o.finishAct(cl, m, street, ob, before, refuse("not_food", batterflyNotFood))
		return
	}
	o.uses.ask(cl, m.C, m.N, func(use map[string]any, code, message string) {
		ob := o.get(street, spot)
		before := o.state(ob)
		if code != "" {
			o.finishAct(cl, m, street, ob, before, refuse(code, message))
			return
		}
		ob.food += m.N * food.Cost
		guano := batterflyGuano(ob.food, perks)
		if guano > 0 {
			ob.food = 0
		}
		o.rewindCreature(ob, m.At)
		o.hold(ob, batterflyChew)
		v := verdict{ok: true, ev: "feed", got: creditItem("guano", guano), extra: map[string]any{"guano": guano}}
		if use != nil {
			v.extra["use"] = use
		}
		o.finishAct(cl, m, street, ob, before, v)
	})
}

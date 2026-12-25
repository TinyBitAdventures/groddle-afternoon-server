package main

// A street Chicken's or Butterfly's life (W147, Austin 2026-12-25: "as in Glitch"), part of the shared
// street animals (objects_creatures.go). In the original npc_chicken had 2,000 life points and
// npc_butterfly 400 (instanceProps.life_points). A squeeze took 1 (npc_chicken.js onSqueezeComplete 1436),
// an egg hatched 10 (doneIncubating 926), a milking by hand 2 (npc_butterfly.js onMilkComplete 1212), from
// whoever did it: one animal, one life. At the end it "ascends to a higher plane": whoever did it got 50
// iMG, it said goodbye, went up in a puff 5.5 s on and was gone at 6 s, leaving nothing
// (removeLifePoints, npc_chicken.js 1641-1672, npc_butterfly.js 1533-1562). Singing to a Butterfly gave 1
// back (2 from Animal Kinship III, 3 from VI), never past 400, for the first hundred times it helped
// (verbs.sing_to 641-655, addLifePoints 837-856).
//
// On a public street nothing was taken while the animal was the only one of its class there (1649-1653),
// so a street always kept its last one. The same here, counting the street's own that are not away.
//
// Kept as what is used up ("lifeUsed"), so every animal had its whole life when this server started.
//
// Ours: the source never brought a street animal back. Here it is back at the next game day, a new one (no
// name, a whole life), as street Piggies (G605, objects_pigs_gone.go) and crowded-out animals (G82) are.
//
// The server decides it all: a use is taken only as a verb lands (tendCreature: the player's daily limit,
// the massage first, the egg), so a request sent again takes nothing and pays nothing, and the use that
// ends the life is one answer to one player ("ascend": true on obj_ok, or on the hatch's obj_ev), which
// pays that page's 50 iMG. From then every verb on it is refused as gone.
//
// Server to client, on a Chicken's or Butterfly's state: "gone": true, and "going": ms until it leaves
// (the goodbye and the puff play in it; absent when it has left already).

import (
	"log"
	"time"
)

const (
	ascendAfter = 6 * time.Second // npc_chicken.js 1667 apiSetTimer('leave', 6000)
	singLimit   = 1               // npc_butterfly.js 574
	singCount   = 100             // 649: only the first hundred that helped give life

	creatureTextGone = "It has gone to a higher plane."                   // ours
	singTextLimit    = "You already sang to this Butterfly enough today." // npc_butterfly.js 575
)

// animalLife is each kind's whole life; lifeCost what a verb takes of it.
var (
	animalLife = map[string]int{"chicken": 2000, "butterfly": 400}
	lifeCost   = map[string]int{"squeeze": 1, "milk": 2, "hatch": 10}
)

// ascended: its life is over, and it is off the street until the next game day.
func (ob *liveObj) ascended() bool {
	return ob.goneDay > 0 && ob.goneWhy == "ascend"
}

// othersOf: is another of its class on the street, here still (countItemClass > 1, npc_chicken.js 1650)?
func (o *objects) othersOf(street string, ob *liveObj) bool {
	for id, spot := range o.spots(street) {
		if spot.kind != ob.spot.kind || id == ob.spot.id {
			continue
		}
		if other := o.streets[street][id]; other == nil || !other.ascended() || o.today() > other.goneDay {
			return true
		}
	}
	return false
}

// useLife is removeLifePoints for a verb that landed; true when it was the last of it.
func (o *objects) useLife(street string, ob *liveObj, verb string) bool {
	whole, cost := animalLife[ob.spot.kind], lifeCost[verb]
	if whole == 0 || cost == 0 || ob.ascended() || !o.othersOf(street, ob) {
		return false
	}
	if ob.lifeUsed += cost; ob.lifeUsed < whole {
		return false
	}
	now := o.h.Now()
	ob.goneDay, ob.goneWhy, ob.goneAt = o.today(), "ascend", now.Add(ascendAfter)
	o.hold(ob, ascendAfter) // it stays where the puff is
	o.armDay()
	log.Printf("objects: %s on %s ascended until the next game day", ob.spot.id, street)
	return true
}

// creatureBackIfDue is a new animal in its place once the game day has turned; true when it came now.
func (o *objects) creatureBackIfDue(ob *liveObj) bool {
	if !ob.ascended() || o.today() <= ob.goneDay || ob.goneAt.After(o.h.Now()) {
		return false
	}
	ob.goneDay, ob.goneWhy, ob.goneAt = 0, "", time.Time{}
	ob.lifeUsed, ob.sung = 0, 0
	ob.userName, ob.namer, ob.namedAt = "", 0, time.Time{}
	ob.uses, ob.tally, ob.usesDay = nil, nil, 0
	ob.costume = ""
	return true
}

// lifeState puts the animal's leaving on its state.
func (o *objects) lifeState(ob *liveObj, m map[string]any) {
	if !ob.ascended() {
		return
	}
	m["gone"] = true
	if left := ob.goneAt.Sub(o.h.Now()); left > 0 {
		m["going"] = left.Milliseconds()
	}
}

// singTo is a player's song to a Butterfly: the song is the player's own (their page's rules, its iMG and
// energy); the life it gives is the Butterfly's, everyone's, so it is given here, once a game day a player.
func (o *objects) singTo(ob *liveObj, m objAct, user int64) verdict {
	o.creatureDay(ob)
	if ob.usesOf(user, "sing_to") >= singLimit {
		return refuse("daily_limit", singTextLimit)
	}
	ob.use(user, "sing_to")
	if give := 1 + akRank(m.Skill)/3; ob.sung < singCount && ob.lifeUsed > 0 { // 641-655: 1, 2 from III, 3 from VI
		ob.lifeUsed = max(0, ob.lifeUsed-give)
		ob.sung++
	}
	return verdict{ok: true}
}

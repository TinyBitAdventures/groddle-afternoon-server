package main

import "math"

// Walls that stop animals and not players. The original's walls say apart what stops a player
// (pc_perm) and what stops an item (item_perm, Wall.as 35-41), and every animal is an item: a
// garden's animal pen is one such wall, one-way, that players walk through. The game seats the
// Piggies and Chickens behind it (js/street-ecology.js seatPennedAnimals) and writes each Piggy's
// own side of the walls beside its place (data/objects.json, tools/build-realtime-objects.mjs), so
// this server needs no walls of its own: a Piggy walks, and goes for food, only between them.
//
// Nothing saved changes: a Piggy or Chicken is saved by its number, not its place, so one with a
// name or hungry since before the pens is the same one, now inside. A Chicken's place is each page's
// own, and a page from before the pens still draws it where it stood: on those streets its verbs
// take no reach check (creatureReach), as a Butterfly's and a Heli Kitty's do not.

// holds is whether x is on a spot's own side of the walls that stop animals (anywhere, without any).
func (s *objSpot) holds(x float64) bool {
	return (s.lo == 0 && s.hi == 0) || (x > s.lo && x < s.hi)
}

// inside is x moved to the spot's own side of its walls, half a Piggy's body off them.
func (s *objSpot) inside(x float64) float64 {
	if s.lo == 0 && s.hi == 0 {
		return x
	}
	const pad = 30
	return math.Min(s.hi-pad, math.Max(s.lo+pad, x))
}

// foodInside is the nearest food on the ground a Piggy can reach on its own side of the walls
// (drops.go food picks the nearest of all).
func (o *objects) foodInside(street string, ob *liveObj) (string, float64) {
	m, _ := o.h.ProvidedLocked("drops.self").(*drops)
	if m == nil {
		return "", 0
	}
	x := o.pigX(street, ob)
	best, at := "", 0.0
	for _, s := range m.byStreet[street] {
		if s == nil || !ob.spot.holds(s.X) {
			continue
		}
		id, sx := m.food(street, s.ID, x, ob.spot.y, pigReachX, pigEatDY)
		if id == "" {
			continue
		}
		if d, b := math.Abs(sx-x), math.Abs(at-x); best == "" || d < b || (d == b && id < best) {
			best, at = id, sx
		}
	}
	return best, at
}

package main

// Each player's harvests of each street tree, a game day at a time (Austin 2026-12-07, as Glitch:
// include/trants.js performHarvest 214-226 kept harvest intervals per player, per tree, per game
// day, on the server). Before this the only count was the one in the player's own save, so a
// cleared save or a second device harvested the same tree again the same day.
//
// - A trant's harvest (objects.go actOn) is refused once this player has had the day's limit from
//   that tree: the fruit first, then the limit (performHarvest 233-243, as patches.go does for a
//   shared Patch tree), with the source's line "You can only harvest from each tree 1 time per
//   game day." ("daily_limit"). Both answers carry "harvests" (this player's count today) and
//   "limit".
// - The limit is rules.harvestLimit by Arborology rank (catalog_skill_packages.js gardening_harvest
//   interval_limit: 1, twice from Arborology II). The rank is the page's word ("skill" on obj_act):
//   this server does not see a player's skills (the save is the site's, and no signed rank comes
//   here for Arborology; radiance.go's watch token is the one signed skill read today). An unknown
//   word is no_skill, and the table's most is 2, so a page that lies gets at most two a day from a
//   tree, never more. A rank the site signs from the save (as Radiance.php does) is the next step.
// - The day is the game's (objects.go today: the Dametime midnight the page's own reset uses).
//   Only today is kept: an older day is dropped as it is read, at the day turn (rollDay) and when
//   the state file is loaded.
// - The counts live in the objects state file ("harvests": {"day", "by": {player: {street|id: n}}}),
//   so a restart keeps them.
// - The street snapshot (obj_sync's "objs") carries this player's counts for that street's trees,
//   "harvested": {"tree:3": 1} with "harvestDay", so the page's menu padlocks a tree it harvested
//   on another device or before a reload. One small map per street join.
//
// The page pays a harvest at once from its own count and asks here alongside
// (features/street-objects-feature.js): a refusal takes the fruit back from the pack. Fruit already
// gone from the pack is not taken (no count goes below zero); the page says so with obj_note, and
// it is logged here:
//
//	{"t":"obj_note","id":"tree:3","verb":"harvest","c":"cherry","n":3}

import (
	"encoding/json"
	"fmt"
	"log"
	"strings"
)

// harvestLog is today's harvests: player -> "street|tree:<i>" -> harvests on day.
type harvestLog struct {
	day int64
	by  map[int64]map[string]int
}

// harvestRec is the state file's copy of harvestLog.
type harvestRec struct {
	Day int64                    `json:"day"`
	By  map[int64]map[string]int `json:"by"`
}

func harvestKey(street, id string) string { return street + "|" + id }

// harvestDay drops counts from a day before today.
func (o *objects) harvestDay() {
	if today := o.today(); o.harvests.day != today {
		o.harvests = harvestLog{day: today}
	}
}

// harvestLimit is the day's limit for an Arborology rank word, no_skill for any other word.
func (o *objects) harvestLimit(skill string) int {
	if n, ok := o.w.rules.HarvestLimit[skill]; ok && n > 0 {
		return n
	}
	return max(1, o.w.rules.HarvestLimit["no_skill"])
}

// harvestLine is include/trants.js performHarvest 223-224 (js/trants.js canHarvestTrant).
func harvestLine(limit int) string {
	times := "time"
	if limit > 1 {
		times = "times"
	}
	return fmt.Sprintf("You can only harvest from each tree %d %s per game day.", limit, times)
}

// harvestsOf is who's harvests of the tree today.
func (o *objects) harvestsOf(who int64, street, id string) int {
	o.harvestDay()
	return o.harvests.by[who][harvestKey(street, id)]
}

// harvestTree is a trant's harvest with this player's limit: the fruit first (treeHarvest's
// "empty"), then the day's limit, then the take.
func (o *objects) harvestTree(street string, ob *liveObj, skill string, who int64) verdict {
	limit := o.harvestLimit(skill)
	id := ob.spot.id
	n := o.harvestsOf(who, street, id)
	if ob.fruit > 0 && n >= limit {
		log.Printf("objects: %d refused a harvest of %s %s over the limit (%d of %d today)", who, street, id, n, limit)
		v := refuse("daily_limit", harvestLine(limit))
		v.extra = map[string]any{"harvests": n, "limit": limit}
		return v
	}
	v := o.w.treeHarvest(&ob.treeCore, ob.spot.class, skill)
	if !v.ok {
		v.extra = map[string]any{"harvests": n, "limit": limit}
		return v
	}
	if o.harvests.by == nil {
		o.harvests.by = map[int64]map[string]int{}
	}
	mine := o.harvests.by[who]
	if mine == nil {
		mine = map[string]int{}
		o.harvests.by[who] = mine
	}
	mine[harvestKey(street, id)] = n + 1
	v.extra["harvests"], v.extra["limit"] = n+1, limit
	return v
}

// harvestSnapshot puts this player's harvests today of the street's trees on its snapshot.
func (o *objects) harvestSnapshot(msg map[string]any, who int64, street string) {
	o.harvestDay()
	prefix := street + "|"
	mine := map[string]int{}
	for key, n := range o.harvests.by[who] {
		if id, ok := strings.CutPrefix(key, prefix); ok && n > 0 {
			mine[id] = n
		}
	}
	if len(mine) > 0 {
		msg["harvested"], msg["harvestDay"] = mine, o.harvests.day
	}
}

// handleNote is the page's word that a refused harvest's fruit had already left the pack (eaten,
// given, sold): nothing is taken below zero, and the server's log keeps it.
func (o *objects) handleNote(cl *Client, frame json.RawMessage) {
	var m struct {
		ID   string `json:"id"`
		Verb string `json:"verb"`
		C    string `json:"c"`
		N    int    `json:"n"`
	}
	if json.Unmarshal(frame, &m) != nil || m.Verb != "harvest" || !objIDRe.MatchString(m.ID) || len(m.C) > 64 || m.N < 1 || m.N > tradeSlotMax || !o.allow(cl) {
		return
	}
	log.Printf("objects: %d kept %d %s from a refused harvest of %s %s (already out of the pack)", cl.ID(), m.N, m.C, cl.Street(), m.ID)
}

// harvestsRecord is the state file's copy (nil when there is nothing for today).
func (o *objects) harvestsRecord() *harvestRec {
	o.harvestDay()
	if len(o.harvests.by) == 0 {
		return nil
	}
	by := make(map[int64]map[string]int, len(o.harvests.by))
	for who, mine := range o.harvests.by {
		if len(mine) == 0 {
			continue
		}
		cp := make(map[string]int, len(mine))
		for k, n := range mine {
			cp[k] = n
		}
		by[who] = cp
	}
	return &harvestRec{Day: o.harvests.day, By: by}
}

// harvestsLoad takes the state file's counts when they are today's.
func (o *objects) harvestsLoad(r *harvestRec) {
	o.harvests = harvestLog{day: o.today()}
	if r == nil || r.Day != o.harvests.day {
		return
	}
	o.harvests.by = r.By
}

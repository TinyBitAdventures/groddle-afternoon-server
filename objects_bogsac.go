package main

import (
	"encoding/json"
	"log"
	"time"
)

// Bog Sac Powder (I554): a Fertilidust-style powder that triples Mortar Barnacle and Jellisac
// harvest yields on the current street for 15 minutes, limited to once per street per UTC day.
// Server-authoritative: validates at least one target node on the street, enforces the daily
// per-street lock (with an in-flight guard against concurrent uses), consumes 1 charge of
// bog_sac_powder (5/5 like other Beaker powders) through the site's ledger before activating, broadcasts the buff to the street, persists the
// daily lock and active window across restarts, and credits 3x yields on node harvests during
// the active window.

const (
	bogSacDuration   = 15 * time.Minute
	bogSacMultiplier = 3

	bogSacTextNone         = "There are no Mortar Barnacles or Jellisacs on this street. Save your Bog Sac Powder for a boggy stretch!"
	bogSacTextAlreadyToday = "This street's barnacles and jellisacs have already been dusted today."
	bogSacTextBusy         = "Someone is already dispersing Bog Sac Powder here."
)

type bogSacState struct {
	Day    string
	Until  time.Time
	By     int64
	ByName string
}

type bogSacRec struct {
	Day    string `json:"day"`
	Until  int64  `json:"until,omitempty"`
	By     int64  `json:"by,omitempty"`
	ByName string `json:"name,omitempty"`
}

func bogSacDay(now time.Time) string {
	return now.UTC().Format("2006-01-02")
}

func isBogSacNode(class string) bool {
	return class == "mortar_barnacle" || class == "jellisac"
}

func (o *objects) bogSacActive(street string) bool {
	rec := o.bogSac[street]
	return rec != nil && o.h.Now().Before(rec.Until)
}

func (o *objects) bogSacSnapshot(street string) map[string]any {
	rec := o.bogSac[street]
	if rec == nil {
		return nil
	}
	now := o.h.Now()
	today := bogSacDay(now)
	if rec.Day != today && !now.Before(rec.Until) {
		return nil
	}
	left := int64(0)
	if rec.Until.After(now) {
		left = rec.Until.Sub(now).Milliseconds()
	}
	return map[string]any{"day": rec.Day, "left": left}
}

func (o *objects) bogSacRecord() map[string]*bogSacRec {
	if len(o.bogSac) == 0 {
		return nil
	}
	now := o.h.Now()
	today := bogSacDay(now)
	var out map[string]*bogSacRec
	for street, rec := range o.bogSac {
		if rec == nil || partyInstance(street) {
			continue
		}
		if rec.Day != today && !now.Before(rec.Until) {
			continue
		}
		if out == nil {
			out = map[string]*bogSacRec{}
		}
		out[street] = &bogSacRec{Day: rec.Day, Until: msOf(rec.Until), By: rec.By, ByName: rec.ByName}
	}
	return out
}

func (o *objects) bogSacLoad(recs map[string]*bogSacRec) {
	if len(recs) == 0 {
		return
	}
	now := o.h.Now()
	today := bogSacDay(now)
	for street, r := range recs {
		if r == nil || r.Day == "" || partyInstance(street) {
			continue
		}
		until := timeOf(r.Until)
		if r.Day != today && !now.Before(until) {
			continue
		}
		o.bogSac[street] = &bogSacState{Day: r.Day, Until: until, By: r.By, ByName: r.ByName}
	}
}

func (o *objects) countBogSacTargets(street string) int {
	spots := o.spots(street)
	count := 0
	for _, spot := range spots {
		if spot.kind == "node" && isBogSacNode(spot.class) {
			count++
		}
	}
	return count
}

func (o *objects) handleBogSac(cl *Client, frame json.RawMessage) {
	var m struct {
		Req int64 `json:"req"`
		K   *int  `json:"k"` // the jar used: its place among the class's jars in the pack (objects_uses.go copyOf)
	}
	if json.Unmarshal(frame, &m) != nil || m.Req < 1 || m.Req > 1<<31 {
		o.h.ErrorLocked(cl, "bad_obj", "That object message did not check out.")
		return
	}
	no := func(code, message string) {
		o.h.SendLocked(cl, map[string]any{"t": "obj_no", "req": m.Req, "id": "bog_sac", "verb": "bog_sac", "code": code, "message": message})
	}
	if !o.allow(cl) {
		no("slow_down", "Slow down a little.")
		return
	}
	street := cl.Street()
	if street == "" || o.countBogSacTargets(street) < 1 {
		no("no_targets", bogSacTextNone)
		return
	}
	now := o.h.Now()
	today := bogSacDay(now)
	if rec := o.bogSac[street]; rec != nil && rec.Day == today {
		no("already_today", bogSacTextAlreadyToday)
		return
	}
	if o.bogSacAsking[street] {
		no("busy", bogSacTextBusy)
		return
	}
	o.bogSacAsking[street] = true
	o.askUseCopy(cl, useBogSacPowder, copyOf(m.K), func(use map[string]any, code, message string) {
		delete(o.bogSacAsking, street)
		if code != "" {
			if cl.Online() {
				no(code, message)
			}
			return
		}
		now := o.h.Now()
		today := bogSacDay(now)
		if rec := o.bogSac[street]; rec != nil && rec.Day == today {
			o.uses.giveBack(use, cl.ID())
			if cl.Online() {
				no("already_today", bogSacTextAlreadyToday)
			}
			return
		}
		until := now.Add(bogSacDuration)
		o.bogSac[street] = &bogSacState{Day: today, Until: until, By: cl.ID(), ByName: cl.Name()}
		o.saveSoon()
		log.Printf("objects: Bog Sac Powder on %s by %d (%s) active until %s", street, cl.ID(), cl.Name(), until.UTC().Format(time.RFC3339))
		left := bogSacDuration.Milliseconds()
		ans := map[string]any{"t": "obj_bog_sac_used", "req": m.Req, "c": useBogSacPowder, "day": today, "left": left}
		if use != nil {
			ans["use"] = use
		}
		if cl.Online() {
			o.h.SendLocked(cl, ans)
		}
		o.h.BroadcastStreetLocked(street, map[string]any{
			"t":      "obj_bog_sac",
			"street": street,
			"day":    today,
			"left":   left,
			"by":     cl.ID(),
			"name":   cl.Name(),
		}, cl.ID())
	})
}

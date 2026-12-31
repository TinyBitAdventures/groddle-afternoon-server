package main

// #883 (Austin 2026-12-01: "a visitor's restore shows for everyone at once, like Glitch"): in
// Glitch a finished restoration put the item back in the location at once, for everyone there,
// owner online or not (GameServerJS quest.js doJobEffects 1871-1890), and a finished Tower floor
// was built in the location the same way (tower.js tower_end_expand). Here the owner's home is
// their stored save, so when a home project finishes (home_projects.go homeRestored, towerBuilt)
// the site is asked to write it to the owner's home (groddle-afternoon-site src/HomeRestored.php,
// signed as ledger.go signs):
//
//	POST <site>/wp-json/groddle/v1/homes/restored
//	     {"owner":7,"job":"h7-c-1","kind":"restore","proto":"proto_metal_rock","yard":"street","end":"rock_metal_2"}
//	     {"owner":7,"job":"t7-3","kind":"tower","floor":3}
//	     200 {"status":"settled"}   (idempotent per job)
//
// The site keeps it until the owner's stored save has it, shows it to every visitor in the
// meantime (Neighbours.php, the visit's copy of the home) and signs no new restoration for it
// (HomeStreet.php). Once it is written, everyone on the owner's street, in their house and on
// their Tower's floors is told home_refresh "home" and reads the home again; the owner's game
// still applies home_restored or home_tower_floor (owed until acked, with the same end item).
// A write with no answer is asked again, with a growing wait, and again when anyone connects
// (it is kept in -projects-file across a restart).

import (
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"time"
)

const ledgerRouteHomeRestored = "/groddle/v1/homes/restored"

// homeWrite is one finished home project the site has not written yet.
type homeWrite struct {
	Owner int64  `json:"owner"`
	Job   string `json:"job"`
	Kind  string `json:"kind"` // restore | tower
	Proto string `json:"proto,omitempty"`
	Yard  string `json:"yard,omitempty"`
	End   string `json:"end,omitempty"`
	Floor int    `json:"floor,omitempty"`
	busy  bool
	tries int
}

// homeWriteSite is the site's side (httpLedger). Calls block; the module makes them off the hub lock.
type homeWriteSite interface {
	homeWritten(w homeWrite) bool
}

func (l *httpLedger) homeWritten(w homeWrite) bool {
	body, _ := json.Marshal(w)
	for try := 0; try < ledgerTries; try++ {
		if try > 0 {
			l.pause(time.Duration(try) * ledgerPauseStep)
		}
		code, raw, err := l.raw(ledgerRouteHomeRestored, body)
		if err != nil {
			log.Printf("home restored: %v", err)
			continue
		}
		var a struct {
			Status string `json:"status"`
		}
		if code == http.StatusOK && json.Unmarshal(raw, &a) == nil && a.Status == "settled" {
			return true
		}
		log.Printf("home restored: HTTP %d: %.200s", code, raw)
	}
	return false
}

// writeHome keeps a finished home project for the site, and asks it now; with no site (development)
// everyone at the home is told at once.
func (m *projects) writeHome(w *homeWrite) {
	if _, ok := m.ledger.(homeWriteSite); !ok {
		m.homeTell(w)
		return
	}
	m.st.HomeWrites[w.Job] = w
	m.save()
	m.askHomeWrite(w)
}

// askHomeWrites asks again every write that is not being asked now.
func (m *projects) askHomeWrites() {
	for _, w := range m.st.HomeWrites {
		if !w.busy {
			m.askHomeWrite(w)
		}
	}
}

func (m *projects) askHomeWrite(w *homeWrite) {
	site, ok := m.ledger.(homeWriteSite)
	if !ok {
		return
	}
	w.busy = true
	call := *w
	m.spawn(func() {
		ok := site.homeWritten(call)
		m.h.After(0, func() { m.homeWriteAnswered(w, ok) })
	})
}

func (m *projects) homeWriteAnswered(w *homeWrite, ok bool) {
	w.busy = false
	if m.st.HomeWrites[w.Job] != w {
		return
	}
	if ok {
		delete(m.st.HomeWrites, w.Job)
		m.save()
		m.homeTell(w)
		return
	}
	w.tries++
	wait := min(time.Minute, time.Second<<min(w.tries, 6))
	log.Printf("home restored %s: no site answer (try %d): again in %s", w.Job, w.tries, wait)
	m.h.After(wait, func() {
		if m.st.HomeWrites[w.Job] == w && !w.busy {
			m.askHomeWrite(w)
		}
	})
}

// homeTell: everyone at the owner's home (the street, every floor of the house, the Tower's floors,
// and any apartment, treehouse, estate or extra Quarter lot) reads it again, as homes_street.go refresh "home" tells them.
func (m *projects) homeTell(w *homeWrite) {
	id := strconv.FormatInt(w.Owner, 10)
	streets := append([]string{homeStreetPrefix + id}, houseStreets(w.Owner)...)
	for f := 0; f <= towerFloorsMax; f++ {
		streets = append(streets, towerStreetPrefix+id+"_"+strconv.Itoa(f))
	}
	streets = append(streets, homeRoomStreets(m.h, w.Owner)...)
	out := map[string]any{"t": "home_refresh", "owner": w.Owner, "what": "home", "job": w.Job}
	for _, street := range streets {
		for _, c := range m.h.StreetLocked(street) {
			if c.ID() != w.Owner {
				m.h.SendLocked(c, out)
			}
		}
	}
}

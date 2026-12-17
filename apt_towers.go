package main

// Lane apttower (Austin 2026-12-12, "Make restoring the tower a street project"; ours): each apartment
// tower's restoration is a street upgrade in the game's table (data/projects.json rows with "tower", written
// by the game's tools/build-realtime-projects.mjs from js/apartment-tower-restore.js), offered on the tower's
// street and in its lobby.
//
// Dormant until an administrator starts it (Austin 2026-12-12: Glitchmas first, no new project yet; "Some way
// for an admin to trigger the tower cleanup project would be helpful"). The console's Apartment towers card
// (the site's src/AdminAptTowers.php) sends the signed call apt_tower: {"op":"status"} or
// {"op":"start","tower":"gregarious"|"sabudana"}. Started is world state (projState.Towers, kept over a
// restart) and cannot be taken back. Until then a tower's project is as if it were not in the table: no board
// offers it (project_street leaves it out), it takes nothing (gate: "There is no such project here."), it is
// never featured, and nothing is said of it. The hello frame carries "aptTowers" (the towers started) and a
// start tells everyone online ({"t":"apt_towers","on":[...]}), so the game turns that tower's boards and its
// restored look on only then.

import (
	"encoding/json"
	"log"
	"math"
	"net/http"
	"sort"
)

// aptTowerIDs are the towers with a restoration (the game's js/tower-floors.js ids).
var aptTowerIDs = []string{"gregarious", "sabudana"}

// aptTowerNames are the buildings by name, as the game's js/apartment-tower-restore.js labels them
// (Global says "the restoration of Sabudana Drama Towers", not "the upgrade of Sabudana Drama").
var aptTowerNames = map[string]string{"gregarious": "Gregarious Towers", "sabudana": "Sabudana Drama Towers"}

func init() { serviceHandlers["apt_tower"] = adminAptTower }

func knownAptTower(id string) bool {
	for _, t := range aptTowerIDs {
		if t == id {
			return true
		}
	}
	return false
}

// aptTowerOn: has an administrator started this tower's restoration?
func (m *projects) aptTowerOn(tower string) bool { return m.st.Towers[tower] > 0 }

// aptShut: is job a tower's restoration not started yet?
func (m *projects) aptShut(job projJob) bool { return job.Tower != "" && !m.aptTowerOn(job.Tower) }

// aptTowersList: the towers started, sorted (never nil, so JSON says []).
func (m *projects) aptTowersList() []string {
	list := []string{}
	for id, at := range m.st.Towers {
		if at > 0 && knownAptTower(id) {
			list = append(list, id)
		}
	}
	sort.Strings(list)
	return list
}

// aptTowersOfHub is the hello's "aptTowers" (the caller holds h.mu).
func aptTowersOfHub(h *Hub) []string {
	if m, _ := h.provided["projects.self"].(*projects); m != nil {
		return m.aptTowersList()
	}
	return []string{}
}

// aptTowerJob is the tower's restoration in the table ("" when the table has none).
func (m *projects) aptTowerJob(tower string) string {
	for id, job := range m.t.Jobs {
		if job.Tower == tower {
			return id
		}
	}
	return ""
}

// aptTowerStatus is how each tower stands, for the console: dormant, running (its phase) or restored.
func (m *projects) aptTowerStatus() map[string]any {
	towers := []map[string]any{}
	for _, tower := range aptTowerIDs {
		id := m.aptTowerJob(tower)
		row := map[string]any{"tower": tower, "job": id, "state": "dormant", "started": m.st.Towers[tower], "phase": 0, "phases": 0, "perc": 0.0, "done": int64(0), "ready": int64(0)}
		if job, ok := m.t.Jobs[id]; ok {
			row["phases"] = len(job.Phases)
			if m.aptTowerOn(tower) {
				row["state"] = "running"
				phase, perc, _ := m.featuredProgress(id)
				row["phase"], row["perc"] = phase+1, math.Round(perc*1000)/10 // this phase, percent
				if r := m.st.Jobs[id]; r != nil {
					row["ready"] = r.Ready
					if r.Done > 0 {
						row["state"], row["done"], row["phase"] = "restored", r.Done, len(job.Phases)
					}
				}
			}
		}
		towers = append(towers, row)
	}
	return map[string]any{"status": "ok", "towers": towers}
}

// aptTowerStart starts tower's restoration: "ok", "started" (it already was) or "bad".
func (m *projects) aptTowerStart(tower string) string {
	if !knownAptTower(tower) || m.aptTowerJob(tower) == "" {
		return "bad"
	}
	if m.aptTowerOn(tower) {
		return "started"
	}
	if m.st.Towers == nil {
		m.st.Towers = map[string]int64{}
	}
	m.st.Towers[tower] = m.ms()
	log.Printf("apt towers: %s's restoration (%s) started by an admin", tower, m.aptTowerJob(tower))
	m.save()
	// Everyone online hears it (the game merges the project and builds that tower's street or lobby again);
	// those on its street or in its lobby get its board's row.
	m.toAll(map[string]any{"t": "apt_towers", "on": m.aptTowersList()})
	m.broadcast(m.aptTowerJob(tower))
	// With nothing featured (every street built), the restoration becomes the featured project now, not at the
	// next restart or build: the Projects panel, the line under the street name and Global all show it.
	if m.ensureFeatured() { // it saves
		m.flushFeaturedNotice()
		m.toAll(m.featuredMsg())
	}
	return "ok"
}

func adminAptTower(h *Hub, body []byte) (int, any) {
	var c struct {
		Op    string `json:"op"`
		Tower string `json:"tower"`
	}
	if json.Unmarshal(body, &c) != nil {
		return http.StatusBadRequest, adminBad
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	m, _ := h.provided["projects.self"].(*projects)
	if m == nil {
		return http.StatusOK, statusOf("none")
	}
	switch c.Op {
	case "", "status":
		return http.StatusOK, m.aptTowerStatus()
	case "start":
		st := m.aptTowerStart(c.Tower)
		if st == "bad" {
			return http.StatusBadRequest, adminBad
		}
		out := m.aptTowerStatus()
		out["status"] = st
		return http.StatusOK, out
	default:
		return http.StatusBadRequest, adminBad
	}
}

package main

import (
	"encoding/json"
	"net/http"
	"sort"
)

// Group Hall upgrades (ours, Austin 2026-12-02: "Let's build it"; the game's
// public/js/group-hall-upgrades.js). quest.js 1866-1870 names a job of type 4
// "Group Hall expansion!" and leaves its effect empty; Tiny Speck's 2011-06-01
// post put Community Gardens and Machine Rooms in the Group Halls to come, and
// Stoot said "mining areas inside group halls are on the drawing board"
// (forum ideas/8178). Here a built hall's group builds it up with projects of
// kind "hallup" on the hall's own street, in order: "garden" (a Community
// Garden's bed, shared by the members as a public garden's, gardens.go) and
// then "mining" (four rocks, objects.go's upgrade layout).
//
// Who decides: the group's founder (its administrator) or an officer starts
// each upgrade (stage 1, Austin 2026-12-07), through the site, which checks the
// role and sends the signed hall_up_start below. Who may put things in once
// it is started: whoever stands on the hall street, which only the group's
// members can (group_hall_streets.go hallGate). Each upgrade waits for the hall
// to be owned, for the one before it and for its start (gate); one already
// partly built or built (before starts were asked) counts as started. Once
// built, the street's layout is the last upgrade's (upgradeOn), as a street
// upgrade's is.

const (
	hallUpTextNoHall  = "This group hall isn't built yet."                                   // ours, as hallTextNotBuilt
	hallUpTextAfter   = "Your group has to finish the hall's last project first."            // ours
	hallUpTextStart   = "Your group's founder or an officer starts the hall's next project." // ours
	hallUpTextNotOurs = "That group doesn't own this hall."                                  // ours
)

// hallUpStart is who started a hall upgrade (the site's word: the founder or an officer).
type hallUpStart struct {
	By    string `json:"by"`
	At    int64  `json:"at"` // ms
	Group int64  `json:"group"`
}

// hallUpgradeStarted: hall upgrade row r has begun (started through the site, or already given to or built).
func hallUpgradeStarted(r *projRow) bool {
	return r != nil && (r.UpStart != nil || r.Started > 0 || r.Done > 0 || len(r.Per) > 0)
}

// hallUpgradeJSON adds a hall upgrade row's "begun" (started by the founder or an officer, or already
// given to or built) and, when started through the site, "begunBy" and "begunAt" (ms). The row's own
// "started" stays the first contribution's ms, as for every project.
func hallUpgradeJSON(out map[string]any, r *projRow) {
	out["begun"] = hallUpgradeStarted(r)
	if r != nil && r.UpStart != nil {
		out["begunBy"], out["begunAt"] = r.UpStart.By, r.UpStart.At
	}
}

// hallUpgradeReady is why hall upgrade id can't be started or built yet ("" when it can): the hall
// owned, the upgrade before it built.
func (m *projects) hallUpgradeReady(job projJob) string {
	if !hallFeatures { // hall_features.go: the hall work held back
		return hallUpTextNoHall
	}
	if r := m.st.Jobs[job.Hall]; r == nil || r.Hall == nil || !r.Hall.Owned || r.Hall.Orphan > 0 {
		return hallUpTextNoHall
	}
	if job.After != "" {
		if r := m.st.Jobs[job.After]; r == nil || r.Done <= 0 {
			return hallUpTextAfter
		}
	}
	return ""
}

// hallUpgradeGate is why hall upgrade id takes nothing yet ("" when it may): ready and started.
func (m *projects) hallUpgradeGate(id string, job projJob) string {
	if why := m.hallUpgradeReady(job); why != "" {
		return why
	}
	if !hallUpgradeStarted(m.st.Jobs[id]) {
		return hallUpTextStart
	}
	return ""
}

// The founder or an officer starts a hall's next upgrade (the site checks the role). A signed site
// call as hall_open, never a socket message:
//
//	hall_up_start {"job":"692","key":"garden","group":12,"by":"Ada"}
//	  200 {"status":"started","upgrade":"hall692-garden"} | {"status":"already","upgrade":…}
//	  409 {"status":"refused","why":"gate"|"group","text":"…","message":"…"}  the upgrade before not built, or the hall not that group's
//	  400 bad call, unknown upgrade; 404 while the hall work is off
//
// Everyone on the hall street gets the upgrade's new row (project_state, its "begun").
func init() { serviceHandlers["hall_up_start"] = hallUpgradeStartService }

func hallUpgradeStartService(h *Hub, body []byte) (int, any) {
	if !hallFeatures {
		return hallFeaturesOffAnswer()
	}
	var c struct {
		Job   string `json:"job"`
		Key   string `json:"key"`
		Group int64  `json:"group"`
		By    string `json:"by"`
	}
	if json.Unmarshal(body, &c) != nil || !hallJobRe.MatchString(c.Job) || c.Group <= 0 || c.Key == "" || len(c.Key) > 16 {
		return http.StatusBadRequest, adminBad
	}
	by := renameName(c.By)
	if by == "" {
		by = unnamedPlayer
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	m, _ := h.provided["projects.self"].(*projects)
	if m == nil {
		return http.StatusServiceUnavailable, adminBad
	}
	id := "hall" + c.Job + "-" + c.Key
	job, ok := m.t.Jobs[id]
	if !ok || job.Kind != "hallup" || job.Hall != c.Job {
		return http.StatusBadRequest, adminBad
	}
	if why := m.hallUpgradeReady(job); why != "" {
		return http.StatusConflict, map[string]string{"status": "refused", "why": "gate", "message": why, "text": why}
	}
	if hr := m.st.Jobs[c.Job]; hr == nil || hr.Hall == nil || hr.Hall.Group.ID != c.Group {
		return http.StatusConflict, map[string]string{"status": "refused", "why": "group", "message": hallUpTextNotOurs, "text": hallUpTextNotOurs}
	}
	r := m.row(id)
	if hallUpgradeStarted(r) {
		return http.StatusOK, map[string]string{"status": "already", "upgrade": id}
	}
	r.UpStart = &hallUpStart{By: by, At: m.ms(), Group: c.Group}
	m.save()
	m.broadcast(id)
	return http.StatusOK, map[string]string{"status": "started", "upgrade": id}
}

// hallUpgradeLevel is how many upgrades stand under (and including) hall upgrade id.
func (m *projects) hallUpgradeLevel(id string) int {
	level := 0
	for seen := 0; id != "" && seen < 16; seen++ {
		job, ok := m.t.Jobs[id]
		if !ok || job.Kind != "hallup" {
			break
		}
		level++
		id = job.After
	}
	return level
}

// The charter wall's upgrades (lane land1203b: groddle-afternoon-site src/HallLibrary.php charterOf
// lists a hall's finished upgrades with their dates). A signed site call as in admin.go, never a
// socket message:
//
//	hall_upgrades {"job":"692"}   200 {"status":"ok","upgrades":[{"id":"garden","job":"hall692-garden","at":ms}, ...]}
//
// Each finished upgrade of hall job `job`, in the order they were finished. Nothing about players.
func init() { serviceHandlers["hall_upgrades"] = hallUpgradesService }

// hallUpgradeDone is one finished upgrade of a hall.
type hallUpgradeDone struct {
	ID  string `json:"id"`  // the upgrade's option ("garden", "mining")
	Job string `json:"job"` // its project ("hall692-garden")
	At  int64  `json:"at"`  // ms it was finished
}

func hallUpgradesService(h *Hub, body []byte) (int, any) {
	if !hallFeatures {
		return hallFeaturesOffAnswer()
	}
	var c struct {
		Job string `json:"job"`
	}
	if json.Unmarshal(body, &c) != nil || c.Job == "" || len(c.Job) > 16 {
		return http.StatusBadRequest, adminBad
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	m, _ := h.provided["projects.self"].(*projects)
	if m == nil {
		return http.StatusOK, map[string]any{"status": "none", "upgrades": []hallUpgradeDone{}}
	}
	return http.StatusOK, map[string]any{"status": "ok", "upgrades": m.hallUpgradesDone(c.Job)}
}

// hallUpgradesDone is hall `hall`'s finished upgrades, oldest first (the hub lock held).
func (m *projects) hallUpgradesDone(hall string) []hallUpgradeDone {
	out := []hallUpgradeDone{}
	for id, job := range m.t.Jobs {
		if job.Kind != "hallup" || job.Hall != hall {
			continue
		}
		r := m.st.Jobs[id]
		if r == nil || r.Done <= 0 {
			continue
		}
		opt := ""
		if len(job.Options) > 0 {
			opt = job.Options[0]
		}
		out = append(out, hallUpgradeDone{ID: opt, Job: id, At: r.Done})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].At != out[j].At {
			return out[i].At < out[j].At
		}
		return out[i].Job < out[j].Job
	})
	return out
}

package main

// Cleanups (lane upkeep, Austin 2026-12-17; ours: Glitch had no upkeep projects). Every street is built now, so a
// cleanup keeps the shared projects going (the game's js/upkeep.js has the jobs, their stages and their dirt):
//
//	"Saturday, starting in the morning: tower alternating between the 2 apartments
//	 Sunday to Friday, starting in the morning: 1 random street
//	 Make it shows up for everyone as the featured project.
//	 Don't start a new one if the current featured isn't completed
//	 Make them in scale to the current tower project"
//
//   - The jobs are in the table (data/projects.json, kind "upkeep": "upkeep" tower|street, a tower's "of"), each
//     idle until this module runs it: an idle cleanup is offered on no board and takes nothing, as a dormant tower
//     restoration (projects.shut). Only one runs at a time (state Upkeep.Job); once finished it stays the one shown
//     (its board says Finished, the game draws no dirt) until the next is started.
//   - Each morning at 9 AM Eastern (upkeepHour; a restart later that morning, up to upkeepLate, still starts the
//     day's) the day's cleanup starts on Mon, Wed, Fri, Sat (a tower) and Sun, unless the featured project is
//     unfinished (any project: the last cleanup, a tower restoration, a street) or an administrator paused the
//     schedule. Tuesday and Thursday are rest days (no automatic cleanup; any finished previous day's cleanup is
//     cleared at 9 AM Eastern so there is no leftover banner or dirt, while an admin can still start one manually).
//     Saturday is a tower's: the restored towers in turn (Upkeep.Tower, the one cleaned last). Mon, Wed, Fri and
//     Sun pick a street at random among those not cleaned in the last two weeks (upkeepStreetGap), on an open road.
//   - Starting one clears its row (each run is a fresh project: its contributions, shares and rewards), makes it
//     the featured project (By "upkeep", kept as an administrator's choice is until it is built) with Global's
//     line, and tells everyone online ({"t":"upkeep","job":id}; the hello carries "upkeep").
//   - Size (Austin: "in scale to the current tower project"): the table's amounts are a tower restoration's stage
//     size at divisor 10, and the share cap is the towers' 15% (capFractionFor), so about seven players fill a
//     stage before the cap lifts after 12 hours. A tower's three stages are 8 hours apart, as its restoration's.
//   - Finished: no road opens and no street rests; Global thanks everyone (builtText) and the featured slot goes
//     back to the rule (nothing, while every street is built) until the next morning.
//
// The timer is armed at startup (so mornings fire even with nobody online) and checked again on connect; a
// restart later in the morning catches up until upkeepLate.
//
// Admin (the console, signed as every admin call: admin.go): POST /realtime/v1/upkeep
//
//	{"op":"status"}                    what runs, when the next morning is, what the last morning did, paused
//	{"op":"start","job":"clean-s05"}   start that cleanup now (refused while the featured project is unfinished,
//	                                   unless "force":true); "job":"" picks as the morning would
//	{"op":"pause"} / {"op":"resume"}   hold the mornings back, or let them run again
//
// QA (GRODDLE_PROJECTS_DEV=1 only): {"t":"project_upkeep_dev","job":"clean-s05"} starts it at once, whatever is
// featured; with project_featured_dev's finish one reviewer can walk every stage online.

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"
)

const (
	upkeepHour      = 9                   // 9 AM Eastern: the morning a cleanup starts
	upkeepLate      = 15                  // a restart after 3 PM Eastern leaves that day's for the next morning
	upkeepStreetGap = 14 * 24 * time.Hour // a street is not cleaned twice in two weeks
	upkeepWakeMax   = 6 * time.Hour       // the timer looks again at least this often
)

// upkeepZone is US Eastern (the online peak is 9 AM to midnight there); a fixed -5 when the zone data is missing.
var upkeepZone = func() *time.Location {
	if z, err := time.LoadLocation("America/New_York"); err == nil {
		return z
	}
	return time.FixedZone("EST", -5*60*60)
}()

// upkeepState is the schedule's own state, kept with the projects (projState.Upkeep).
type upkeepState struct {
	Job    string           `json:"job,omitempty"`    // the cleanup running or last run ("" none yet)
	Since  int64            `json:"since,omitempty"`  // ms: when it started
	Day    string           `json:"day,omitempty"`    // the last morning handled, YYYY-MM-DD Eastern
	Last   map[string]int64 `json:"last,omitempty"`   // job -> ms it last started
	Tower  string           `json:"tower,omitempty"`  // the tower cleaned last (Saturdays go in turn)
	Paused bool             `json:"paused,omitempty"` // an administrator held the mornings back
	Note   string           `json:"note,omitempty"`   // what the last morning did (the console's status)
}

func (m *projects) upkeep() *upkeepState {
	if m.st.Upkeep == nil {
		m.st.Upkeep = &upkeepState{}
	}
	if m.st.Upkeep.Last == nil {
		m.st.Upkeep.Last = map[string]int64{}
	}
	return m.st.Upkeep
}

// upkeepIdle: is job a cleanup that is not the one running (or shown, finished)?
func (m *projects) upkeepIdle(jobID string, job projJob) bool {
	return job.Kind == "upkeep" && (m.st.Upkeep == nil || m.st.Upkeep.Job != jobID)
}

// shut: is job no project anyone may see or help with now (a tower restoration not started, an idle cleanup)?
func (m *projects) shut(jobID string, job projJob) bool {
	return m.aptShut(job) || m.upkeepIdle(jobID, job)
}

// upkeepRunning is the hello's "upkeep": the cleanup shown now ("" none).
func (m *projects) upkeepRunning() string {
	if m.st.Upkeep == nil {
		return ""
	}
	return m.st.Upkeep.Job
}

// upkeepOfHub is the hello's "upkeep" (the caller holds h.mu).
func upkeepOfHub(h *Hub) string {
	if m, _ := h.provided["projects.self"].(*projects); m != nil {
		return m.upkeepRunning()
	}
	return ""
}

func init() { serviceHandlers["upkeep"] = adminUpkeep }

func (m *projects) registerUpkeep(r *Registry) {
	r.OnConnect(func(*Client) { m.upkeepWake() })
	r.OnShutdown(func() {
		if m.upkeepTimer != nil {
			m.upkeepTimer()
			m.upkeepTimer = nil
		}
	})
	if os.Getenv("GRODDLE_PROJECTS_DEV") == "1" {
		r.Handle("project_upkeep_dev", m.upkeepDev)
	}
	m.h.mu.Lock()
	m.upkeepWake()
	m.h.mu.Unlock()
}

// upkeepRestDay: Tuesday and Thursday are rest days (no automatic cleanup).
func upkeepRestDay(wd time.Weekday) bool {
	return wd == time.Tuesday || wd == time.Thursday
}

// upkeepMorning is the morning of `now` (9 AM Eastern) and its day key.
func upkeepMorning(now time.Time) (time.Time, string) {
	e := now.In(upkeepZone)
	return time.Date(e.Year(), e.Month(), e.Day(), upkeepHour, 0, 0, 0, upkeepZone), e.Format("2006-01-02")
}

// upkeepWake runs the day's morning once it has come (and not too late in the day), then arms the next look.
func (m *projects) upkeepWake() {
	now := m.h.Now()
	morning, day := upkeepMorning(now)
	u := m.upkeep()
	if !now.Before(morning) && u.Day != day {
		u.Day = day
		wd := now.In(upkeepZone).Weekday()
		if upkeepRestDay(wd) {
			m.upkeepMorningRun(wd)
		} else if now.In(upkeepZone).Hour() >= upkeepLate {
			u.Note = "missed: the server was not running this morning"
		} else {
			m.upkeepMorningRun(wd)
		}
		m.save()
	}
	if m.upkeepTimer != nil {
		return
	}
	next := morning
	if !now.Before(morning) {
		next = time.Date(morning.Year(), morning.Month(), morning.Day()+1, upkeepHour, 0, 0, 0, upkeepZone)
	}
	m.upkeepTimer = m.h.After(min(next.Sub(now)+time.Second, upkeepWakeMax), func() {
		m.upkeepTimer = nil
		m.upkeepWake()
	})
}

// upkeepBlocked says why no new cleanup may start now ("" when one may): the featured project is unfinished.
func (m *projects) upkeepBlocked() string {
	if f := m.st.Featured; f != nil && m.featuredOK(f.Job) {
		return fmt.Sprintf("waits: %s is not finished", m.jobLabel(m.t.Jobs[f.Job]))
	}
	return ""
}

// upkeepMorningRun starts the day's cleanup (Saturday a tower, Mon/Wed/Fri/Sun a street, Tue/Thu rest day), or notes why not.
func (m *projects) upkeepMorningRun(wd time.Weekday) {
	u := m.upkeep()
	if upkeepRestDay(wd) {
		if u.Job != "" {
			if r := m.st.Jobs[u.Job]; r != nil && r.Done > 0 {
				was := u.Job
				u.Job, u.Since = "", 0
				m.toAll(map[string]any{"t": "upkeep", "job": ""})
				m.broadcast(was) // its board's street hears it is gone
			}
		}
		u.Note = "rest day"
		log.Printf("upkeep: %s is a rest day, no cleanup this morning", wd)
		return
	}
	if u.Paused {
		u.Note = "paused"
		log.Printf("upkeep: paused, no cleanup this morning")
		return
	}
	if why := m.upkeepBlocked(); why != "" {
		u.Note = why
		log.Printf("upkeep: no cleanup this morning, %s", why)
		return
	}
	id := m.upkeepPick(wd)
	if id == "" {
		u.Note = "nothing to clean"
		return
	}
	if st := m.upkeepStart(id, "upkeep"); st != "ok" {
		u.Note = "could not start " + id + ": " + st
		return
	}
	u.Note = "started " + id
}

// upkeepTowersRestored are the towers whose restoration is finished, in order (only those are cleaned).
func (m *projects) upkeepTowersRestored() []string {
	var out []string
	for _, t := range aptTowerIDs {
		if r := m.st.Jobs[m.aptTowerJob(t)]; r != nil && r.Done > 0 {
			out = append(out, t)
		}
	}
	return out
}

// upkeepJobFor is the cleanup id of a kind ("tower" with its tower, or a street's).
func (m *projects) upkeepJobs(kind string) []string {
	var out []string
	for id, j := range m.t.Jobs {
		if j.Kind == "upkeep" && j.Upkeep == kind {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

// upkeepPick is the day's cleanup: Saturday the next restored tower after the one cleaned last; else (or with no
// tower restored) a street at random among those on an open road not cleaned in two weeks, the longest ago when
// every one was.
func (m *projects) upkeepPick(wd time.Weekday) string {
	u := m.upkeep()
	if wd == time.Saturday {
		if towers := m.upkeepTowersRestored(); len(towers) > 0 {
			next := towers[0]
			for i, t := range towers {
				if t == u.Tower {
					next = towers[(i+1)%len(towers)]
				}
			}
			for _, id := range m.upkeepJobs("tower") {
				if m.t.Jobs[id].Of == next {
					return id
				}
			}
		}
	}
	closed, reach := m.openWorldNow()
	now := m.ms()
	var fresh, open []string
	for _, id := range m.upkeepJobs("street") {
		j := m.t.Jobs[id]
		if closed[gStreet(j.Street)] || !projectReachable(j, reach) {
			continue
		}
		open = append(open, id)
		if now-u.Last[id] >= upkeepStreetGap.Milliseconds() {
			fresh = append(fresh, id)
		}
	}
	if len(fresh) > 0 {
		return fresh[int(m.rng()*float64(len(fresh)))%len(fresh)]
	}
	if len(open) == 0 {
		return ""
	}
	sort.SliceStable(open, func(i, j int) bool { return u.Last[open[i]] < u.Last[open[j]] })
	return open[0]
}

// upkeepStart runs cleanup id now: a fresh row, the featured project, Global's line, everyone told. "ok", or why not.
func (m *projects) upkeepStart(id, by string) string {
	job, ok := m.t.Jobs[id]
	if !ok || job.Kind != "upkeep" {
		return "bad"
	}
	if job.Upkeep == "tower" {
		if r := m.st.Jobs[m.aptTowerJob(job.Of)]; r == nil || r.Done == 0 {
			return "not restored"
		}
	}
	u := m.upkeep()
	now := m.ms()
	was := u.Job
	delete(m.st.Jobs, id) // each run is a fresh project
	u.Job, u.Since = id, now
	u.Last[id] = now
	if job.Upkeep == "tower" {
		u.Tower = job.Of
	}
	m.st.Featured = &projFeatured{Job: id, Since: now, By: "upkeep"}
	m.armFeaturedBack()
	m.queueNotice(m.featuredText(id))
	log.Printf("upkeep: %s (%s) started by %s", id, job.Label, by)
	m.save()
	m.toAll(map[string]any{"t": "upkeep", "job": id})
	if was != "" && was != id {
		m.broadcast(was) // its board's street hears it is gone
	}
	m.broadcast(id)
	m.flushFeaturedNotice()
	m.toAll(m.featuredMsg())
	return "ok"
}

// upkeepNextMorning is the next scheduled cleanup morning (9 AM Eastern, skipping Tue/Thu rest days) after now (ms).
func (m *projects) upkeepNextMorning() int64 {
	now := m.h.Now()
	morning, _ := upkeepMorning(now)
	if !now.Before(morning) {
		morning = time.Date(morning.Year(), morning.Month(), morning.Day()+1, upkeepHour, 0, 0, 0, upkeepZone)
	}
	for upkeepRestDay(morning.Weekday()) {
		morning = time.Date(morning.Year(), morning.Month(), morning.Day()+1, upkeepHour, 0, 0, 0, upkeepZone)
	}
	return morning.UnixMilli()
}

// upkeepStatus is the console's view.
func (m *projects) upkeepStatus() map[string]any {
	u := m.upkeep()
	out := map[string]any{"status": "ok", "job": u.Job, "since": u.Since, "day": u.Day, "note": u.Note, "paused": u.Paused, "tower": u.Tower, "next": m.upkeepNextMorning()}
	if u.Job != "" {
		job := m.t.Jobs[u.Job]
		phase, _, whole := m.featuredProgress(u.Job)
		r := m.st.Jobs[u.Job]
		out["label"], out["kind"], out["phase"], out["phases"], out["percent"] = job.Label, job.Upkeep, phase, len(job.Phases), int(whole*100)
		out["done"] = r != nil && r.Done > 0
	}
	out["blocked"] = m.upkeepBlocked()
	return out
}

func adminUpkeep(h *Hub, body []byte) (int, any) {
	var c struct {
		Op    string `json:"op"`
		Job   string `json:"job"`
		Force bool   `json:"force"`
	}
	if json.Unmarshal(body, &c) != nil || len(c.Job) > 16 {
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
		return http.StatusOK, m.upkeepStatus()
	case "pause", "resume":
		m.upkeep().Paused = c.Op == "pause"
		m.save()
		log.Printf("upkeep: %sd by an admin", c.Op)
		return http.StatusOK, m.upkeepStatus()
	case "start":
		if why := m.upkeepBlocked(); why != "" && !c.Force {
			out := m.upkeepStatus()
			out["status"] = "blocked"
			return http.StatusConflict, out
		}
		id := strings.TrimSpace(c.Job)
		if id == "" {
			id = m.upkeepPick(m.h.Now().In(upkeepZone).Weekday())
		}
		if st := m.upkeepStart(id, "an admin"); st != "ok" {
			return http.StatusBadRequest, statusOf(st)
		}
		return http.StatusOK, m.upkeepStatus()
	}
	return http.StatusBadRequest, adminBad
}

// upkeepDev (GRODDLE_PROJECTS_DEV=1): start a cleanup now, whatever is featured.
func (m *projects) upkeepDev(cl *Client, raw json.RawMessage) {
	var c struct {
		Job string `json:"job"`
	}
	if json.Unmarshal(raw, &c) != nil {
		return
	}
	id := strings.TrimSpace(c.Job)
	if id == "" {
		id = m.upkeepPick(m.h.Now().In(upkeepZone).Weekday())
	}
	if st := m.upkeepStart(id, "dev "+cl.Name()); st != "ok" {
		m.h.SendLocked(cl, map[string]any{"t": "error", "message": "upkeep: " + st})
	}
}

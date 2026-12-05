package main

// Light the Glitchmas Tree (G1375, Austin 2026-12-05; the game's js/glitchmas-tree.js and
// features/glitchmas-tree-feature.js, inventions glitchmas-tree-*). Ours: Glitch never ran a town
// tree project.
//
// A seasonal street project (kind "season") on Groddle Forest Junction, the street's board and the
// tree beside it, built the way every street project is (projects.go: contributions through the
// ledger, work units, shares, winners, the delay between phases). What differs:
//
//   - It is made each Glitchmas, not read from the table: at the season's opening (December 12,
//     midnight on Ur's clock) the module makes this year's project ("xmas-tree-2026"; a message names a job in at most 16 characters) from the
//     table's template (data/projects.json seasons.glitchmas_tree, the game's
//     tools/build-realtime-projects.mjs), and packs it away (its row too) after January 3; next
//     year's starts fresh. Timers as the Harvest Table's (harvest_table.go): armed at the first
//     connect, woken at least every seasonWakeMax, a held -season-date never ends.
//   - It is sized once, at its spawn, to the players: yesterday's players over 20 (feats.go
//     yesterday, the same count the Feats size their goals from), clamped 0.5x to 2x, kept in the
//     job (Scale) so a restart keeps the size; every amount is scaled but a fixed one (the 66 Bulbs,
//     one bulb on the tree each). The rows carry "scale" so the game sizes its board the same.
//   - Its three phases are a Groddle day apart (the table's delays, 14,400 s).
//   - Global hears it at the spawn, as each of the first two phases is done, and when it is lit,
//     each once (SeasonTold, kept in the state file).
//   - Done, it opens no road and rests no street, and it never takes the featured slot (slice 2).
//
// QA (GRODDLE_PROJECTS_DEV=1 only, as project_featured_dev): {"t":"project_tree_dev","op":…} on the
// tree's street, so one reviewer can walk every phase online alone (the game's ?qa=glitchmas panel):
//
//	{"op":"give","req":"gx305","n":1}   n more of a requirement, as the sender's contribution ("fill": all it needs)
//	{"op":"fill"}                       the current phase's every requirement filled (it settles: Global's line, rewards)
//	{"op":"skip"}                       the delay before the next phase skipped
//	{"op":"reset","scale":1.5}          the row cleared and the lines unsaid; the size set when given (0.5 to 2)
//
// -glitchmas-tree=false holds it back (no tree is made; one made already stays until its season ends).

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math"
	"sort"
	"testing"
	"time"
)

const (
	treeTemplate   = "glitchmas_tree"
	treeRefPlayers = 20.0
	treeScaleMin   = 0.5
	treeScaleMax   = 2.0
	treeSwag       = 11 // a swag of bulbs: amounts in elevens stay in elevens
)

// Global's lines (the game's js/glitchmas-tree.js TREE_GLOBAL; ours, no dashes).
const (
	treeTextSpawn   = "Glitchmas is here! Help raise and light the Glitchmas Tree in Groddle Forest Junction."
	treeTextStood   = "The Glitchmas Tree stands in Groddle Forest Junction! Trimming starts in a Groddle day."
	treeTextTrimmed = "The Glitchmas Tree is trimmed! Stringing the lights starts in a Groddle day: bring Bulbs."
	treeTextLit     = "The Glitchmas Tree in Groddle Forest Junction is lit! Merry Glitchmas, everyone."
)

var glitchmasTreeFlag = flag.Bool("glitchmas-tree", true, "make the Glitchmas Tree project on Groddle Forest Junction each Glitchmas (December 12 to January 3); false holds it back")

// glitchmasTreeForTest turns the tree on under go test (the flag is ignored there).
var glitchmasTreeForTest bool

func treeEnabled() bool {
	if testing.Testing() {
		return glitchmasTreeForTest
	}
	return *glitchmasTreeFlag
}

// glitchmasOn: is it Glitchmas on Ur's calendar (js/seasons.js REAL_WINDOWS: December 12 to January 3)?
func glitchmasOn(now time.Time) bool {
	_, m, d, _ := seasonDate(now)
	return (m == time.December && d >= 12) || (m == time.January && d <= 3)
}

// glitchmasYear is the season's year: January's days belong to the December before (js/seasons.js seasonYearKey).
func glitchmasYear(now time.Time) int {
	y, m, _, _ := seasonDate(now)
	if m == time.January {
		return y - 1
	}
	return y
}

// treeJobID is a season's project id (the game's treeJobId).
func treeJobID(year int) string { return fmt.Sprintf("xmas-tree-%d", year) }

// glitchmasLeft is how long the season has left (0 when off; a held QA date never ends).
func glitchmasLeft(now time.Time) time.Duration {
	if !glitchmasOn(now) {
		return 0
	}
	if _, _, _, held := seasonDate(now); held {
		return 365 * 24 * time.Hour
	}
	end := time.Date(glitchmasYear(now)+1, time.January, 4, 0, 0, 0, 0, urZone)
	return max(time.Second, end.Sub(now))
}

// glitchmasStartIn is how long until the next opening (December 12, midnight on Ur's clock); 0 while
// it is on or under a held QA date.
func glitchmasStartIn(now time.Time) time.Duration {
	if _, _, _, held := seasonDate(now); held || glitchmasOn(now) {
		return 0
	}
	y := now.In(urZone).Year()
	start := time.Date(y, time.December, 12, 0, 0, 0, 0, urZone)
	if !start.After(now) {
		start = time.Date(y+1, time.December, 12, 0, 0, 0, 0, urZone)
	}
	return start.Sub(now)
}

// treeScale is the size from yesterday's players (the game's treeScale): 20 players is 1, clamped
// 0.5 to 2, two decimals; unknown or none is 1.
func treeScale(players int64, known bool) float64 {
	if !known || players <= 0 {
		return 1
	}
	s := math.Min(treeScaleMax, math.Max(treeScaleMin, float64(players)/treeRefPlayers))
	return math.Round(s*100) / 100
}

// scaledNeed is one amount at a scale (the game's scaledNeed): a fixed one keeps its number; one in
// elevens stays in elevens once it is eleven or more; else rounded, at least 1.
func scaledNeed(n int64, scale float64, fixed bool) int64 {
	n = max(1, n)
	if fixed || scale <= 0 || scale == 1 {
		return n
	}
	v := float64(n) * scale
	if n%treeSwag == 0 && v >= treeSwag {
		return max(treeSwag, int64(jsRound(v/treeSwag))*treeSwag)
	}
	return max(1, int64(jsRound(v)))
}

// scaled is the class with every requirement's amount at scale (a copy).
func (c projClass) scaled(scale float64) projClass {
	reqs := make([]projReq, len(c.Reqs))
	for i, q := range c.Reqs {
		q.Need = scaledNeed(q.Need, scale, q.Fixed)
		reqs[i] = q
	}
	c.Reqs = reqs
	return c
}

// seasonScaleOf is a seasonal project's size (1 when unset).
func seasonScaleOf(job projJob) float64 {
	if job.Scale > 0 {
		return job.Scale
	}
	return 1
}

// seasonOffer is this season's projects whose board stands on street, in id order (for project_sync).
func (m *projects) seasonOffer(street string) []string {
	g := gStreet(street)
	var out []string
	for id, j := range m.st.Seasons {
		for _, s := range j.Offer {
			if s == g {
				out = append(out, id)
				break
			}
		}
	}
	sort.Strings(out)
	return out
}

func (m *projects) registerTree(r *Registry) {
	r.OnConnect(func(*Client) { m.treeWake() })
	r.Handle("project_tree_dev", m.treeDev)
	// For tests: this season's tree (its id, size and row), "" when none stands.
	r.Provide("projects.tree", func() (string, float64) {
		for id, j := range m.st.Seasons {
			return id, seasonScaleOf(*j)
		}
		return "", 0
	})
}

// treeWake packs away a tree from another season, makes this season's, says its Global line once and
// arms the timer for the next change.
func (m *projects) treeWake() {
	now := m.h.Now()
	on := glitchmasOn(now)
	want := ""
	if on {
		want = treeJobID(glitchmasYear(now))
	}
	changed := false
	for id := range m.st.Seasons {
		if id != want {
			delete(m.st.Seasons, id)
			delete(m.st.Jobs, id)
			for k := range m.st.SeasonTold {
				if len(k) > len(id) && k[:len(id)+1] == id+"/" {
					delete(m.st.SeasonTold, k)
				}
			}
			log.Printf("glitchmas tree: %s packed away", id)
			changed = true
		}
	}
	if want != "" && m.st.Seasons[want] == nil && treeEnabled() {
		if tpl, ok := m.t.Seasons[treeTemplate]; ok {
			job := tpl
			job.Offer = append([]string(nil), tpl.Offer...)
			job.Phases = append([]projPhaseDef(nil), tpl.Phases...)
			n, known := int64(0), false
			if f, ok := m.h.ProvidedLocked("feats.yesterday").(func() (int64, bool)); ok {
				n, known = f()
			}
			job.Scale = treeScale(n, known)
			if m.st.Seasons == nil {
				m.st.Seasons = map[string]*projJob{}
			}
			m.st.Seasons[want] = &job
			log.Printf("glitchmas tree: %s set out on %s at %.2fx (yesterday's players %d, known %v)", want, job.Street, job.Scale, n, known)
			changed = true
			m.treeSay(want, "spawn", treeTextSpawn)
		}
	}
	if changed {
		m.save()
		if want != "" && m.st.Seasons[want] != nil {
			m.broadcast(want)
		}
	}
	m.treeArm(now, on)
}

// treeArm arms the next wake: the season's end, or (out of season) its opening, woken at least every seasonWakeMax.
func (m *projects) treeArm(now time.Time, on bool) {
	if !on && m.treeStarting == nil {
		if wait := glitchmasStartIn(now); wait > 0 {
			m.treeStarting = m.h.After(min(wait, seasonWakeMax), func() {
				m.treeStarting = nil
				m.treeWake()
			})
		}
	}
	if on && m.treeEnding == nil {
		if left := glitchmasLeft(now); left > 0 && left < 300*24*time.Hour {
			m.treeEnding = m.h.After(left+time.Second, func() {
				m.treeEnding = nil
				m.treeWake()
			})
		}
	}
}

// seasonPhaseDone is a seasonal project's phase finished (projects.go settleIfComplete): Global's line.
func (m *projects) seasonPhaseDone(jobID string, phase int, final bool) {
	switch {
	case final:
		m.treeSay(jobID, "lit", treeTextLit)
	case phase == 0:
		m.treeSay(jobID, "stood", treeTextStood)
	case phase == 1:
		m.treeSay(jobID, "trimmed", treeTextTrimmed)
	}
}

// treeSay posts a Global line once per project and moment (none without the chat module).
func (m *projects) treeSay(jobID, moment, text string) {
	key := jobID + "/" + moment
	if m.st.SeasonTold[key] {
		return
	}
	post, _ := m.h.ProvidedLocked("channels.notice").(func(string, string))
	if post == nil {
		return
	}
	post("global", text)
	if m.st.SeasonTold == nil {
		m.st.SeasonTold = map[string]bool{}
	}
	m.st.SeasonTold[key] = true
	m.save()
}

// treeDev is project_tree_dev (GRODDLE_PROJECTS_DEV=1): the QA panel's online steps (see the top).
func (m *projects) treeDev(cl *Client, frame json.RawMessage) {
	var msg struct {
		Op    string  `json:"op"`
		Req   string  `json:"req"`
		N     int64   `json:"n"`
		Fill  bool    `json:"fill"`
		Scale float64 `json:"scale"`
	}
	if !m.feat.dev || json.Unmarshal(frame, &msg) != nil {
		m.refuse(cl, projectTextNoJob)
		return
	}
	id := ""
	for _, j := range m.seasonOffer(cl.Street()) {
		id = j
	}
	if id == "" {
		m.refuse(cl, projectTextNotHere)
		return
	}
	job := *m.st.Seasons[id]
	r := m.row(id)
	if r.Started == 0 {
		r.Started = m.ms()
	}
	switch msg.Op {
	case "reset":
		delete(m.st.Jobs, id)
		for _, k := range []string{"spawn", "stood", "trimmed", "lit"} {
			delete(m.st.SeasonTold, id+"/"+k)
		}
		if msg.Scale >= treeScaleMin && msg.Scale <= treeScaleMax {
			m.st.Seasons[id].Scale = math.Round(msg.Scale*100) / 100
		}
		log.Printf("glitchmas tree: %s reset by %s (project_tree_dev, %.2fx)", id, cl.Name(), m.st.Seasons[id].Scale)
		m.save()
		m.broadcast(id)
		return
	case "skip":
		r.Ready = 0
	case "give", "fill":
		if r.Done > 0 {
			m.refuse(cl, projectTextDone)
			return
		}
		r.Ready = 0
		for _, v := range m.reqs(job, r) {
			if msg.Op == "give" && v.ID != msg.Req {
				continue
			}
			left := v.Need - v.got - v.held
			if msg.Op == "give" && !msg.Fill {
				left = min(left, max(0, msg.N))
			}
			if left <= 0 {
				continue
			}
			r.Got[v.ID] += left
			m.contribute(r, cl.ID(), cl.Name(), left*v.Cost, "")
		}
		log.Printf("glitchmas tree: %s %s %s by %s (project_tree_dev)", id, msg.Op, msg.Req, cl.Name())
		m.settleIfComplete(id, cl.ID())
	default:
		m.refuse(cl, projectTextNoJob)
		return
	}
	m.save()
	m.broadcast(id)
}

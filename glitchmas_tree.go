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
//   - Done, it opens no road and rests no street, and it never takes the featured slot.
//   - Keepsakes (slice 2, Austin's pick 7): every helper is owed the felt Glitchmas Tree (item
//     glitchmas_tree) once a season, when the tree is lit, or at the season's end when it never was;
//     a lit tree's helpers also get the Tree Lighter badge (gx_tree_lighter). Each rides the owed queue
//     (project_keepsake, acked with project_ack) so a player offline then gets it at their next
//     connect; SeasonTold "<job>/kept/<player>" keeps it to once. The game puts the item in the pack
//     (its save), as every project reward that is not a ledger item.
//   - Its row carries "lighters" (the top 11 over all three phases, by base cost) and "helpers" (how
//     many put anything in): the top 11's ornaments hang on the tree and its Look names them.
//
// QA (GRODDLE_PROJECTS_DEV=1 only, as project_featured_dev): {"t":"project_tree_dev","op":…} on the
// tree's street, so one reviewer can walk every phase online alone (the game's ?qa=glitchmas panel):
//
//	{"op":"give","req":"gx305","n":1}   n more of a requirement, as the sender's contribution ("fill": all it needs)
//	{"op":"fill"}                       the current phase's every requirement filled (it settles: Global's line, rewards)
//	{"op":"skip"}                       the delay before the next phase skipped
//	{"op":"reset","scale":1.5}          the row cleared and the lines unsaid; the size set when given (0.5 to 2)
//
// Admin (the console's Glitchmas Tree card, site src/AdminGlitchmasTree.php, signed as every admin call:
// admin.go): POST /realtime/v1/glitchmas_tree {"op":"status"|"scale"|"spawn"|"reset","scale":1.2}.
// status says how the tree stands; scale sets the size while phase 1 has nothing in it yet (0.5 to 2);
// spawn makes this season's tree now (a missed timer); reset clears its row and lines (start again).
//
// -glitchmas-tree=false holds it back (no tree is made; one made already stays until its season ends).

import (
	"encoding/json"
	"flag"
	"fmt"
	"hash/fnv"
	"log"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	treeTemplate   = "glitchmas_tree"
	treeRefPlayers = 20.0
	treeScaleMin   = 0.5
	treeScaleMax   = 2.0
	treeSwag       = 11 // a swag of bulbs: amounts in elevens stay in elevens
	treeLighters   = 11 // the top helpers whose ornaments hang on the tree
	treeKeepsake   = "glitchmas_tree"
	treeBadge      = "gx_tree_lighter"
)

// Global's lines (the game's js/glitchmas-tree.js TREE_GLOBAL; ours, no dashes).
const (
	treeTextSpawn   = "Glitchmas is here! Help raise and light the Glitchmas Tree in Groddle Forest Junction."
	treeTextStood   = "The Glitchmas Tree stands in Groddle Forest Junction! Trimming starts in a Groddle day."
	treeTextTrimmed = "The Glitchmas Tree is trimmed! Stringing the lights starts in a Groddle day: bring Bulbs."
	treeTextLit     = "The Glitchmas Tree in Groddle Forest Junction is lit! Merry Glitchmas, everyone."
	// The keepsake's card (the game's TREE_TEXT.keepsake / keepsakeUnlit).
	treeTextKeptLit   = "Thank you for helping light the Glitchmas Tree! A little felt Glitchmas Tree for your home came with the post."
	treeTextKeptUnlit = "The Glitchmas Tree was packed away before it was lit, but thank you for helping! A little felt Glitchmas Tree for your home came with the post."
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

// seasonEveryone is every player online, in id order: this season's tree is told to all of them (the game's
// Map pin on Groddle Forest Junction and the Calendar's Glitchmas line come from its row), not only to those
// on its street. Before, a player saw neither until they had been to the Junction once.
func (m *projects) seasonEveryone() []*Client {
	out := make([]*Client, 0, len(m.h.clients))
	for _, cl := range m.h.clients {
		if cl.Online() {
			out = append(out, cl)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID() < out[j].ID() })
	return out
}

// seasonSync answers a project_sync with this season's projects whose board is not on the asker's street (the
// street's own came in project_street), each as a project_state with the asker's share.
func (m *projects) seasonSync(cl *Client) {
	g := gStreet(cl.Street())
	ids := make([]string, 0, len(m.st.Seasons))
	for id, j := range m.st.Seasons {
		here := false
		for _, s := range j.Offer {
			if cl.Street() != "" && s == g {
				here = true
				break
			}
		}
		if !here {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		m.h.SendLocked(cl, map[string]any{"t": "project_state", "job": id, "now": m.ms(), "row": m.rowJSON(id, m.st.Jobs[id], cl.ID())})
	}
}

func (m *projects) registerTree(r *Registry) {
	r.OnConnect(func(*Client) { m.treeWake() })
	r.Handle("project_tree_dev", m.treeDev)
	r.Handle("project_tree_claim", m.treeClaim)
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
			if r := m.st.Jobs[id]; r != nil && r.Done == 0 {
				m.treeKeepsakes(id, false) // never lit: the helpers still get their keepsake (no badge)
			}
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
		m.treeKeepsakes(jobID, true)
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
		for k := range m.st.SeasonTold {
			if strings.HasPrefix(k, id+"/") {
				delete(m.st.SeasonTold, k)
			}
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
		if r.PhaseOpened > m.ms() {
			r.PhaseOpened = m.ms()
		}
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

// treeHelpers is everyone who put anything into a tree, over all its phases, by base cost (most
// first; a tie keeps who came first).
func treeHelpers(r *projRow) []projContrib {
	if r == nil {
		return nil
	}
	at := map[int64]int{}
	var out []projContrib
	for _, rec := range r.Per {
		for _, c := range rec.Mine {
			if c.ID == 0 || c.Cost <= 0 {
				continue
			}
			if i, ok := at[c.ID]; ok {
				out[i].Cost += c.Cost
				if c.Name != "" {
					out[i].Name = c.Name
				}
				continue
			}
			at[c.ID] = len(out)
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Cost > out[b].Cost })
	return out
}

// treeKeepsakeID is the owed message's id for a season's keepsake to one player (fixed, so it is owed once).
func treeKeepsakeID(jobID string, player int64) string {
	return "job-k-" + jobID + "-" + strconv.FormatInt(player, 10)
}

// treeKeepsakes owes every helper of the tree its keepsake (and, lit, the Tree Lighter badge), once a season each.
func (m *projects) treeKeepsakes(jobID string, lit bool) {
	helpers := treeHelpers(m.st.Jobs[jobID])
	if len(helpers) == 0 {
		return
	}
	year := strings.TrimPrefix(jobID, "xmas-tree-")
	text := treeTextKeptUnlit
	if lit {
		text = treeTextKeptLit
	}
	if m.st.SeasonTold == nil {
		m.st.SeasonTold = map[string]bool{}
	}
	n := 0
	for _, c := range helpers {
		key := jobID + "/kept/" + strconv.FormatInt(c.ID, 10)
		if m.st.SeasonTold[key] {
			continue
		}
		m.st.SeasonTold[key] = true
		msg := map[string]any{"t": "project_keepsake", "id": treeKeepsakeID(jobID, c.ID), "job": jobID, "season": year, "item": treeKeepsake, "lit": lit, "text": text}
		if lit {
			msg["badge"] = treeBadge
		}
		m.owe(c.ID, treeKeepsakeID(jobID, c.ID), msg)
		n++
	}
	if n > 0 {
		log.Printf("glitchmas tree: %s keepsakes owed to %d helpers (lit %v)", jobID, n, lit)
		m.save()
	}
}

const (
	treeTextKeptVisitor = "Happy Glitchmas! A little felt Glitchmas Tree for your home came with the post."
	treeTextAlreadyKept = "You already took a Glitchmas Tree this Glitchmas."
	treeTextNotLitYet   = "The Glitchmas Tree is not lit yet. Help string its lights!"
)

// treeClaim handles project_tree_claim (#1331, Austin 2026-12-15): any player who missed the town tree
// lighting can still claim 1 free felt Glitchmas Tree + String of Lights from the lit tree during Glitchmas.
func (m *projects) treeClaim(cl *Client, _ json.RawMessage) {
	m.treeWake()
	id := ""
	for _, j := range m.seasonOffer(cl.Street()) {
		id = j
	}
	if id == "" {
		m.refuse(cl, projectTextNotHere)
		return
	}
	r := m.st.Jobs[id]
	if r == nil || r.Done == 0 {
		m.refuse(cl, treeTextNotLitYet)
		return
	}
	if m.st.SeasonTold == nil {
		m.st.SeasonTold = map[string]bool{}
	}
	key := id + "/kept/" + strconv.FormatInt(cl.ID(), 10)
	if m.st.SeasonTold[key] {
		m.refuse(cl, treeTextAlreadyKept)
		return
	}
	m.st.SeasonTold[key] = true
	year := strings.TrimPrefix(id, "xmas-tree-")
	msg := map[string]any{
		"t":      "project_keepsake",
		"id":     treeKeepsakeID(id, cl.ID()),
		"job":    id,
		"season": year,
		"item":   treeKeepsake,
		"lit":    true,
		"badge":  false,
		"text":   treeTextKeptVisitor,
	}
	m.owe(cl.ID(), treeKeepsakeID(id, cl.ID()), msg)
	m.save()
	log.Printf("glitchmas tree: %s latecomer keepsake claimed by %s (%d)", id, cl.Name(), cl.ID())
}

// treeOrnament is one helper's own ornament on the tree (G1375 slice 3): its variant (pack 1's A four,
// js/glitchmas-tree.js HUNG_ORNAMENTS) and its spot (one of the tree's 22 red ornament spots,
// ORNAMENT_SPOTS; -1 when all were taken: hung, not drawn).
type treeOrnament struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	V    int    `json:"v"`
	Spot int    `json:"spot"`
}

const (
	treeHungSpots    = 22 // js/glitchmas-tree.js HUNG_MAX (ORNAMENT_SPOTS.length)
	treeHungVariants = 4  // HUNG_ORNAMENTS
	treeHungStep     = 7  // HUNG_STEP: coprime with treeHungSpots, so every spot is tried once
)

// treeHungSeed is FNV-1a (32 bit) of "<job>:<player>", as js/glitchmas-tree.js hungSeed.
func treeHungSeed(jobID string, player int64) uint32 {
	f := fnv.New32a()
	f.Write([]byte(jobID + ":" + strconv.FormatInt(player, 10)))
	return f.Sum32()
}

// treeHungFor is a player's variant and the first free spot in their seed's order (-1: all taken).
func treeHungFor(jobID string, player int64, taken map[int]bool) (v, spot int) {
	seed := treeHungSeed(jobID, player)
	spot = -1
	for k := 0; k < treeHungSpots; k++ {
		at := int((uint64(seed) + uint64(k*treeHungStep)) % treeHungSpots)
		if !taken[at] {
			spot = at
			break
		}
	}
	return int(seed % treeHungVariants), spot
}

// treeSeasonJob is the season job a row belongs to, "" for every other row.
func (m *projects) treeSeasonJob(r *projRow) string {
	for id := range m.st.Seasons {
		if m.st.Jobs[id] == r {
			return id
		}
	}
	return ""
}

// treeHang hangs a tree helper's own ornament the first time they put anything in (a later gift
// only keeps their name current): its spot and variant from their seed, so every screen draws the same tree.
func (m *projects) treeHang(r *projRow, player int64, name string) {
	if r == nil || player <= 0 {
		return
	}
	job := m.treeSeasonJob(r)
	if job == "" {
		return
	}
	taken := map[int]bool{}
	for i := range r.Hung {
		if r.Hung[i].ID == player {
			if name != "" {
				r.Hung[i].Name = name
			}
			return
		}
		if r.Hung[i].Spot >= 0 {
			taken[r.Hung[i].Spot] = true
		}
	}
	v, spot := treeHungFor(job, player, taken)
	r.Hung = append(r.Hung, treeOrnament{ID: player, Name: name, V: v, Spot: spot})
}

// treeRowJSON adds a seasonal row's lighters (the top 11 over the whole project) and helpers (rowJSON).
func treeRowJSON(out map[string]any, r *projRow) {
	all := treeHelpers(r)
	top := all[:min(treeLighters, len(all))]
	if top == nil {
		top = []projContrib{}
	}
	out["lighters"], out["helpers"] = top, len(all)
	drawn := []treeOrnament{}
	if r == nil {
		out["hung"], out["hungAll"] = drawn, 0
		return
	}
	for _, o := range r.Hung {
		if o.Spot >= 0 {
			drawn = append(drawn, o)
		}
	}
	out["hung"], out["hungAll"] = drawn, len(r.Hung)
}

func init() { serviceHandlers["glitchmas_tree"] = adminGlitchmasTree }

// treeStatus is how this season's tree stands, for the console.
func (m *projects) treeStatus() map[string]any {
	now := m.h.Now()
	out := map[string]any{"status": "ok", "season": glitchmasOn(now), "enabled": treeEnabled(), "job": ""}
	for id, j := range m.st.Seasons {
		out["job"], out["scale"], out["street"] = id, seasonScaleOf(*j), j.Street
		r := m.st.Jobs[id]
		phase, done, bulbs := 0, int64(0), int64(0)
		if r != nil {
			phase, done, bulbs = r.Phase, r.Done, r.Got["gx305"]
		}
		helpers := treeHelpers(r)
		out["phase"], out["phases"], out["done"], out["bulbs"], out["helpers"] = phase+1, len(j.Phases), done, bulbs, len(helpers)
		out["ready"] = int64(0)
		if r != nil {
			out["ready"] = r.Ready
		}
		out["scalable"] = r == nil || (r.Phase == 0 && r.Done == 0 && len(helpers) == 0)
	}
	return out
}

func adminGlitchmasTree(h *Hub, body []byte) (int, any) {
	var c struct {
		Op    string  `json:"op"`
		Scale float64 `json:"scale"`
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
	id := ""
	for j := range m.st.Seasons {
		id = j
	}
	switch c.Op {
	case "", "status":
	case "spawn":
		if !treeEnabled() {
			return http.StatusOK, statusOf("held")
		}
		if !glitchmasOn(m.h.Now()) {
			return http.StatusOK, statusOf("off-season")
		}
		m.treeWake()
		log.Printf("glitchmas tree: spawn asked by an admin (%s)", m.treeStatus()["job"])
	case "scale":
		st := m.treeStatus()
		if id == "" {
			return http.StatusOK, statusOf("none")
		}
		if st["scalable"] != true {
			return http.StatusOK, statusOf("started")
		}
		if c.Scale < treeScaleMin || c.Scale > treeScaleMax {
			return http.StatusBadRequest, adminBad
		}
		m.st.Seasons[id].Scale = math.Round(c.Scale*100) / 100
		log.Printf("glitchmas tree: %s sized %.2fx by an admin", id, m.st.Seasons[id].Scale)
		m.save()
		m.broadcast(id)
	case "reset":
		if id == "" {
			return http.StatusOK, statusOf("none")
		}
		delete(m.st.Jobs, id)
		for k := range m.st.SeasonTold {
			if strings.HasPrefix(k, id+"/") && !strings.HasPrefix(k, id+"/kept/") {
				delete(m.st.SeasonTold, k)
			}
		}
		if m.st.SeasonTold == nil { // a state saved before anything was told (omitempty)
			m.st.SeasonTold = map[string]bool{}
		}
		m.st.SeasonTold[id+"/spawn"] = true // reset is not a new season: Global is not told again
		log.Printf("glitchmas tree: %s reset by an admin", id)
		m.save()
		m.broadcast(id)
	default:
		return http.StatusBadRequest, adminBad
	}
	return http.StatusOK, m.treeStatus()
}

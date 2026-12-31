package main

// Restorations on real players' homes (register G328, the Philanthropic
// Member of the Social Construct badge; lane HOMES3): a worn-out
// cultivation's restoration project, run by projects.go as a project of kind
// "restore" that everyone the owner lets stand on their home street (or in
// their house, for the back yard) shares. The rules are GameServerJS
// quest.js type 5 and players/inc_jobs.js:
//
//   - Anyone at the proto may put items, currants and work into it, the owner
//     too; the requirements, buckets and groups are the restoration class's
//     (items/proto_*.js job_class_id; the source amounts, divisor 1, as solo).
//   - Each contributor's reward is the class rewards x (their base cost / the
//     phase's total base cost, quest.js getTotalBasecost 1606-1615) x the
//     proto's lifespan multiplier (onJobComplete 1762-1767,
//     getMaxWearMultiplier; jobs_familiar_job_complete_do 437-438).
//   - A contributor who is not the owner and put in more than half gets the
//     Philanthropic Member of the Social Construct badge (inc_jobs.js
//     459-463): the reward says so (philanthropic) and the game grants it.
//   - Finished, the owner's item comes back (doJobEffects type 5): the owner
//     is told home_restored, kept until they ack it, whether or not they put
//     anything in.
//
// The job is made from the site's word: groddle/v1/homes/<id>/street
// (groddle-afternoon-site src/HomeStreet.php) reads the owner's stored save
// and signs a token for each worn-out item ({k: home_restore, sub, o, job,
// proto, yard, mult}); a player at that home hands it over (project_home)
// and the job exists from then on (it is kept in -projects-file). Its id is
// h<owner>-<item>-<cycle>, base 36 (y in place of h for the back yard), the
// same in both games. The owner drops it (project_home_drop) when they pour Wine of the
// Dead on the proto or remove it: everything put in is lost, as in the
// source. A finished restoration is forgotten two hours later.
//
// Tower floors (G795, kind "tower"): once a Tower's owner starts a floor at the
// Workbench (tower.js tower_start_expand, the owner's alone), the floor is a
// project everyone on the floor under construction shares. In Glitch it was a
// Workbench job (items/tower_expander.js configureJob, quests/job_tower_floor_3
// ..9.js, quest type 5) and items/include/jobs.js let anyone put items and
// work into a job with no owner check; the rest of the Tower's verbs were the
// owner's (furniture_tower_chassis.js pols_is_owner). The site signs it from
// the owner's stored save ({k: home_tower, sub, o, job, floor, got}); its id is
// t<owner>-<floor>, base 36, its street TOWER_<owner>_<floor - 1> (the floor
// under construction, homes.go towerOwner), its one phase job_tower_floor_<n>
// at divisor 1 (data/projects.json, the game's js/home-tower.js TOWER_JOBS).
// got is what the owner put in alone before the floor was shared: taken once,
// when the project is made, each count cut to its requirement's need, as progress. The
// rules otherwise are a restoration's (no winners, no rewards in the class,
// the Philanthropic Member badge for a visitor over half: inc_jobs.js 420-470
// covers every type 5 job). Finished, the owner is told home_tower_floor until
// they ack it, and the game adds the floor (tower.js tower_end_expand).
//
// Cancelling a floor (ours, Austin 2026-12-05: "for convenience sake I'd like to let folks
// cancel"; Glitch had no way to give up a started floor): the owner's project_home_drop on a
// Tower floor not yet built cancels it. Every item and currant given to the shared floor goes back
// to whoever gave it (projRow.Gave; the start from the token is progress), each as a credit through the site's ledger with
// its own job-r- id (once per id, as a reward), told as project_refund until acked; work is not
// given back. The owner is told home_tower_cancelled until acked (the game takes the floor
// under construction away: js/home-tower.js cancelExpansion), and until then the job's id is
// remembered (TowerCancels), so a token signed from the owner's save before it was stored
// opens nothing. Refused while a give is still with the ledger, once the floor is built, and for
// a floor from before this record whose unrecorded items still cannot be uniquely attributed from Per.
//
// Client to server:
//
//	{"t":"project_home","token":"…"}       a restoration or a Tower floor the site vouches for (then project_state for it)
//	{"t":"project_home_drop","job":"h7-c-1"}  the owner gives it up
//
// Server to client (beside projects.go's):
//
//	{"t":"project_reward",…,"owner":7,"yard":"street","philanthropic":true}
//	{"t":"home_restored","id":"job-h-h7-c-1","job":"h7-c-1","proto":"proto_metal_rock","yard":"street","end":"rock_metal_2","by":7}   to the owner (ack it; by: who finished it)
//	{"t":"home_tower_floor","id":"job-h-t7-3","job":"t7-3","floor":3}   to the owner (ack it): the floor is built
//	{"t":"home_tower_cancelled","id":"job-h-c-…","job":"t7-3","floor":3}   to the owner (ack it): the floor is cancelled
//	{"t":"project_refund","id":"job-r-x…","job":"t7-3","owner":7,"floor":3,"items":{"beam":4},"currants":0}   to each giver (ack it): in the ledger already

import (
	"encoding/json"
	"fmt"
	"log"
	"regexp"
	"sort"
	"strconv"
	"time"
)

const (
	homeJobsPerOwner = 120           // ours: more than a full yard and back yard of cultivations
	homeJobForget    = 2 * time.Hour // a finished restoration is dropped after this (longer than a token lives)
	homeRestoredPre  = "job-h-"

	projectTextNotYours = "Only the owner can give up this project." // ours

	homeCancelPre = "job-h-c-" // a cancelled Tower floor's owed id (then the boot and a sequence)
	refundPre     = "job-r-x"  // a cancel's refund credit (job-r-: the site's ledger takes it as a reward that pays)

	projectTextTowerBuilt  = "This floor is already built."                                                         // ours
	projectTextTowerBusy   = "Something put in is still being counted. Try again in a moment."                      // ours
	projectTextTowerLegacy = "Friends put things into this floor before floors could be cancelled, so it can't be." // ours
)

var homeJobRe = regexp.MustCompile(`^([hypctml])([0-9a-z]{1,8})-[0-9a-z]{1,4}-[0-9a-z]{1,2}(?:-([1-9][0-9]?))?$`)

// towerJobRe is a Tower floor's id: t, the owner and the floor being built (3..9), base 36.
var towerJobRe = regexp.MustCompile(`^t([0-9a-z]{1,8})-([3-9])$`)

type projRestoration struct {
	Phases []projPhaseDef `json:"phases"`
	// The items the proto comes back as (quest.js doJobEffects type 5 choose_one; the game's cultivationDef endItems).
	Ends []string `json:"ends,omitempty"`
}

type homeRestoreClaims struct {
	K     string  `json:"k"`
	Sub   int64   `json:"sub"`
	O     int64   `json:"o"`
	Job   string  `json:"job"`
	Proto string  `json:"proto"`
	Yard  string  `json:"yard"`
	Mult  float64 `json:"mult"`
	Exp   int64   `json:"exp"`
	// A Tower floor's (k home_tower): the floor being built and what the owner put in alone so far.
	Floor int              `json:"floor"`
	Got   map[string]int64 `json:"got"`
	// A floor already being built before gives were recorded from its start: what the owner had put
	// in alone then (the site's count of the stored saves, HomeStreet::snapshotTowerLegacy).
	Legacy map[string]int64 `json:"lgot,omitempty"`
}

// isHomeKind: a project on someone's home, made from the site's word (a restoration or a Tower floor).
func isHomeKind(kind string) bool { return kind == "restore" || kind == "tower" }

// job is a project's definition: the table's, or a restoration made at a home.
func (m *projects) job(id string) (projJob, bool) {
	if j, ok := m.t.Jobs[id]; ok {
		return j, true
	}
	if j := m.st.Homes[id]; j != nil {
		return *j, true
	}
	if j := m.st.Seasons[id]; j != nil {
		return *j, true // G1375: this season's Glitchmas Tree (glitchmas_tree.go)
	}
	return projJob{}, false
}

// homeRestoreYard maps a restoration job id's prefix letter and optional room number
// to its canonical yard name ("street", "back", "balcony", "bog_cellar:1", "tree", "model:1", "lot:1").
func homeRestoreYard(letter, roomStr string) (string, bool) {
	switch letter {
	case "h":
		return "street", roomStr == ""
	case "y":
		return "back", roomStr == ""
	}
	room := 0
	if roomStr != "" {
		room = homeRoomNumber(roomStr)
		if room == 0 {
			return "", false
		}
	}
	for _, k := range roomKinds {
		for yname, code := range k.Yards {
			if code == letter {
				if !k.hasRoom(room) {
					return "", false
				}
				if room == 0 {
					return yname, true
				}
				return yname + ":" + strconv.Itoa(room), true
			}
		}
	}
	return "", false
}

// homeStreetOf is where a restoration is offered: the home street, the house (back yard),
// or the room street (APT_<id>[_<n>], TREE_<id>[_<n>], MODEL_<id>_<n>, LOT_<id>_<n>).
func homeStreetOf(owner int64, yard string) string {
	if owner <= 0 {
		return ""
	}
	if yard == "street" {
		return homeStreetPrefix + strconv.FormatInt(owner, 10)
	}
	if yard == "back" {
		return houseStreetPrefix + strconv.FormatInt(owner, 10)
	}
	if kind, room := homeYardOf(yard); kind != "" {
		return homeRoomStreet(kind, owner, room)
	}
	return ""
}

// towerFloorJob is a Tower floor's definition from its owner and the floor being built.
func towerFloorJob(owner int64, floor int) projJob {
	street := towerStreetPrefix + strconv.FormatInt(owner, 10) + "_" + strconv.Itoa(floor-1)
	return projJob{Kind: "tower", Street: street, Offer: []string{street}, Phases: []projPhaseDef{{C: "job_tower_floor_" + strconv.Itoa(floor)}}, Divisor: 1, Owner: owner, Mult: 1}
}

// towerJobOK checks a Tower floor's definition against its id and the table.
func (m *projects) towerJobOK(id string, j projJob) bool {
	sub := towerJobRe.FindStringSubmatch(id)
	if sub == nil || j.Kind != "tower" || j.Owner <= 0 || strconv.FormatInt(j.Owner, 36) != sub[1] {
		return false
	}
	floor, _ := strconv.Atoi(sub[2])
	want := towerFloorJob(j.Owner, floor)
	if _, ok := m.t.Classes[want.Phases[0].C+"/1"]; !ok {
		return false
	}
	return len(j.Phases) == 1 && j.Phases[0] == want.Phases[0] && j.Divisor == 1 && j.Street == want.Street && len(j.Offer) == 1 && j.Offer[0] == want.Street
}

// homeJobOK checks a restoration's (or a Tower floor's) definition against its id and the table.
func (m *projects) homeJobOK(id string, j projJob) bool {
	if j.Kind == "tower" {
		return m.towerJobOK(id, j)
	}
	sub := homeJobRe.FindStringSubmatch(id)
	if sub == nil || j.Kind != "restore" || j.Owner <= 0 || strconv.FormatInt(j.Owner, 36) != sub[2] {
		return false
	}
	wantYard, ok := homeRestoreYard(sub[1], sub[3])
	if !ok || j.Yard != wantYard {
		return false
	}
	rest, ok := m.t.Restorations[j.Proto]
	if !ok || len(rest.Phases) == 0 || len(j.Phases) != len(rest.Phases) {
		return false
	}
	for i, p := range rest.Phases {
		if j.Phases[i] != p {
			return false
		}
		if _, ok := m.t.Classes[p.C+"/1"]; !ok {
			return false
		}
	}
	street := homeStreetOf(j.Owner, j.Yard)
	return street != "" && j.Divisor == 1 && j.Street == street && len(j.Offer) == 1 && j.Offer[0] == street && j.Mult >= 1 && j.Mult <= 2
}

// homeOffer is the restorations on a home street, in a house, or in an apartment, treehouse,
// estate or extra Quarter lot, and a Tower's floor under construction on that floor, in id order (for project_sync).
func (m *projects) homeOffer(street string) []string {
	owner, _ := doorOwner(street)
	if owner == 0 {
		owner = towerOwner(street)
	}
	if owner == 0 {
		return nil
	}
	var out []string
	for id, j := range m.st.Homes {
		if j.Owner == owner && j.Street == street {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

// homeJob is project_home: the site's token names a worn-out item at a home; its project exists from now on.
func (m *projects) homeJob(cl *Client, frame json.RawMessage) {
	var msg struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(frame, &msg)
	var c homeRestoreClaims
	err := errBuddyOff
	if len(m.secret) > 0 {
		err = errBuddyToken
		if raw, e := signedBody(m.secret, msg.Token); e == nil && json.Unmarshal(raw, &c) == nil && (c.K == "home_restore" || c.K == "home_tower") && c.O > 0 {
			switch {
			case c.Sub != cl.ID():
				err = errBuddyOwner
			case c.Exp < m.h.Now().Unix():
				err = errBuddyExpired
			default:
				err = nil
			}
		}
	}
	if err != nil {
		m.h.ErrorLocked(cl, "homes", err.Error())
		return
	}
	m.forgetHomeJobs()
	id := c.Job
	// A floor its owner cancelled, before the owner's game has stored the cancel: the token is from the old save.
	if tell, ok := m.st.TowerCancels[id]; ok && c.K == "home_tower" {
		if m.owedTo(c.O, tell) {
			m.h.SendLocked(cl, map[string]any{"t": "project_state", "job": id, "now": m.ms(), "row": m.rowJSON(id, nil, 0), "gone": true})
			return
		}
		delete(m.st.TowerCancels, id)
	}
	if have := m.st.Homes[id]; have != nil {
		m.h.SendLocked(cl, map[string]any{"t": "project_state", "job": id, "now": m.ms(), "row": m.rowJSON(id, m.st.Jobs[id], cl.ID())})
		return
	}
	if c.K == "home_tower" {
		m.towerJob(cl, id, c)
		return
	}
	yard := c.Yard
	if yard == "" {
		yard = "street"
	}
	rest := m.t.Restorations[c.Proto]
	street := homeStreetOf(c.O, yard)
	j := projJob{Kind: "restore", Street: street, Offer: []string{street}, Phases: append([]projPhaseDef(nil), rest.Phases...), Divisor: 1,
		Owner: c.O, Proto: c.Proto, Yard: yard, Mult: min(2, max(1, c.Mult))}
	if !m.homeJobOK(id, j) {
		m.refuse(cl, projectTextNoJob)
		return
	}
	n := 0
	for _, h := range m.st.Homes {
		if h.Owner == c.O {
			n++
		}
	}
	if n >= homeJobsPerOwner {
		m.refuse(cl, projectTextNotSaved)
		return
	}
	m.st.Homes[id] = &j
	if !m.save() {
		delete(m.st.Homes, id)
		m.refuse(cl, projectTextNotSaved)
		return
	}
	log.Printf("project %s: restoration of %d's %s (%s yard) opened by %d", id, c.O, c.Proto, yard, cl.ID())
	m.h.SendLocked(cl, map[string]any{"t": "project_state", "job": id, "now": m.ms(), "row": m.rowJSON(id, nil, cl.ID())})
}

// towerJob makes a Tower floor's project from the site's word: what the owner put in alone so far
// is its start, each count cut to its requirement's need (an id the floor does not have is left out).
func (m *projects) towerJob(cl *Client, id string, c homeRestoreClaims) {
	j := towerFloorJob(c.O, c.Floor)
	if !m.towerJobOK(id, j) {
		m.refuse(cl, projectTextNoJob)
		return
	}
	n := 0
	for _, h := range m.st.Homes {
		if h.Owner == c.O {
			n++
		}
	}
	if n >= homeJobsPerOwner {
		m.refuse(cl, projectTextNotSaved)
		return
	}
	cls, _ := m.t.class(j, 0)
	got := map[string]int64{}
	r := m.row(id)
	r.Gave = nil
	// Austin 2026-12-07 ("legacy = once"): a floor started before gives were recorded keeps its
	// start the owner's, as before, until its one cancel (TowerLegacy).
	legacy := len(c.Legacy) > 0 && m.st.TowerLegacy[id] == 0
	for _, q := range cls.Reqs {
		if v := c.Got[q.ID]; v > 0 {
			got[q.ID] = min(v, q.Need)
		}
		if n := min(c.Legacy[q.ID], got[q.ID]); legacy && n > 0 {
			switch q.Type {
			case "item":
				r.noteGave(c.O, q.C, n)
			case "currants":
				r.noteGave(c.O, "$", n)
			}
		}
	}
	m.st.Homes[id] = &j
	r.Got = got
	// The start is the floor's progress only: a cancel gives back what was given here (Gave).
	r.Recorded = !legacy
	if !m.save() {
		delete(m.st.Homes, id)
		delete(m.st.Jobs, id)
		m.refuse(cl, projectTextNotSaved)
		return
	}
	log.Printf("project %s: floor %d of %d's Tower opened by %d (%d requirements started)", id, c.Floor, c.O, cl.ID(), len(got))
	m.h.SendLocked(cl, map[string]any{"t": "project_state", "job": id, "now": m.ms(), "row": m.rowJSON(id, r, cl.ID())})
	// Everything the owner had put in alone may already be the whole floor.
	m.settleIfComplete(id)
}

// towerBuilt is tower_end_expand for the owner: the floor is built, told until acked.
func (m *projects) towerBuilt(jobID string, job projJob) {
	floor := 0
	if sub := towerJobRe.FindStringSubmatch(jobID); sub != nil {
		floor, _ = strconv.Atoi(sub[2])
	}
	log.Printf("project %s done: floor %d of %d's Tower built", jobID, floor, job.Owner)
	m.owe(job.Owner, homeRestoredPre+jobID, map[string]any{"t": "home_tower_floor", "id": homeRestoredPre + jobID, "job": jobID, "floor": floor})
	// #883: the floor stands for everyone at once too (tower_end_expand built it in the location).
	m.writeHome(&homeWrite{Owner: job.Owner, Job: jobID, Kind: "tower", Floor: floor})
}

// homeDrop is the owner giving a restoration up (Wine of the Dead, or the proto removed): what was put in is lost.
func (m *projects) homeDrop(cl *Client, frame json.RawMessage) {
	var msg struct {
		Job string `json:"job"`
	}
	if json.Unmarshal(frame, &msg) != nil || len(msg.Job) > 16 {
		return
	}
	j := m.st.Homes[msg.Job]
	if j == nil {
		return
	}
	if j.Kind == "tower" {
		m.towerCancel(cl, msg.Job, j)
		return
	}
	if j.Owner != cl.ID() {
		m.refuse(cl, projectTextNotYours)
		return
	}
	for _, g := range m.st.Gives {
		if g.Job == msg.Job {
			m.refuse(cl, projectTextCounting)
			return
		}
	}
	street := j.Street
	delete(m.st.Homes, msg.Job)
	delete(m.st.Jobs, msg.Job)
	m.save()
	log.Printf("project %s: restoration given up by its owner %d", msg.Job, cl.ID())
	gone := map[string]any{"t": "project_state", "job": msg.Job, "now": m.ms(), "row": m.rowJSON(msg.Job, nil, 0), "gone": true}
	for _, o := range m.h.StreetLocked(street) {
		m.h.SendLocked(o, gone)
	}
}

// towerCancel is the owner cancelling a Tower floor not yet built (ours, Austin 2026-12-05): what
// was put in goes back to whoever gave it, through the ledger; work is not given back.
func (m *projects) towerCancel(cl *Client, id string, j *projJob) {
	if j.Owner != cl.ID() {
		m.refuse(cl, projectTextNotYours)
		return
	}
	r := m.st.Jobs[id]
	if r != nil && r.Done > 0 {
		m.refuse(cl, projectTextTowerBuilt)
		return
	}
	for _, g := range m.st.Gives {
		if g.Job == id {
			m.refuse(cl, projectTextTowerBusy)
			return
		}
	}
	// A floor from before the record refunds the old way once (Austin 2026-12-07, "legacy = once").
	legacy := r != nil && !r.Recorded && m.st.TowerLegacy[id] == 0
	if r != nil && !legacy {
		r.Recorded = true
	}
	back, ok := m.towerRefunds(*j, r)
	if !ok {
		m.refuse(cl, projectTextTowerLegacy)
		return
	}
	if legacy {
		m.st.TowerLegacy[id] = m.ms()
	}
	floor := 0
	if sub := towerJobRe.FindStringSubmatch(id); sub != nil {
		floor, _ = strconv.Atoi(sub[2])
	}
	street := j.Street
	m.st.Seq++
	tell := fmt.Sprintf("%s%s-%s", homeCancelPre, m.boot, strconv.FormatInt(m.st.Seq, 36))
	delete(m.st.Homes, id)
	delete(m.st.Jobs, id)
	m.st.TowerCancels[id] = tell
	players := make([]int64, 0, len(back))
	for p := range back {
		players = append(players, p)
	}
	sort.Slice(players, func(a, b int) bool { return players[a] < players[b] })
	var asks []*projCredit
	for _, p := range players {
		goods := tradeGoods{Items: []tradeItem{}}
		items := map[string]int64{}
		keys := make([]string, 0, len(back[p]))
		for k := range back[p] {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			n := back[p][k]
			if k == "$" {
				goods.Currants += n
				continue
			}
			items[k] = n
			goods.Items = append(goods.Items, tradeItem{C: k, N: int(n)})
		}
		m.st.Seq++
		cid := fmt.Sprintf("%s%s-%s", refundPre, m.boot, strconv.FormatInt(m.st.Seq, 36))
		msg := map[string]any{"t": "project_refund", "id": cid, "job": id, "owner": j.Owner, "floor": floor, "items": items, "currants": goods.Currants}
		if m.ledger == nil {
			m.owe(p, cid, msg)
			continue
		}
		c := &projCredit{ID: cid, Player: p, Goods: goods}
		c.Msg, _ = json.Marshal(msg)
		m.st.Credits[cid] = c
		asks = append(asks, c)
	}
	m.owe(j.Owner, tell, map[string]any{"t": "home_tower_cancelled", "id": tell, "job": id, "floor": floor})
	m.save()
	log.Printf("project %s: floor %d of %d's Tower cancelled by its owner, %d refunds", id, floor, j.Owner, len(players))
	for _, c := range asks {
		m.askCredit(c)
	}
	gone := map[string]any{"t": "project_state", "job": id, "now": m.ms(), "row": m.rowJSON(id, nil, 0), "gone": true}
	for _, o := range m.h.StreetLocked(street) {
		m.h.SendLocked(o, gone)
	}
}

// towerRefunds is what goes back to each player when a Tower floor is cancelled: what each put in
// here by class ("$" currants), never more than the floor holds. A floor made before the record
// kept (items in it nobody is recorded for, not Recorded) attributes the unrecorded remainder from
// Per's base costs whenever that uniquely names each giver (#1135), and refuses only when whose
// they were still cannot be told (false).
func (m *projects) towerRefunds(j projJob, r *projRow) (map[int64]map[string]int64, bool) {
	out := map[int64]map[string]int64{}
	if r == nil {
		return out, true
	}
	cls, _ := m.t.class(j, 0)
	holds := map[string]int64{}
	unitCost := map[string]int64{}
	var workCost, workUnitCost int64
	workMixed := false
	for _, q := range cls.Reqs {
		n := r.Got[q.ID]
		switch q.Type {
		case "item":
			holds[q.C] += n
			if unitCost[q.C] == 0 {
				unitCost[q.C] = q.Cost
			} else if unitCost[q.C] != q.Cost {
				unitCost[q.C] = -1
			}
		case "currants":
			holds["$"] += n
			if unitCost["$"] == 0 {
				unitCost["$"] = q.Cost
			} else if unitCost["$"] != q.Cost {
				unitCost["$"] = -1
			}
		case "work":
			if n > 0 {
				workCost += n * q.Cost
				if workUnitCost == 0 {
					workUnitCost = q.Cost
				} else if workUnitCost != q.Cost {
					workMixed = true
				}
			}
		}
	}
	players := make([]int64, 0, len(r.Gave))
	for p := range r.Gave {
		players = append(players, p)
	}
	sort.Slice(players, func(a, b int) bool { return players[a] < players[b] })
	left := map[string]int64{}
	for k, n := range holds {
		left[k] = n
	}
	for _, p := range players {
		for k, n := range r.Gave[p] {
			n = min(n, left[k])
			if n <= 0 {
				continue
			}
			left[k] -= n
			if out[p] == nil {
				out[p] = map[string]int64{}
			}
			out[p][k] += n
		}
	}
	rest := false
	for _, n := range left {
		if n > 0 {
			rest = true
		}
	}
	// A floor made since every give is recorded gives back only those; its start was progress.
	if !rest || r.Recorded {
		return out, true
	}
	extra, ok := legacyTowerAttribution(j.Owner, holds, left, unitCost, workCost, workUnitCost, workMixed, out, r.Per)
	if !ok {
		return nil, false
	}
	for p, bag := range extra {
		for k, n := range bag {
			if n <= 0 {
				continue
			}
			if out[p] == nil {
				out[p] = map[string]int64{}
			}
			out[p][k] += n
		}
	}
	return out, true
}

type legacyItem struct {
	key   string
	count int64
	cost  int64
}

type legacyNeed struct {
	player int64
	cost   int64
}

func copyCounts(in map[string]int64) map[string]int64 {
	out := map[string]int64{}
	for k, n := range in {
		if n > 0 {
			out[k] = n
		}
	}
	return out
}

// legacyTowerAttribution attributes unrecorded items (left) on a pre-12-05 Tower floor from each
// contributor's base cost in Per minus their already-recorded gives (out). Returns (extra, true)
// only when there is a single valid assignment of the unrecorded items (and any work) to players;
// returns (nil, false) when two or more assignments fit or the costs do not reconcile (#1135).
func legacyTowerAttribution(owner int64, holds, left, unitCost map[string]int64, workCost, workUnitCost int64, workMixed bool, out map[int64]map[string]int64, per []projPhaseRec) (map[int64]map[string]int64, bool) {
	perCost := map[int64]int64{}
	hasOther := false
	for _, rec := range per {
		for _, c := range rec.Mine {
			if c.Cost > 0 {
				perCost[c.ID] += c.Cost
				if c.ID != owner {
					hasOther = true
				}
			}
		}
	}
	// No friend contributed on the shared server: every unrecorded item is the owner's.
	if !hasOther {
		return map[int64]map[string]int64{owner: copyCounts(left)}, true
	}
	for k, n := range holds {
		if n > 0 && unitCost[k] <= 0 {
			return nil, false
		}
	}
	if workCost > 0 && (workMixed || workUnitCost <= 0) {
		return nil, false
	}
	outCost := map[int64]int64{}
	for p, bag := range out {
		for k, n := range bag {
			if n > 0 {
				outCost[p] += n * unitCost[k]
			}
		}
	}
	var friends []legacyNeed
	var friendsSum int64
	for p, pc := range perCost {
		if p == owner {
			continue
		}
		rem := pc - outCost[p]
		if rem < 0 {
			return nil, false
		}
		if rem > 0 {
			friends = append(friends, legacyNeed{player: p, cost: rem})
			friendsSum += rem
		}
	}
	// Every friend's Per cost is already accounted for in Gave: the rest is the owner's.
	if len(friends) == 0 {
		return map[int64]map[string]int64{owner: copyCounts(left)}, true
	}
	var leftCost int64
	var items []legacyItem
	for k, n := range left {
		if n > 0 {
			leftCost += n * unitCost[k]
			items = append(items, legacyItem{key: k, count: n, cost: unitCost[k]})
		}
	}
	ownerTarget := (leftCost + workCost) - friendsSum
	if ownerTarget < 0 {
		return nil, false
	}
	if ownerRem := perCost[owner] - outCost[owner]; ownerRem > ownerTarget {
		return nil, false
	}
	// One friend accounts for all unrecorded items and work (#1135).
	if len(friends) == 1 && ownerTarget == 0 {
		return map[int64]map[string]int64{friends[0].player: copyCounts(left)}, true
	}
	sort.Slice(items, func(a, b int) bool {
		if items[a].cost != items[b].cost {
			return items[a].cost > items[b].cost
		}
		return items[a].key < items[b].key
	})
	buckets := make([]legacyNeed, 0, len(friends)+1)
	buckets = append(buckets, friends...)
	if ownerTarget > 0 {
		buckets = append(buckets, legacyNeed{player: owner, cost: ownerTarget})
	}
	sort.Slice(buckets, func(a, b int) bool {
		if buckets[a].cost != buckets[b].cost {
			return buckets[a].cost < buckets[b].cost
		}
		return buckets[a].player < buckets[b].player
	})
	return solveUniqueLegacy(items, buckets, workCost, workUnitCost)
}

func solveUniqueLegacy(items []legacyItem, buckets []legacyNeed, workCost, workUnitCost int64) (map[int64]map[string]int64, bool) {
	const maxSteps = 50000
	m, k := len(items), len(buckets)
	remCount := make([]int64, m)
	for i, it := range items {
		remCount[i] = it.count
	}
	cur := make([][]int64, k)
	sol := make([][]int64, k)
	for b := range cur {
		cur[b] = make([]int64, m)
		sol[b] = make([]int64, m)
	}
	found := 0
	steps := 0
	aborted := false

	validWork := func(w, workLeft int64) bool {
		if w < 0 || w > workLeft {
			return false
		}
		if workCost == 0 {
			return w == 0
		}
		return w%workUnitCost == 0
	}

	var fillBucket func(b int, workLeft int64)
	var fillItem func(b, i int, need, workLeft int64, avail []int64)

	fillBucket = func(b int, workLeft int64) {
		if found >= 2 || aborted {
			return
		}
		if b == k-1 {
			var remItemCost int64
			for i, it := range items {
				remItemCost += remCount[i] * it.cost
			}
			w := buckets[b].cost - remItemCost
			if w != workLeft || !validWork(w, workLeft) {
				return
			}
			copy(cur[b], remCount)
			found++
			if found == 1 {
				for j := range cur {
					copy(sol[j], cur[j])
				}
			}
			return
		}
		avail := make([]int64, m+1)
		for i := m - 1; i >= 0; i-- {
			avail[i] = avail[i+1] + remCount[i]*items[i].cost
		}
		fillItem(b, 0, buckets[b].cost, workLeft, avail)
	}

	fillItem = func(b, i int, need, workLeft int64, avail []int64) {
		if found >= 2 || aborted {
			return
		}
		steps++
		if steps > maxSteps {
			aborted = true
			return
		}
		if i == m {
			if !validWork(need, workLeft) {
				return
			}
			fillBucket(b+1, workLeft-need)
			return
		}
		cost := items[i].cost
		maxTake := min(remCount[i], need/cost)
		var minTake int64
		if shortfall := need - workLeft - avail[i+1]; shortfall > 0 {
			minTake = (shortfall + cost - 1) / cost
		}
		if minTake > maxTake {
			return
		}
		for t := minTake; t <= maxTake; t++ {
			cur[b][i] = t
			remCount[i] -= t
			fillItem(b, i+1, need-t*cost, workLeft, avail)
			remCount[i] += t
			if found >= 2 || aborted {
				return
			}
		}
	}

	fillBucket(0, workCost)
	if aborted || found != 1 {
		return nil, false
	}
	extra := map[int64]map[string]int64{}
	for b, bk := range buckets {
		for i, it := range items {
			if n := sol[b][i]; n > 0 {
				if extra[bk.player] == nil {
					extra[bk.player] = map[string]int64{}
				}
				extra[bk.player][it.key] += n
			}
		}
	}
	return extra, true
}

// homeReward adds to a restoration's project_reward who owns it and whether this share was philanthropic.
func (m *projects) homeReward(msg map[string]any, job projJob, player int64, share float64) {
	msg["owner"] = job.Owner
	msg["yard"] = job.Yard
	// players/inc_jobs.js:459-463: not the owner's home, and more than half of the project.
	msg["philanthropic"] = player != job.Owner && share > 0.5
}

// homeRestored is doJobEffects type 5 for the owner: their item comes back, told until acked.
// #883 (Austin 2026-12-01): the item comes back in the location for everyone at once (quest.js
// doJobEffects 1871-1890), owner online or not: the site writes it to the owner's home and everyone
// there reads the home again (home_restored_site.go); the owner's game still applies it on its own
// save. The end item is chosen here once (choose_one), so the site, the visitors and the owner agree.
//
// #860: "by" names the player whose contribution finished it (0 when not known), so the owner's game
// knows whether they are its restorer (quest.js doJobEffects 1897-1904: the finisher, pc) even when
// home_restored reaches it before its own project_reward.
func (m *projects) homeRestored(jobID string, job projJob, by int64) {
	end := m.restoredEnd(job.Proto)
	log.Printf("project %s done: %d's %s restored as %s", jobID, job.Owner, job.Proto, end)
	m.owe(job.Owner, homeRestoredPre+jobID, map[string]any{"t": "home_restored", "id": homeRestoredPre + jobID, "job": jobID, "proto": job.Proto, "yard": job.Yard, "end": end, "by": by})
	m.writeHome(&homeWrite{Owner: job.Owner, Job: jobID, Kind: "restore", Proto: job.Proto, Yard: job.Yard, End: end})
}

// restoredEnd picks the item a restored proto comes back as ("" when the table names none).
func (m *projects) restoredEnd(proto string) string {
	ends := m.t.Restorations[proto].Ends
	if len(ends) == 0 {
		return ""
	}
	i := int(m.rng() * float64(len(ends)))
	return ends[min(max(i, 0), len(ends)-1)]
}

// forgetHomeJobs drops restorations finished more than homeJobForget ago, once the owner's game has
// applied the result (acked home_restored or home_tower_floor; the game acks after its save is stored).
// Until then the site still reads the item as worn out and signs the same job's token, so forgetting
// the job would open a fresh, empty one that anyone could finish again for the rewards (report #883).
func (m *projects) forgetHomeJobs() {
	cut := m.ms() - homeJobForget.Milliseconds()
	for id, j := range m.st.Homes {
		if r := m.st.Jobs[id]; r != nil && r.Done > 0 && r.Done < cut && !m.owedTo(j.Owner, homeRestoredPre+id) {
			delete(m.st.Homes, id)
			delete(m.st.Jobs, id)
		}
	}
	// A cancelled floor is forgotten once its owner's game has stored the cancel (acked it).
	for id, tell := range m.st.TowerCancels {
		var owner int64
		if sub := towerJobRe.FindStringSubmatch(id); sub != nil {
			owner, _ = strconv.ParseInt(sub[1], 36, 64)
		}
		if owner <= 0 || !m.owedTo(owner, tell) {
			delete(m.st.TowerCancels, id)
		}
	}
}

// owedTo: a message with this id is still kept for the player (not acked yet).
func (m *projects) owedTo(player int64, id string) bool {
	for _, o := range m.st.Owed[player] {
		if o.ID == id {
			return true
		}
	}
	return false
}

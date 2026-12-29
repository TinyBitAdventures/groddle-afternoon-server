package main

// Group Halls' rules for v0.100.0 (lane hallrules, Austin's decisions 2026-12-08):
//
//   - Everything comes back when the claim runs out. What each contributor put
//     into the claimed phase is kept on the row (projRow.Gave, as a Tower
//     floor's is; the claim's currants are the claimer's), and the expiry
//     asks the site to mail it back (op expire with "back"): the site marks
//     the claim expired and writes the letters in one transaction, once per
//     claim (groddle-afternoon-site src/LedgerHall.php). The server writes the
//     ask to its state file in the same save that resets the row, so a crash
//     on either side neither loses nor doubles a refund. A give the ledger
//     takes after the claim ran out is mailed back on its own (op back, once
//     per give).
//
//   - A hall whose group has no members left. The site's last member leaving
//     marks the hall's row (orphan_at, the last member) and tells this server
//     (hall_orphan, below); a start asks the site about every hall (op check)
//     so a call lost while this server was away is caught. The hall takes
//     nothing more and nobody goes in; its lot says "This hall has no members"
//     for hallOrphanGrace, then the hall is released: a built hall's things
//     (cabinet, shop boxes, placed furniture, hopper, bank) go to the last
//     member by mail (op release, once), and an unfinished one expires as
//     above. Then the row goes (with the hall's upgrades), and the lot is free
//     for a new claim. The grace is the hall row's, not the group's: groups
//     are deleted with their last member, so a group made later never takes
//     an orphaned hall back.
//
//	hall_orphan {"job":"694","claim":"job-g-…","at":unix}   (the site, signed) 200 {"status":"ok"}

import (
	"encoding/json"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// hallOrphanGrace is how long a hall with no members keeps its lot (Austin 2026-12-08: 7 days).
const hallOrphanGrace = 7 * 24 * time.Hour

// Words players read (ours).
const (
	hallTextNoMembers      = "This hall has no members."
	projectTextExpiredBack = "What you put in, and the claim's currants, are on their way back to you by mail."
	projectTextGiveBack    = "The Group Hall stopped taking things before that was counted, so it is on its way back to you by mail."
)

// projectTextExpiredGave: the expiry's news for everyone else who gave to the hall (hallux #6).
func projectTextExpiredGave(group string, back bool) string {
	text := "The Group Hall " + group + " was building ran out of time before it was finished."
	if back {
		return text + " What you put into it is on its way back to you by mail."
	}
	return text
}

// projectTextOrphanEnded: an unfinished hall whose group ended is released.
func projectTextOrphanEnded(back bool) string {
	text := "A Group Hall you helped build has had no members for 7 days, so its lot is free again."
	if back {
		return text + " What you put into it is on its way back to you by mail."
	}
	return text
}

// hallBack is what one contributor gets back by mail.
type hallBack struct {
	User     int64            `json:"user"`
	Items    map[string]int64 `json:"items"`
	Currants int64            `json:"currants"`
}

// hallBacks turns a row's Gave into the letters' contents, by player.
func hallBacks(gave map[int64]map[string]int64) []hallBack {
	var out []hallBack
	for player, goods := range gave {
		b := hallBack{User: player, Items: map[string]int64{}}
		for k, n := range goods {
			if n <= 0 {
				continue
			}
			if k == "$" {
				b.Currants += n
			} else {
				b.Items[k] += n
			}
		}
		if player > 0 && (b.Currants > 0 || len(b.Items) > 0) {
			out = append(out, b)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].User < out[j].User })
	return out
}

// —— Everything back by mail ——

// expireHall resets a hall's claim: its claimed phase ran out (onJobTimeout), or its group ended and
// its grace is over (orphan). Everyone who gave is told; what they gave goes back by mail.
func (m *projects) expireHall(jobID string, r *projRow, orphan bool) {
	hall := *r.Hall
	delete(m.st.Jobs, jobID) // jobs_reset
	back := hallBacks(r.Gave)
	has := map[int64]bool{}
	for _, b := range back {
		has[b.User] = true
	}
	eid := "job-e-" + strings.TrimPrefix(hall.Claim, "job-g-")
	tell := func(pid int64, id, text string) {
		m.owe(pid, id, map[string]any{"t": "project_expired", "id": id, "job": jobID, "text": text})
	}
	if orphan {
		tell(hall.By, eid, projectTextOrphanEnded(has[hall.By]))
	} else {
		text := projectTextExpired
		if has[hall.By] {
			text += " " + projectTextExpiredBack
		}
		tell(hall.By, eid, text)
	}
	told := map[int64]bool{hall.By: true}
	others := hallContributors(r, hall.By)
	for _, b := range back {
		others = append(others, b.User)
	}
	for _, pid := range others {
		if told[pid] {
			continue
		}
		told[pid] = true
		id := eid + "-" + strconv.FormatInt(pid, 10)
		if orphan {
			tell(pid, id, projectTextOrphanEnded(has[pid]))
		} else {
			tell(pid, id, projectTextExpiredGave(hall.Group.shown(), has[pid]))
		}
	}
	log.Printf("group hall %s: %s's claim for %s expired (orphan %v), %d to mail back", jobID, hall.ByName, hall.Group.shown(), orphan, len(back))
	if !m.trusted {
		// Kept until the site answers (hallsConnected asks again): the site writes the letters once.
		a := &hallAsk{Op: "expire", ID: hall.Claim, Job: jobID, Player: hall.By, Name: hall.ByName, Group: hall.Group.ID, Back: back}
		m.st.Halls[a.key()] = a
		m.save()
		if m.halls != nil {
			m.askHall(a)
		}
	} else {
		m.save()
	}
	m.broadcast(jobID)
}

// hallGiveBack: the ledger took a give after its hall's claim ran out (or was released): back by mail, once.
func (m *projects) hallGiveBack(g *projGive) {
	b := hallBack{User: g.Player, Items: map[string]int64{}}
	if k := g.goodsKey(); k == "$" {
		b.Currants = g.N
	} else {
		b.Items[k] = g.N
	}
	log.Printf("group hall %s: %s's give %s came after its claim ran out: back by mail", g.Job, g.Name, g.ID)
	id := "job-e-" + strings.TrimPrefix(g.ID, "job-g-")
	m.owe(g.Player, id, map[string]any{"t": "project_expired", "id": id, "job": g.Job, "text": projectTextGiveBack})
	if m.trusted {
		return
	}
	a := &hallAsk{Op: "back", ID: g.ID, Job: g.Job, Player: g.Player, Name: g.Name, Back: []hallBack{b}}
	m.st.Halls[a.key()] = a // counted saves
	if m.halls != nil {
		m.askHall(a)
	}
}

// —— A hall with no members ——

// hallOrphaned: the site says the hall's group ended at (ms). Once: the lot says so, nobody goes in.
func (m *projects) hallOrphaned(jobID, claim string, at int64) bool {
	r := m.st.Jobs[jobID]
	if r == nil || r.Hall == nil || r.Hall.Claim != claim || at <= 0 {
		return false
	}
	if r.Hall.Orphan > 0 {
		return true
	}
	r.Hall.Orphan = at
	m.save()
	log.Printf("group hall %s: %s has no members: free at %s", jobID, r.Hall.Group.shown(), time.UnixMilli(at).Add(hallOrphanGrace).UTC().Format(time.RFC3339))
	m.armOrphan(r.Hall)
	// Its open house ends with its group: a hall with no members is open to nobody.
	if closeOpen, _ := m.h.ProvidedLocked("hallsocial.close").(func(string)); closeOpen != nil {
		closeOpen(jobID)
	}
	m.hallWalkOut(jobID)
	m.broadcast(jobID)
	return true
}

func (m *projects) armOrphans() {
	for _, r := range m.st.Jobs {
		if r.Hall != nil && r.Hall.Orphan > 0 {
			m.armOrphan(r.Hall)
		}
	}
}

func (m *projects) armOrphan(hall *projHall) {
	wait := time.Duration(max(0, hall.Orphan+hallOrphanGrace.Milliseconds()-m.ms())) * time.Millisecond
	m.h.After(wait, func() { m.releaseHalls() })
}

// releaseHalls frees every hall whose group ended hallOrphanGrace ago.
func (m *projects) releaseHalls() {
	now := m.ms()
	ids := make([]string, 0)
	for id, r := range m.st.Jobs {
		if r.Hall != nil && r.Hall.Orphan > 0 && now >= r.Hall.Orphan+hallOrphanGrace.Milliseconds() {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		r := m.st.Jobs[id]
		switch {
		case !r.Hall.Owned && r.Done == 0:
			m.expireHall(id, r, true) // unfinished: back by mail, as an expiry
		case r.Hall.Owned:
			a := &hallAsk{Op: "release", ID: r.Hall.Claim, Job: id, Player: r.Hall.By, Name: r.Hall.ByName, Group: r.Hall.Group.ID}
			if m.st.Halls[a.key()] != nil {
				continue
			}
			if m.halls == nil {
				m.released(a, hallAnswer{Status: "settled"})
				continue
			}
			m.st.Halls[a.key()] = a
			m.save()
			m.askHall(a)
		}
		// Done but not yet owned: the site's own answer comes first (owned), then this runs again.
	}
}

// released: the site mailed the hall's things to its last member; the lot is free.
func (m *projects) released(a *hallAsk, ans hallAnswer) {
	r := m.st.Jobs[a.Job]
	if r == nil || r.Hall == nil || r.Hall.Claim != a.ID {
		m.save()
		return
	}
	if ans.Status != "settled" {
		// The site says the hall has members (a stale orphan): it stays.
		log.Printf("group hall %s: release refused (%s): kept", a.Job, ans.Why)
		r.Hall.Orphan = 0
		m.save()
		m.broadcast(a.Job)
		return
	}
	delete(m.st.Jobs, a.Job)
	ups := []string{}
	for id, job := range m.t.Jobs {
		if job.Kind == "hallup" && job.Hall == a.Job && m.st.Jobs[id] != nil {
			delete(m.st.Jobs, id)
			ups = append(ups, id)
		}
	}
	if hs := m.h.hallSocialOf(); hs != nil {
		hs.close(a.Job)
	}
	// #2037: return any shared stacks left in the released Hall Room back to their droppers.
	if back, ok := m.h.ProvidedLocked("drops.homeGone").(func(string)); ok {
		back(hallRoomStreet(a.Job))
	}
	m.hallWalkOut(a.Job)
	m.save()
	log.Printf("group hall %s released: the lot is free (upgrades %v)", a.Job, ups)
	m.broadcast(a.Job)
	sort.Strings(ups)
	for _, id := range ups {
		m.broadcast(id)
	}
}

// hallWalkOut: everyone standing in hall jobID's street, machine room, Hall Room or Library who may not now.
func (m *projects) hallWalkOut(jobID string) {
	job := m.t.Jobs[jobID]
	streets := []string{hallRoomStreet(jobID), hallLibStreet(jobID)}
	if len(job.Street) > 1 {
		streets = append(streets, "G"+job.Street[1:], "L"+job.Street[1:])
	}
	if n, err := strconv.Atoi(jobID); err == nil {
		room := hallRoomPrefix + strings.Repeat("0", max(0, 5-len(strconv.Itoa(n)))) + strconv.Itoa(n)
		streets = append(streets, "G"+room, "L"+room)
	}
	for _, street := range streets {
		for _, cl := range m.h.StreetLocked(street) {
			why := hallTextNoMembers
			if r := m.st.Jobs[jobID]; r == nil || r.Hall == nil || !r.Hall.Owned {
				why = hallTextNotBuilt
			}
			m.h.leaveLocked(cl)
			m.h.SendLocked(cl, map[string]any{"t": "hall_out", "job": jobID, "text": why})
		}
	}
}

// checkHalls asks the site, at a start, whether each hall's group has ended (a hall_orphan call
// lost while this server was away).
func (m *projects) checkHalls() {
	if m.halls == nil {
		return
	}
	ids := make([]string, 0)
	for id, r := range m.st.Jobs {
		if r.Hall != nil && r.Hall.Orphan == 0 {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		h := m.st.Jobs[id].Hall
		a := &hallAsk{Op: "check", ID: h.Claim, Job: id, Player: h.By, Name: h.ByName, Group: h.Group.ID}
		if m.st.Halls[a.key()] != nil {
			continue
		}
		m.st.Halls[a.key()] = a
		m.askHall(a)
	}
}

func (m *projects) checked(a *hallAsk, ans hallAnswer) {
	if ans.Status == "settled" && ans.Orphan > 0 {
		m.hallOrphaned(a.Job, a.ID, ans.Orphan*1000)
	}
	m.save()
}

func init() { serviceHandlers["hall_orphan"] = hallOrphanService }

func hallOrphanService(h *Hub, body []byte) (int, any) {
	var c struct {
		Job   string `json:"job"`
		Claim string `json:"claim"`
		At    int64  `json:"at"`
	}
	if json.Unmarshal(body, &c) != nil || !hallJobRe.MatchString(c.Job) || !projIDOK(c.Claim) || c.At <= 0 {
		return http.StatusBadRequest, adminBad
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	m, _ := h.provided["projects.self"].(*projects)
	if m == nil {
		return http.StatusServiceUnavailable, adminBad
	}
	if t, ok := m.t.Jobs[c.Job]; !ok || t.Kind != "hall" {
		return http.StatusBadRequest, adminBad
	}
	return http.StatusOK, map[string]any{"status": "ok", "orphan": m.hallOrphaned(c.Job, c.Claim, c.At*1000)}
}

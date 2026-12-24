package main

// "Tell me when it opens" (I469, ours, Austin 2026-12-24): a switch on a project's card in the Projects panel. Glitch
// told only the players standing on the street when a phase opened (locations/inc_jobs.js jobs_announce_phase 828-836)
// and kept no such asks. A player's bells are kept with the projects (projState.Bells), so they hold on every device
// and through a restart, and they ring by the projects' own clock (projRow.Ready, a street's rest), never the page's.
//
//   - Any open shared project with something still to open may have one: a street, an upgrade or a tower's
//     restoration, a group hall, the running cleanup (bellCan). A one phase project has nothing to open unless its
//     street rests after a build. It starts off and nothing turns it on but the player (helping does not).
//   - It rings each time the project opens again, once. It goes off by itself when the last phase has opened, and when
//     the project is done, or gone (a hall's claim that ran out, a cleanup replaced).
//   - A player who is online hears at once; one who is away hears at their next project_sync, everything that opened and
//     is still open in one message. It is owed (owe.go), so a dropped socket neither loses it nor shows it twice.
//   - At most projectBellMax each.
//
// Client to server:
//
//	{"t":"project_bell","job":"62","on":true}
//
// Server to client:
//
//	{"t":"project_world",…,"bells":["62"],"bellMax":20}       with every sync: the bells on (a server without them says nothing)
//	{"t":"project_bells","bells":["62"],"bellMax":20,"why":""} after a change; why: "" | "full" | "none" (nothing left to open)
//	{"t":"project_open","oid":"…","at":ms,"away":false,"jobs":[{"job":"62","phase":1,"phases":3}]}   owed

import (
	"encoding/json"
	"sort"
	"strconv"
	"time"
)

const (
	projectBellMax   = 20 // bells one player keeps
	projectBellBurst = 10 // switches at once, then one every projectBellEvery
	projectBellEvery = 500 * time.Millisecond
)

// projBell is one bell: the phase it last knew, and whether that phase was still shut then.
type projBell struct {
	Phase int  `json:"phase"`
	Shut  bool `json:"shut,omitempty"`
}

// projBells is one player's bells, and the projects that opened and are not told yet (they were away).
type projBells struct {
	On   map[string]projBell `json:"on,omitempty"`
	Rung map[string]int      `json:"rung,omitempty"` // job -> the phase that opened
}

func (m *projects) registerBells(r *Registry) {
	r.Handle("project_bell", m.bellSet)
	r.OnDisconnect(func(cl *Client) { delete(m.bellRate, cl.ID()) })
}

// bellCan says how a project stands for a bell: live, one the players can still finish; at, when it opens (ms, 0 open
// now); phase, the one that is or will be open; more, something is still to open.
func (m *projects) bellCan(jobID string) (phase int, at int64, live, more bool) {
	job, ok := m.t.Jobs[jobID]
	if !ok || job.Exempt || job.Built || len(job.Phases) == 0 || m.shut(jobID, job) {
		return 0, 0, false, false
	}
	switch job.Kind {
	case "street", "upgrade", "upkeep", "hall":
	default:
		return 0, 0, false, false
	}
	r := m.st.Jobs[jobID]
	if r != nil && r.Done > 0 {
		return 0, 0, false, false
	}
	if job.Kind == "hall" && (r == nil || r.Hall == nil || r.Hall.Orphan > 0) {
		return 0, 0, false, false
	}
	now := m.ms()
	if r != nil {
		phase = r.Phase
		if r.Ready > now {
			at = r.Ready
		}
	}
	if job.Kind == "street" || job.Kind == "upgrade" {
		at = max(at, m.bellRest(job, now))
	}
	return phase, at, true, at > 0 || phase < len(job.Phases)-1
}

// bellRest is when the board rests until after a build (0: a board takes things now), as the featured project counts it.
func (m *projects) bellRest(job projJob, now int64) int64 {
	resting := false
	for _, s := range job.Offer {
		resting = resting || m.restEndAt(s, now) > 0
	}
	if !resting {
		return 0
	}
	closed, reach, _ := m.featuredWorld(job)
	_, end := m.featuredBoardRest(job, closed, reach, now)
	return end
}

// bellsOf is a player's bells for the page, in order.
func (m *projects) bellsOf(player int64) []string {
	out := []string{}
	if b := m.st.Bells[player]; b != nil {
		for id := range b.On {
			out = append(out, id)
		}
	}
	sort.Slice(out, func(i, j int) bool { return jobIDLess(out[i], out[j]) })
	return out
}

func (m *projects) bellOn(player int64, jobID string) bool {
	b := m.st.Bells[player]
	if b == nil {
		return false
	}
	_, on := b.On[jobID]
	return on
}

func (m *projects) sendBells(cl *Client, why string) {
	m.h.SendLocked(cl, map[string]any{"t": "project_bells", "bells": m.bellsOf(cl.ID()), "bellMax": projectBellMax, "why": why})
}

// bellSet answers project_bell: the switch on a card.
func (m *projects) bellSet(cl *Client, frame json.RawMessage) {
	var f struct {
		Job string `json:"job"`
		On  bool   `json:"on"`
	}
	if json.Unmarshal(frame, &f) != nil || !projIDOK(f.Job) || cl.ID() <= 0 {
		return
	}
	if m.bellRate == nil {
		m.bellRate = map[int64]*bucket{}
	}
	rate := m.bellRate[cl.ID()]
	if rate == nil {
		rate = &bucket{}
		m.bellRate[cl.ID()] = rate
	}
	if !rate.take(m.h.Now(), projectBellBurst, projectBellEvery) {
		m.sendBells(cl, "")
		return
	}
	b := m.st.Bells[cl.ID()]
	if !f.On {
		if m.bellOn(cl.ID(), f.Job) {
			delete(b.On, f.Job)
			m.bellsTidy(cl.ID())
			m.saveSoon()
		}
		m.sendBells(cl, "")
		return
	}
	if m.bellOn(cl.ID(), f.Job) {
		m.sendBells(cl, "")
		return
	}
	phase, at, live, more := m.bellCan(f.Job)
	if !live || !more {
		m.sendBells(cl, "none")
		return
	}
	if b != nil && len(b.On) >= projectBellMax {
		m.sendBells(cl, "full")
		return
	}
	if b == nil {
		b = &projBells{}
		if m.st.Bells == nil {
			m.st.Bells = map[int64]*projBells{}
		}
		m.st.Bells[cl.ID()] = b
	}
	if b.On == nil {
		b.On = map[string]projBell{}
	}
	b.On[f.Job] = projBell{Phase: phase, Shut: at > 0}
	m.saveSoon()
	m.sendBells(cl, "")
	m.bellsArm(at)
}

func (m *projects) bellsTidy(player int64) {
	if b := m.st.Bells[player]; b != nil && len(b.On) == 0 && len(b.Rung) == 0 {
		delete(m.st.Bells, player)
	}
}

// bellsCheck looks at every bell: rings those whose project opened, drops those with nothing left to open, and sets the
// timer for the next one. Run when a phase ends, a cleanup starts, the timer comes and the server starts.
func (m *projects) bellsCheck() {
	if len(m.st.Bells) == 0 {
		return
	}
	type look struct {
		phase      int
		at         int64
		live, more bool
	}
	seen := map[string]look{}
	see := func(id string) look {
		l, ok := seen[id]
		if !ok {
			l.phase, l.at, l.live, l.more = m.bellCan(id)
			seen[id] = l
		}
		return l
	}
	changed := false
	next := int64(0)
	for player, b := range m.st.Bells {
		if b == nil {
			delete(m.st.Bells, player)
			changed = true
			continue
		}
		cl := m.h.ClientLocked(player)
		off := false
		for id, bell := range b.On {
			l := see(id)
			switch {
			case !l.live:
				delete(b.On, id)
				off, changed = true, true
			case l.at > 0:
				if !bell.Shut || bell.Phase != l.phase {
					b.On[id] = projBell{Phase: l.phase, Shut: true}
					changed = true
				}
				if next == 0 || l.at < next {
					next = l.at
				}
			case bell.Shut || bell.Phase != l.phase:
				if b.Rung == nil {
					b.Rung = map[string]int{}
				}
				b.Rung[id] = l.phase
				if l.more {
					b.On[id] = projBell{Phase: l.phase}
				} else {
					delete(b.On, id) // the last phase is open: nothing left to say
					off = true
				}
				changed = true
			}
		}
		// Not told yet, and shut again or finished meanwhile: no news any more.
		for id := range b.Rung {
			if l := see(id); !l.live || l.at > 0 {
				delete(b.Rung, id)
				changed = true
			}
		}
		if cl != nil {
			if off {
				m.sendBells(cl, "")
			}
			m.bellsTell(cl, false)
		}
		m.bellsTidy(player)
	}
	if changed {
		m.saveSoon()
	}
	m.bellsArm(next)
}

// bellsTell owes a player one message for everything that opened and is not told yet.
func (m *projects) bellsTell(cl *Client, away bool) {
	b := m.st.Bells[cl.ID()]
	if b == nil || len(b.Rung) == 0 {
		return
	}
	ids := make([]string, 0, len(b.Rung))
	for id := range b.Rung {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return jobIDLess(ids[i], ids[j]) })
	jobs := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		jobs = append(jobs, map[string]any{"job": id, "phase": b.Rung[id], "phases": len(m.t.Jobs[id].Phases)})
	}
	b.Rung = nil
	now := m.ms()
	m.h.OweLocked(cl.ID(), "project_open", strconv.FormatInt(now, 36)+"-"+ids[0]+"-"+strconv.Itoa(len(ids)), map[string]any{"at": now, "away": away, "jobs": jobs})
	m.saveSoon()
}

// bellsSync is a player's project_sync: what opened while they were away, said now that their page listens.
func (m *projects) bellsSync(cl *Client) {
	b := m.st.Bells[cl.ID()]
	if b == nil || len(b.Rung) == 0 {
		return
	}
	for id := range b.Rung {
		if _, at, live, _ := m.bellCan(id); !live || at > 0 {
			delete(b.Rung, id)
			m.saveSoon()
		}
	}
	m.bellsTell(cl, true)
	m.bellsTidy(cl.ID())
}

// bellsDrop forgets every bell on a job (upkeep.go: a new run of the same cleanup is a new project).
func (m *projects) bellsDrop(jobID string) {
	for player, b := range m.st.Bells {
		if b == nil {
			continue
		}
		_, on := b.On[jobID]
		delete(b.On, jobID)
		delete(b.Rung, jobID)
		if cl := m.h.ClientLocked(player); on && cl != nil {
			m.sendBells(cl, "")
		}
		m.bellsTidy(player)
	}
}

// bellsArm sets the timer for the next project to open, when that is sooner than the one set.
func (m *projects) bellsArm(at int64) {
	if at <= 0 || (m.bellAt > 0 && m.bellAt <= at) {
		return
	}
	if m.bellOff != nil {
		m.bellOff()
	}
	m.bellAt = at
	m.bellOff = m.h.After(time.Duration(max(at-m.ms(), 0))*time.Millisecond, func() {
		m.bellAt, m.bellOff = 0, nil
		m.bellsCheck()
	})
}

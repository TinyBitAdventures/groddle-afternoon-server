package main

// Hire a hand for a group hall's work, online (lane hallrules, Austin 2026-12-08).
//
// Ours, not Glitch's (inventions hall-hire-online): Hire a hand is the remake's
// solo stand-in for a neighbour with the tool or the skill (inventions
// solo-stand-ins, G320; the game's js/street-jobs.js hireQuote: the
// requirement's base_cost in currants a unit). Glitch had no hire for street
// or hall projects. For a hall, anyone who may put things in may hire, in
// either phase. The units are held against the requirement while the site's
// ledger takes the currants (one project give, projects.go askGive), and count
// only once it has: atomically, never twice, never more units than are left.
// A player who can't pay is refused and nothing moves. What a hire paid is the
// hirer's to get back if the claim runs out (projRow.Gave, "$").
//
//	{"t":"project_hire","job":"694","req":"r12","max":1200}   hire the rest of work r12, paying at most max
//	  -> {"t":"project_given","id":"job-g-…","job":"694","req":"r12","hire":true,"units":40,"currants":1200,"cost":1200,…}

import (
	"encoding/json"
	"log"
	"strconv"
)

// Words players read (ours).
const (
	projectTextNoHire    = "You can't hire a hand for this project."
	projectTextHirePrice = "The price of hiring a hand changed. Have another look."
)

func projectTextHireCurrants(cost int64) string {
	return "Hiring a hand costs " + strconv.FormatInt(cost, 10) + " currants, and you don't have that many."
}

func (m *projects) hire(cl *Client, frame json.RawMessage) {
	var msg struct {
		Job string `json:"job"`
		Req string `json:"req"`
		Max int64  `json:"max"`
	}
	if json.Unmarshal(frame, &msg) != nil || len(msg.Job) > 16 || len(msg.Req) > 16 {
		m.refuse(cl, projectTextNoWork)
		return
	}
	now := m.h.Now()
	if last, ok := m.giveAt[cl.ID()]; ok && now.Sub(last) < projectGiveEvery {
		m.refuse(cl, projectTextCounting)
		return
	}
	for _, g := range m.st.Gives {
		if g.Player == cl.ID() {
			m.refuse(cl, projectTextCounting)
			return
		}
	}
	job, why := m.gate(cl, msg.Job)
	if why != "" {
		m.refuse(cl, why)
		return
	}
	if job.Kind != "hall" {
		m.refuse(cl, projectTextNoHire)
		return
	}
	var req *reqView
	for _, v := range m.reqs(job, m.st.Jobs[msg.Job]) {
		if v.ID == msg.Req && v.Type == "work" {
			v := v
			req = &v
		}
	}
	if req == nil {
		m.refuse(cl, projectTextNoWork)
		return
	}
	if !req.open {
		if req.done {
			m.refuse(cl, projectTextWorkDone)
		} else {
			m.refuse(cl, projectTextEarlier)
		}
		return
	}
	units := req.Need - req.got - req.held
	if units <= 0 {
		m.refuse(cl, projectTextWorkDone)
		return
	}
	cost := units * req.Cost
	// The quote the player saw (hireQuote): never more than it, though fewer units may be left by now.
	if msg.Max <= 0 || cost > msg.Max {
		m.refuse(cl, projectTextHirePrice)
		return
	}
	if m.ledger == nil && !m.trusted {
		m.refuse(cl, projectTextNoLedger)
		return
	}
	m.giveAt[cl.ID()] = now
	r := m.row(msg.Job)
	m.st.Seq++
	g := &projGive{ID: "job-g-" + m.boot + "-" + strconv.FormatInt(m.st.Seq, 36), Job: msg.Job, Phase: r.Phase, Req: req.ID, Player: cl.ID(), Name: cl.Name(),
		N: units, Cost: cost, Hire: true, Claim: r.Hall.Claim}
	if m.ledger == nil { // -trade-ledger off: the client's word (development only)
		m.counted(g)
		return
	}
	m.st.Gives[g.ID] = g
	r.held[g.Req] += g.N
	if !m.save() {
		delete(m.st.Gives, g.ID)
		r.held[g.Req] -= g.N
		m.refuse(cl, projectTextNotSaved)
		return
	}
	log.Printf("project %s: %s hires a hand for %d units of %s (%d currants)", g.Job, g.Name, units, g.Req, cost)
	m.broadcast(msg.Job)
	m.askGive(g)
}

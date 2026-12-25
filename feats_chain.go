package main

// The Incantations of Absurdity counted once a street (W149, Austin 2026-12-25: "as in Glitch").
//
// GameServerJS main.js doLocalChat 1732-1745 ran every line said on a public street (not a POL, not an
// instance) through the street's chain, locations/location.js doIncantationsFeat 4522-4572:
// line 1 when no chain is going, line 2 after 1, line 3 after 2, worth 1, 2 and 3 points, and
// incantations_redux[pc.tsid] marked the player on that street as they scored. Someone marked there
// scored nothing more on it, whichever line they said: one line a player a street for the whole Feat
// (resetIncantationsFeat 4587-4590 cleared the marks), so groups toured the world. Any other line said
// broke a chain that was going ("Oops! The incantation chain has been broken!", 4574-4585).
//
// Until now each page ran its own chain and reported its points (feat_add), and the server could not
// tell that a player had already spoken on the street. This server hears every street line itself
// (Registry.OnChat), so it runs the chain: the page's word is not asked, and nothing it sends can count
// a line twice or a line nobody said.
//
// From the next run: a run says whether it counts this way (featRun.Chain), set when the run begins
// (current). A run kept in the state file from a server before this has no such mark, so it ends as it
// began, on the pages' reports, and the points already in it stand. The marks (Said) and where each
// street's chain is (Steps) are in the run, so they are in the state file, last through a restart and
// go when the run ends.
//
// Kept from Austin's G656 (2026-11-11): someone who has already spoken is not heard rather than
// breaking the chain (in the source their line cleared it, 4567-4569); they are told to try another
// street.
//
// Server to client:
//
//	{"t":"feat_chain","street":"GA5…","run":n,"by":7,"name":"Ada","step":1,"points":1,"next":2}   to the street: a line counted
//	{"t":"feat_chain","street":"GA5…","run":n,"by":7,"name":"Ada","broken":true,"next":1}         to the street: the chain is broken
//	{"t":"feat_chain","street":"GA5…","run":n,"by":7,"already":true,"next":2}                      to the speaker: you have spoken on this street
//	{"t":"feat_chain","street":"GA5…","run":n,"next":2,"said":true,"counts":true}                  to someone arriving: the street's next line, whether they have spoken here
//
// feat_state carries that last one as "chain" (street, next, said, counts) in such a run, which is how a
// page knows not to run its own chain. A page from before this keeps reporting (feat_add): answered
// "already", which settles the report, and its lines count here like everyone's.

import (
	"slices"
	"strings"
)

const incantationFeat = "makeup_feat_redux"

// incantationLines: main.js 1733-1741, looked for anywhere in what was said, in any case; the n-th is worth n points.
var incantationLines = []string{"this game is absolutely preposterous", "i agree wholeheartedly", "and yet, i will really miss it"}

// incantationStep is which line a text holds (1 to 3), 0 for any other.
func incantationStep(text string) int {
	text = strings.ToLower(text)
	for i, line := range incantationLines {
		if strings.Contains(text, line) {
			return i + 1
		}
	}
	return 0
}

// chainStreet is the street as the chain's marks name it, "" where the lines do not count (main.js 1732:
// a public street, not a home and not an instance).
func chainStreet(street string) string {
	if key := gStreet(street); streetIndex[key] {
		return key
	}
	return ""
}

// saidOn: the player has scored on this street in this run (incantations_redux[pc.tsid]).
func (r *featRun) saidOn(key string, id int64) bool { return slices.Contains(r.Said[key], id) }

// chainState is what a player standing on street needs of its chain.
func (r *featRun) chainState(street string, id int64) map[string]any {
	key := chainStreet(street)
	return map[string]any{"street": street, "run": r.Run, "next": r.Steps[key] + 1, "said": key != "" && r.saidOn(key, id), "counts": key != ""}
}

// chainJoined tells someone arriving where the street's chain is.
func (m *feats) chainJoined(cl *Client) {
	r := m.st.Run
	if r == nil || !r.Chain || cl.Street() == "" {
		return
	}
	msg := r.chainState(cl.Street(), cl.ID())
	msg["t"] = "feat_chain"
	m.h.SendLocked(cl, msg)
}

// chainSaid is doIncantationsFeat (and clearIncantationsFeat) for one line said on a street.
func (m *feats) chainSaid(cl *Client, text string) {
	street := cl.Street()
	key := chainStreet(street)
	if key == "" {
		return
	}
	r := m.current()
	if r == nil || !r.Chain {
		return
	}
	tell := func(extra map[string]any) map[string]any {
		msg := map[string]any{"t": "feat_chain", "street": street, "run": r.Run, "by": cl.ID(), "name": cl.Name(), "next": r.Steps[key] + 1}
		for k, v := range extra {
			msg[k] = v
		}
		return msg
	}
	step, at := incantationStep(text), r.Steps[key]
	if step > 0 && r.saidOn(key, cl.ID()) {
		m.h.SendLocked(cl, tell(map[string]any{"already": true}))
		return
	}
	if step != at+1 {
		if at > 0 {
			delete(r.Steps, key)
			m.saveSoon()
			m.h.BroadcastStreetLocked(street, tell(map[string]any{"broken": true}), 0)
		}
		return
	}
	if r.Said == nil {
		r.Said = map[string][]int64{}
	}
	if r.Steps == nil {
		r.Steps = map[string]int{}
	}
	r.Said[key] = append(r.Said[key], cl.ID())
	if step == len(incantationLines) {
		delete(r.Steps, key)
	} else {
		r.Steps[key] = step
	}
	m.count(r, cl.ID(), cl.Name(), int64(step)) // saves the marks with it
	m.h.BroadcastStreetLocked(street, tell(map[string]any{"step": step, "points": step}), 0)
	m.reply(cl, r, r.Feat, int64(step), "", featAsk{Street: street})
}

package main

// Chimney smoke (idea I766, ours; Austin 2026-12-24: a chimney smokes while the player who owns the
// house is signed in, wherever they are in the world). Glitch's chimneys were part of the picture and
// never smoked. The smoke itself is the game's (js/chimney-smoke.js); this says whose chimneys to light.
//
// Server to client:
//
//	{"t":"home_smoke","street":"HOME_7","on":true}             on somebody else's home street, and
//	                                                           in their house (its roof has the chimney too)
//	{"t":"home_smoke","street":"GQR…","lots":[1105,1130]}      on a block of Quarter lots or treehouses: the lots whose
//	                                                           owner is signed in, lowest first
//
// Sent after each join of such a street, and again whenever it changes for that viewer (presence.go's
// flush, a third of a second after the change). An owner who is not signed in, one with Appear offline on
// and one with a block between them and the viewer (either way) are all told the same way: "on" is false,
// or the lot is not in the list. Nothing else is sent and nothing says which it was. The viewer's own
// house and lots are never in it: their game lights those itself.
//
// Signed in is a game socket (idle or not), or one that dropped less than presenceGrace ago. Being on the
// website's chat page alone is not. Who may see whom is presence.go's `entry`, the one rule.

import (
	"sort"
	"strconv"
)

// smokeSeen is what one viewer was last told: the street, and which of its chimneys (lot 0: the house on
// a home street, or round its rooms) are lit.
type smokeSeen struct {
	street string
	lit    map[int]bool
}

// smokeOwners is the chimneys on a street that are not cl's own, lot -> owner (lot 0 on a home street
// and in the house), and false when the street has none to tell about (apartment floors, every ordinary street).
func (m *presence) smokeOwners(cl *Client) (map[int]int64, bool) {
	street := cl.Street()
	if owner, _ := homeOwner(street); owner > 0 {
		if owner == cl.ID() {
			return nil, false
		}
		return map[int]int64{0: owner}, true
	}
	owners, _ := m.h.ProvidedLocked("quarter.chimneys").(func(string) (map[int]int64, bool))
	if owners == nil {
		return nil, false
	}
	all, ok := owners(street)
	if !ok {
		return nil, false
	}
	out := make(map[int]int64, len(all))
	for lot, owner := range all {
		if owner != cl.ID() {
			out[lot] = owner
		}
	}
	return out, true
}

// smokeLit is whether owner's chimney is lit for viewer. `was` is what the viewer was told last.
//
// A player's block list comes a moment after their socket (buddies.go watchMsg), and is gone as soon as
// the socket is. Lighting a chimney in between could show a blocked viewer that the owner had just come,
// so a chimney is only ever lit while both lists are here; without them it stays as the viewer had it.
func (m *presence) smokeLit(viewer, owner int64, on map[int64]presWho, was bool) bool {
	w, here := on[owner]
	if !here || !w.game || m.h.off[owner] {
		return false
	}
	if _, ok := m.entry(viewer, owner, w); !ok {
		return false
	}
	if m.h.ClientLocked(owner) == nil {
		return was // their grace: they were here, or they were not
	}
	known, _ := m.h.ProvidedLocked("buddies.watching").(func(int64) bool)
	if known != nil && (!known(owner) || !known(viewer)) {
		return was
	}
	return true
}

func smokeMsg(street string, lit map[int]bool) map[string]any {
	msg := map[string]any{"t": "home_smoke", "street": street}
	if owner, _ := homeOwner(street); owner > 0 {
		// The house is one chimney, named by its home street from every floor of it.
		msg["street"], msg["on"] = homeStreetPrefix+strconv.FormatInt(owner, 10), lit[0]
		return msg
	}
	lots := []int{}
	for lot, yes := range lit {
		if yes {
			lots = append(lots, lot)
		}
	}
	sort.Ints(lots)
	msg["lots"] = lots
	return msg
}

// sendSmoke tells cl about the chimneys where it stands: always on a join (fresh), else only a change.
func (m *presence) sendSmoke(cl *Client, on map[int64]presWho, fresh bool) {
	owners, ok := m.smokeOwners(cl)
	if !ok {
		delete(m.smoke, cl)
		return
	}
	street := cl.Street()
	seen := m.smoke[cl]
	if fresh || seen == nil || seen.street != street {
		seen, fresh = &smokeSeen{street: street, lit: map[int]bool{}}, true
	}
	lit := make(map[int]bool, len(owners))
	for lot, owner := range owners {
		if m.smokeLit(cl.ID(), owner, on, seen.lit[lot]) {
			lit[lot] = true
		}
	}
	same := len(lit) == len(seen.lit)
	for lot := range lit {
		same = same && seen.lit[lot]
	}
	m.smoke[cl] = &smokeSeen{street: street, lit: lit}
	if fresh || !same {
		m.h.SendLocked(cl, smokeMsg(street, lit))
	}
}

func (m *presence) smokeJoined(cl *Client) {
	if _, ok := m.smokeOwners(cl); !ok {
		delete(m.smoke, cl)
		return
	}
	m.sendSmoke(cl, m.online(), true)
}

// flushSmoke tells every viewer what changed for them.
func (m *presence) flushSmoke(on map[int64]presWho) {
	viewers := make([]*Client, 0, len(m.smoke))
	for cl := range m.smoke {
		viewers = append(viewers, cl)
	}
	sort.Slice(viewers, func(i, j int) bool { return viewers[i].ID() < viewers[j].ID() })
	for _, cl := range viewers {
		if cl.closed || m.h.ClientLocked(cl.ID()) != cl {
			delete(m.smoke, cl)
			continue
		}
		m.sendSmoke(cl, on, false)
	}
}

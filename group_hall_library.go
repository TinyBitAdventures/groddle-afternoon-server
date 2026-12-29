package main

import "strings"

// A Group Hall's Library (ours, idea I408, Austin 2026-12-10/11; the game's
// public/js/group-hall-library.js). Glitch's halls never had one: players
// running clubs asked for a reading room, and #1134 found the books on the
// hall's outdoor Bookcase too small to see. The Library is a hall upgrade of
// kind "hallup" ("hall<job>-library") that any built hall's group may start
// at any level: it needs no upgrade before it ("after" empty) and stands
// beside the hall, not on it ("side": upgradeOn never names the hall street's
// layout by it, so the garden and the rocks stay the garden's and mining's).
// The founder or an officer starts it through the site, as every hall
// upgrade (group_hall_upgrades.go).
//
// Once it is built, its reading room HALLLIB_<job> takes the hall's members
// (pols_canEnter, locations/inc_pols.js 286-349), and during an open house
// lets visitors in to tour and read shelved books in read-only mode (Austin
// 2026-12-28 Option A; shelving, taking out, bay naming and decorating stay
// members-only on the site). Its shelves are the site's (HallLibrary.php); a
// shelving, a taking out or a bay named there is told to the room and the hall
// street as hall_note kind "library" ({"t":"hall_library","job"}), so everyone
// there sees it.

const (
	hallLibPrefix       = "HALLLIB_"
	hallLibUpgrade      = "library"
	hallTextNoLibrary   = "This hall has no Library yet." // ours
	hallTextLibMembersA = "Only members of "              // ours
	hallTextLibMembersB = " can read in its Library."     // ours
)

// hallLibStreet is hall job's Library reading room.
func hallLibStreet(job string) string { return hallLibPrefix + job }

// libraryBuilt: hall job's Library project is finished.
func (m *projects) libraryBuilt(job string) bool {
	r := m.st.Jobs["hall"+job+"-"+hallLibUpgrade]
	return r != nil && r.Done > 0
}

// libraryRefusal is why cl may not be in hall job's Library now ("" when they may): the hall owned, its
// Library built, and cl is a member of its group or the hall is hosting an open house (the hub lock held).
func (m *projects) libraryRefusal(cl *Client, job string) string {
	r := m.st.Jobs[job]
	if t, ok := m.t.Jobs[job]; !ok || t.Kind != "hall" || r == nil || r.Hall == nil || !r.Hall.Owned || hallShut(hallLibStreet(job), job) {
		return hallTextNotBuilt
	}
	if r.Hall.Orphan > 0 { // group_hall_rules.go: its group has ended
		return hallTextNoMembers
	}
	if !m.libraryBuilt(job) {
		return hallTextNoLibrary
	}
	if !m.hallOpenNow(job) && !m.hallMember(cl.ID(), r.Hall.Group.ID) {
		return hallTextLibMembersA + r.Hall.Group.shown() + hallTextLibMembersB
	}
	return ""
}

// libraryGate is pols_canEnter for a Library: the hall owned, its Library built, a member of its group.
func (m *hallSocial) libraryGate(cl *Client, street string) (bool, string, string) {
	job, ok := strings.CutPrefix(street, hallLibPrefix)
	if !ok {
		return true, "", ""
	}
	p := m.proj()
	if p == nil {
		return false, "hall_members", hallTextNotBuilt
	}
	switch why := p.libraryRefusal(cl, job); why {
	case "":
		return true, "", ""
	case hallTextNoLibrary:
		return false, "hall_library", why
	default:
		return false, "hall_members", why
	}
}

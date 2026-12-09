package main

// The treehouse listing (ours). Austin 2026-12-07: "Let's just remove a limit to how many treehouses are
// sold": every treehouse lot nobody holds is for sale, in every block, at all times (2026-12-06 to 12-07 a
// daily pick listed 3 to 8 lots a Groddle day; that pick and its count are gone). Glitch sold its
// treehouse-style homes through the familiar like any location (inc_houses.js houses_familiar_no_owner
// 318-430). The game runs the same rule in a solo world (js/treehouse-listing.js treehouseListing):
//
//   - a Groddle day D = floor((unixMs - gameEpochMs) / gameDayMs) (objects.go: 4 real hours);
//   - every treehouse lot (every block of kind treehouse, every lot) in order, street then lot, but none of a block
//     closed with its parent street (quarter.go closedBlock: Fairgower Lane is street project 43);
//   - "listed" (for sale): every lot nobody holds;
//   - "sold": every lot claimed during day D (the Groddle Gazette prints today's sales); one held from before
//     is in neither.
//
// The frame keeps the daily pick's shape ({"t":"treehouse_listing","day","listed","sold","endsIn"}) so older
// clients read it unchanged: they offer a lot only while it is listed. A claim is judged as any lot's (taken,
// one of each kind); nothing else refuses it. The listing is sent when asked ({"t":"treehouse_listing"}), on
// joining a treehouse block, and to every treehouse block after a treehouse lot's owner changes (quarter.go
// settle).

import (
	"encoding/json"
	"sort"
)

// treehouseFNV is FNV-1a 32-bit over the UTF-8 bytes of s (offset 0x811c9dc5, prime 0x01000193): the game's
// fnv1a, which places the Groddle Gazette's copy (js/gazette.js); the vector test keeps the two alike.
func treehouseFNV(s string) uint32 {
	h := uint32(0x811c9dc5)
	for i := 0; i < len(s); i++ {
		h ^= uint32(s[i])
		h *= 0x01000193
	}
	return h
}

// treehouseDayOf is the Groddle day of a unix time in milliseconds.
func treehouseDayOf(ms int64) int64 { return floorDiv(ms-gameEpochMs, gameDayMs) }

// treehouseSpot is one treehouse lot.
type treehouseSpot struct {
	Street string `json:"street"`
	Lot    int    `json:"lot"`
}

// treehouseListing is day D's listing: listed (every lot nobody holds) and sold (held, claimed during D), both by
// street then lot. claimedDay answers a spot's holder's claim day, held false when nobody holds it.
func treehouseListing(day int64, spots []treehouseSpot, claimedDay func(treehouseSpot) (held bool, on int64)) (listed, sold []treehouseSpot) {
	listed, sold = []treehouseSpot{}, []treehouseSpot{}
	in := append([]treehouseSpot(nil), spots...)
	sort.Slice(in, func(i, j int) bool {
		if in[i].Street != in[j].Street {
			return in[i].Street < in[j].Street
		}
		return in[i].Lot < in[j].Lot
	})
	for _, s := range in {
		held, on := claimedDay(s)
		switch {
		case !held:
			listed = append(listed, s)
		case on == day:
			sold = append(sold, s)
		}
	}
	return listed, sold
}

// treehouseSpots is every treehouse lot of the quarter data.
func (m *quarter) treehouseSpots() []treehouseSpot {
	out := []treehouseSpot{}
	for street, b := range m.data.Streets {
		// A block closed with its parent street (closedBlock, Austin 2026-12-09) lists no lot.
		if m.kindOf(street) != quarterKindTreehouse || m.closedBlock(street) {
			continue
		}
		for _, lot := range b.Lots {
			out = append(out, treehouseSpot{Street: street, Lot: lot})
		}
	}
	return out
}

// today is the Groddle day now (m.h.Now()).
func (m *quarter) today() int64 { return treehouseDayOf(m.h.Now().UnixMilli()) }

// listing is the listing now against the table here.
func (m *quarter) listing() (day int64, listed, sold []treehouseSpot) {
	day = m.today()
	listed, sold = treehouseListing(day, m.treehouseSpots(), func(s treehouseSpot) (bool, int64) {
		h := m.lots[s.Street][s.Lot]
		if h == nil {
			return false, 0
		}
		if h.at <= 0 {
			return true, day - 1 // no claim time: held from before today
		}
		return true, treehouseDayOf(h.at * 1000)
	})
	return day, listed, sold
}

// listingMsg is {"t":"treehouse_listing","day","listed","sold","endsIn"}: endsIn is the ms to the next day.
func (m *quarter) listingMsg() map[string]any {
	day, listed, sold := m.listing()
	ends := gameEpochMs + (day+1)*gameDayMs - m.h.Now().UnixMilli()
	return map[string]any{"t": "treehouse_listing", "day": day, "listed": listed, "sold": sold, "endsIn": ends}
}

// listingFrame answers {"t":"treehouse_listing"} (rate limited as claims are).
func (m *quarter) listingFrame(cl *Client, _ json.RawMessage) {
	if !m.allow(cl) {
		return
	}
	m.h.SendLocked(cl, m.listingMsg())
}

// broadcastListing tells everyone on a treehouse block the listing.
func (m *quarter) broadcastListing() {
	msg := map[string]any(nil)
	for street := range m.data.Streets {
		if m.kindOf(street) != quarterKindTreehouse {
			continue
		}
		if msg == nil {
			msg = m.listingMsg()
		}
		m.h.BroadcastStreetLocked(street, msg, 0)
	}
}

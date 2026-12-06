package main

// Today's treehouse listing (ours, Austin 2026-12-06): treehouses sell from a deterministic daily pick
// only. Glitch sold its treehouse-style homes through the familiar like any location (inc_houses.js
// houses_familiar_no_owner 318-430); the daily listing is the remake's, decided here online (seed
// "groddle-online") and by the game in a solo world (seed "groddle-solo"), by the same rules:
//
//   - a Groddle day D = floor((unixMs - gameEpochMs) / gameDayMs) (objects.go: 4 real hours);
//   - fnv(s) = FNV-1a 32-bit over the UTF-8 bytes of s;
//   - N(D) = treehouseListMin + fnv(seed + "|count|" + D) % 6 (3..8);
//   - every treehouse lot (every block of kind treehouse, every lot) ranked by
//     fnv(seed + "|" + D + "|" + street + "|" + lot) ascending, ties by street then lot;
//   - eligible: a lot nobody holds, or one claimed during day D (sold today);
//   - the day's listing is the first N eligible lots in rank order: a held one is "sold" (it has left
//     the listing for everyone), the rest are "listed" (for sale). Only a listed lot may be bought.
//
// A lot sold back mid-day may enter the listing at its rank (accepted). The listing is sent when asked
// ({"t":"treehouse_listing"}), on joining a treehouse block, and to every treehouse block after a
// treehouse lot's owner changes (quarter.go settle); the client counts endsIn down to the next day.

import (
	"encoding/json"
	"sort"
	"strconv"
)

const (
	treehouseSeed    = "groddle-online" // the realtime server's; a solo game's is "groddle-solo"
	treehouseListMin = 3
	treehouseListMax = 8
)

// treehouseFNV is FNV-1a 32-bit over the UTF-8 bytes of s (offset 0x811c9dc5, prime 0x01000193).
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

// treehouseCount is N(D), how many treehouses day D lists: treehouseListMin..treehouseListMax.
func treehouseCount(seed string, day int64) int {
	span := uint32(treehouseListMax - treehouseListMin + 1)
	return treehouseListMin + int(treehouseFNV(seed+"|count|"+strconv.FormatInt(day, 10))%span)
}

// treehouseSpot is one treehouse lot.
type treehouseSpot struct {
	Street string `json:"street"`
	Lot    int    `json:"lot"`
}

// treehouseRank orders spots by fnv(seed|D|street|lot) ascending, ties by street then lot.
func treehouseRank(seed string, day int64, spots []treehouseSpot) []treehouseSpot {
	d := strconv.FormatInt(day, 10)
	type ranked struct {
		s treehouseSpot
		h uint32
	}
	rs := make([]ranked, len(spots))
	for i, s := range spots {
		rs[i] = ranked{s, treehouseFNV(seed + "|" + d + "|" + s.Street + "|" + strconv.Itoa(s.Lot))}
	}
	sort.Slice(rs, func(i, j int) bool {
		if rs[i].h != rs[j].h {
			return rs[i].h < rs[j].h
		}
		if rs[i].s.Street != rs[j].s.Street {
			return rs[i].s.Street < rs[j].s.Street
		}
		return rs[i].s.Lot < rs[j].s.Lot
	})
	out := make([]treehouseSpot, len(rs))
	for i, r := range rs {
		out[i] = r.s
	}
	return out
}

// treehouseListing is day D's listing: listed (for sale) and sold (held, claimed during D), both in rank
// order. claimedDay answers a spot's holder's claim day, held false when nobody holds it.
func treehouseListing(seed string, day int64, spots []treehouseSpot, claimedDay func(treehouseSpot) (held bool, on int64)) (listed, sold []treehouseSpot) {
	listed, sold = []treehouseSpot{}, []treehouseSpot{}
	n := treehouseCount(seed, day)
	for _, s := range treehouseRank(seed, day, spots) {
		if len(listed)+len(sold) >= n {
			break
		}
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
		if m.kindOf(street) != quarterKindTreehouse {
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

// listing is today's listing against the table here.
func (m *quarter) listing() (day int64, listed, sold []treehouseSpot) {
	day = m.today()
	listed, sold = treehouseListing(treehouseSeed, day, m.treehouseSpots(), func(s treehouseSpot) (bool, int64) {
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

// forSaleToday: the treehouse lot is listed and unsold today.
func (m *quarter) forSaleToday(street string, lot int) bool {
	_, listed, _ := m.listing()
	for _, s := range listed {
		if s.Street == street && s.Lot == lot {
			return true
		}
	}
	return false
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

// broadcastListing tells everyone on a treehouse block today's listing.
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

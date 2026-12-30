package main

// Night Lights (I282, ours): a shared Feat for a few days, off until it is given its dates. Everyone sets
// Fireflies free after dark, and each Firefly counts once.
//
// Glitch had Fireflies, jars and Feats but no Feat about Fireflies and no night event. The Feat itself is
// feats.go's as it stands: a run of 24 hours, the three goals from yesterday's players, the ranks, the
// board and the rewards. This file holds only its days and what counts.
//
// The switch is the flag -night-lights, a first and a last day ("2027-01-06..2027-01-08"), empty for off.
// A day is the Feat run that starts at 05:00 UTC on that date (midnight Eastern, 9 PM Pacific the evening
// before), so the example is three runs. On those days Night Lights takes the place of the Feat whose turn
// it was (that one waits for its next turn; nothing else in the order moves). A run that is open when the
// flag changes keeps its Feat to its end, so nobody's count is lost: turned on in the middle of a day it
// begins with the next run, turned off in the middle of one it ends with that day.
//
// What counts. This server sees every Firefly on a street go into a jar and every one let out
// (objects_fireflies.go), so the page is not asked: a feat_add for Night Lights answers "already".
//
//   - A Firefly is new while it has never counted. The street's own always are; one let out by day (or
//     past the pace) stays new; one that counted, one the street had before the flag was set and one a
//     save handed over (keep) are not. A let-out Firefly carries it on the street (streetFly.New).
//   - Catching a new one adds one to what the player holds (featState.Flies). Letting any out takes one
//     off. Let out at night with one held it counts, and the Firefly on the street is not new any more,
//     for anybody. So whoever catches it and however often, one Firefly counts once, and a player can
//     never count more than the new ones they caught themselves.
//   - Night is Ur's (rareVendorAt: 21:00 to 5:00, 80 minutes every four hours, the same for everyone),
//     by this server's clock, with nightGrace after dawn for a jar still emptying.
//   - The table's pace (feats-mp.js MP_PACE night_lights) bounds a page that lies about its jars.
//   - A street that already keeps its most Fireflies (fflyMax) still counts one let out there; it is only
//     not kept.
//   - Only the world's streets: not homes, halls, party spaces or community maps.
//
// Its days (Austin 2026-12-30) are January 6 to 8, 2027, in deploy/groddle-realtime.service: it opens at
// 12:00 AM US Eastern on Wednesday January 6 and closes at 12:00 AM on Saturday January 9, by itself.
//
// What is held is kept from when the flag is set (jars filled in the days before count) until the last
// day is over, in the Feats' state file. With no flag nothing is kept and nothing here does anything.
//
// Server to client, only from the start of its first day to the end of its last (before that nothing says it
// is coming: Austin 2026-12-30):
//
//	feat_state carries "event":{"feat":"night_lights","start":ms,"end":ms}, so the Calendar has the days
//	feat_counted (feats.go) for each one let out during a run: n 1, or n 0 with reason "day", "seen" (it
//	    has counted, or was not caught on a street) or "pace"

import (
	"flag"
	"fmt"
	"log"
	"strings"
	"time"
)

const (
	nightLightsFeat = "night_lights"
	// nightGrace: a jar opened just before dawn empties over two seconds, and the page's clock may trail.
	nightGrace = 10 * time.Second
	// nightMaxDays guards against a mistyped year.
	nightMaxDays = 14
	// eventFeatIndex is an event Feat's place in a message id (feat-f-<place>-<player>). It is no turn in
	// the order, so its place must never be one the order can grow into.
	eventFeatIndex = 100
)

var nightLightsFlag = flag.String("night-lights", "", "the first and last day of the Night Lights Feat, YYYY-MM-DD..YYYY-MM-DD (each day starts 05:00 UTC); empty: off")

// nightDays is the event as runs of the Feat schedule, first and last included.
type nightDays struct{ first, last int64 }

// parseNight reads the flag: nil when it is empty.
func parseNight(s string, t featTable) (*nightDays, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	from, to, ok := strings.Cut(s, "..")
	if !ok {
		return nil, fmt.Errorf("%q is not YYYY-MM-DD..YYYY-MM-DD", s)
	}
	run := func(day string) (int64, error) {
		at, err := time.Parse("2006-01-02", strings.TrimSpace(day))
		if err != nil {
			return 0, err
		}
		return floorDiv(at.Add(12*time.Hour).UnixMilli()-t.EpochMs, t.RunMs), nil
	}
	first, err := run(from)
	if err != nil {
		return nil, err
	}
	last, err := run(to)
	if err != nil {
		return nil, err
	}
	if last < first || last-first >= nightMaxDays {
		return nil, fmt.Errorf("%q is not 1 to %d days", s, nightMaxDays)
	}
	return &nightDays{first, last}, nil
}

// setNight turns the event on or off (at start, from the flag). A value that does not parse leaves it off.
func (m *feats) setNight(s string) {
	d, err := parseNight(s, m.t)
	if err != nil {
		log.Printf("night lights: %v: off", err)
	}
	if _, ok := m.t.Feats[nightLightsFeat]; !ok {
		d = nil
	}
	m.night = d
	if d != nil {
		start, end := m.nightSpan()
		log.Printf("night lights: on from %s until %s", time.UnixMilli(start).UTC().Format(time.RFC3339), time.UnixMilli(end).UTC().Format(time.RFC3339))
	}
}

// nightRun: the schedule's run n is one of the event's.
func (m *feats) nightRun(n int64) bool {
	return m.night != nil && n >= m.night.first && n <= m.night.last
}

func (m *feats) nightSpan() (start, end int64) {
	return m.t.EpochMs + m.night.first*m.t.RunMs - m.st.Shift, m.t.EpochMs + (m.night.last+1)*m.t.RunMs - m.st.Shift
}

// nightOpen: the event has its days and they are not over (they may not have begun), or its last run is
// still going with the flag already gone.
func (m *feats) nightOpen() bool {
	if r := m.st.Run; r != nil && r.Feat == nightLightsFeat && m.ms() < r.End {
		return true
	}
	if m.night == nil {
		return false
	}
	_, end := m.nightSpan()
	return m.ms() < end
}

// nightEvent is feat_state's "event", nil when there is none, or not yet.
func (m *feats) nightEvent() map[string]any {
	if m.night == nil || !m.nightOpen() {
		return nil
	}
	start, end := m.nightSpan()
	if m.ms() < start {
		return nil
	}
	return map[string]any{"feat": nightLightsFeat, "start": start, "end": end}
}

// featIndex is a Feat's place in its message ids.
func (m *feats) featIndex(feat string) int {
	for i, f := range m.t.Order {
		if f == feat {
			return i
		}
	}
	return eventFeatIndex
}

// nightCaught is a new Firefly gone into a player's jar on a street.
func (m *feats) nightCaught(id int64, street string) {
	if !m.nightOpen() || chainStreet(street) == "" {
		return
	}
	if m.st.Flies == nil {
		m.st.Flies = map[int64]int64{}
	}
	m.st.Flies[id]++
	m.saveSoon()
}

// nightLetOut is a Firefly let out of a player's jar on a street. It says whether the Firefly is still
// new, for the street to keep with it.
func (m *feats) nightLetOut(cl *Client, street string) bool {
	if !m.nightOpen() || chainStreet(street) == "" {
		return false
	}
	run := m.current()
	open := run != nil && run.Feat == nightLightsFeat
	held := m.st.Flies[cl.ID()] > 0
	if held {
		if m.st.Flies[cl.ID()]--; m.st.Flies[cl.ID()] == 0 {
			delete(m.st.Flies, cl.ID())
		}
		m.saveSoon()
	}
	if !open {
		return held
	}
	now := m.h.Now()
	night, _ := rareVendorAt(now)
	if !night {
		night, _ = rareVendorAt(now.Add(-nightGrace))
	}
	switch {
	case !night:
		m.reply(cl, run, run.Feat, 0, "day", featAsk{})
	case !held:
		m.reply(cl, run, run.Feat, 0, "seen", featAsk{})
	case m.take(cl.ID(), run.Feat, m.t.Feats[run.Feat], 1) < 1:
		m.reply(cl, run, run.Feat, 0, "pace", featAsk{})
	default:
		m.count(run, cl.ID(), cl.Name(), 1)
		m.reply(cl, run, run.Feat, 1, "", featAsk{})
		return false
	}
	return held
}

// —— The street's side (objects_fireflies.go) ——

// fireflyCaught tells the Feat that a new Firefly went into a player's jar.
func (o *objects) fireflyCaught(id int64, street string) {
	if f, ok := o.h.ProvidedLocked("feats.firefly.caught").(func(int64, string)); ok {
		f(id, street)
	}
}

// fireflyLetOut tells the Feat that a player let one out, and says whether it is still new.
func (o *objects) fireflyLetOut(cl *Client, street string) bool {
	f, ok := o.h.ProvidedLocked("feats.firefly.out").(func(*Client, string) bool)
	return ok && f(cl, street)
}

package main

// Host an Event (Testers' Lab Beta, Groddle__Host_an_Event_design 2026-12-13):
// User-driven one-time event spaces on the Party Spaces machinery (PARTY_EV_*).
//
// Service handlers (site -> server, signed via teleport.go serviceHandlers):
//   event_open        {id, code, street, hostId, hostName, honoreeName, kind, title, message, style, venue, capacity, minGuests, lengthSeconds, fillSeconds, invite, cost, spendOp, decor}
//   event_decor       {id, title, message, decor}
//   event_invite_send {id, invite, status}
//   event_cancel      {id, refundOp, refunded}
//   event_close       {id}
//   event_hide        {id}
//   event_link        {id, code}
//
// Client -> server:
//   event_enter       {id?, code?}
//   event_coming      {id, on}
//   event_leave       {id}
//   event_sync        {id?}
//   event_extend      {id, minutes: 10|30}
//   event_kick        {id, player}
//   event_cohost      {id, player}
//   event_end         {id}
//   event_radio       {id, on, pick?}
//   event_radio_lock  {id, locked}
//   event_open_list   {}

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"
)

const (
	eventStreetPrefix   = "PARTY_EV_"
	eventPrepHold       = 60 * time.Minute
	eventGlobalGap      = 10 * time.Minute
	eventMaxTotal       = 180 * time.Minute
	eventRadioEvery     = 10 * time.Second
	eventSiteStatusPath = "/groddle/v1/events/service/status"
)

var (
	eventsFileFlag    = flag.String("events-file", "", "file that keeps active Host an Event rooms across restarts (default: realtime-events.json beside -secret-file; off: memory only)")
	eventsFileForTest string
)

type hostEventRadio struct {
	On       bool   `json:"on"`
	Pick     string `json:"pick"`
	By       string `json:"by"`
	At       int64  `json:"at"`
	Locked   bool   `json:"locked"`
	LockedBy string `json:"locked_by"`
}

type hostEvent struct {
	ID          int64           `json:"id"`
	Code        string          `json:"code"`
	Street      string          `json:"street"`
	HostID      int64           `json:"hostId"`
	HostName    string          `json:"hostName"`
	HonoreeName string          `json:"honoreeName,omitempty"`
	Kind        string          `json:"kind"`
	Title       string          `json:"title"`
	Message     string          `json:"message"`
	Style       string          `json:"style"`
	Venue       string          `json:"venue"`
	Capacity    int             `json:"capacity"`
	MinGuests   int             `json:"minGuests"`
	LengthSec   int             `json:"lengthSeconds"`
	FillSec     int             `json:"fillSeconds"`
	Invite      string          `json:"invite"` // "everyone" | "link"
	Phase       string          `json:"phase"`  // prep|queued|gathering|running|over|unfilled|cancelled|closed
	Cost        int             `json:"cost"`
	SpendOp     string          `json:"spendOp,omitempty"`
	Decor       json.RawMessage `json:"decor"`
	DecorRev    int             `json:"decorRev"`
	Hidden      bool            `json:"hidden,omitempty"`
	CohostID    int64           `json:"cohostId,omitempty"`
	PeakGuests  int             `json:"peakGuests"`
	AddedSec    int             `json:"addedSeconds"`
	PrepUntil   time.Time       `json:"prepUntil"`
	FillUntil   time.Time       `json:"fillUntil,omitempty"`
	StartedAt   time.Time       `json:"startedAt,omitempty"`
	EndsAt      time.Time       `json:"endsAt,omitempty"`
	Warned      []int           `json:"warned,omitempty"`
	Coming      map[int64]bool  `json:"coming,omitempty"`
	Kicked      map[int64]bool  `json:"kicked,omitempty"`
	Admitted    map[int64]bool  `json:"admitted,omitempty"`
	Radio       hostEventRadio  `json:"radio"`
	GlobalSent  bool            `json:"globalSent,omitempty"`
	timers      []func() bool
}

type hostEvents struct {
	h            *Hub
	path         string
	ledger       *httpLedger
	spend        spendLedger
	byID         map[int64]*hostEvent
	byStreet     map[string]*hostEvent
	byCode       map[string]*hostEvent
	lastGlobalAt time.Time
	globalTimer  func()
	tuned        map[int64]time.Time
	spawn        func(func())
}

func init() {
	modules = append(modules, newHostEvents)
	serviceHandlers["event_open"] = eventOpenService
	serviceHandlers["event_decor"] = eventDecorService
	serviceHandlers["event_invite_send"] = eventInviteSendService
	serviceHandlers["event_cancel"] = eventCancelService
	serviceHandlers["event_close"] = eventCloseService
	serviceHandlers["event_hide"] = eventHideService
	serviceHandlers["event_link"] = eventLinkService
}

func newHostEvents(h *Hub) Module {
	m := &hostEvents{
		h:        h,
		byID:     map[int64]*hostEvent{},
		byStreet: map[string]*hostEvent{},
		byCode:   map[string]*hostEvent{},
		tuned:    map[int64]time.Time{},
		spawn:    func(fn func()) { go fn() },
	}
	m.path = statePath(eventsFileForTest, eventsFileFlag, "realtime-events.json")
	if !testing.Testing() {
		if site, _ := newLedgerFromFlags(); site != nil {
			if l, ok := site.(*httpLedger); ok {
				m.ledger = l
				m.spend = l
			}
		}
	}
	if m.path != "" {
		var file struct {
			SavedAt      time.Time    `json:"savedAt"`
			LastGlobalAt time.Time    `json:"lastGlobalAt"`
			Events       []*hostEvent `json:"events"`
		}
		if ok, err := readStateFile("events", m.path, &file); err != nil {
			log.Printf("events %s: %v (kept in memory only)", m.path, err)
			m.path = ""
		} else if ok {
			m.lastGlobalAt = file.LastGlobalAt
			now := h.now()
			down := time.Duration(0)
			if !file.SavedAt.IsZero() && now.Sub(file.SavedAt) > 5*time.Minute {
				down = now.Sub(file.SavedAt)
			}
			for _, ev := range file.Events {
				if ev == nil || !eventIsActive(ev.Phase) {
					continue
				}
				if ev.Coming == nil {
					ev.Coming = map[int64]bool{}
				}
				if ev.Kicked == nil {
					ev.Kicked = map[int64]bool{}
				}
				if ev.Admitted == nil {
					ev.Admitted = map[int64]bool{}
				}
				if down > 0 {
					if ev.Phase == "gathering" && !ev.FillUntil.IsZero() {
						ev.FillUntil = ev.FillUntil.Add(down)
					}
					if ev.Phase == "running" && !ev.EndsAt.IsZero() {
						ev.EndsAt = ev.EndsAt.Add(down)
					}
				}
				m.index(ev)
			}
		}
	}
	return m
}

func (m *hostEvents) Register(r *Registry) {
	r.Provide("events.self", m)
	r.Provide("events.owns", func(street string) bool {
		return strings.HasPrefix(street, eventStreetPrefix)
	})
	r.GateJoin(m.gate)
	r.OnJoin(m.onJoin)
	r.OnLeave(m.onLeave)
	r.OnConnect(m.onConnect)
	r.OnDisconnect(m.onDisconnect)
	r.OnShutdown(func() { m.save() })

	r.Handle("event_enter", m.handleEnter)
	r.Handle("event_coming", m.handleComing)
	r.Handle("event_leave", m.handleLeave)
	r.Handle("event_sync", m.handleSync)
	r.Handle("event_extend", m.handleExtend)
	r.Handle("event_kick", m.handleKick)
	r.Handle("event_cohost", m.handleCohost)
	r.Handle("event_end", m.handleEnd)
	r.Handle("event_radio", m.handleRadio)
	r.Handle("event_radio_lock", m.handleRadioLock)
	r.Handle("event_open_list", m.handleOpenList)

	for _, ev := range m.byID {
		m.schedule(ev)
	}
}

func eventIsActive(phase string) bool {
	return phase == "prep" || phase == "queued" || phase == "gathering" || phase == "running"
}

func (m *hostEvents) index(ev *hostEvent) {
	m.byID[ev.ID] = ev
	if ev.Street != "" {
		m.byStreet[ev.Street] = ev
	}
	if ev.Code != "" {
		m.byCode[strings.ToUpper(ev.Code)] = ev
	}
}

func (m *hostEvents) save() {
	if m.path == "" {
		return
	}
	list := make([]*hostEvent, 0, len(m.byID))
	for _, ev := range m.byID {
		if eventIsActive(ev.Phase) {
			list = append(list, ev)
		}
	}
	payload := struct {
		SavedAt      time.Time    `json:"savedAt"`
		LastGlobalAt time.Time    `json:"lastGlobalAt"`
		Events       []*hostEvent `json:"events"`
	}{
		SavedAt:      m.h.Now(),
		LastGlobalAt: m.lastGlobalAt,
		Events:       list,
	}
	b, _ := json.Marshal(payload)
	if err := writeStateSoon(m.path, b); err != nil {
		log.Printf("events save %s: %v", m.path, err)
	}
}

func (m *hostEvents) stopTimers(ev *hostEvent) {
	for _, stop := range ev.timers {
		stop()
	}
	ev.timers = nil
}

func (m *hostEvents) guestsIn(ev *hostEvent) []map[string]any {
	out := []map[string]any{}
	seen := map[int64]bool{}
	for _, cl := range m.h.clients {
		if cl == nil || cl.closed || cl.Street() != ev.Street || seen[cl.ID()] {
			continue
		}
		seen[cl.ID()] = true
		out = append(out, map[string]any{
			"id":     cl.ID(),
			"name":   cl.Name(),
			"host":   cl.ID() == ev.HostID,
			"cohost": ev.CohostID > 0 && cl.ID() == ev.CohostID,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["id"].(int64) < out[j]["id"].(int64) })
	return out
}

func (m *hostEvents) comingOnline(ev *hostEvent) []map[string]any {
	out := []map[string]any{}
	ids := make([]int64, 0, len(ev.Coming))
	for id := range ev.Coming {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		if id == ev.HostID {
			continue
		}
		cl := m.h.ClientLocked(id)
		if cl == nil || cl.closed || cl.Street() == ev.Street {
			continue
		}
		out = append(out, map[string]any{"id": cl.ID(), "name": cl.Name()})
	}
	return out
}

func (m *hostEvents) countTowardMin(ev *hostEvent) (have, insideNonHost int) {
	seen := map[int64]bool{}
	for _, cl := range m.h.clients {
		if cl == nil || cl.closed || cl.Street() != ev.Street {
			continue
		}
		if cl.ID() != ev.HostID && !seen[cl.ID()] {
			seen[cl.ID()] = true
			insideNonHost++
		}
	}
	have = insideNonHost
	for id := range ev.Coming {
		if id == ev.HostID || seen[id] {
			continue
		}
		if cl := m.h.ClientLocked(id); cl != nil && !cl.closed {
			seen[id] = true
			have++
		}
	}
	return have, insideNonHost
}

func (m *hostEvents) isKeeper(ev *hostEvent, cl *Client) bool {
	return cl != nil && (cl.ID() == ev.HostID || (ev.CohostID > 0 && cl.ID() == ev.CohostID) || cl.adm)
}

func (m *hostEvents) isAdmitted(ev *hostEvent, cl *Client) bool {
	if m.isKeeper(ev, cl) {
		return true
	}
	if ev.Invite == "everyone" {
		return true
	}
	return cl != nil && ev.Admitted[cl.ID()]
}

func (m *hostEvents) canSync(ev *hostEvent, cl *Client) bool {
	if m.isKeeper(ev, cl) || cl.Street() == ev.Street {
		return true
	}
	if ev.Phase == "prep" || ev.Phase == "queued" {
		return false
	}
	if ev.Hidden || ev.Kicked[cl.ID()] || blockedBetween(m.h, ev.HostID, cl.ID()) {
		return false
	}
	return ev.Invite == "everyone" || ev.Admitted[cl.ID()]
}

func (m *hostEvents) view(ev *hostEvent) map[string]any {
	return m.viewFor(ev, true)
}

func (m *hostEvents) viewFor(ev *hostEvent, includeCode bool) map[string]any {
	now := m.h.Now()
	guests := m.guestsIn(ev)
	coming := m.comingOnline(ev)
	have, _ := m.countTowardMin(ev)
	decor := any(map[string]any{"pieces": []any{}, "swatches": nil})
	if len(ev.Decor) > 0 {
		var d any
		if json.Unmarshal(ev.Decor, &d) == nil {
			decor = d
		}
	}
	fillUntilMs := int64(0)
	if !ev.FillUntil.IsZero() {
		fillUntilMs = ev.FillUntil.UnixMilli()
	}
	endsAtMs := int64(0)
	if !ev.EndsAt.IsZero() {
		endsAtMs = ev.EndsAt.UnixMilli()
	}
	prepUntilMs := int64(0)
	if !ev.PrepUntil.IsZero() {
		prepUntilMs = ev.PrepUntil.UnixMilli()
	}
	startedAtMs := int64(0)
	if !ev.StartedAt.IsZero() {
		startedAtMs = ev.StartedAt.UnixMilli()
	}
	out := map[string]any{
		"id":            ev.ID,
		"street":        ev.Street,
		"hostId":        ev.HostID,
		"hostName":      ev.HostName,
		"honoreeName":   ev.HonoreeName,
		"kind":          ev.Kind,
		"title":         ev.Title,
		"message":       ev.Message,
		"style":         ev.Style,
		"venue":         ev.Venue,
		"capacity":      ev.Capacity,
		"minGuests":     ev.MinGuests,
		"need":          ev.MinGuests,
		"have":          have,
		"lengthSeconds": ev.LengthSec,
		"addedSeconds":  ev.AddedSec,
		"fillSeconds":   ev.FillSec,
		"invite":        ev.Invite,
		"phase":         ev.Phase,
		"cost":          ev.Cost,
		"cohostId":      ev.CohostID,
		"hidden":        ev.Hidden,
		"guests":        guests,
		"coming":        coming,
		"decor":         decor,
		"decorRev":      ev.DecorRev,
		"prepUntil":     prepUntilMs,
		"fillUntil":     fillUntilMs,
		"startedAt":     startedAtMs,
		"endsAt":        endsAtMs,
		"now":           now.UnixMilli(),
		"radio": map[string]any{
			"on":        ev.Radio.On,
			"pick":      ev.Radio.Pick,
			"by":        ev.Radio.By,
			"at":        ev.Radio.At,
			"now":       now.UnixMilli(),
			"locked":    ev.Radio.Locked,
			"locked_by": ev.Radio.LockedBy,
		},
	}
	if includeCode {
		out["code"] = ev.Code
	}
	return out
}

func (m *hostEvents) inviteCard(ev *hostEvent) map[string]any {
	have, _ := m.countTowardMin(ev)
	fillUntilMs := int64(0)
	if !ev.FillUntil.IsZero() {
		fillUntilMs = ev.FillUntil.UnixMilli()
	}
	endsAtMs := int64(0)
	if !ev.EndsAt.IsZero() {
		endsAtMs = ev.EndsAt.UnixMilli()
	}
	return map[string]any{
		"id":          ev.ID,
		"code":        ev.Code,
		"hostId":      ev.HostID,
		"hostName":    ev.HostName,
		"kind":        ev.Kind,
		"title":       ev.Title,
		"message":     ev.Message,
		"style":       ev.Style,
		"venue":       ev.Venue,
		"phase":       ev.Phase,
		"need":        ev.MinGuests,
		"have":        have,
		"capacity":    ev.Capacity,
		"fillUntil":   fillUntilMs,
		"endsAt":      endsAtMs,
		"now":         m.h.Now().UnixMilli(),
	}
}

func (m *hostEvents) broadcastState(ev *hostEvent) {
	keeperFrame := map[string]any{"t": "event_state", "event": m.viewFor(ev, true)}
	guestFrame := map[string]any{"t": "event_state", "event": m.viewFor(ev, false)}
	for _, cl := range m.h.clients {
		if cl == nil || cl.closed {
			continue
		}
		if cl.Street() == ev.Street || cl.ID() == ev.HostID || (ev.CohostID > 0 && cl.ID() == ev.CohostID) || ev.Coming[cl.ID()] {
			if m.isKeeper(ev, cl) {
				m.h.SendLocked(cl, keeperFrame)
			} else {
				m.h.SendLocked(cl, guestFrame)
			}
		}
	}
}

func (m *hostEvents) schedule(ev *hostEvent) {
	m.stopTimers(ev)
	now := m.h.Now()
	switch ev.Phase {
	case "prep":
		if ev.PrepUntil.IsZero() {
			ev.PrepUntil = now.Add(eventPrepHold)
		}
		left := ev.PrepUntil.Sub(now)
		ev.timers = append(ev.timers, m.h.After(max(0, left), func() {
			if ev.Phase == "prep" {
				m.finish(ev, "cancelled", true)
			}
		}))
	case "gathering":
		if ev.FillUntil.IsZero() {
			ev.FillUntil = now.Add(time.Duration(max(60, ev.FillSec)) * time.Second)
		}
		left := ev.FillUntil.Sub(now)
		ev.timers = append(ev.timers, m.h.After(max(0, left), func() {
			if ev.Phase == "gathering" {
				m.finish(ev, "unfilled", true)
			}
		}))
	case "running":
		if ev.EndsAt.IsZero() {
			ev.EndsAt = now.Add(time.Duration(max(60, ev.LengthSec)) * time.Second)
		}
		left := ev.EndsAt.Sub(now)
		// 5-min warning only for events > 10 min; 1-min warning always.
		for _, secs := range []int{300, 60} {
			if secs == 300 && ev.LengthSec <= 600 && ev.AddedSec == 0 {
				continue
			}
			w := time.Duration(secs) * time.Second
			if left <= w || containsInt(ev.Warned, secs) {
				continue
			}
			s := secs
			ev.timers = append(ev.timers, m.h.After(left-w, func() {
				if ev.Phase != "running" {
					return
				}
				ev.Warned = append(ev.Warned, s)
				m.broadcastWarning(ev, s)
				m.save()
			}))
		}
		ev.timers = append(ev.timers, m.h.After(max(0, left), func() {
			if ev.Phase == "running" {
				m.finish(ev, "ended", false)
			}
		}))
	}
}

func (m *hostEvents) broadcastWarning(ev *hostEvent, secs int) {
	frame := map[string]any{"t": "event_warning", "id": ev.ID, "seconds": secs}
	for _, cl := range m.h.clients {
		if cl != nil && !cl.closed && cl.Street() == ev.Street {
			m.h.SendLocked(cl, frame)
		}
	}
}

func (m *hostEvents) checkDoors(ev *hostEvent) {
	if ev.Phase != "gathering" {
		return
	}
	have, _ := m.countTowardMin(ev)
	if have < ev.MinGuests {
		return
	}
	now := m.h.Now()
	ev.Phase = "running"
	ev.StartedAt = now
	ev.EndsAt = now.Add(time.Duration(max(60, ev.LengthSec)) * time.Second)
	ev.Warned = nil
	m.schedule(ev)
	m.save()

	keeperDoors := map[string]any{"t": "event_doors", "id": ev.ID, "event": m.viewFor(ev, true)}
	guestDoors := map[string]any{"t": "event_doors", "id": ev.ID, "event": m.viewFor(ev, false)}
	for _, cl := range m.h.clients {
		if cl == nil || cl.closed {
			continue
		}
		if cl.Street() == ev.Street || cl.ID() == ev.HostID || (ev.CohostID > 0 && cl.ID() == ev.CohostID) || ev.Coming[cl.ID()] {
			if m.isKeeper(ev, cl) {
				m.h.SendLocked(cl, keeperDoors)
			} else {
				m.h.SendLocked(cl, guestDoors)
			}
		}
	}
	m.broadcastState(ev)
	m.notifySiteStatus(ev, "running")
}

func (m *hostEvents) finish(ev *hostEvent, why string, refund bool) {
	if !eventIsActive(ev.Phase) {
		return
	}
	m.stopTimers(ev)
	phase := "over"
	switch why {
	case "unfilled":
		phase = "unfilled"
	case "cancelled":
		phase = "cancelled"
	case "closed":
		phase = "closed"
	}
	ev.Phase = phase
	m.save()

	keeperFrame := map[string]any{
		"t":      "event_over",
		"id":     ev.ID,
		"why":    why,
		"title":  ev.Title,
		"cost":   ev.Cost,
		"refund": refund && ev.Cost > 0,
		"style":  ev.Style,
		"event":  m.viewFor(ev, true),
	}
	guestFrame := map[string]any{
		"t":      "event_over",
		"id":     ev.ID,
		"why":    why,
		"title":  ev.Title,
		"cost":   ev.Cost,
		"refund": refund && ev.Cost > 0,
		"style":  ev.Style,
		"event":  m.viewFor(ev, false),
	}
	var toEvict []*Client
	for _, cl := range m.h.clients {
		if cl == nil || cl.closed {
			continue
		}
		onStreet := cl.Street() == ev.Street
		if onStreet || cl.ID() == ev.HostID || (ev.CohostID > 0 && cl.ID() == ev.CohostID) || ev.Coming[cl.ID()] {
			if m.isKeeper(ev, cl) {
				m.h.SendLocked(cl, keeperFrame)
			} else {
				m.h.SendLocked(cl, guestFrame)
			}
		}
		if onStreet {
			toEvict = append(toEvict, cl)
		}
	}
	for _, cl := range toEvict {
		m.h.leaveLocked(cl)
	}
	if refund && ev.Cost > 0 && ev.SpendOp != "" {
		if hostCl := m.h.ClientLocked(ev.HostID); hostCl != nil && !hostCl.closed {
			m.h.SendLocked(hostCl, map[string]any{
				"t":        "event_refunded",
				"id":       ev.ID,
				"op":       ev.SpendOp + "-r",
				"currants": ev.Cost,
			})
		}
	}
	m.notifySiteStatus(ev, phase)
}

func (m *hostEvents) notifySiteStatus(ev *hostEvent, status string) {
	if m.ledger == nil {
		return
	}
	payload := map[string]any{
		"id":         ev.ID,
		"status":     status,
		"peakGuests": ev.PeakGuests,
	}
	if !ev.EndsAt.IsZero() {
		payload["endsAt"] = ev.EndsAt.UnixMilli()
	}
	l := m.ledger
	m.spawn(func() {
		body, _ := json.Marshal(payload)
		_, _ = l.once(eventSiteStatusPath, body)
	})
}

func (m *hostEvents) postGlobalCard(ev *hostEvent) int64 {
	if ev.Invite != "everyone" || ev.Hidden || ev.GlobalSent {
		return 0
	}
	now := m.h.Now()
	nextSlot := m.lastGlobalAt.Add(eventGlobalGap)
	if !m.lastGlobalAt.IsZero() && now.Before(nextSlot) {
		delay := nextSlot.Sub(now)
		evID := ev.ID
		m.h.After(delay, func() {
			cur := m.byID[evID]
			if cur != nil && (cur.Phase == "gathering" || cur.Phase == "running") && !cur.Hidden && !cur.GlobalSent {
				m.postGlobalCard(cur)
			}
		})
		return nextSlot.UnixMilli()
	}
	ev.GlobalSent = true
	m.lastGlobalAt = now
	m.save()
	line := fmt.Sprintf("%s is hosting %s (%d of %d guests needed).", ev.HostName, ev.Title, 0, ev.MinGuests)
	if post, ok := m.h.ProvidedLocked("channels.noticeEvent").(func(string, string, map[string]any)); ok && post != nil {
		post("global", line, m.inviteCard(ev))
	} else if post, ok := m.h.ProvidedLocked("channels.notice").(func(string, string)); ok && post != nil {
		post("global", line)
	}
	// Also push an event_invite card to online non-blocked players.
	card := m.inviteCard(ev)
	for _, cl := range m.h.clients {
		if cl == nil || cl.closed || cl.ID() == ev.HostID || blockedBetween(m.h, ev.HostID, cl.ID()) {
			continue
		}
		m.h.SendLocked(cl, map[string]any{"t": "event_invite", "event": card})
	}
	return 0
}

// —— Gate & street hooks ——

func (m *hostEvents) gate(cl *Client, street string) (bool, string, string) {
	if !strings.HasPrefix(street, eventStreetPrefix) {
		return true, "", ""
	}
	ev := m.byStreet[street]
	if ev == nil || !eventIsActive(ev.Phase) {
		return false, "over", "This event has already ended."
	}
	if ev.Phase == "prep" || ev.Phase == "queued" {
		if !m.isKeeper(ev, cl) {
			return false, "prep", "The host is still getting this room ready."
		}
		return true, "", ""
	}
	if ev.Kicked[cl.ID()] && !cl.adm {
		return false, "kicked", "You cannot rejoin this event."
	}
	if cl.ID() != ev.HostID && !cl.adm && blockedBetween(m.h, ev.HostID, cl.ID()) {
		return false, "blocked", "This event isn't open to you."
	}
	if !m.isAdmitted(ev, cl) {
		return false, "invite", "You need an invite link to join this event."
	}
	if cl.ID() != ev.HostID && !cl.adm && len(m.guestsIn(ev)) >= ev.Capacity {
		return false, "full", "This event is full."
	}
	return true, "", ""
}

func (m *hostEvents) onJoin(cl *Client) {
	ev := m.byStreet[cl.Street()]
	if ev == nil || !eventIsActive(ev.Phase) {
		return
	}
	delete(ev.Coming, cl.ID())
	if n := len(m.guestsIn(ev)); n > ev.PeakGuests {
		ev.PeakGuests = n
	}
	m.broadcastState(ev)
	m.checkDoors(ev)
}

func (m *hostEvents) onLeave(cl *Client, street string) {
	ev := m.byStreet[street]
	if ev == nil || !eventIsActive(ev.Phase) {
		return
	}
	m.broadcastState(ev)
}

func (m *hostEvents) onConnect(cl *Client) {
	for _, ev := range m.byID {
		if !eventIsActive(ev.Phase) {
			continue
		}
		if cl.ID() == ev.HostID || (ev.CohostID > 0 && cl.ID() == ev.CohostID) || ev.Coming[cl.ID()] || cl.Street() == ev.Street {
			m.h.SendLocked(cl, map[string]any{"t": "event_state", "event": m.viewFor(ev, m.isKeeper(ev, cl))})
		}
	}
}

func (m *hostEvents) onDisconnect(cl *Client) {
	for _, ev := range m.byID {
		if !eventIsActive(ev.Phase) {
			continue
		}
		if ev.Coming[cl.ID()] {
			delete(ev.Coming, cl.ID())
			m.broadcastState(ev)
		}
	}
}

// —— Client handlers ——

func (m *hostEvents) findEvent(id int64, code string) *hostEvent {
	if id > 0 {
		return m.byID[id]
	}
	if code != "" {
		return m.byCode[strings.ToUpper(strings.TrimSpace(code))]
	}
	return nil
}

func (m *hostEvents) refuse(cl *Client, why, text string) {
	m.h.SendLocked(cl, map[string]any{"t": "event_refused", "why": why, "text": text})
}

func (m *hostEvents) handleEnter(cl *Client, raw json.RawMessage) {
	var msg struct {
		ID   int64  `json:"id"`
		Code string `json:"code"`
	}
	if json.Unmarshal(raw, &msg) != nil {
		return
	}
	ev := m.findEvent(msg.ID, msg.Code)
	if ev == nil || !eventIsActive(ev.Phase) {
		m.refuse(cl, "over", "This event has already ended.")
		return
	}
	if ev.Phase == "prep" || ev.Phase == "queued" {
		if !m.isKeeper(ev, cl) {
			m.refuse(cl, "prep", "The host is still getting this room ready.")
			return
		}
	} else {
		if ev.Kicked[cl.ID()] && !cl.adm {
			m.refuse(cl, "kicked", "You cannot rejoin this event.")
			return
		}
		if cl.ID() != ev.HostID && !cl.adm && blockedBetween(m.h, ev.HostID, cl.ID()) {
			m.refuse(cl, "blocked", "This event isn't open to you.")
			return
		}
		code := strings.ToUpper(strings.TrimSpace(msg.Code))
		if code != "" && ev.Code != "" && code == strings.ToUpper(ev.Code) && !m.isKeeper(ev, cl) {
			if ev.Admitted == nil {
				ev.Admitted = map[int64]bool{}
			}
			if !ev.Admitted[cl.ID()] {
				ev.Admitted[cl.ID()] = true
				m.save()
			}
		}
	}
	ok, why, text := m.gate(cl, ev.Street)
	if !ok {
		m.refuse(cl, why, text)
		return
	}
	m.h.SendLocked(cl, map[string]any{"t": "event_state", "event": m.viewFor(ev, m.isKeeper(ev, cl))})
}

func (m *hostEvents) handleComing(cl *Client, raw json.RawMessage) {
	var msg struct {
		ID int64 `json:"id"`
		On bool  `json:"on"`
	}
	if json.Unmarshal(raw, &msg) != nil {
		return
	}
	ev := m.byID[msg.ID]
	if ev == nil || !eventIsActive(ev.Phase) {
		m.refuse(cl, "over", "This event has already ended.")
		return
	}
	if ev.Phase != "gathering" && ev.Phase != "running" {
		m.refuse(cl, "prep", "The host is still getting this room ready.")
		return
	}
	if ev.Kicked[cl.ID()] && !cl.adm {
		m.refuse(cl, "kicked", "You cannot rejoin this event.")
		return
	}
	if cl.ID() != ev.HostID && !cl.adm && blockedBetween(m.h, ev.HostID, cl.ID()) {
		m.refuse(cl, "blocked", "This event isn't open to you.")
		return
	}
	if !m.isAdmitted(ev, cl) {
		m.refuse(cl, "invite", "You need an invite link to join this event.")
		return
	}
	if msg.On {
		if cl.ID() != ev.HostID {
			ev.Coming[cl.ID()] = true
		}
	} else {
		delete(ev.Coming, cl.ID())
	}
	m.save()
	m.broadcastState(ev)
	m.checkDoors(ev)
}

func (m *hostEvents) handleLeave(cl *Client, raw json.RawMessage) {
	var msg struct {
		ID int64 `json:"id"`
	}
	_ = json.Unmarshal(raw, &msg)
	ev := m.byID[msg.ID]
	if ev == nil {
		ev = m.byStreet[cl.Street()]
	}
	if ev == nil {
		return
	}
	delete(ev.Coming, cl.ID())
	m.broadcastState(ev)
}

func (m *hostEvents) handleSync(cl *Client, raw json.RawMessage) {
	var msg struct {
		ID int64 `json:"id"`
	}
	_ = json.Unmarshal(raw, &msg)
	if msg.ID > 0 {
		if ev := m.byID[msg.ID]; ev != nil && m.canSync(ev, cl) {
			m.h.SendLocked(cl, map[string]any{"t": "event_state", "event": m.viewFor(ev, m.isKeeper(ev, cl))})
		}
		return
	}
	m.onConnect(cl)
}

func (m *hostEvents) handleOpenList(cl *Client, _ json.RawMessage) {
	list := []map[string]any{}
	for _, ev := range m.byID {
		if !eventIsActive(ev.Phase) || ev.Hidden {
			continue
		}
		if ev.Invite == "everyone" && (ev.Phase == "gathering" || ev.Phase == "running") {
			if cl.ID() != ev.HostID && blockedBetween(m.h, ev.HostID, cl.ID()) {
				continue
			}
			list = append(list, m.inviteCard(ev))
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i]["id"].(int64) > list[j]["id"].(int64) })
	m.h.SendLocked(cl, map[string]any{"t": "event_open_list", "events": list})
}

func (m *hostEvents) handleExtend(cl *Client, raw json.RawMessage) {
	var msg struct {
		ID      int64 `json:"id"`
		Minutes int   `json:"minutes"`
	}
	if json.Unmarshal(raw, &msg) != nil || (msg.Minutes != 10 && msg.Minutes != 30) {
		return
	}
	ev := m.byID[msg.ID]
	if ev == nil || ev.Phase != "running" || cl.Street() != ev.Street {
		m.refuse(cl, "over", "Down low, too slow.")
		return
	}
	addSec := msg.Minutes * 60
	if time.Duration(ev.LengthSec+ev.AddedSec+addSec)*time.Second > eventMaxTotal {
		m.refuse(cl, "max", "This event has already reached the 3-hour limit.")
		return
	}
	quoin := ev.Venue == "moon" || ev.Venue == "val_holla" || ev.Venue == "aquarius"
	cost := 250
	if msg.Minutes == 30 {
		cost = 700
	}
	if quoin {
		if msg.Minutes == 10 {
			cost = 375
		} else {
			cost = 1050
		}
	}
	uid := cl.ID()
	apply := func() {
		if ev.Phase != "running" {
			return
		}
		ev.AddedSec += addSec
		ev.EndsAt = ev.EndsAt.Add(time.Duration(addSec) * time.Second)
		if ev.EndsAt.Sub(m.h.Now()) > 5*time.Minute {
			ev.Warned = nil
		}
		m.schedule(ev)
		m.save()
		m.broadcastState(ev)
		m.notifySiteStatus(ev, "running")
	}
	if m.spend == nil || cl.adm {
		apply()
		return
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	op := "event-" + hex.EncodeToString(b)
	l := m.spend
	m.spawn(func() {
		ans := l.spend(op, uid, tradeGoods{Currants: int64(cost)}, "event_atm")
		m.h.mu.Lock()
		defer m.h.mu.Unlock()
		if ans.Status != "settled" {
			if c := m.h.ClientLocked(uid); c != nil {
				m.refuse(c, "currants", "You don't have enough currants to do that.")
			}
			return
		}
		apply()
	})
}

func (m *hostEvents) handleKick(cl *Client, raw json.RawMessage) {
	var msg struct {
		ID     int64 `json:"id"`
		Player int64 `json:"player"`
	}
	if json.Unmarshal(raw, &msg) != nil || msg.Player <= 0 {
		return
	}
	ev := m.byID[msg.ID]
	if ev == nil || !eventIsActive(ev.Phase) {
		return
	}
	if cl.ID() != ev.HostID && cl.ID() != ev.CohostID && !cl.adm {
		return
	}
	if msg.Player == ev.HostID {
		return
	}
	ev.Kicked[msg.Player] = true
	delete(ev.Coming, msg.Player)
	delete(ev.Admitted, msg.Player)
	if ev.CohostID == msg.Player {
		ev.CohostID = 0
	}
	if target := m.h.ClientLocked(msg.Player); target != nil && !target.closed {
		m.h.SendLocked(target, map[string]any{"t": "event_over", "id": ev.ID, "why": "kicked", "title": ev.Title})
		if target.Street() == ev.Street {
			m.h.leaveLocked(target)
		}
	}
	m.save()
	m.broadcastState(ev)
}

func (m *hostEvents) handleCohost(cl *Client, raw json.RawMessage) {
	var msg struct {
		ID     int64 `json:"id"`
		Player int64 `json:"player"`
	}
	if json.Unmarshal(raw, &msg) != nil {
		return
	}
	ev := m.byID[msg.ID]
	if ev == nil || !eventIsActive(ev.Phase) || (cl.ID() != ev.HostID && !cl.adm) {
		return
	}
	if msg.Player == ev.HostID || ev.Kicked[msg.Player] {
		return
	}
	ev.CohostID = msg.Player
	m.save()
	m.broadcastState(ev)
}

func (m *hostEvents) handleEnd(cl *Client, raw json.RawMessage) {
	var msg struct {
		ID int64 `json:"id"`
	}
	if json.Unmarshal(raw, &msg) != nil {
		return
	}
	ev := m.byID[msg.ID]
	if ev == nil || !eventIsActive(ev.Phase) || (cl.ID() != ev.HostID && !cl.adm) {
		return
	}
	m.finish(ev, "host_ended", false)
}

func (m *hostEvents) handleRadio(cl *Client, raw json.RawMessage) {
	var msg struct {
		ID   int64  `json:"id"`
		On   bool   `json:"on"`
		Pick string `json:"pick"`
	}
	if json.Unmarshal(raw, &msg) != nil {
		return
	}
	ev := m.byID[msg.ID]
	if ev == nil || !eventIsActive(ev.Phase) || cl.Street() != ev.Street {
		return
	}
	keeper := cl.ID() == ev.HostID || (ev.CohostID > 0 && cl.ID() == ev.CohostID) || cl.adm
	if ev.Radio.Locked && !keeper {
		m.h.SendLocked(cl, map[string]any{"t": "event_radio_refused", "why": "locked", "text": "The host locked the radio."})
		return
	}
	now := m.h.Now()
	if !keeper && now.Sub(m.tuned[cl.ID()]) < eventRadioEvery {
		m.h.SendLocked(cl, map[string]any{"t": "event_radio_refused", "why": "slow", "text": "Wait a moment before changing the station."})
		return
	}
	m.tuned[cl.ID()] = now
	ev.Radio.On = msg.On
	if msg.Pick != "" {
		ev.Radio.Pick = msg.Pick
	}
	ev.Radio.By = cl.Name()
	ev.Radio.At = now.UnixMilli()
	m.save()
	frame := map[string]any{
		"t":  "event_radio",
		"id": ev.ID,
		"radio": map[string]any{
			"on":        ev.Radio.On,
			"pick":      ev.Radio.Pick,
			"by":        ev.Radio.By,
			"at":        ev.Radio.At,
			"now":       now.UnixMilli(),
			"locked":    ev.Radio.Locked,
			"locked_by": ev.Radio.LockedBy,
		},
	}
	for _, c := range m.h.clients {
		if c != nil && !c.closed && c.Street() == ev.Street {
			m.h.SendLocked(c, frame)
		}
	}
}

func (m *hostEvents) handleRadioLock(cl *Client, raw json.RawMessage) {
	var msg struct {
		ID     int64 `json:"id"`
		Locked bool  `json:"locked"`
	}
	if json.Unmarshal(raw, &msg) != nil {
		return
	}
	ev := m.byID[msg.ID]
	if ev == nil || !eventIsActive(ev.Phase) {
		return
	}
	if cl.ID() != ev.HostID && cl.ID() != ev.CohostID && !cl.adm {
		m.h.SendLocked(cl, map[string]any{"t": "event_radio_refused", "why": "lock", "text": "Only the host or co-host can lock the radio."})
		return
	}
	ev.Radio.Locked = msg.Locked
	if msg.Locked {
		ev.Radio.LockedBy = cl.Name()
	} else {
		ev.Radio.LockedBy = ""
	}
	m.save()
	m.broadcastState(ev)
}

// —— Service handlers (site -> server) ——

func hostEventsOf(h *Hub) *hostEvents {
	m, _ := h.ProvidedLocked("events.self").(*hostEvents)
	return m
}

func eventOpenService(h *Hub, body []byte) (int, any) {
	var in struct {
		ID          int64           `json:"id"`
		Code        string          `json:"code"`
		Street      string          `json:"street"`
		HostID      int64           `json:"hostId"`
		HostName    string          `json:"hostName"`
		HonoreeName string          `json:"honoreeName"`
		Kind        string          `json:"kind"`
		Title       string          `json:"title"`
		Message     string          `json:"message"`
		Style       string          `json:"style"`
		Venue       string          `json:"venue"`
		Capacity    int             `json:"capacity"`
		MinGuests   int             `json:"minGuests"`
		LengthSec   int             `json:"lengthSeconds"`
		FillSec     int             `json:"fillSeconds"`
		Invite      string          `json:"invite"`
		Cost        int             `json:"cost"`
		SpendOp     string          `json:"spendOp"`
		Decor       json.RawMessage `json:"decor"`
	}
	if json.Unmarshal(body, &in) != nil || in.ID <= 0 || !strings.HasPrefix(in.Street, eventStreetPrefix) {
		return http.StatusBadRequest, map[string]any{"error": "bad_event"}
	}
	h.mu.Lock()
	m := hostEventsOf(h)
	ev := &hostEvent{
		ID:          in.ID,
		Code:        strings.ToUpper(in.Code),
		Street:      in.Street,
		HostID:      in.HostID,
		HostName:    in.HostName,
		HonoreeName: in.HonoreeName,
		Kind:        in.Kind,
		Title:       in.Title,
		Message:     in.Message,
		Style:       in.Style,
		Venue:       in.Venue,
		Capacity:    max(2, in.Capacity),
		MinGuests:   max(1, in.MinGuests),
		LengthSec:   max(60, in.LengthSec),
		FillSec:     max(60, in.FillSec),
		Invite:      in.Invite,
		Phase:       "prep",
		Cost:        in.Cost,
		SpendOp:     in.SpendOp,
		Decor:       in.Decor,
		DecorRev:    1,
		PrepUntil:   h.Now().Add(eventPrepHold),
		Coming:      map[int64]bool{},
		Kicked:      map[int64]bool{},
		Admitted:    map[int64]bool{},
	}
	m.index(ev)
	m.schedule(ev)
	m.save()
	m.broadcastState(ev)
	out := map[string]any{"status": "ok", "event": m.view(ev)}
	h.mu.Unlock()
	return http.StatusOK, out
}

// decorKeepsSize is `next` in the hall the event was opened with (I1335): the wide Party Hall is chosen when the event
// is planned, and a later change of its pieces never moves the walls under the people in it.
func decorKeepsSize(next, held json.RawMessage) json.RawMessage {
	var was struct {
		Size string `json:"size"`
	}
	_ = json.Unmarshal(held, &was)
	var d map[string]json.RawMessage
	if json.Unmarshal(next, &d) != nil || d == nil {
		return next
	}
	delete(d, "size")
	if was.Size == "wide" {
		d["size"] = json.RawMessage(`"wide"`)
	}
	out, err := json.Marshal(d)
	if err != nil {
		return next
	}
	return out
}

func eventDecorService(h *Hub, body []byte) (int, any) {
	var in struct {
		ID      int64           `json:"id"`
		Title   string          `json:"title"`
		Message string          `json:"message"`
		Decor   json.RawMessage `json:"decor"`
	}
	if json.Unmarshal(body, &in) != nil || in.ID <= 0 {
		return http.StatusBadRequest, map[string]any{"error": "bad_event"}
	}
	h.mu.Lock()
	m := hostEventsOf(h)
	ev := m.byID[in.ID]
	if ev != nil && ev.Phase == "prep" {
		if in.Title != "" {
			ev.Title = in.Title
		}
		ev.Message = in.Message
		if len(in.Decor) > 0 {
			ev.Decor = decorKeepsSize(in.Decor, ev.Decor)
		}
		ev.DecorRev++
		m.save()
		m.broadcastState(ev)
	}
	h.mu.Unlock()
	return http.StatusOK, map[string]any{"status": "ok"}
}

func eventInviteSendService(h *Hub, body []byte) (int, any) {
	var in struct {
		ID     int64  `json:"id"`
		Invite string `json:"invite"`
		Status string `json:"status"`
	}
	if json.Unmarshal(body, &in) != nil || in.ID <= 0 {
		return http.StatusBadRequest, map[string]any{"error": "bad_event"}
	}
	var queuedUntil int64
	h.mu.Lock()
	m := hostEventsOf(h)
	ev := m.byID[in.ID]
	if ev != nil && ev.Phase == "prep" {
		if in.Invite != "" {
			ev.Invite = in.Invite
		}
		ev.Phase = "gathering"
		if in.Status == "queued" {
			ev.Phase = "queued"
		}
		ev.FillUntil = h.Now().Add(time.Duration(max(60, ev.FillSec)) * time.Second)
		m.schedule(ev)
		m.save()
		if ev.Phase == "gathering" && ev.Invite == "everyone" {
			queuedUntil = m.postGlobalCard(ev)
		}
		m.broadcastState(ev)
	}
	h.mu.Unlock()
	return http.StatusOK, map[string]any{"status": "ok", "globalQueuedUntil": queuedUntil}
}

func eventCancelService(h *Hub, body []byte) (int, any) {
	var in struct {
		ID int64 `json:"id"`
	}
	if json.Unmarshal(body, &in) != nil || in.ID <= 0 {
		return http.StatusBadRequest, map[string]any{"error": "bad_event"}
	}
	h.mu.Lock()
	m := hostEventsOf(h)
	if ev := m.byID[in.ID]; ev != nil && eventIsActive(ev.Phase) {
		m.finish(ev, "cancelled", true)
	}
	h.mu.Unlock()
	return http.StatusOK, map[string]any{"status": "cancelled"}
}

func eventCloseService(h *Hub, body []byte) (int, any) {
	var in struct {
		ID int64 `json:"id"`
	}
	if json.Unmarshal(body, &in) != nil || in.ID <= 0 {
		return http.StatusBadRequest, map[string]any{"error": "bad_event"}
	}
	h.mu.Lock()
	m := hostEventsOf(h)
	if ev := m.byID[in.ID]; ev != nil && eventIsActive(ev.Phase) {
		m.finish(ev, "closed", false)
	}
	h.mu.Unlock()
	return http.StatusOK, map[string]any{"status": "closed"}
}

func eventHideService(h *Hub, body []byte) (int, any) {
	var in struct {
		ID int64 `json:"id"`
	}
	if json.Unmarshal(body, &in) != nil || in.ID <= 0 {
		return http.StatusBadRequest, map[string]any{"error": "bad_event"}
	}
	h.mu.Lock()
	m := hostEventsOf(h)
	if ev := m.byID[in.ID]; ev != nil {
		ev.Hidden = true
		m.save()
		m.broadcastState(ev)
	}
	h.mu.Unlock()
	return http.StatusOK, map[string]any{"status": "hidden"}
}

func eventLinkService(h *Hub, body []byte) (int, any) {
	var in struct {
		ID   int64  `json:"id"`
		Code string `json:"code"`
	}
	if json.Unmarshal(body, &in) != nil || in.ID <= 0 || in.Code == "" {
		return http.StatusBadRequest, map[string]any{"error": "bad_event"}
	}
	h.mu.Lock()
	m := hostEventsOf(h)
	if ev := m.byID[in.ID]; ev != nil {
		delete(m.byCode, strings.ToUpper(ev.Code))
		ev.Code = strings.ToUpper(in.Code)
		m.byCode[ev.Code] = ev
		m.save()
		m.broadcastState(ev)
	}
	h.mu.Unlock()
	return http.StatusOK, map[string]any{"status": "ok"}
}

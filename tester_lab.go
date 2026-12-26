package main

// The Testers' Lab (ours): a permanent shared multiplayer room (LAB_TESTERS) gated to testers
// (Claims.LabTier 1..5, legacy Claims.Lab -> tier 1) and site administrators (Claims.Adm -> tier 5).
//
// Client to server:
//
//	{"t":"lab_sync"}                                           ask for the room's state
//	{"t":"lab_keepsake","c":"artifact_roll_of_blueprints"}     claim a tier-gated lab keepsake (once per player)
//	{"t":"lab_button"}                                         press the big red button (shared counter + gag)
//	{"t":"lab_server_reboot"}                                  trigger the fake server reboot gag for the room
//	{"t":"lab_radio","on":true,"pick":"region:56"}             switch the shared lab radio (on/off + Vine Radio pick)
//	{"t":"lab_radio_lock","locked":true}                       Tier 5 tester or administrator: lock/unlock the radio
//
// Server to client:
//
//	{"t":"lab_state","taken":["…"],"radio":Radio,"buttonCount":N,"tier":N,"may_lock":bool}
//	{"t":"lab_keepsake_ok","c":"…","taken":["…"]}
//	{"t":"lab_keepsake_refused","c":"…","why":"taken|tier|invalid|room|forbidden","needTier":N}
//	{"t":"lab_button","by":"…","gag":N,"count":N}
//	{"t":"lab_server_reboot","by":"…"}
//	{"t":"lab_radio","radio":Radio}
//	{"t":"lab_radio_refused","why":"locked|lock|slow|pick|invalid|room|forbidden","text":"…","wait_ms":4000}
//
// Radio is {"on","pick","by","at","now","locked","locked_by"}: at is when the pick started on this
// server's clock (ms; 0 never), now this server's clock as the message goes.

import (
	"encoding/json"
	"flag"
	"log"
	"sort"
	"time"
)

const (
	testerLabStreet = "LAB_TESTERS"
	// labHomeClass is data/streets.json's word for a home only the Lab leads to (the game's js/model-home.js
	// LAB_HOMES, the arcade cottages): streetgate.go lets in whoever may enter the Lab, of any tier, and nobody else.
	labHomeClass = "lab_home"

	labButtonEvery = 2 * time.Second
	labRebootEvery = 3 * time.Second
	labRadioEvery  = 4 * time.Second

	labTextNoLock = "Only Tier 5 testers or administrators can lock the radio."
)

var (
	testerLabFileFlag    = flag.String("tester-lab-file", "", "file that keeps the Testers' Lab state (default: realtime-tester-lab.json beside -secret-file; off: memory only)")
	testerLabFileForTest string

	// labKeepsakes maps each keepsake class to the minimum labTier required to claim it:
	// Tier 1 (26+ pts), Tier 2 (100+ pts), Tier 3 (250+ pts), Tier 4 (500+ pts).
	labKeepsakes = map[string]int{
		"artifact_roll_of_blueprints": 1,
		"artifact_goggles":            2,
		"gameserver":                  3,
		"depression_button":           4,
	}

	// labWeirdDoorStreets are refused streets in data/streets.json that Tier 4+ testers (and admins)
	// may visit via the Weird Door: Institute of Ocular Testing (GNV1T7PCUM53T25), Hall of Rejected
	// Concepts (GA9L33D5CNE3I0J), Piano Party (GA96OS42D6F3M9P), and unnnn (GIFPV9EMLT72DP4).
	labWeirdDoorStreets = map[string]bool{
		"GNV1T7PCUM53T25": true,
		"GA9L33D5CNE3I0J": true,
		"GA96OS42D6F3M9P": true,
		"GIFPV9EMLT72DP4": true,
	}
)

// labRadio is the Testers' Lab shared radio: what plays (Pick, kept when stopped), since when, and its lock.
type labRadio struct {
	On       bool      `json:"on"`
	Pick     string    `json:"pick"`
	By       string    `json:"by"`
	At       time.Time `json:"at"`
	Locked   bool      `json:"locked"`
	LockedBy string    `json:"locked_by"`
}

// testerLabState is persisted to realtime-tester-lab.json.
type testerLabState struct {
	Taken       map[int64]map[string]bool `json:"taken"`
	Radio       labRadio                  `json:"radio"`
	ButtonCount int                       `json:"buttonCount"`
}

type testerLab struct {
	h        *Hub
	path     string
	state    testerLabState
	buttonAt time.Time
	rebootAt time.Time
	radioAt  map[int64]time.Time
}

func init() { modules = append(modules, newTesterLab) }

func newTesterLab(h *Hub) Module {
	m := &testerLab{
		h:       h,
		radioAt: map[int64]time.Time{},
	}
	m.path = statePath(testerLabFileForTest, testerLabFileFlag, "realtime-tester-lab.json")
	if m.path != "" {
		if _, err := readStateFile("tester-lab", m.path, &m.state); err != nil {
			log.Printf("tester-lab %s: %v (kept in memory only)", m.path, err)
			m.path = ""
		}
	}
	m.fill()
	return m
}

func (m *testerLab) fill() {
	if m.state.Taken == nil {
		m.state.Taken = map[int64]map[string]bool{}
	}
}

func (m *testerLab) Register(r *Registry) {
	r.Provide("tester_lab.self", m)
	r.GateJoin(m.gate)
	r.OnJoin(m.joined)
	r.Handle("lab_sync", m.sync)
	r.Handle("lab_keepsake", m.keepsake)
	r.Handle("lab_button", m.button)
	r.Handle("lab_server_reboot", m.reboot)
	r.Handle("lab_radio", m.radio)
	r.Handle("lab_radio_lock", m.radioLock)
}

// testerLabMay is whether cl may enter the Lab, and so its arcade cottages.
func testerLabMay(cl *Client) bool {
	return cl.labTier >= 1 || cl.lab || cl.adm
}

func (m *testerLab) allowed(cl *Client) bool {
	return testerLabMay(cl)
}

func (m *testerLab) mayLock(cl *Client) bool {
	return cl.labTier >= 5 || cl.adm
}

// gate enforces that only testers with Claims.Lab or administrators (Claims.Adm) may enter LAB_TESTERS and the
// arcade cottages, an administrator's teleport of somebody else included (streetgate.go lets that one through).
func (m *testerLab) gate(cl *Client, street string) (bool, string, string) {
	if street != testerLabStreet && streetRefused[gStreet(street)] != labHomeClass {
		return true, "", ""
	}
	if m.allowed(cl) {
		return true, "", ""
	}
	return false, streetGateCode, streetGateText
}

func (m *testerLab) joined(cl *Client) {
	if cl.Street() == testerLabStreet {
		m.sendState(cl)
	}
}

func (m *testerLab) sync(cl *Client, _ json.RawMessage) {
	if !m.allowed(cl) {
		return
	}
	m.sendState(cl)
}

func (m *testerLab) takenOf(id int64) []string {
	out := []string{}
	for c := range m.state.Taken[id] {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

func (m *testerLab) radioView() map[string]any {
	r := m.state.Radio
	at := int64(0)
	if !r.At.IsZero() {
		at = r.At.UnixMilli()
	}
	return map[string]any{
		"on":        r.On,
		"pick":      r.Pick,
		"by":        r.By,
		"at":        at,
		"now":       m.h.Now().UnixMilli(),
		"locked":    r.Locked,
		"locked_by": r.LockedBy,
	}
}

func (m *testerLab) sendState(cl *Client) {
	m.h.SendLocked(cl, map[string]any{
		"t":           "lab_state",
		"taken":       m.takenOf(cl.ID()),
		"radio":       m.radioView(),
		"buttonCount": m.state.ButtonCount,
		"tier":        cl.labTier,
		"may_lock":    m.mayLock(cl),
	})
}

func (m *testerLab) refuseKeepsake(cl *Client, c, why string, needTier int) {
	msg := map[string]any{"t": "lab_keepsake_refused", "c": c, "why": why}
	if needTier > 0 {
		msg["needTier"] = needTier
	}
	m.h.SendLocked(cl, msg)
}

func (m *testerLab) keepsake(cl *Client, frame json.RawMessage) {
	var msg struct {
		C string `json:"c"`
	}
	err := json.Unmarshal(frame, &msg)
	c := msg.C
	if !m.allowed(cl) {
		m.refuseKeepsake(cl, c, "forbidden", 0)
		return
	}
	if cl.Street() != testerLabStreet {
		m.refuseKeepsake(cl, c, "room", 0)
		return
	}
	needTier, ok := labKeepsakes[c]
	if err != nil || !ok {
		m.refuseKeepsake(cl, c, "invalid", 0)
		return
	}
	if cl.labTier < needTier {
		m.refuseKeepsake(cl, c, "tier", needTier)
		return
	}
	id := cl.ID()
	if m.state.Taken[id][c] {
		m.refuseKeepsake(cl, c, "taken", 0)
		return
	}
	if m.state.Taken[id] == nil {
		m.state.Taken[id] = map[string]bool{}
	}
	m.state.Taken[id][c] = true
	m.save()
	m.h.SendLocked(cl, map[string]any{"t": "lab_keepsake_ok", "c": c, "taken": m.takenOf(id)})
}

func (m *testerLab) button(cl *Client, _ json.RawMessage) {
	if !m.allowed(cl) || cl.Street() != testerLabStreet {
		return
	}
	now := m.h.Now()
	if !m.buttonAt.IsZero() && now.Sub(m.buttonAt) < labButtonEvery {
		return
	}
	m.buttonAt = now
	m.state.ButtonCount++
	idx := m.state.ButtonCount - 1
	m.save()
	m.h.BroadcastStreetLocked(testerLabStreet, map[string]any{
		"t":     "lab_button",
		"by":    cl.Name(),
		"gag":   idx,
		"count": m.state.ButtonCount,
	}, 0)
}

func (m *testerLab) reboot(cl *Client, _ json.RawMessage) {
	if !m.allowed(cl) || cl.Street() != testerLabStreet {
		return
	}
	now := m.h.Now()
	if !m.rebootAt.IsZero() && now.Sub(m.rebootAt) < labRebootEvery {
		return
	}
	m.rebootAt = now
	m.h.BroadcastStreetLocked(testerLabStreet, map[string]any{
		"t":  "lab_server_reboot",
		"by": cl.Name(),
	}, 0)
}

func (m *testerLab) refuseRadio(cl *Client, why, text string, wait time.Duration) {
	msg := map[string]any{"t": "lab_radio_refused", "why": why, "text": text}
	if wait > 0 {
		msg["wait_ms"] = wait.Milliseconds()
	}
	m.h.SendLocked(cl, msg)
}

func (m *testerLab) radio(cl *Client, frame json.RawMessage) {
	var msg struct {
		On   *bool  `json:"on"`
		Pick string `json:"pick"`
	}
	err := json.Unmarshal(frame, &msg)
	if !m.allowed(cl) {
		m.refuseRadio(cl, "forbidden", "", 0)
		return
	}
	if cl.Street() != testerLabStreet {
		m.refuseRadio(cl, "room", "", 0)
		return
	}
	if err != nil || msg.On == nil {
		m.refuseRadio(cl, "invalid", "", 0)
		return
	}
	r := &m.state.Radio
	keeper := m.mayLock(cl)
	if r.Locked && !keeper {
		m.refuseRadio(cl, "locked", r.LockedBy+" locked the radio.", 0)
		return
	}
	pick := r.Pick
	if *msg.On && msg.Pick != "" {
		if !validRadioPick(msg.Pick) {
			m.refuseRadio(cl, "pick", "", 0)
			return
		}
		pick = msg.Pick
	}
	if *msg.On && pick == "" {
		m.refuseRadio(cl, "pick", "", 0)
		return
	}
	if r.On == *msg.On && (!*msg.On || pick == r.Pick) {
		m.h.SendLocked(cl, map[string]any{"t": "lab_radio", "radio": m.radioView()})
		return
	}
	now := m.h.Now()
	if last, ok := m.radioAt[cl.ID()]; ok && !keeper && now.Sub(last) < labRadioEvery {
		m.refuseRadio(cl, "slow", bdayTextSlow, labRadioEvery-now.Sub(last))
		return
	}
	m.radioAt[cl.ID()] = now
	r.On = *msg.On
	if r.On {
		r.At = now
	}
	r.Pick = pick
	r.By = cl.Name()
	m.save()
	m.h.BroadcastStreetLocked(testerLabStreet, map[string]any{"t": "lab_radio", "radio": m.radioView()}, 0)
}

func (m *testerLab) radioLock(cl *Client, frame json.RawMessage) {
	var msg struct {
		Locked *bool `json:"locked"`
	}
	err := json.Unmarshal(frame, &msg)
	if !m.allowed(cl) {
		m.refuseRadio(cl, "forbidden", "", 0)
		return
	}
	if cl.Street() != testerLabStreet {
		m.refuseRadio(cl, "room", "", 0)
		return
	}
	if err != nil || msg.Locked == nil {
		m.refuseRadio(cl, "invalid", "", 0)
		return
	}
	if !m.mayLock(cl) {
		m.refuseRadio(cl, "lock", labTextNoLock, 0)
		return
	}
	r := &m.state.Radio
	r.Locked = *msg.Locked
	r.LockedBy = ""
	if r.Locked {
		r.LockedBy = cl.Name()
	}
	m.save()
	m.h.BroadcastStreetLocked(testerLabStreet, map[string]any{"t": "lab_radio", "radio": m.radioView()}, 0)
}

func (m *testerLab) save() {
	if m.path == "" {
		return
	}
	b, _ := json.Marshal(m.state)
	if err := writeStateSoon(m.path, b); err != nil {
		log.Printf("tester-lab %s: %v", m.path, err)
	}
}

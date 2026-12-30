package main

// The Hall Radio (I948, ours, Austin 2026-12-29): one House Radio in every Hall Room (HALLCLUB_<job>), free,
// which everyone in the room hears together. It is the birthday party's shared radio (birthday.go: the same
// picks, validRadioPick; the same wait between one player's changes, bdayRadioEvery; the same view of it),
// kept for the hall instead of for a party:
//
//   - Anyone who may be in the room (roomGate: a member, or anyone during an open house) and is standing in it
//     starts it, stops it and picks its music.
//   - The group's administrator and officers lock and unlock it, and change it while it is locked, with no
//     wait of their own (as the birthday player does). Who they are is the site's signed word (channels.go
//     chanClaims.O). A site from before it says nothing, and nobody can lock the radio.
//   - The hall keeps its last choice, on or off, across a restart (group_hall_social_persist.go, the halls'
//     state file). A hall another group takes over starts with a fresh one.
//
// Nothing here is an item: there is no row in any pack or in the hall's storage, so it cannot be taken home,
// sold or copied. Where it stands, and whether it is put away, is the room's layout (the site's HallSocial.php).
//
// Client to server:
//
//	{"t":"hall_radio","on":true,"pick":"region:56"}    pick left out: the last one
//	{"t":"hall_radio_lock","locked":true}              the group's administrator or an officer
//
// Server to client:
//
//	{"t":"hall_radio","job":"692","radio":{"on":true,"pick":"region:56","by":"Ada","at":ms,"now":ms,"locked":false,"locked_by":""}}   everyone in the room, and whoever comes in
//	{"t":"hall_radio_refused","job":"692","why":"room|locked|slow|pick|lock","text":"…","wait_ms":4000}

import (
	"encoding/json"
	"strings"
	"time"
)

const (
	hallRadioTextRoom = "You need to be in the hall's room to do that."
	hallRadioTextLock = "Only the group's administrator or an officer can lock the radio." // ours
	hallRadioTextPick = "The radio can't play that."                                       // ours
)

// hallRadio is a hall's radio as the state file keeps it. Group: whose hall it was set in.
type hallRadio struct {
	Group int64 `json:"group"`
	bdayRadio
}

// radioOf is the hall's radio now: a stopped one with no choice until somebody makes one, or when the
// hall has another group than it was set by.
func (m *hallSocial) radioOf(job string, group int64) *hallRadio {
	r := m.radios[job]
	if r == nil || r.Group != group {
		return &hallRadio{Group: group}
	}
	return r
}

// radioHere is the hall whose room cl stands in and may be in, and its group ("" for none).
func (m *hallSocial) radioHere(cl *Client) (string, int64) {
	job, ok := strings.CutPrefix(cl.Street(), hallClubPrefix)
	if !ok || !hallFeatures {
		return "", 0
	}
	if ok, _, _ := m.roomGate(cl, cl.Street()); !ok {
		return "", 0
	}
	return job, m.proj().st.Jobs[job].Hall.Group.ID
}

func (m *hallSocial) radioFrame(job string, r *hallRadio) map[string]any {
	return map[string]any{"t": "hall_radio", "job": job, "radio": r.view(m.h.Now())}
}

// radioJoined: whoever comes into the room hears what it plays, from where it is.
func (m *hallSocial) radioJoined(cl *Client) {
	if job, group := m.radioHere(cl); job != "" {
		m.h.SendLocked(cl, m.radioFrame(job, m.radioOf(job, group)))
	}
}

func (m *hallSocial) refuseRadio(cl *Client, job, why, text string, wait time.Duration) {
	msg := map[string]any{"t": "hall_radio_refused", "job": job, "why": why, "text": text}
	if wait > 0 {
		msg["wait_ms"] = wait.Milliseconds()
	}
	m.h.SendLocked(cl, msg)
}

// hallLead: the site's signed list has id as group's administrator or an officer.
func (m *hallSocial) hallLead(id, group int64) bool {
	fn, _ := m.h.ProvidedLocked("channels.leadsGroup").(func(int64, int64) bool)
	return fn != nil && fn(id, group)
}

// keepRadio stores the hall's radio and tells the room.
func (m *hallSocial) keepRadio(job string, r *hallRadio) {
	m.radios[job] = r
	m.save()
	m.sendStreets(m.radioFrame(job, r), hallRoomStreet(job))
}

// radio: somebody in the room plays a pick (or the last one) or stops it, for everyone there.
func (m *hallSocial) radio(cl *Client, frame json.RawMessage) {
	var msg struct {
		On   *bool  `json:"on"`
		Pick string `json:"pick"`
	}
	if json.Unmarshal(frame, &msg) != nil || msg.On == nil {
		m.h.ErrorLocked(cl, "bad_hall_radio", "Say on or off")
		return
	}
	job, group := m.radioHere(cl)
	if job == "" {
		m.refuseRadio(cl, "", "room", hallRadioTextRoom, 0)
		return
	}
	r := *m.radioOf(job, group)
	lead := m.hallLead(cl.ID(), group)
	if r.Locked && !lead {
		m.refuseRadio(cl, job, "locked", r.LockedBy+" locked the radio.", 0)
		return
	}
	pick := r.Pick
	if *msg.On && msg.Pick != "" {
		pick = msg.Pick
	}
	if *msg.On && !validRadioPick(pick) {
		m.refuseRadio(cl, job, "pick", hallRadioTextPick, 0)
		return
	}
	if r.On == *msg.On && (!*msg.On || pick == r.Pick) {
		// Already so: nothing changes, nobody waits.
		m.h.SendLocked(cl, m.radioFrame(job, &r))
		return
	}
	now := m.h.Now()
	if last, ok := m.tuned[cl.ID()]; ok && !lead && now.Sub(last) < bdayRadioEvery {
		m.refuseRadio(cl, job, "slow", bdayTextSlow, bdayRadioEvery-now.Sub(last))
		return
	}
	// Only waits still running are kept (leaving and coming back does not end one).
	for id, at := range m.tuned {
		if now.Sub(at) >= bdayRadioEvery {
			delete(m.tuned, id)
		}
	}
	m.tuned[cl.ID()] = now
	r.On, r.Pick, r.By = *msg.On, pick, cl.Name()
	if r.On {
		// A new pick, or the radio on again: it starts from the top for everyone in the room.
		r.At = now
	}
	m.keepRadio(job, &r)
}

// radioLock: the group's administrator or an officer locks (or unlocks) the radio.
func (m *hallSocial) radioLock(cl *Client, frame json.RawMessage) {
	var msg struct {
		Locked *bool `json:"locked"`
	}
	if json.Unmarshal(frame, &msg) != nil || msg.Locked == nil {
		m.h.ErrorLocked(cl, "bad_hall_radio", "Say locked or not")
		return
	}
	job, group := m.radioHere(cl)
	if job == "" {
		m.refuseRadio(cl, "", "room", hallRadioTextRoom, 0)
		return
	}
	if !m.hallLead(cl.ID(), group) {
		m.refuseRadio(cl, job, "lock", hallRadioTextLock, 0)
		return
	}
	r := *m.radioOf(job, group)
	if r.Locked == *msg.Locked {
		m.h.SendLocked(cl, m.radioFrame(job, &r))
		return
	}
	r.Locked, r.LockedBy = *msg.Locked, ""
	if r.Locked {
		r.LockedBy = cl.Name()
	}
	m.keepRadio(job, &r)
}

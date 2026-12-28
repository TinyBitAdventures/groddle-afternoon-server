package main

// I461: a group's administrator made it public or private, as the site tells it (Groups::edit), and the
// realtime server's own copy of a group: the name and privacy its hall's rows keep (group_halls.go
// hallGroup) and its hall's open house (group_hall_social.go). Glitch set a group's mode only when it was
// made (groups/group.js 33), so the change, its line in the chat and this call are ours.
//
//	site -> server (signed, teleport.go serviceHandlers):
//	  POST ?call=group_mode {"group":12,"name":"Zebra Club","private":true,"by":"Ada"}
//	        200 {"status":"ok"} | 400 {"status":"bad"}. "quiet":true: told again after a call that got no
//	        answer, so the copies are set and nothing is said twice. "request":true (with private false):
//	        found by everyone, joined by asking (I804, group_request.go)
//
//	server -> the group's members:
//	  {"t":"channel_note","channel":"group:12","text":"Ada made the group private.","at":…}
//	  {"t":"group_mode","group":12,"private":true}   (and "request":true) chat open or not: the game's groups list takes it
//
//	server -> everyone: project_state for the group's hall (its "hall":{"group":{"name":…}} reads "A Private
//	  Group" or the name), and hall_open again when its open house shows the group's name
//
// A new name (group_rename.go) takes the same way to the hall, so a renamed group's hall reads its new name
// to everyone, not only to members.

import (
	"encoding/json"
	"net/http"
	"sort"
)

func init() { serviceHandlers["group_mode"] = groupModeService }

// groupModeText is the line the group's chat shows (ours).
func groupModeText(by string, private, request bool) string {
	if request && !private {
		return by + " made the group by request. New members ask to join."
	}
	if private {
		return by + " made the group private. New members need an invitation."
	}
	return by + " made the group public. Anyone can join it now."
}

func groupModeService(h *Hub, body []byte) (int, any) {
	var c struct {
		Group   int64  `json:"group"`
		Name    string `json:"name"`
		Private *bool  `json:"private"`
		Request bool   `json:"request"`
		By      string `json:"by"`
		Quiet   bool   `json:"quiet"`
	}
	bad := map[string]string{"status": "bad"}
	if json.Unmarshal(body, &c) != nil || c.Group <= 0 || c.Private == nil {
		return http.StatusBadRequest, bad
	}
	name := renameName(c.Name)
	if name == "" {
		return http.StatusBadRequest, bad
	}
	by := renameName(c.By)
	if by == "" {
		by = unnamedPlayer
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	m, _ := h.provided["channels.self"].(*channels)
	if m == nil {
		return http.StatusServiceUnavailable, bad
	}
	// The copies first: nobody reads the line while the sign still says the name.
	h.hallGroupChanged(c.Group, name, c.Private)
	if !c.Quiet {
		m.groupNote(c.Group, groupModeText(by, *c.Private, c.Request))
	}
	msg := map[string]any{"t": "group_mode", "group": c.Group, "private": *c.Private}
	if c.Request && !*c.Private {
		msg["request"] = true
	}
	m.toGroup(c.Group, msg)
	return http.StatusOK, map[string]string{"status": "ok"}
}

// toGroup sends msg to every game socket whose signed list holds the group, chat open or not.
func (m *channels) toGroup(group int64, msg map[string]any) {
	ids := make([]int64, 0, len(m.watch))
	for id, w := range m.watch {
		if w.groups[group] {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		m.send(id, msg)
	}
}

// hallGroupChanged takes a group's new name (and privacy, when private is not nil) into every hall it
// has, claimed or owned, and tells everyone online: a sign, a board or an open house never keeps the old
// one. The hub's lock is held.
func (h *Hub) hallGroupChanged(group int64, name string, private *bool) {
	p, _ := h.provided["projects.self"].(*projects)
	if p == nil {
		return
	}
	jobs := []string{}
	for job, r := range p.st.Jobs {
		if r == nil || r.Hall == nil || r.Hall.Group.ID != group {
			continue
		}
		was := r.Hall.Group
		r.Hall.Group.Name = name
		if private != nil {
			r.Hall.Group.Private = *private
		}
		if r.Hall.Group != was {
			jobs = append(jobs, job)
		}
	}
	if len(jobs) > 0 {
		p.save()
	}
	sort.Strings(jobs)
	for _, job := range jobs {
		for _, cl := range p.seasonEveryone() {
			h.SendLocked(cl, map[string]any{"t": "project_state", "job": job, "now": p.ms(), "row": p.rowJSON(job, p.st.Jobs[job], cl.ID())})
		}
	}
	s := h.hallSocialOf()
	if s == nil {
		return
	}
	for job, o := range s.open {
		r := p.st.Jobs[job]
		if o == nil || o.Group != group || r == nil || r.Hall == nil || o.Name == r.Hall.Group.shown() {
			continue
		}
		o.Name = r.Hall.Group.shown()
		s.save()
		s.everyone(s.openFrame(job, o, false))
	}
}

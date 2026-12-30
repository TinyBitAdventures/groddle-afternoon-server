package main

// A group's new name, as the site tells it (register G1300, report #698: a group's administrator
// renames it as well as editing its description, as Glitch's groups/group.js 494-499 admin_edit set
// label and desc). The site checked the name (its rules, the word filter, no other group has it) and
// stored it; the next groups list carries it. This tells the members online at once:
//
//	site -> server (signed, teleport.go serviceHandlers):
//	  POST ?call=group_rename {"group":12,"name":"Zebra Club","by":"Ada"}   200 {"status":"ok"} | 400 {"status":"bad"}
//
//	server -> the group's members:
//	  {"t":"channel_note","channel":"group:12","text":"Ada renamed the group to Zebra Club.","at":…}
//	        to everyone with its chat open, and kept in the chat's history (id 0, note) for whoever opens it later
//	  {"t":"group_renamed","group":12,"name":"Zebra Club"}
//	        to every game socket whose signed list holds the group, chat open or not: its tabs and lists take the name
//
// Ours: Glitch's admin_edit changed the name with no word to the members; the note is Austin's ruling.
// The note is the server's, like the featured street project's (channels.go notice): nobody can react
// to it or reply to it, and it is not sent to the site's long-term chat history, which keeps players' lines.
//
// A hall keeps its group's name from the day it was claimed (group_halls.go hallGroup), so one renamed
// before this call reached halls, or while this server was off, still shows the old name. Every start asks
// the site about every hall (group_halls.go checkHallsAtStart); its answer carries the group as it is now,
// and hallNameChecked puts a changed name in the way a live rename does.

import (
	"encoding/json"
	"log"
	"net/http"
	"strconv"
)

func init() { serviceHandlers["group_rename"] = groupRenameService }

type groupRenameCall struct {
	Group int64  `json:"group"`
	Name  string `json:"name"`
	By    string `json:"by"`
}

// groupRenameText is the line the group's chat shows.
func groupRenameText(by, name string) string {
	return by + " renamed the group to " + name + "."
}

func groupRenameService(h *Hub, body []byte) (int, any) {
	var c groupRenameCall
	if json.Unmarshal(body, &c) != nil || c.Group <= 0 {
		return http.StatusBadRequest, map[string]string{"status": "bad"}
	}
	name := renameName(c.Name) // a group's name fits a character name's bounds (the site's is stricter)
	if name == "" {
		return http.StatusBadRequest, map[string]string{"status": "bad"}
	}
	by := renameName(c.By)
	if by == "" {
		by = unnamedPlayer
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	m, _ := h.provided["channels.self"].(*channels)
	if m == nil {
		return http.StatusServiceUnavailable, map[string]string{"status": "bad"}
	}
	// The group's hall reads its new name too, to everyone (group_mode.go).
	h.hallGroupChanged(c.Group, name, nil)
	m.groupRenamed(c.Group, name, by)
	return http.StatusOK, map[string]string{"status": "ok"}
}

// groupRenamed posts the note in the group's chat and tells every member online the new name.
func (m *channels) groupRenamed(group int64, name, by string) {
	room := "group:" + strconv.FormatInt(group, 10)
	text := groupRenameText(by, name)
	r := m.rooms[room]
	if r == nil {
		r = &chanRoom{members: map[int64]bool{}}
		m.rooms[room] = r
	}
	at := m.h.Now().UnixMilli()
	r.history = append(r.history, chanLine{Text: text, At: at, Note: true})
	if over := len(r.history) - chanHistory; over > 0 {
		r.history = append([]chanLine{}, r.history[over:]...)
	}
	m.broadcast(room, map[string]any{"t": "channel_note", "channel": room, "text": text, "at": at}, 0)
	m.webNote(room, text, at, nil, 0)
	m.toGroup(group, map[string]any{"t": "group_renamed", "group": group, "name": name})
}

// hallNameTally counts one start's answers about the halls' groups, for one line in the log (counts only).
type hallNameTally struct {
	left, changed, unknown int
}

// hallNameChecked takes the site's word on a hall's group at a start: its name now, and whether it is
// private, into the hall as a live change goes (group_mode.go hallGroupChanged), which writes the state
// and tells everyone only when something changed. A group the site cannot name (gone, or an older site
// that does not say) changes nothing, and so does a name the live rename would not take: the hall keeps
// the name it has. A change that came in while the site was answering is newer than the answer and stands.
func (m *projects) hallNameChecked(a *hallAsk, ans hallAnswer) {
	r := m.st.Jobs[a.Job]
	switch {
	case r == nil || r.Hall == nil || r.Hall.Claim != a.ID || r.Hall.Group != a.was:
	case ans.Status != "settled" || ans.Group == nil || ans.Group.ID != a.was.ID || ans.Group.Name == "":
		if a.names != nil {
			a.names.unknown++
		}
	default:
		name := renameName(ans.Group.Name)
		if name == "" || filterWords(name) != name { // wordfilter.go: the site's rule for a new name (Groups::nameProblem)
			name = a.was.Name
		}
		private := ans.Group.Private
		m.h.hallGroupChanged(a.was.ID, name, &private)
		if a.names != nil && r.Hall.Group != a.was {
			a.names.changed++
		}
	}
	if a.names != nil {
		if a.names.left--; a.names.left == 0 {
			log.Printf("group halls: every hall's group name checked: %d changed, %d not known to the site", a.names.changed, a.names.unknown)
		}
	}
}

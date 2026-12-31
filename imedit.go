package main

// Editing a private IM line (or IM thread reply) by its sender, with revision
// history strictly limited to the two participants of that conversation.
//
// The site validates ownership, blocks, IM restriction, and stores the revision
// in groddle_im_line_revisions (groddle-afternoon-site src/ChatHistory.php
// editImLine), then sends the signed service call here:
//
//	im_edit {"from":7,"to":9,"line":12,"text":"fixed typo","parent":0,"at":1730000000000,
//	         "prev":"orginal typo","prev_at":1730000000000,"edited":1730000050000,
//	         "revisions":[{"text":"orginal typo","at":1730000000000,"replacedAt":1730000050000}]}
//	    200 {"status":"edited","line":12,"parent":0,"held":true,"text":"fixed typo","edited":1730000050000,"revisions":[…]}
//	    403 {"status":"not_yours"} | {"status":"banned"} | {"status":"blocked"} | {"status":"restricted"}
//	    429 {"status":"slow_down"}
//	    400 {"status":"bad"} | {"status":"unchanged"}
//	    404 {"status":"unknown"}
//
// Privacy: IM text is NEVER written to chatlog.go or logged via log.Printf.

import (
	"encoding/json"
	"net/http"
	"strings"
)

func init() { serviceHandlers["im_edit"] = imEditService }

type imEditCall struct {
	From      int64          `json:"from"`
	To        int64          `json:"to"`
	Line      int64          `json:"line"`
	Text      string         `json:"text"`
	Parent    int64          `json:"parent"`
	At        int64          `json:"at"`
	Prev      string         `json:"prev"`
	PrevAt    int64          `json:"prev_at"`
	Edited    int64          `json:"edited"`
	Revisions []chatRevision `json:"revisions"`
}

func imEditService(h *Hub, body []byte) (int, any) {
	var c imEditCall
	if json.Unmarshal(body, &c) != nil || c.From <= 0 || c.To <= 0 || c.From == c.To || c.Line <= 0 || c.Parent < 0 || c.At < 0 || c.PrevAt < 0 || c.Edited < 0 {
		return http.StatusBadRequest, map[string]string{"status": "bad"}
	}
	rawText := strings.TrimSpace(cleanChatLines(stripMarkup(cleanChatLines(c.Text))))
	if rawText == "" {
		return http.StatusBadRequest, map[string]string{"status": "bad"}
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	m, _ := h.provided["ims.self"].(*ims)
	if m == nil {
		return http.StatusServiceUnavailable, map[string]string{"status": "bad"}
	}
	if h.adminOf().isBannedLocked(c.From) {
		return http.StatusForbidden, map[string]string{"status": "banned"}
	}
	if blockedBetween(h, c.From, c.To) {
		return http.StatusForbidden, map[string]string{"status": "blocked"}
	}
	if h.modIMRestrictedLocked(c.From, c.To) {
		return http.StatusForbidden, map[string]string{"status": "restricted"}
	}
	if !m.allowID("im", c.From, imBurst, imEvery) {
		return http.StatusTooManyRequests, map[string]string{"status": "slow_down"}
	}

	k := pairOf(c.From, c.To)
	conv := m.convs[k]
	var line *imLine
	if conv != nil {
		for i := len(conv.Lines) - 1; i >= 0; i-- {
			if conv.Lines[i].ID == c.Line && (c.At == 0 || conv.Lines[i].At == c.At) {
				line = &conv.Lines[i]
				break
			}
		}
	}
	if line == nil && c.Prev == "" {
		return http.StatusNotFound, map[string]string{"status": "unknown"}
	}

	filtered, loose := filterWords(rawText), h.looseIM(rawText, c.From, c.To)
	editedAt := c.Edited
	if editedAt <= 0 {
		editedAt = h.Now().UnixMilli()
	}

	var parent, lineAt, prevAt int64
	var prevText string
	var revs []chatRevision
	held := line != nil

	if line != nil {
		if line.From != c.From {
			return http.StatusForbidden, map[string]string{"status": "not_yours"}
		}
		if line.Text == filtered {
			return http.StatusBadRequest, map[string]string{"status": "unchanged"}
		}
		parent = line.Parent
		lineAt = line.At
		prevText = line.Text
		prevAt = line.Edited
		if prevAt <= 0 {
			prevAt = line.At
		}
		if len(c.Revisions) > len(line.Revisions) {
			line.Revisions = append([]chatRevision(nil), c.Revisions...)
		} else {
			line.Revisions = append(line.Revisions, chatRevision{Text: prevText, At: prevAt, ReplacedAt: editedAt})
		}
		if len(line.Revisions) > 50 {
			line.Revisions = append([]chatRevision(nil), line.Revisions[len(line.Revisions)-50:]...)
		}
		line.Text, line.loose = filtered, loose
		line.Edited = editedAt
		revs = append([]chatRevision(nil), line.Revisions...)
		m.saveSoon()
	} else {
		parent = c.Parent
		lineAt = c.At
		prevText = c.Prev
		prevAt = c.PrevAt
		if prevAt <= 0 {
			prevAt = c.At
		}
		revs = append([]chatRevision(nil), c.Revisions...)
		if len(revs) == 0 && prevText != "" {
			revs = []chatRevision{{Text: prevText, At: prevAt, ReplacedAt: editedAt}}
		}
	}

	whoFor := func(other int64) map[string]any {
		if conv != nil {
			return m.who(conv, other)
		}
		name := ""
		if cl := h.ClientLocked(other); cl != nil {
			name = cl.Name()
		} else if tabs := h.WebLocked(other); len(tabs) > 0 {
			name = tabs[0].Name()
		}
		return map[string]any{"id": other, "name": name, "online": h.ClientLocked(other) != nil && !h.OffLocked(other)}
	}

	base := map[string]any{
		"t":         "im_edited",
		"line":      c.Line,
		"text":      filtered,
		"edited":    editedAt,
		"revisions": revs,
	}
	if parent > 0 {
		base["parent"] = parent
	}
	sendSide := func(cl *Client, other int64) {
		out := make(map[string]any, len(base)+1)
		for key, val := range base {
			out[key] = val
		}
		out["with"] = whoFor(other)
		h.SendLocked(cl, h.wordsFor(cl, out, loose))
	}
	if cl := h.ClientLocked(c.From); cl != nil {
		sendSide(cl, c.To)
	}
	if tcl := m.ready(c.To); tcl != nil && m.sent[c.To] == tcl {
		sendSide(tcl, c.From)
	}
	for _, side := range [][2]int64{{c.From, c.To}, {c.To, c.From}} {
		me, other := side[0], side[1]
		for _, w := range h.WebLocked(me) {
			if w.ww == nil || blockedBetween(h, me, other) {
				continue
			}
			sendSide(w, other)
		}
	}

	h.storeChatLocked(chatEntry{
		K:      "im_edit",
		A:      k[0],
		B:      k[1],
		Line:   c.Line,
		LineAt: lineAt,
		Prev:   prevText,
		PrevAt: prevAt,
		Text:   filtered,
		At:     editedAt,
	})
	return http.StatusOK, map[string]any{
		"status":    "edited",
		"line":      c.Line,
		"parent":    parent,
		"held":      held,
		"text":      filtered,
		"edited":    editedAt,
		"revisions": revs,
	}
}

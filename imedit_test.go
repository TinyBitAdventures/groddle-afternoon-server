package main

import (
	"encoding/json"
	"testing"
	"time"
)

func (r *delRig) imEdit(body map[string]any) (int, map[string]any) {
	r.t.Helper()
	b, _ := json.Marshal(body)
	code, out := imEditService(r.hub, b)
	raw, _ := json.Marshal(out)
	var m map[string]any
	json.Unmarshal(raw, &m)
	return code, m
}

func TestImEditUpdatesLineAccumulatesRevisionsAndNotifiesBothParticipants(t *testing.T) {
	r := newDelRig(t)
	ada := r.game(7, "Ada", lists{bud: []int64{9}})
	bo := r.game(9, "Bo", lists{bud: []int64{7}})
	boWeb := r.web(9, "Bo", lists{bud: []int64{7}})
	cy := r.game(11, "Cy", lists{})
	r.do(ada, map[string]any{"t": "im_sync"})
	r.do(bo, map[string]any{"t": "im_sync"})
	drain(ada)
	drain(bo)
	drain(boWeb)
	drain(cy)

	r.do(ada, map[string]any{"t": "im_send", "to": 9, "text": "secrt hello"})
	imMsg := one(t, drain(bo), "im")
	line := imMsg["line"].(map[string]any)
	lineID := int64(line["id"].(float64))
	drain(ada)
	drain(boWeb)

	// Recipient cannot edit sender's IM line.
	code, out := r.imEdit(map[string]any{"from": 9, "to": 7, "line": lineID, "text": "hijacked"})
	if code != 403 || out["status"] != "not_yours" {
		t.Fatalf("expected 403 not_yours, got %d %v", code, out)
	}

	// Unchanged text is refused.
	code, out = r.imEdit(map[string]any{"from": 7, "to": 9, "line": lineID, "text": "secrt hello"})
	if code != 400 || out["status"] != "unchanged" {
		t.Fatalf("expected 400 unchanged, got %d %v", code, out)
	}

	// First edit by Ada updates memory, notifies Ada, Bo (game + web), and never Cy.
	r.now = r.now.Add(15 * time.Second)
	code, out = r.imEdit(map[string]any{"from": 7, "to": 9, "line": lineID, "text": "secret hello"})
	if code != 200 || out["status"] != "edited" || out["held"] != true || out["text"] != "secret hello" {
		t.Fatalf("first im edit: %d %v", code, out)
	}
	revs := out["revisions"].([]any)
	if len(revs) != 1 || revs[0].(map[string]any)["text"] != "secrt hello" {
		t.Fatalf("first im edit revisions: %v", revs)
	}
	adaEd := one(t, drain(ada), "im_edited")
	if int64(adaEd["with"].(map[string]any)["id"].(float64)) != 9 || int64(adaEd["line"].(float64)) != lineID || adaEd["text"] != "secret hello" {
		t.Fatalf("Ada heard %v", adaEd)
	}
	for who, cl := range map[string]*Client{"Bo (game)": bo, "Bo (web)": boWeb} {
		m := one(t, drain(cl), "im_edited")
		if int64(m["with"].(map[string]any)["id"].(float64)) != 7 || int64(m["line"].(float64)) != lineID || m["text"] != "secret hello" {
			t.Fatalf("%s heard %v", who, m)
		}
		if len(m["revisions"].([]any)) != 1 {
			t.Fatalf("%s revisions %v", who, m["revisions"])
		}
	}
	if len(drain(cy)) != 0 {
		t.Fatalf("unrelated player Cy must never receive im_edited")
	}

	// Second edit accumulates both prior versions.
	r.now = r.now.Add(20 * time.Second)
	code, out = r.imEdit(map[string]any{"from": 7, "to": 9, "line": lineID, "text": "secret hello!"})
	if code != 200 || out["status"] != "edited" || out["text"] != "secret hello!" {
		t.Fatalf("second im edit: %d %v", code, out)
	}
	revs = out["revisions"].([]any)
	if len(revs) != 2 || revs[0].(map[string]any)["text"] != "secrt hello" || revs[1].(map[string]any)["text"] != "secret hello" {
		t.Fatalf("second im edit revisions: %v", revs)
	}
	drain(ada)
	drain(bo)
	drain(boWeb)

	// Re-syncing im_state returns the edited text, edited timestamp, and both revisions.
	r.do(bo, map[string]any{"t": "im_sync"})
	state := one(t, drain(bo), "im_state")
	convs := state["convs"].([]any)
	if len(convs) != 1 {
		t.Fatalf("expected 1 conv, got %v", convs)
	}
	lines := convs[0].(map[string]any)["lines"].([]any)
	l0 := lines[0].(map[string]any)
	if l0["text"] != "secret hello!" || int64(l0["edited"].(float64)) != r.now.UnixMilli() || len(l0["revisions"].([]any)) != 2 {
		t.Fatalf("im_state line mismatch: %v", l0)
	}

	// Chat store received im followed by both im_edit entries in order.
	if !r.cs.flush(0) {
		t.Fatal("flush")
	}
	var kinds []string
	for _, e := range r.sink.all() {
		if e.A == 7 && e.B == 9 && e.Line == lineID {
			kinds = append(kinds, e.K)
		}
	}
	if len(kinds) != 3 || kinds[0] != "im" || kinds[1] != "im_edit" || kinds[2] != "im_edit" {
		t.Fatalf("expected [im im_edit im_edit], got %v", kinds)
	}
}

func TestImEditThreadReplyAndOlderMySQLFallback(t *testing.T) {
	r := newDelRig(t)
	ada := r.game(7, "Ada", lists{bud: []int64{9}})
	bo := r.game(9, "Bo", lists{bud: []int64{7}})
	r.do(ada, map[string]any{"t": "im_sync"})
	r.do(bo, map[string]any{"t": "im_sync"})
	drain(ada)
	drain(bo)

	r.do(ada, map[string]any{"t": "im_send", "to": 9, "text": "parent line"})
	parentID := int64(one(t, drain(bo), "im")["line"].(map[string]any)["id"].(float64))
	drain(ada)

	r.do(bo, map[string]any{"t": "im_send", "to": 7, "text": "reply typo", "parent": parentID})
	replyID := int64(one(t, drain(ada), "im")["line"].(map[string]any)["id"].(float64))
	drain(bo)

	// Bo edits their own IM thread reply.
	code, out := r.imEdit(map[string]any{"from": 9, "to": 7, "line": replyID, "text": "reply fixed"})
	if code != 200 || out["status"] != "edited" || int64(out["parent"].(float64)) != parentID {
		t.Fatalf("im thread reply edit: %d %v", code, out)
	}
	adaEd := one(t, drain(ada), "im_edited")
	if int64(adaEd["parent"].(float64)) != parentID || int64(adaEd["line"].(float64)) != replyID || adaEd["text"] != "reply fixed" {
		t.Fatalf("Ada thread reply edit: %v", adaEd)
	}
	drain(bo)

	// Older IM line not in memory (verified by site with prev) still broadcasts live.
	code, out = r.imEdit(map[string]any{
		"from":      7,
		"to":        9,
		"line":      999,
		"text":      "old im fixed",
		"at":        1700000000000,
		"prev":      "old im typo",
		"prev_at":   1700000000000,
		"edited":    1700000050000,
		"revisions": []map[string]any{{"text": "old im typo", "at": 1700000000000, "replacedAt": 1700000050000}},
	})
	if code != 200 || out["status"] != "edited" || out["held"] != false {
		t.Fatalf("older im edit: %d %v", code, out)
	}
	boEd := one(t, drain(bo), "im_edited")
	if int64(boEd["line"].(float64)) != 999 || boEd["text"] != "old im fixed" {
		t.Fatalf("Bo older im edit: %v", boEd)
	}
}

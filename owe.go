package main

// Owed results (root R3, 2026-12-06): one way for any module to give a player a result that must
// reach them. A one-shot send went to whichever socket asked; a socket that had died, or was
// replaced by a reload or a second browser, took the result with it (Radiate's end bonus, a
// newbie's Greeter Twig). Projects, feats, gardens, patches, trades, crowns and mayhem each kept
// their own copy until the page acked it after saving; this is that pattern for everyone else.
//
//	h.OweLocked(player, "radiate_done", rad, msg)
//
// keeps msg for the character (not the socket) with "oid":"<kind>:<id>" added, sends it now when
// the character is online, and sends it again on every connect and every street join until the
// page answers
//
//	{"t":"owed_ack","id":"radiate_done:…"}      applied (or already had) the owed message and saved
//
// The game's realtime-client owed(kind, fn) applies each oid once (the ids applied are in the
// save) and acks after the save that holds it has landed (savedThrough). Sends go through the
// paced window (owed_pace.go): at most owedBatch unacked at a time, the rest as acks come.
//
// Kept in -owed-file (default realtime-owed.json beside -secret-file; off: memory only), so a
// restart owes the same. What no page acks within oweKeep is forgotten (an old page that never
// acks, a character never played again), and a character holds at most oweMax (oldest go first).

import (
	"encoding/json"
	"flag"
	"log"
	"regexp"
	"sort"
	"time"
)

var oweFileFlag = flag.String("owed-file", "", "file that keeps players' results not yet acknowledged by their page (default: realtime-owed.json beside -secret-file; off: memory only)")

// oweFileForTest lets a test give the book a state file; under go test the flag is ignored.
var oweFileForTest string

const (
	oweKeep = 14 * 24 * time.Hour // an owed result no page acked in this long is forgotten
	oweMax  = 200                 // owed results kept per character

	oweResendAfter = 5 * time.Second // a street join sends again what went this long ago unacked
)

// oweIDRe is an oid: the message kind, a colon, the module's id for it.
var oweIDRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}:[A-Za-z0-9_.:-]{1,96}$`)

// oweEntry is one owed message.
type oweEntry struct {
	ID  string          `json:"id"`
	At  int64           `json:"at"` // unix ms it was owed
	Msg json.RawMessage `json:"msg"`
}

// oweBook is every character's owed messages, oldest first. Hub lock held for everything.
type oweBook struct {
	h        *Hub
	path     string
	owed     map[int64][]oweEntry
	pace     *owedPacer
	saveAt   bool
	saveStop func() bool
}

// newOweBook is part of every hub (NewHub), whatever modules a build or a test registers.
func newOweBook(h *Hub) *oweBook {
	b := &oweBook{h: h, owed: map[int64][]oweEntry{}}
	b.pace = newOwedPacer(h, b.items)
	h.owe = b
	b.useFile(statePath(oweFileForTest, oweFileFlag, "realtime-owed.json"))
	return b
}

func (b *oweBook) Register(r *Registry) {
	r.Handle("owed_ack", b.ack)
	// Every connect (a replacing socket too) sends what is owed; every street join sends again what
	// went to this socket oweResendAfter ago or more and is still not acked (a page not listening yet).
	r.OnConnect(func(cl *Client) { b.pace.resume(cl) })
	r.OnJoin(func(cl *Client) { b.pace.resend(cl, oweResendAfter) })
	r.OnDisconnect(func(cl *Client) { b.pace.drop(cl) })
	r.OnShutdown(b.flushSave)
}

// OweLocked keeps msg for player until their page acks it (owe.go) and sends it now when they are
// online; the same kind and id owed again is the one result. msg["t"] is set to kind and
// msg["oid"] to the oid, which it returns.
func (h *Hub) OweLocked(player int64, kind, id string, msg map[string]any) string {
	oid := kind + ":" + id
	if h.owe == nil || player <= 0 || !oweIDRe.MatchString(oid) {
		log.Printf("owe: refused %q for %d", oid, player)
		return ""
	}
	msg["t"] = kind
	msg["oid"] = oid
	h.owe.add(player, oid, msg)
	return oid
}

// OwedLocked lists the oids owed to player now, oldest first (tests and the console).
func (h *Hub) OwedLocked(player int64) []string {
	if h.owe == nil {
		return nil
	}
	out := []string{}
	for _, e := range h.owe.owed[player] {
		out = append(out, e.ID)
	}
	return out
}

func (b *oweBook) add(player int64, oid string, msg map[string]any) {
	for _, e := range b.owed[player] {
		if e.ID == oid {
			return
		}
	}
	raw, err := json.Marshal(msg)
	if err != nil {
		log.Printf("owe %s for %d: %v", oid, player, err)
		return
	}
	list := append(b.prune(b.owed[player]), oweEntry{ID: oid, At: b.h.Now().UnixMilli(), Msg: raw})
	if len(list) > oweMax {
		log.Printf("owe: %d has %d owed, the oldest %d forgotten", player, len(list), len(list)-oweMax)
		list = list[len(list)-oweMax:]
	}
	b.owed[player] = list
	b.saveSoon()
	if cl := b.h.ClientLocked(player); cl != nil {
		b.pace.now(cl, owedItem{ID: oid, Msg: raw})
	}
}

// prune drops what is older than oweKeep.
func (b *oweBook) prune(list []oweEntry) []oweEntry {
	cut := b.h.Now().Add(-oweKeep).UnixMilli()
	kept := list[:0:0]
	for _, e := range list {
		if e.At >= cut {
			kept = append(kept, e)
		}
	}
	return kept
}

// items is what is owed to player, oldest first (owed_pace.go reads it at each top-up).
func (b *oweBook) items(player int64) []owedItem {
	list := b.owed[player]
	if pruned := b.prune(list); len(pruned) != len(list) {
		list = pruned
		if len(list) == 0 {
			delete(b.owed, player)
		} else {
			b.owed[player] = list
		}
		b.saveSoon()
	}
	out := make([]owedItem, len(list))
	for i, e := range list {
		out[i] = owedItem{ID: e.ID, Msg: e.Msg}
	}
	return out
}

func (b *oweBook) ack(cl *Client, frame json.RawMessage) {
	var msg struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(frame, &msg) != nil || !oweIDRe.MatchString(msg.ID) {
		return
	}
	list := b.owed[cl.ID()]
	for i, e := range list {
		if e.ID == msg.ID {
			list = append(list[:i:i], list[i+1:]...)
			if len(list) == 0 {
				delete(b.owed, cl.ID())
			} else {
				b.owed[cl.ID()] = list
			}
			b.saveSoon()
			break
		}
	}
	b.pace.acked(cl, msg.ID) // the next owed takes the freed slot
}

// —— Persistence (-owed-file) ——

func (b *oweBook) useFile(path string) {
	b.path = path
	if path == "" {
		return
	}
	var st map[int64][]oweEntry
	ok, err := readStateFile("owed", path, &st)
	if err != nil {
		log.Printf("owed %s: %v (owed results are kept in memory only)", path, err)
		b.path = ""
		return
	}
	if !ok {
		return
	}
	n := 0
	for player, list := range st {
		kept := []oweEntry{}
		for _, e := range b.prune(list) {
			if player > 0 && oweIDRe.MatchString(e.ID) && json.Valid(e.Msg) {
				kept = append(kept, e)
			}
		}
		sort.SliceStable(kept, func(i, j int) bool { return kept[i].At < kept[j].At })
		if len(kept) > 0 {
			b.owed[player] = kept
			n += len(kept)
		}
	}
	if n > 0 {
		log.Printf("owed %s: %d results owed to %d players", path, n, len(b.owed))
	}
}

func (b *oweBook) saveSoon() {
	if b.path == "" {
		return
	}
	if stateSaveDebounce <= 0 {
		b.save()
		return
	}
	if b.saveAt {
		return
	}
	b.saveAt = true
	b.saveStop = b.h.After(stateSaveDebounce, func() {
		b.saveAt = false
		b.saveStop = nil
		b.save()
	})
}

func (b *oweBook) flushSave() {
	if b.saveStop != nil {
		b.saveStop()
		b.saveStop = nil
	}
	if b.saveAt {
		b.saveAt = false
		b.save()
	}
}

func (b *oweBook) save() {
	if b.saveStop != nil {
		b.saveStop()
		b.saveStop = nil
	}
	b.saveAt = false
	if b.path == "" {
		return
	}
	raw, err := json.Marshal(b.owed)
	if err == nil {
		err = writeStateSoon(b.path, raw)
	}
	if err != nil {
		log.Printf("owed %s: %v", b.path, err)
	}
}

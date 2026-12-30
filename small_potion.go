package main

// The Pocket-Size Potion (ours, idea I1292; not Glitch's): a drink keeps you small to look at for 30
// minutes, on every street you walk to, and everyone there sees it. Glitch's own De-Embiggenifying
// Potion (street_potions.go) keeps its cloud and its ten seconds. Looks only: the moves, the reach and
// the collision box are the player's own as ever, and nobody is made small by someone else's drink.
//
// Client to server:
//
//	{"t":"small_drink","k":0}        the drink's 2.5 s ended; k the bottle among the player's (none: the one in use)
//	{"t":"small_show","pass":"…"}    sent on each connect: this page knows these frames; the pass if it holds one
//	{"t":"small_stop"}               Grow back
//
// Server to client:
//
//	{"t":"small_ok","ms":1800000,"pass":"…","use":{…}}   to the drinker: one drink used, small for ms
//	{"t":"small_no","why":"no_item","message":"…"}      to the drinker: refused, nothing used
//	{"t":"small_me","ms":1200000,"pass":"…"}             the answer to small_show and small_stop (ms 0: full size)
//	{"t":"small","id":7,"ms":1200000}                    to the rest of the street: player 7 is small (ms 0: grown back)
//	{"t":"small_state","street":"G…","small":[{"id":7,"ms":1200000}]}   to a player joining a street with anyone small
//
// Trust. The drink is the site's ledger's to confirm, as every pour (objects_uses.go): nobody is small
// before one is used. Who is small, and until when, is this server's word and lives in memory, across
// streets and lost connections. The pass is that word signed (HMAC with the site's realtime secret, for
// one player and one end time), so a page can show it again after this server restarts; a page cannot
// write one, and one for another player or a longer time does not verify.

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	usePocketSize  = "potion_pocket_size"
	smallLife      = 30 * time.Minute
	smallTextAgain = "You are already pocket-size."
)

// smallSecretForTest is the secret in tests (the flag is not parsed there).
var smallSecretForTest = []byte("small-potion-test")

type smallPotion struct {
	h      *Hub
	uses   *useAsker
	secret []byte
	until  map[int64]time.Time // player -> when they are full size again
}

func init() { modules = append(modules, newSmallPotion) }

func newSmallPotion(h *Hub) Module {
	secret := smallSecretForTest
	if !testing.Testing() {
		path := ""
		if f := flag.Lookup("secret-file"); f != nil {
			path = expandHome(f.Value.String())
		}
		secret, _ = readSecret(path)
	}
	return &smallPotion{h: h, uses: newUseAsker(h, "Pocket-Size Potion"), secret: secret, until: map[int64]time.Time{}}
}

func (m *smallPotion) Register(r *Registry) {
	r.Handle("small_drink", m.drink)
	r.Handle("small_show", m.show)
	r.Handle("small_stop", func(cl *Client, _ json.RawMessage) {
		if m.left(cl.ID()) > 0 {
			delete(m.until, cl.ID())
			m.tellStreet(cl)
		}
		m.tellMe(cl)
	})
	r.OnJoin(m.joined)
}

// left is how long id is small for, in ms (0: full size; an ended one is forgotten).
func (m *smallPotion) left(id int64) int64 {
	end, ok := m.until[id]
	if !ok {
		return 0
	}
	ms := end.Sub(m.h.Now()).Milliseconds()
	if ms <= 0 {
		delete(m.until, id)
		return 0
	}
	return ms
}

func (m *smallPotion) sign(id, end int64) string {
	mac := hmac.New(sha256.New, m.secret)
	fmt.Fprintf(mac, "small|%d|%d", id, end)
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// pass is "<end in unix ms>.<signature>" for a small player ("" without a secret).
func (m *smallPotion) pass(id int64) string {
	if len(m.secret) == 0 || m.left(id) <= 0 {
		return ""
	}
	end := m.until[id].UnixMilli()
	return strconv.FormatInt(end, 10) + "." + m.sign(id, end)
}

// passEnd is when id's pass ends; ok false for one this site never signed for them, or a spent one.
func (m *smallPotion) passEnd(id int64, pass string) (time.Time, bool) {
	at, sig, cut := strings.Cut(pass, ".")
	end, err := strconv.ParseInt(at, 10, 64)
	if len(m.secret) == 0 || !cut || err != nil || !hmac.Equal([]byte(sig), []byte(m.sign(id, end))) {
		return time.Time{}, false
	}
	t := time.UnixMilli(end)
	return t, t.After(m.h.Now()) && t.Sub(m.h.Now()) <= smallLife
}

func (m *smallPotion) tellMe(cl *Client) {
	m.h.SendLocked(cl, map[string]any{"t": "small_me", "ms": m.left(cl.ID()), "pass": m.pass(cl.ID())})
}

func (m *smallPotion) tellStreet(cl *Client) {
	if street := cl.Street(); street != "" {
		m.h.BroadcastStreetLocked(street, map[string]any{"t": "small", "id": cl.ID(), "ms": m.left(cl.ID())}, cl.ID())
	}
}

func (m *smallPotion) drink(cl *Client, frame json.RawMessage) {
	var msg struct {
		K *int `json:"k"`
	}
	if json.Unmarshal(frame, &msg) != nil {
		return
	}
	refuse := func(why, text string) {
		m.h.SendLocked(cl, map[string]any{"t": "small_no", "why": why, "message": text})
	}
	if m.left(cl.ID()) > 0 {
		refuse("again", smallTextAgain)
		return
	}
	m.uses.askCopy(cl, usePocketSize, 0, copyOf(msg.K), func(use map[string]any, code, message string) {
		if code != "" {
			if cl.Online() {
				refuse(code, message)
			}
			return
		}
		// The drink is used: they are small even if they walked on, or lost the line, meanwhile.
		m.until[cl.ID()] = m.h.Now().Add(smallLife)
		log.Printf("small: %d drank a Pocket-Size Potion", cl.ID())
		if cl.Online() {
			ok := map[string]any{"t": "small_ok", "ms": m.left(cl.ID()), "pass": m.pass(cl.ID())}
			if use != nil {
				ok["use"] = use
			}
			m.h.SendLocked(cl, ok)
			m.tellStreet(cl)
		}
	})
}

// show is a page saying it knows these frames, with the pass it holds: used only where this server
// remembers nothing (it restarted).
func (m *smallPotion) show(cl *Client, frame json.RawMessage) {
	var msg struct {
		Pass string `json:"pass"`
	}
	if json.Unmarshal(frame, &msg) != nil {
		return
	}
	if msg.Pass != "" && m.left(cl.ID()) <= 0 {
		if end, ok := m.passEnd(cl.ID(), msg.Pass); ok {
			m.until[cl.ID()] = end
			m.tellStreet(cl)
		}
	}
	m.tellMe(cl)
}

// joined tells an arriving player who is small there, and the others that they are.
func (m *smallPotion) joined(cl *Client) {
	street := cl.Street()
	if street == "" {
		return
	}
	small := []map[string]any{}
	players := m.h.StreetLocked(street)
	sort.Slice(players, func(i, j int) bool { return players[i].ID() < players[j].ID() })
	for _, o := range players {
		if ms := m.left(o.ID()); ms > 0 && o.ID() != cl.ID() {
			small = append(small, map[string]any{"id": o.ID(), "ms": ms})
		}
	}
	if len(small) > 0 {
		m.h.SendLocked(cl, map[string]any{"t": "small_state", "street": street, "small": small})
	}
	if m.left(cl.ID()) > 0 {
		m.tellStreet(cl)
	}
}

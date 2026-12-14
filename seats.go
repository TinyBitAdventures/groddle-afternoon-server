package main

// Seats: players sitting, lying down and napping on home furniture (a chair, a sofa, an armchair, a
// bed). Ours: Glitch had no sit or lie pose, so nothing here comes from the source.
//
// A player who sits tells the street which piece and which pose; everyone else there draws them on it
// until they stand, change pose, or leave the street. A player arriving on the street is told who is
// already seated there.
//
// Client to server:
//
//	{"t":"seat","f":"h:12","pose":"sit_chair","side":1}   I sit, lie or nap on that piece (or change pose on it)
//	{"t":"seat","pose":""}                                 I stood up (pose empty or missing)
//
// f is the game's furniture key, 1..48 of [A-Za-z0-9:_-] ("h:12", "v:7:12"); pose a word
// (wordRe: sit_chair, sit_sofa, sit_armchair, doze_armchair, lie_bed, lie_sofa, nap_bed, …);
// side which way the player faces on it: -1 or 1 (a negative number is -1, anything else 1). A sit
// with a bad f or pose is answered {"t":"error","code":"bad_seat"} and changes nothing.
//
// Server to client:
//
//	{"t":"seated","id":7,"seat":{"f":"h:12","pose":"sit_chair","side":1}}   to the rest of the street: 7 sat or changed pose
//	{"t":"seated","id":7,"seat":null}                                       to the rest of the street: 7 stood up
//	{"t":"seats","street":"G…","seats":[{"id":7,"f":"h:12","pose":"sit_chair","side":1},…]}   after a join, when anyone else there is seated
//
// Rules (ours):
//   - Only a player on a street sits; the sender never hears its own seat back.
//   - A stand from a player who was not seated, and a seat the same as the one held (f, pose and
//     side), are not broadcast; a new pose, piece or side is.
//   - A seat ends when the player leaves the street (a join elsewhere, a leave, a disconnect, a
//     socket replaced): it is forgotten silently, as the others already hear "left".
//   - Not between players where either blocks the other (blockedBetween), as typing: no "seated"
//     either way, and neither is listed in the other's "seats".
//   - A socket may send seatBurst seat frames at once and seatEvery after; past that a frame is
//     dropped silently.
//
// The laptop (/code, ours, Austin 2026-12-12: "The /code command put my avatar in sit mode with a laptop
// out and coding happening"): a sit on the ground whose f is codeSeat ("code") draws the Glitch with a
// laptop open on its lap. Only a team, lab (>25 pt tester), or admin socket (Claims.Team, Claims.Lab,
// Claims.Adm — the site's word) may take it; anyone else's is answered bad_seat and changes nothing,
// so no one else is ever drawn with it.
//
// Trust: the server does not know a home's furniture or where a piece stands; it checks only the
// shape of f and pose and that the player is on a street, so a seat is the player's own word about
// where they are drawn, which is all a move frame is too.
//
// Persistence: none. Seats live in memory while the player is on the street.

import (
	"encoding/json"
	"regexp"
	"sort"
	"strconv"
	"time"
)

const (
	seatBurst = 8
	seatEvery = 250 * time.Millisecond // four a second
)

// codeSeat is the /code sit's f: the team's laptop sit (above).
const codeSeat = "code"

var seatFurnitureRe = regexp.MustCompile(`^[A-Za-z0-9:_-]{1,48}$`)

func init() { modules = append(modules, newSeats) }

// seatView is one seat as the street sees it ("seated"'s seat).
type seatView struct {
	F    string `json:"f"`
	Pose string `json:"pose"`
	Side int    `json:"side"`
}

// seatListed is one entry of "seats".
type seatListed struct {
	ID   int64  `json:"id"`
	F    string `json:"f"`
	Pose string `json:"pose"`
	Side int    `json:"side"`
}

// seatHeld is a seated player's seat, with the socket and street it was taken on.
type seatHeld struct {
	cl     *Client
	street string
	view   seatView
}

// seatRate is one socket's seat allowance.
type seatRate struct {
	cl *Client
	b  bucket
}

type seats struct {
	h     *Hub
	held  map[int64]*seatHeld
	rates map[int64]*seatRate
}

func newSeats(h *Hub) Module {
	return &seats{h: h, held: map[int64]*seatHeld{}, rates: map[int64]*seatRate{}}
}

func (m *seats) Register(r *Registry) {
	r.Handle("seat", m.seat)
	r.OnJoin(m.joined)
	r.OnLeave(m.left)
	r.OnDisconnect(m.gone)
}

// seatSide is the frame's side: -1 for a negative number, 1 for anything else.
func seatSide(raw json.RawMessage) int {
	if f, err := strconv.ParseFloat(string(raw), 64); err == nil && f < 0 {
		return -1
	}
	return 1
}

func (m *seats) seat(cl *Client, frame json.RawMessage) {
	r := m.rates[cl.ID()]
	if r == nil || r.cl != cl {
		r = &seatRate{cl: cl}
		m.rates[cl.ID()] = r
	}
	if !r.b.take(m.h.Now(), seatBurst, seatEvery) {
		return
	}
	street := cl.Street()
	if street == "" {
		return
	}
	var in struct {
		F    string          `json:"f"`
		Pose string          `json:"pose"`
		Side json.RawMessage `json:"side"`
	}
	if json.Unmarshal(frame, &in) != nil {
		return
	}
	old := m.held[cl.ID()]
	if old != nil && (old.cl != cl || old.street != street) {
		old = nil // left over from another socket or street (the leave hook forgets it first)
	}
	if in.Pose == "" {
		delete(m.held, cl.ID())
		if old != nil {
			m.tellLocked(cl, street, nil)
		}
		return
	}
	if !seatFurnitureRe.MatchString(in.F) || !wordRe.MatchString(in.Pose) || (in.F == codeSeat && !(cl.team || cl.lab || cl.adm)) {
		m.h.ErrorLocked(cl, "bad_seat", "That seat can't be used.")
		return
	}
	v := seatView{F: in.F, Pose: in.Pose, Side: seatSide(in.Side)}
	if old != nil && old.view == v {
		return
	}
	m.held[cl.ID()] = &seatHeld{cl: cl, street: street, view: v}
	m.tellLocked(cl, street, &v)
}

// tellLocked sends cl's seat (nil: stood up) to everyone else on street but those blocked either way.
func (m *seats) tellLocked(cl *Client, street string, v *seatView) {
	b, _ := json.Marshal(map[string]any{"t": "seated", "id": cl.ID(), "seat": v})
	for _, o := range m.h.StreetLocked(street) {
		if o.ID() != cl.ID() && !blockedBetween(m.h, cl.ID(), o.ID()) {
			m.h.pushLocked(o, b)
		}
	}
}

// joined tells a player arriving on a street who is seated there.
func (m *seats) joined(cl *Client) {
	street := cl.Street()
	var list []seatListed
	for _, o := range m.h.StreetLocked(street) {
		s := m.held[o.ID()]
		if o.ID() == cl.ID() || s == nil || s.cl != o || s.street != street || blockedBetween(m.h, cl.ID(), o.ID()) {
			continue
		}
		list = append(list, seatListed{ID: o.ID(), F: s.view.F, Pose: s.view.Pose, Side: s.view.Side})
	}
	if len(list) == 0 {
		return
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	m.h.SendLocked(cl, map[string]any{"t": "seats", "street": street, "seats": list})
}

// left forgets the seat a player held on the street they left.
func (m *seats) left(cl *Client, street string) {
	if s := m.held[cl.ID()]; s != nil && s.cl == cl && s.street == street {
		delete(m.held, cl.ID())
	}
}

func (m *seats) gone(cl *Client) {
	if s := m.held[cl.ID()]; s != nil && s.cl == cl {
		delete(m.held, cl.ID())
	}
	if r := m.rates[cl.ID()]; r != nil && r.cl == cl {
		delete(m.rates, cl.ID())
	}
}

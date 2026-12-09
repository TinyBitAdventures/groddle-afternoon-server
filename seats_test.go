package main

import (
	"testing"
	"time"
)

// seatTestMod is the seats module with a stand-in for buddies.go's buddies.ignoring hook.
type seatTestMod struct {
	s      Module
	ignore map[[2]int64]bool
}

func (m seatTestMod) Register(r *Registry) {
	m.s.Register(r)
	r.Provide("buddies.ignoring", func(a, b int64) bool { return m.ignore[[2]int64{a, b}] })
}

type seatRig struct {
	*clockRig
	m      *seats
	ignore map[[2]int64]bool
}

const seatStreet = "GA5101HF7F429V5"

func newSeatRig(t *testing.T) *seatRig {
	r := &seatRig{ignore: map[[2]int64]bool{}}
	r.clockRig = newClockRig(t, func(h *Hub) Module {
		r.m = newSeats(h).(*seats)
		return seatTestMod{s: r.m, ignore: r.ignore}
	})
	return r
}

// onStreet connects players and puts them on seatStreet, their queues drained.
func (r *seatRig) onStreet(ids ...int64) []*Client {
	var out []*Client
	for _, id := range ids {
		cl := r.hub.Connect(Claims{Sub: id, Name: "P"})
		r.join(cl, seatStreet, 0)
		out = append(out, cl)
	}
	for _, cl := range out {
		drain(cl)
	}
	return out
}

func (r *seatRig) sit(cl *Client, f, pose string, side any) {
	r.do(cl, map[string]any{"t": "seat", "f": f, "pose": pose, "side": side})
}

func (r *seatRig) stand(cl *Client) { r.do(cl, map[string]any{"t": "seat", "pose": ""}) }

// seatOf is a "seated" frame's seat (nil: stood up).
func seatOf(t *testing.T, m map[string]any) map[string]any {
	t.Helper()
	if _, ok := m["seat"]; !ok {
		t.Fatalf("seated with no seat key: %v", m)
	}
	s, _ := m["seat"].(map[string]any)
	return s
}

func TestSeatSitGoesToTheOthersNotTheSender(t *testing.T) {
	r := newSeatRig(t)
	p := r.onStreet(7, 9, 11)
	r.sit(p[0], "h:12", "sit_chair", 1)
	if got := kinds(drain(p[0]), "seated"); len(got) != 0 {
		t.Fatalf("the sender heard its own seat: %v", got)
	}
	for _, o := range p[1:] {
		got := kinds(drain(o), "seated")
		if len(got) != 1 || got[0]["id"] != float64(7) {
			t.Fatalf("seated %v", got)
		}
		s := seatOf(t, got[0])
		if s["f"] != "h:12" || s["pose"] != "sit_chair" || s["side"] != float64(1) {
			t.Fatalf("seat %v", s)
		}
	}
}

func TestSeatStandSendsNullOnlyWhenSeated(t *testing.T) {
	r := newSeatRig(t)
	p := r.onStreet(7, 9)
	// Standing with no seat says nothing.
	r.stand(p[0])
	r.do(p[0], map[string]any{"t": "seat"})
	if got := kinds(drain(p[1]), "seated"); len(got) != 0 {
		t.Fatalf("a stand with no seat was broadcast: %v", got)
	}
	r.sit(p[0], "v:7:12", "lie_bed", -1)
	drain(p[1])
	r.stand(p[0])
	got := kinds(drain(p[1]), "seated")
	if len(got) != 1 || got[0]["id"] != float64(7) || seatOf(t, got[0]) != nil {
		t.Fatalf("stand: %v", got)
	}
	// A second stand is a stand with no seat.
	r.do(p[0], map[string]any{"t": "seat"})
	if got := kinds(drain(p[1]), "seated"); len(got) != 0 {
		t.Fatalf("a second stand was broadcast: %v", got)
	}
}

func TestSeatSameSeatIsNotSentAgainButAChangeIs(t *testing.T) {
	r := newSeatRig(t)
	p := r.onStreet(7, 9)
	r.sit(p[0], "h:12", "sit_armchair", 1)
	if n := len(kinds(drain(p[1]), "seated")); n != 1 {
		t.Fatalf("first sit: %d", n)
	}
	r.sit(p[0], "h:12", "sit_armchair", 1)
	if n := len(kinds(drain(p[1]), "seated")); n != 0 {
		t.Fatalf("the same seat was sent again (%d)", n)
	}
	r.sit(p[0], "h:12", "doze_armchair", 1)
	got := kinds(drain(p[1]), "seated")
	if len(got) != 1 || seatOf(t, got[0])["pose"] != "doze_armchair" {
		t.Fatalf("pose change: %v", got)
	}
	r.sit(p[0], "h:12", "doze_armchair", -1)
	got = kinds(drain(p[1]), "seated")
	if len(got) != 1 || seatOf(t, got[0])["side"] != float64(-1) {
		t.Fatalf("side change: %v", got)
	}
	r.sit(p[0], "h:13", "doze_armchair", -1)
	got = kinds(drain(p[1]), "seated")
	if len(got) != 1 || seatOf(t, got[0])["f"] != "h:13" {
		t.Fatalf("piece change: %v", got)
	}
}

func TestSeatLateJoinerGetsTheSeats(t *testing.T) {
	r := newSeatRig(t)
	p := r.onStreet(7, 9, 11)
	r.sit(p[1], "h:3", "lie_sofa", -1)
	r.sit(p[0], "h:12", "sit_chair", 1)
	// Nobody seated: no "seats" at all.
	empty := r.hub.Connect(Claims{Sub: 20, Name: "P"})
	r.join(empty, "GB", 0)
	if got := kinds(drain(empty), "seats"); len(got) != 0 {
		t.Fatalf("seats on an empty street: %v", got)
	}
	late := r.hub.Connect(Claims{Sub: 30, Name: "P"})
	r.join(late, seatStreet, 0)
	got := kinds(drain(late), "seats")
	if len(got) != 1 || got[0]["street"] != seatStreet {
		t.Fatalf("seats %v", got)
	}
	list, _ := got[0]["seats"].([]any)
	if len(list) != 2 {
		t.Fatalf("seats list %v", list)
	}
	a, b := list[0].(map[string]any), list[1].(map[string]any)
	if a["id"] != float64(7) || a["f"] != "h:12" || a["pose"] != "sit_chair" || a["side"] != float64(1) {
		t.Fatalf("first %v", a)
	}
	if b["id"] != float64(9) || b["f"] != "h:3" || b["pose"] != "lie_sofa" || b["side"] != float64(-1) {
		t.Fatalf("second %v", b)
	}
}

func TestSeatEndsWhenThePlayerLeavesTheStreet(t *testing.T) {
	r := newSeatRig(t)
	p := r.onStreet(7, 9, 11)
	for _, cl := range p {
		r.sit(cl, "h:1", "sit_sofa", 1)
	}
	for _, cl := range p {
		drain(cl)
	}
	r.join(p[0], "GB", 0)                    // a join elsewhere
	r.do(p[1], map[string]any{"t": "leave"}) // a leave
	r.hub.Disconnect(p[2])                   // a disconnect
	for _, cl := range p[:2] {
		if got := kinds(drain(cl), "seated"); len(got) != 0 {
			t.Fatalf("a seat's end was broadcast as seated: %v", got)
		}
	}
	late := r.hub.Connect(Claims{Sub: 30, Name: "P"})
	r.join(late, seatStreet, 0)
	if got := kinds(drain(late), "seats"); len(got) != 0 {
		t.Fatalf("players gone from the street still listed: %v", got)
	}
	// Back on the street, 7 is standing until it sits again.
	r.advance(time.Second)
	r.join(p[0], seatStreet, 0)
	if got := kinds(drain(p[0]), "seats"); len(got) != 0 {
		t.Fatalf("seats after coming back: %v", got)
	}
	r.stand(p[0])
	if got := kinds(drain(late), "seated"); len(got) != 0 {
		t.Fatalf("a stand after coming back was broadcast: %v", got)
	}
	if len(r.m.held) != 0 {
		t.Fatalf("seats kept: %v", r.m.held)
	}
}

func TestSeatBadFurnitureOrPoseIsIgnored(t *testing.T) {
	r := newSeatRig(t)
	p := r.onStreet(7, 9)
	long := "h:123456789012345678901234567890123456789012345678" // 50 chars
	for _, c := range [][2]string{{"", "sit_chair"}, {"h 12", "sit_chair"}, {"h:12<", "sit_chair"}, {long, "sit_chair"},
		{"h:12", "Sit_Chair"}, {"h:12", "sit chair"}, {"h:12", "a_pose_word_longer_than_24"}} {
		r.sit(p[0], c[0], c[1], 1)
	}
	if got := kinds(drain(p[1]), "seated"); len(got) != 0 {
		t.Fatalf("a bad seat was broadcast: %v", got)
	}
	if got := kinds(drain(p[0]), "error"); len(got) != 7 || got[0]["code"] != "bad_seat" {
		t.Fatalf("errors %v", got)
	}
	// Off a street: nothing.
	off := r.hub.Connect(Claims{Sub: 40, Name: "P"})
	r.sit(off, "h:12", "sit_chair", 1)
	if got := kinds(drain(p[1]), "seated"); len(got) != 0 {
		t.Fatalf("a seat off any street was broadcast: %v", got)
	}
	// The longest key and pose are fine.
	r.sit(p[0], long[:48], "abcdefghijklmnopqrstuvwx", 1)
	if got := kinds(drain(p[1]), "seated"); len(got) != 1 {
		t.Fatalf("a 48-char key and a 24-char pose: %v", got)
	}
}

func TestSeatRateDropsTheNinthFrame(t *testing.T) {
	r := newSeatRig(t)
	p := r.onStreet(7, 9)
	poses := []string{"sit_chair", "sit_sofa"}
	for i := 0; i < seatBurst+1; i++ {
		r.sit(p[0], "h:12", poses[i%2], 1)
	}
	if n := len(kinds(drain(p[1]), "seated")); n != seatBurst {
		t.Fatalf("%d of a burst of %d went out", n, seatBurst+1)
	}
	// A token comes back each seatEvery.
	r.advance(seatEvery)
	r.sit(p[0], "h:12", "nap_bed", 1)
	r.sit(p[0], "h:12", "lie_bed", 1)
	if n := len(kinds(drain(p[1]), "seated")); n != 1 {
		t.Fatalf("after one seatEvery: %d", n)
	}
	// Four a second keeps up.
	for i := 0; i < 12; i++ {
		r.advance(seatEvery)
		r.sit(p[0], "h:12", poses[i%2], 1)
	}
	if n := len(kinds(drain(p[1]), "seated")); n != 12 {
		t.Fatalf("an honest pace: %d of 12", n)
	}
	// A disconnect forgets the allowance.
	r.hub.Disconnect(p[0])
	if len(r.m.rates) != 0 {
		t.Fatalf("rates after a disconnect: %v", r.m.rates)
	}
}

func TestSeatSideNormalises(t *testing.T) {
	r := newSeatRig(t)
	p := r.onStreet(7, 9)
	for i, c := range []struct {
		side any
		want float64
	}{{1, 1}, {-1, -1}, {-5, -1}, {7, 1}, {0, 1}, {-0.5, -1}, {"left", 1}, {nil, 1}, {-1, -1}} {
		pose := []string{"sit_chair", "sit_sofa"}[i%2]
		r.advance(time.Second)
		r.sit(p[0], "h:12", pose, c.side)
		got := kinds(drain(p[1]), "seated")
		if len(got) != 1 || seatOf(t, got[0])["side"] != c.want {
			t.Fatalf("side %v: %v", c.side, got)
		}
	}
	// No side at all.
	r.advance(time.Second)
	r.do(p[0], map[string]any{"t": "seat", "f": "h:12", "pose": "lie_bed"})
	if got := kinds(drain(p[1]), "seated"); len(got) != 1 || seatOf(t, got[0])["side"] != float64(1) {
		t.Fatalf("no side: %v", got)
	}
}

func TestSeatNotBetweenBlockedPlayers(t *testing.T) {
	r := newSeatRig(t)
	p := r.onStreet(7, 9, 11)
	r.ignore[[2]int64{9, 7}] = true // 9 blocks 7
	r.sit(p[0], "h:12", "sit_chair", 1)
	if got := kinds(drain(p[1]), "seated"); len(got) != 0 {
		t.Fatalf("a blocker heard the seat: %v", got)
	}
	if got := kinds(drain(p[2]), "seated"); len(got) != 1 {
		t.Fatalf("the others: %v", got)
	}
	r.sit(p[1], "h:3", "sit_sofa", 1)
	if got := kinds(drain(p[0]), "seated"); len(got) != 0 {
		t.Fatalf("the blocked heard the blocker's seat: %v", got)
	}
	// A blocked late joiner is not told of the blocker's seat, and the blocker's list leaves it out.
	r.ignore[[2]int64{30, 9}] = true
	late := r.hub.Connect(Claims{Sub: 30, Name: "P"})
	r.join(late, seatStreet, 0)
	got := kinds(drain(late), "seats")
	if len(got) != 1 {
		t.Fatalf("seats %v", got)
	}
	if list, _ := got[0]["seats"].([]any); len(list) != 1 || list[0].(map[string]any)["id"] != float64(7) {
		t.Fatalf("a blocked pair was listed: %v", list)
	}
}

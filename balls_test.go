package main

import (
	"testing"
	"time"
)

const (
	plexusStreet = "GHVDIELDQQ7228K"
	nanduStreet  = "GA9DURMSIAA2S1T"
)

// ballRig is a hub with only the balls module and a clock the test moves.
type ballRig struct {
	hub *Hub
	mod *balls
	now time.Time
}

func newBallRig(t *testing.T) *ballRig {
	t.Helper()
	r := &ballRig{now: time.Unix(1_800_000_000, 0)}
	saved := modules
	modules = []moduleFactory{func(h *Hub) Module { m := newBalls(h); r.mod = m.(*balls); return m }}
	t.Cleanup(func() { modules = saved })
	r.hub = NewHub(func() time.Time { return r.now })
	return r
}

func (r *ballRig) kick(cl *Client, dir int) {
	send(r.hub, cl, map[string]any{"t": "ball_kick", "dir": dir})
}

func (r *ballRig) move(cl *Client, x, y float64) {
	r.now = r.now.Add(60 * time.Millisecond) // past the hub's move rate
	send(r.hub, cl, map[string]any{"t": "move", "x": x, "y": y, "dir": 1, "anim": "stand"})
}

func ballNum(m map[string]any, k string) float64 { v, _ := m[k].(float64); return v }

func TestBallLayoutComesFromTheGame(t *testing.T) {
	lay, err := parseBalls(ballsJSON)
	if err != nil {
		t.Fatal(err)
	}
	p, n := lay.Streets[plexusStreet], lay.Streets[nanduStreet]
	if p.Origin != "glitch" || n.Origin != "ours" {
		t.Fatalf("origins %q %q", p.Origin, n.Origin)
	}
	// #737: 200 px and 40 frames under normal gravity; Plexus (345) floats 1190/345 as far and as long.
	if n.Distance != 200 || n.Ms != 667 || p.Distance != 690 || p.Ms != 2300 {
		t.Fatalf("flights %+v %+v", p, n)
	}
	// The ends less the avatar's 24 px and the ball's 76 px width.
	if p.Min != 100 || p.Max != 5900 || lay.Body != 38 || lay.Reach != 300 {
		t.Fatalf("bounds %+v body %v reach %v", p, lay.Body, lay.Reach)
	}
}

// One ball for the street: everyone sees where it is, and every kick goes to everyone, the kicker too.
func TestBallIsTheStreetsOneBallAndKicksGoToEveryone(t *testing.T) {
	r := newBallRig(t)
	ada := joinAt(r.hub, 1, "Ada", nanduStreet, 4350, 1000)
	st := lastOf(t, ada, "ball_state")
	if st["street"] != nanduStreet || ballNum(st, "x0") != 4400 || ballNum(st, "ms") != 0 {
		t.Fatalf("arrival state %v", st)
	}
	bo := joinAt(r.hub, 2, "Bo", nanduStreet, 4600, 1000)
	frames(bo)
	r.kick(ada, 1)
	for _, cl := range []*Client{ada, bo} {
		k := lastOf(t, cl, "ball_kicked")
		if ballNum(k, "x0") != 4400 || ballNum(k, "x1") != 4600 || ballNum(k, "ms") != 667 || ballNum(k, "dir") != 1 || ballNum(k, "by") != 1 ||
			int64(ballNum(k, "t0")) != r.now.UnixMilli() || int64(ballNum(k, "now")) != r.now.UnixMilli() {
			t.Fatalf("kick heard %v", k)
		}
	}
	// Half way through the flight the ball is where the game's ease-out has it; an arrival then gets the flight.
	r.now = r.now.Add(333 * time.Millisecond)
	x, _ := r.hub.ProvidedLocked("balls.x").(func(string) (float64, bool))(nanduStreet)
	if x < 4540 || x > 4560 {
		t.Fatalf("mid-flight x %v", x)
	}
	cy := joinAt(r.hub, 3, "Cy", nanduStreet, 4000, 1000)
	if s := lastOf(t, cy, "ball_state"); ballNum(s, "ms") != 667 || ballNum(s, "x1") != 4600 {
		t.Fatalf("mid-flight arrival %v", s)
	}
	// Once landed it is settled to a rest at x1.
	r.now = r.now.Add(time.Second)
	dan := joinAt(r.hub, 4, "Dan", nanduStreet, 4000, 1000)
	if s := lastOf(t, dan, "ball_state"); ballNum(s, "x0") != 4600 || ballNum(s, "ms") != 0 || ballNum(s, "t0") != 0 {
		t.Fatalf("rest after landing %v", s)
	}
	// Bo, past it on the right, kicks it back the other way.
	frames(ada)
	r.kick(bo, -1)
	if k := lastOf(t, ada, "ball_kicked"); ballNum(k, "x0") != 4600 || ballNum(k, "x1") != 4400 || ballNum(k, "by") != 2 {
		t.Fatalf("Bo's kick %v", k)
	}
}

// The kick must come from near the ball, at most one each ballKickEvery a player, and only on its street.
func TestBallKickNeedsReachPaceAndTheStreet(t *testing.T) {
	r := newBallRig(t)
	far := joinAt(r.hub, 1, "Far", nanduStreet, 1000, 1000)
	frames(far)
	r.kick(far, 1)
	if e := lastOf(t, far, "error"); e["code"] != "ball_far" {
		t.Fatalf("out of reach %v", e)
	}
	r.move(far, 4300, 1000)
	frames(far)
	r.kick(far, 1)
	lastOf(t, far, "ball_kicked")
	r.now = r.now.Add(100 * time.Millisecond)
	r.kick(far, 1)
	noneOf(t, far, "ball_kicked")
	// Elsewhere there is no ball: no state on arrival, a kick does nothing.
	other := joinAt(r.hub, 2, "Other", "GLI2V0UN7RD1T2J", 4400, 1000)
	noneOf(t, other, "ball_state")
	r.kick(other, 1)
	if got := frames(other); len(got) != 0 {
		t.Fatalf("kick off a Ball street %v", got)
	}
}

// The ends: it rests no nearer than min/max, and a kick from behind it at the end brings it back.
func TestBallEndsLeaveRoomBehindIt(t *testing.T) {
	r := newBallRig(t)
	ada := joinAt(r.hub, 1, "Ada", plexusStreet, 5150, 1000)
	frames(ada)
	r.kick(ada, 1)
	r.now = r.now.Add(3 * time.Second)
	r.move(ada, 5850, 1000)
	frames(ada)
	r.kick(ada, 1)
	if k := lastOf(t, ada, "ball_kicked"); ballNum(k, "x0") != 5890 || ballNum(k, "x1") != 5900 {
		t.Fatalf("clamped at the end %v", k)
	}
	r.now = r.now.Add(3 * time.Second)
	// The avatar can stand at 6000 - 24, past the ball at 5900: with no dir the kick goes away from it.
	r.move(ada, 5976, 1000)
	frames(ada)
	send(r.hub, ada, map[string]any{"t": "ball_kick"})
	if k := lastOf(t, ada, "ball_kicked"); ballNum(k, "dir") != -1 || ballNum(k, "x1") != 5900-690 {
		t.Fatalf("kick back from behind %v", k)
	}
	// A kick while it flies starts from where it is now.
	r.now = r.now.Add(1150 * time.Millisecond)
	r.move(ada, 5400, 1000)
	frames(ada)
	r.kick(ada, 1)
	k := lastOf(t, ada, "ball_kicked")
	if x0 := ballNum(k, "x0"); x0 > 5500 || x0 < 5300 {
		t.Fatalf("mid-air kick from %v", k)
	}
}

// The archive's L tsid names the same street as the game's G.
func TestBallStreetMatchesItsArchiveTsid(t *testing.T) {
	r := newBallRig(t)
	if _, ok := r.mod.spec("LHVDIELDQQ7228K"); !ok {
		t.Fatal("L tsid")
	}
	if _, ok := r.mod.spec("XHVDIELDQQ7228K"); ok {
		t.Fatal("other prefix")
	}
}

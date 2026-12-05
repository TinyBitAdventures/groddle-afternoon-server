package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

type echoModule struct {
	h      *Hub
	events []string
}

func (m *echoModule) Register(r *Registry) {
	r.Handle("echo", func(cl *Client, frame json.RawMessage) {
		m.h.BroadcastStreetLocked(cl.Street(), map[string]any{"t": "echoed", "id": cl.ID()}, 0)
	})
	r.OnConnect(func(cl *Client) { m.events = append(m.events, "connect "+cl.Name()) })
	r.OnJoin(func(cl *Client) { m.events = append(m.events, "join "+cl.Street()) })
	r.OnLeave(func(cl *Client, street string) { m.events = append(m.events, "leave "+street) })
	r.OnDisconnect(func(cl *Client) { m.events = append(m.events, "offline "+cl.Name()) })
}

// dayClock is the real clock moved to midday on Ur's clock, between two night skies (meteor.go
// meteorSkyTo to meteorSkyFrom), and running on from there. A test that reads a socket's messages in
// order needs it: on the real clock, from each night's meteor warning to its shower's end (about 14
// real minutes in every 4 hours), meteor.go wake sends the shower's frame to every game socket as it
// connects, and that frame came where the test's own answer was due.
func dayClock() func() time.Time {
	t0 := time.Now()
	base := time.UnixMilli(gameEpochMs + meteorDay(t0)*gameDayMs + (meteorSkyTo+meteorSkyFrom)/2)
	return func() time.Time { return base.Add(time.Since(t0)) }
}

func TestDayClockIsNeverInAMeteorWindow(t *testing.T) {
	from := time.Now()
	for i := int64(0); i < 6*24; i++ { // every 10 real minutes of a real day
		t0 := from.Add(time.Duration(i) * 10 * time.Minute)
		at := time.UnixMilli(gameEpochMs + meteorDay(t0)*gameDayMs + (meteorSkyTo+meteorSkyFrom)/2)
		if meteorInNightSky(at) || (&meteors{}).nightlyNow(at) != nil {
			t.Fatalf("the day clock for %s is in a night sky or a shower's window: %s", t0, at)
		}
	}
}

func TestModulesGetTheirKindsAndHooks(t *testing.T) {
	var mod *echoModule
	saved := modules
	modules = append(append([]moduleFactory{}, saved...), func(h *Hub) Module { mod = &echoModule{h: h}; return mod })
	defer func() { modules = saved }()

	var fired []func()
	hub := NewHub(dayClock())
	hub.afterFunc = func(d time.Duration, fn func()) func() bool {
		fired = append(fired, fn)
		return func() bool { return true }
	}
	cl := hub.Connect(Claims{Sub: 1, Name: "Ada"})
	<-cl.send
	hub.Handle(cl, []byte(`{"t":"join","street":"ONE"}`))
	<-cl.send
	hub.Handle(cl, []byte(`{"t":"echo"}`))
	if got := string(<-cl.send); !strings.Contains(got, `"echoed"`) {
		t.Fatalf("the module's kind answered %s", got)
	}
	ran := false
	hub.After(time.Minute, func() { ran = hub.ClientLocked(1) != nil })
	// The last timer is this one: modules arm their own on connect (the seasons' start and end).
	fired[len(fired)-1]()
	if !ran {
		t.Fatal("After runs its func with the lock held and the hub usable")
	}
	hub.Handle(cl, []byte(`{"t":"join","street":"TWO"}`))
	hub.Disconnect(cl)
	want := "connect Ada,join ONE,leave ONE,join TWO,leave TWO,offline Ada"
	if got := strings.Join(mod.events, ","); got != want {
		t.Fatalf("hooks ran %s", got)
	}
}

func TestACoreKindCannotBeTaken(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("registering chat should panic")
		}
	}()
	(&Registry{h: NewHub(nil)}).Handle("chat", nil)
}

func TestASlowClientDroppedByTheHubGoesOffline(t *testing.T) {
	var mod *echoModule
	saved := modules
	modules = append(append([]moduleFactory{}, saved...), func(h *Hub) Module { mod = &echoModule{h: h}; return mod })
	defer func() { modules = saved }()
	now := time.Unix(1_700_000_000, 0)
	hub := NewHub(func() time.Time { return now })
	slow := hub.Connect(Claims{Sub: 1, Name: "Ada"})
	fast := hub.Connect(Claims{Sub: 2, Name: "Bo"})
	hub.Handle(slow, []byte(`{"t":"join","street":"ONE"}`))
	for i := 0; i < sendBuffer+5; i++ {
		now = now.Add(joinEvery) // within the joins a socket may make (hub.go joinRate)
		hub.Handle(fast, []byte(`{"t":"join","street":"ONE"}`))
	}
	if !slow.closed || slow.why != closeSlow {
		t.Fatal("a client that stops reading is closed as slow")
	}
	if !strings.Contains(strings.Join(mod.events, ","), "offline Ada") {
		t.Fatalf("the hub's own drop runs the offline hooks: %v", mod.events)
	}
	hub.Disconnect(slow)
	if n := strings.Count(strings.Join(mod.events, ","), "offline Ada"); n != 1 {
		t.Fatalf("offline ran %d times", n)
	}
}

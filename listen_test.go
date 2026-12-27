package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

// listenRig is a hub with only the listen module and a manual clock.
type listenRig struct {
	hub *Hub
	now time.Time
}

func newListenRig(t *testing.T) *listenRig {
	t.Helper()
	r := &listenRig{now: time.Unix(1_700_000_000, 0)}
	saved := modules
	modules = []moduleFactory{newListen}
	r.hub = NewHub(func() time.Time { return r.now })
	modules = saved
	return r
}

func (r *listenRig) connect(id int64, name string, off bool) *Client {
	cl := r.hub.Connect(Claims{Sub: id, Name: name, Off: off})
	drain(cl)
	return cl
}

func (r *listenRig) do(cl *Client, msg map[string]any) {
	(&buddyRig{hub: r.hub}).do(cl, msg)
}

// join walks onto a street, past the hub's join allowance (a few seconds a join).
func (r *listenRig) join(cl *Client, street string) {
	r.now = r.now.Add(5 * time.Second)
	r.do(cl, map[string]any{"t": "join", "street": street})
}

const listenTrackA = "assets/audio/ambient/AMBIENT_URALIA1.mp3"
const listenTrackB = "assets/audio/ambient/AMBIENT_FIREBOGS2.mp3"

// lastNow is the last listen_now a client got, or nil.
func lastNow(t *testing.T, cl *Client) map[string]any {
	t.Helper()
	got := kinds(drain(cl), "listen_now")
	if len(got) == 0 {
		return nil
	}
	return got[len(got)-1]
}

// The owner sends now playing; a visitor on the home hears it with the start on the server's clock.
func TestListenHoldAndAnswerOnJoin(t *testing.T) {
	r := newListenRig(t)
	ada := r.connect(7, "Ada", false)
	bo := r.connect(9, "Bo", false)
	r.join(ada, "GA5SOMEWHEREFAR")
	r.do(ada, map[string]any{"t": "listen_set", "track": listenTrackA, "pos": 12_000})
	r.now = r.now.Add(3 * time.Second)
	r.join(bo, "HOME_7")
	m := lastNow(t, bo)
	if m == nil || m["track"] != listenTrackA || int64(m["owner"].(float64)) != 7 {
		t.Fatalf("visitor on join got %v", m)
	}
	at, now := int64(m["at"].(float64)), int64(m["now"].(float64))
	if now-at != 20_000 {
		t.Fatalf("offset = %d ms, want 20000 (12 s in when sent, 3 s and a 5 s walk since)", now-at)
	}
	// Any floor of the house and the apartment are the home too; another street is not.
	for _, street := range []string{"HOUSE_7", "HOUSE_7_1", "APT_7"} {
		r.join(bo, street)
		if m := lastNow(t, bo); m == nil || m["track"] != listenTrackA {
			t.Fatalf("%s: got %v", street, m)
		}
	}
	r.join(bo, "HOME_8")
	if m := lastNow(t, bo); m == nil || m["track"] != "" {
		t.Fatalf("someone else's home is not Ada's: %v", m)
	}
	r.join(bo, "GA5OTHER")
	if m := lastNow(t, bo); m != nil {
		t.Fatalf("a plain street hears nothing: %v", m)
	}
}

// A change goes to everyone already there (not the owner), and listen_ask answers only on the home.
func TestListenPushAndAsk(t *testing.T) {
	r := newListenRig(t)
	ada := r.connect(7, "Ada", false)
	bo := r.connect(9, "Bo", false)
	cy := r.connect(11, "Cy", false)
	r.join(ada, "GA5SOMEWHEREFAR")
	r.join(bo, "HOME_7")
	r.join(cy, "APT_7")
	drain(bo)
	drain(cy)
	r.do(ada, map[string]any{"t": "listen_set", "track": listenTrackA, "pos": 0})
	for _, cl := range []*Client{bo, cy} {
		if m := lastNow(t, cl); m == nil || m["track"] != listenTrackA {
			t.Fatalf("push: %v", m)
		}
	}
	if m := lastNow(t, ada); m != nil {
		t.Fatalf("the owner is never told: %v", m)
	}
	r.now = r.now.Add(10 * time.Second)
	r.do(ada, map[string]any{"t": "listen_set", "track": listenTrackB, "pos": 500})
	if m := lastNow(t, bo); m == nil || m["track"] != listenTrackB {
		t.Fatalf("change: %v", m)
	}
	drain(cy)
	// The same track still playing (resent to keep in step) is no change.
	r.now = r.now.Add(5 * time.Second)
	r.do(ada, map[string]any{"t": "listen_set", "track": listenTrackB, "pos": 5_400})
	if m := lastNow(t, bo); m != nil {
		t.Fatalf("same track, same start: %v", m)
	}
	// Ask: on the home, the answer; anywhere else, nothing.
	r.do(bo, map[string]any{"t": "listen_ask", "owner": 7})
	if m := lastNow(t, bo); m == nil || m["track"] != listenTrackB {
		t.Fatalf("ask on the home: %v", m)
	}
	r.join(cy, "GA5OTHER")
	drain(cy)
	r.do(cy, map[string]any{"t": "listen_ask", "owner": 7})
	if m := lastNow(t, cy); m != nil {
		t.Fatalf("ask off the home: %v", m)
	}
	// Silent clears.
	r.do(ada, map[string]any{"t": "listen_set", "track": ""})
	if m := lastNow(t, bo); m == nil || m["track"] != "" {
		t.Fatalf("clear: %v", m)
	}
}

// Held only while connected: a disconnect clears it and tells the visitors.
func TestListenClearsOnDisconnect(t *testing.T) {
	r := newListenRig(t)
	ada := r.connect(7, "Ada", false)
	bo := r.connect(9, "Bo", false)
	r.join(ada, "GA5SOMEWHEREFAR")
	r.join(bo, "HOUSE_7")
	r.do(ada, map[string]any{"t": "listen_set", "track": listenTrackA, "pos": 0})
	drain(bo)
	r.hub.Disconnect(ada)
	if m := lastNow(t, bo); m == nil || m["track"] != "" {
		t.Fatalf("disconnect: %v", m)
	}
	ada = r.connect(7, "Ada", false)
	r.join(bo, "HOME_7")
	if m := lastNow(t, bo); m == nil || m["track"] != "" {
		t.Fatalf("nothing kept across a disconnect: %v", m)
	}
}

// "Appear offline": never followed, and a switch is told at once.
func TestListenHiddenOwner(t *testing.T) {
	r := newListenRig(t)
	ada := r.connect(7, "Ada", true)
	bo := r.connect(9, "Bo", false)
	r.join(ada, "GA5SOMEWHEREFAR")
	r.do(ada, map[string]any{"t": "listen_set", "track": listenTrackA, "pos": 0})
	r.join(bo, "HOME_7")
	if m := lastNow(t, bo); m == nil || m["track"] != "" {
		t.Fatalf("hidden owner: %v", m)
	}
	if code, _ := presenceHideService(r.hub, []byte(`{"player":7,"off":false}`)); code != http.StatusOK {
		t.Fatal(code)
	}
	if m := lastNow(t, bo); m == nil || m["track"] != listenTrackA {
		t.Fatalf("shown again: %v", m)
	}
	presenceHideService(r.hub, []byte(`{"player":7,"off":true}`))
	if m := lastNow(t, bo); m == nil || m["track"] != "" {
		t.Fatalf("hidden again: %v", m)
	}
}

// No message carries a location: only t, owner, track, at and now, and never the owner's street.
func TestListenNoLocationInAnyMessage(t *testing.T) {
	r := newListenRig(t)
	ada := r.connect(7, "Ada", false)
	bo := r.connect(9, "Bo", false)
	const secret = "GA5ADAISHERE0001"
	r.join(ada, secret)
	r.join(bo, "HOME_7")
	var all []map[string]any
	all = append(all, drain(bo)...)
	r.do(ada, map[string]any{"t": "listen_set", "track": listenTrackA, "pos": 100, "street": secret, "tsid": secret, "region": "Uralia"})
	all = append(all, drain(bo)...)
	r.do(bo, map[string]any{"t": "listen_ask", "owner": 7})
	all = append(all, drain(bo)...)
	r.hub.Disconnect(ada)
	all = append(all, drain(bo)...)
	allowed := map[string]bool{"t": true, "owner": true, "track": true, "at": true, "now": true}
	n := 0
	for _, m := range all {
		if m["t"] != "listen_now" {
			continue
		}
		n++
		for k := range m {
			if !allowed[k] {
				t.Fatalf("field %q in %v", k, m)
			}
		}
		b, _ := json.Marshal(m)
		if strings.Contains(string(b), secret) || strings.Contains(string(b), "Uralia\"") {
			t.Fatalf("location in %s", b)
		}
	}
	if n < 3 {
		t.Fatalf("listen_now messages = %d, want 3 or more", n)
	}
}

// Only shipped sound files pass, and the owner is rate limited.
func TestListenTrackCheckAndRate(t *testing.T) {
	for _, bad := range []string{"", "GA5STREET", "assets/audio/../x.mp3", "https://x/a.mp3", "assets/audio//a.mp3", "assets/sprites/a.png", "assets/audio/a.mp3?x"} {
		if listenTrack(bad) != "" {
			t.Fatalf("%q passed", bad)
		}
	}
	if listenTrack(listenTrackA) != listenTrackA || listenTrack("assets/audio/musicblocks/Musicblock-DG-2_1291896713.mp3") == "" {
		t.Fatal("a shipped track was refused")
	}
	r := newListenRig(t)
	ada := r.connect(7, "Ada", false)
	bo := r.connect(9, "Bo", false)
	r.join(bo, "HOME_7")
	drain(bo)
	tracks := []string{listenTrackA, listenTrackB}
	for i := 0; i < 20; i++ {
		r.do(ada, map[string]any{"t": "listen_set", "track": tracks[i%2], "pos": 0})
	}
	if got := len(kinds(drain(bo), "listen_now")); got != listenBurst {
		t.Fatalf("pushes in a burst = %d, want %d", got, listenBurst)
	}
}

// Own a model home, section K row 20: the treehouses' visitors were left out. Every home a radio stands in hears
// its owner's: on joining, on a change, on asking; the Tower has none.
func TestListenReachesEveryKindOfHome(t *testing.T) {
	for i, street := range []string{"TREE_7", "TREE_7_2", "APT_7", "APT_7_1", "HOUSE_7_1"} {
		r := newListenRig(t)
		ada, bo := r.connect(7, "Ada", false), r.connect(int64(20+i), "Bo", false)
		r.join(ada, "GA5SOMEWHEREFAR")
		r.do(ada, map[string]any{"t": "listen_set", "track": listenTrackA, "pos": 0})
		r.join(bo, street)
		if m := lastNow(t, bo); m == nil || m["track"] != listenTrackA {
			t.Errorf("%s on joining: %v", street, m)
		}
		r.now = r.now.Add(10 * time.Second)
		r.do(ada, map[string]any{"t": "listen_set", "track": listenTrackB, "pos": 0})
		if m := lastNow(t, bo); m == nil || m["track"] != listenTrackB {
			t.Errorf("%s on a change: %v", street, m)
		}
		r.do(bo, map[string]any{"t": "listen_ask", "owner": 7})
		if m := lastNow(t, bo); m == nil || m["track"] != listenTrackB {
			t.Errorf("%s asking: %v", street, m)
		}
	}
	if listenHomeOwner("TOWER_7_1") != 0 {
		t.Error("the Tower has no radio")
	}
}

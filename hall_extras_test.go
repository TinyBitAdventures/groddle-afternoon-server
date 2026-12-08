package main

import (
	"fmt"
	"net/http"
	"os"
	"testing"
)

// hallExtrasFor turns stage 3 (hall_extras.go) on for one test.
func hallExtrasFor(t testing.TB, on bool) {
	t.Helper()
	was := hallExtras
	hallExtras = on
	t.Cleanup(func() { hallExtras = was })
}

// Stage 3 is on unless GRODDLE_HALL_EXTRAS=0 (released in v0.100.0), and answers nothing while off.
func TestHallExtrasOnByDefault(t *testing.T) {
	hallFeaturesFor(t)
	if !hallExtras && os.Getenv("GRODDLE_HALL_EXTRAS") != "0" {
		t.Fatal("hallExtras is off without GRODDLE_HALL_EXTRAS=0")
	}
	hallExtrasFor(t, false)
	if code, _ := hallExtraService(nil, []byte(`{"group":12,"kind":"bank","text":"x"}`)); code != http.StatusNotFound {
		t.Fatalf("hall_extra answered %d while off", code)
	}
	// On, but the hall work's kill switch thrown: off too.
	hallExtrasFor(t, true)
	hallFeaturesOff(t)
	if code, _ := hallExtraService(nil, []byte(`{"group":12,"kind":"bank","text":"x"}`)); code != http.StatusNotFound {
		t.Fatalf("hall_extra answered %d with the hall work off", code)
	}
}

// The site's word reaches the group: a note in its chat for whoever has it open, and a nudge to
// every member online so an open bank, hopper or crest is read again. Nobody else hears it.
func TestHallExtraNotesTheGroupAndNudgesItsMembers(t *testing.T) {
	hallFeaturesFor(t)
	hallExtrasFor(t, true)
	r := newChanRig(t)
	a, b, c := r.connect(1, "Ada"), r.connect(2, "Bo"), r.connect(3, "Cy")
	r.watch(a, []int64{12}, "global", "")
	r.watch(b, []int64{12}, "global", "") // a member with the chat closed
	r.watch(c, []int64{7}, "global", "")
	r.send(a, map[string]any{"t": "channel_join", "channel": "group:12"})
	for _, cl := range []*Client{a, b, c} {
		drain(cl)
	}
	code, out := hallExtraService(r.hub, []byte(`{"group":12,"kind":"bank","text":"Zz Cy took 50 currants from the group's bank: Seeds"}`))
	if code != http.StatusOK || out.(map[string]string)["status"] != "ok" {
		t.Fatalf("hall_extra %d %v", code, out)
	}
	msgs := drain(a)
	if n := chanNotes(msgs); fmt.Sprint(n) != "[group:12: Zz Cy took 50 currants from the group's bank: Seeds]" {
		t.Fatalf("Ada notes: %v", n)
	}
	if k := chanKind(msgs, "hall_extra"); len(k) != 1 || k[0]["kind"] != "bank" || k[0]["group"].(float64) != 12 {
		t.Fatalf("Ada hall_extra: %v", k)
	}
	msgs = drain(b)
	if n := chanNotes(msgs); len(n) != 0 {
		t.Fatalf("Bo (chat closed) notes: %v", n)
	}
	if k := chanKind(msgs, "hall_extra"); len(k) != 1 {
		t.Fatalf("Bo hall_extra: %v", k)
	}
	if got := drain(c); len(got) != 0 {
		t.Fatalf("Cy, not in the group, heard %v", got)
	}
}

func TestHallExtraRefusesWhatIsNotACall(t *testing.T) {
	hallFeaturesFor(t)
	hallExtrasFor(t, true)
	r := newChanRig(t)
	for _, body := range []string{`{}`, `{"group":0,"kind":"bank"}`, `{"group":12,"kind":"money"}`, `not json`} {
		if code, _ := hallExtraService(r.hub, []byte(body)); code != http.StatusBadRequest {
			t.Errorf("%s answered %d", body, code)
		}
	}
	// No text: the members are nudged, nothing is said.
	a := r.connect(1, "Ada")
	r.watch(a, []int64{12}, "global", "")
	r.send(a, map[string]any{"t": "channel_join", "channel": "group:12"})
	drain(a)
	if code, _ := hallExtraService(r.hub, []byte(`{"group":12,"kind":"crest"}`)); code != http.StatusOK {
		t.Fatalf("code %d", code)
	}
	msgs := drain(a)
	if len(chanNotes(msgs)) != 0 || len(chanKind(msgs, "hall_extra")) != 1 {
		t.Fatalf("got %v", msgs)
	}
}

// The hello frame says whether stage 3 is on, so the game shows it only then.
func TestHelloCarriesTheHallExtrasSwitch(t *testing.T) {
	hallFeaturesFor(t)
	for _, on := range []bool{true, false} {
		hallExtrasFor(t, on)
		url := startServer(t)
		p := dial(t, url)
		p.send(map[string]any{"t": "auth", "ticket": altTicket(t, 9, 0, "Ada", "")})
		if h := p.next("hello"); h["hallExtras"] != on {
			t.Errorf("hello hallExtras = %v, want %v", h["hallExtras"], on)
		}
	}
}

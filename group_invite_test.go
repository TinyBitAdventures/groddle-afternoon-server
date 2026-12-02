package main

import (
	"net/http"
	"testing"
)

// The site's group_invite call tells the invitee's game at once (it learned of an invitation only at
// load or every 30 minutes before); nobody else hears it.
func TestGroupInviteTellsTheInviteeOnly(t *testing.T) {
	r := newChanRig(t)
	a, b := r.connect(1, "Ada"), r.connect(2, "Bo")
	r.watch(a, []int64{12}, "global", "")
	drain(a)
	drain(b)

	code, out := groupInviteService(r.hub, []byte(`{"player":2,"group":12,"name":"Zebra Club","by":"Ada"}`))
	if code != http.StatusOK || out.(map[string]string)["status"] != "ok" {
		t.Fatalf("group_invite %d %v", code, out)
	}
	g := chanKind(drain(b), "group_invited")
	if len(g) != 1 || g[0]["group"].(float64) != 12 || g[0]["name"] != "Zebra Club" || g[0]["by"] != "Ada" {
		t.Fatalf("Bo group_invited: %v", g)
	}
	if got := drain(a); len(got) != 0 {
		t.Fatalf("Ada heard %v", got)
	}
}

func TestGroupInviteToSomeoneOffline(t *testing.T) {
	r := newChanRig(t)
	code, out := groupInviteService(r.hub, []byte(`{"player":9,"group":12,"name":"Zebra Club"}`))
	if code != http.StatusOK || out.(map[string]string)["status"] != "offline" {
		t.Fatalf("group_invite %d %v", code, out)
	}
}

func TestGroupInviteNamesSomeoneWithoutAName(t *testing.T) {
	r := newChanRig(t)
	b := r.connect(2, "Bo")
	drain(b)
	if code, _ := groupInviteService(r.hub, []byte(`{"player":2,"group":12,"name":"Zebra Club","by":"  "}`)); code != http.StatusOK {
		t.Fatalf("code %d", code)
	}
	if g := chanKind(drain(b), "group_invited"); len(g) != 1 || g[0]["by"] != "Someone" {
		t.Fatalf("group_invited %v", g)
	}
}

func TestGroupInviteRefusesWhatIsNotAnInvite(t *testing.T) {
	r := newChanRig(t)
	b := r.connect(2, "Bo")
	drain(b)
	for _, body := range []string{`{"group":12,"name":"Zebra Club"}`, `{"player":2,"name":"Zebra Club"}`, `{"player":-2,"group":12,"name":"Zebra Club"}`, `{"player":2,"group":12,"name":"  "}`, `{"player":2,"group":12,"name":"a\u0007b"}`, `nope`} {
		if code, _ := groupInviteService(r.hub, []byte(body)); code != http.StatusBadRequest {
			t.Fatalf("%s: %d", body, code)
		}
	}
	if got := drain(b); len(got) != 0 {
		t.Fatalf("Bo heard %v", got)
	}
}

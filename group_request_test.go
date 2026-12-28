package main

import (
	"net/http"
	"testing"
)

// I804: the people who may answer a request hear it at once, whoever is connected; nobody else does.
func TestGroupRequestTellsWhoItNames(t *testing.T) {
	r := newChanRig(t)
	a, b, c := r.connect(1, "Ada"), r.connect(2, "Bo"), r.connect(3, "Cy")
	drain(a)
	drain(b)
	drain(c)
	code, out := groupRequestService(r.hub, []byte(`{"what":"asked","players":[1,2,9],"group":12,"name":"Night Owls","by":"Cy"}`))
	if code != http.StatusOK || out.(map[string]any)["told"] != 2 {
		t.Fatalf("group_request %d %v", code, out)
	}
	for _, cl := range []*Client{a, b} {
		g := chanKind(drain(cl), "group_request")
		if len(g) != 1 || g[0]["what"] != "asked" || g[0]["group"].(float64) != 12 || g[0]["name"] != "Night Owls" || g[0]["by"] != "Cy" {
			t.Fatalf("group_request: %v", g)
		}
	}
	if got := drain(c); len(got) != 0 {
		t.Fatalf("Cy heard %v", got)
	}
}

func TestGroupRequestRefusesWhatIsNotOne(t *testing.T) {
	r := newChanRig(t)
	a := r.connect(1, "Ada")
	drain(a)
	for _, body := range []string{`{"what":"asked","players":[],"group":12,"name":"Owls"}`, `{"what":"declined","players":[1],"group":12,"name":"Owls"}`, `{"what":"asked","players":[1],"name":"Owls"}`, `{"what":"asked","players":[1],"group":12,"name":" "}`, `nope`} {
		if code, _ := groupRequestService(r.hub, []byte(body)); code != http.StatusBadRequest {
			t.Fatalf("%s: %d", body, code)
		}
	}
	if got := drain(a); len(got) != 0 {
		t.Fatalf("Ada heard %v", got)
	}
}

func TestGroupModeByRequest(t *testing.T) {
	if got := groupModeText("Ada", false, true); got != "Ada made the group by request. New members ask to join." {
		t.Fatal(got)
	}
	r := newChanRig(t)
	a := r.connect(1, "Ada")
	r.watch(a, []int64{12}, "global", "")
	drain(a)
	if code, _ := groupModeService(r.hub, []byte(`{"group":12,"name":"Night Owls","private":false,"request":true,"by":"Ada"}`)); code != http.StatusOK {
		t.Fatalf("group_mode %d", code)
	}
	g := chanKind(drain(a), "group_mode")
	if len(g) != 1 || g[0]["private"] != false || g[0]["request"] != true {
		t.Fatalf("group_mode: %v", g)
	}
}

package main

import (
	"encoding/json"
	"testing"
	"time"
)

// I1309: a picked name colour reaches everybody online, and only one of the six (or none) is taken.
func TestNameColourReachesEverybody(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	h := NewHub(func() time.Time { return now })
	h.afterFunc = func(d time.Duration, fn func()) func() bool { return func() bool { return false } }
	a := h.Connect(Claims{Sub: 1, Name: "Ada", Iat: now.Unix()})
	b := h.Connect(Claims{Sub: 2, Name: "Bo", Iat: now.Unix()})
	defer h.Disconnect(a)
	defer h.Disconnect(b)
	w := h.ConnectWeb(Claims{Sub: 3, Name: "Cy", Iat: now.Unix()})
	heard := func(cl *Client) (out []map[string]any) {
		for {
			select {
			case raw := <-cl.send:
				var m map[string]any
				_ = json.Unmarshal(raw, &m)
				if m["t"] == "name_colour" {
					out = append(out, m)
				}
			default:
				return out
			}
		}
	}
	for _, body := range []string{``, `{}`, `{"player":1}`, `{"player":0,"c":1}`, `{"player":1,"c":6}`, `{"player":1,"c":-1}`, `{"player":1,"c":"red"}`, `{"player":1,"c":1.5}`, `{"player":1,"c":true}`} {
		if code, _ := nameColourService(h, []byte(body)); code != 400 {
			t.Fatalf("%s answered %d", body, code)
		}
	}
	if got := heard(b); len(got) != 0 {
		t.Fatalf("a refused pick was told: %v", got)
	}
	if code, _ := nameColourService(h, []byte(`{"player":1,"c":3}`)); code != 200 {
		t.Fatal("a good pick was refused")
	}
	for _, cl := range []*Client{a, b, w} {
		if got := heard(cl); len(got) != 1 || got[0]["id"] != 1.0 || got[0]["c"] != 3.0 {
			t.Fatalf("heard %v", got)
		}
	}
	if code, _ := nameColourService(h, []byte(`{"player":1,"c":null}`)); code != 200 {
		t.Fatal("going back to the game's choice was refused")
	}
	if got := heard(b); len(got) != 1 || got[0]["c"] != nil {
		t.Fatalf("heard %v", got)
	}
}

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func say(id int, giant, text string) map[string]any {
	return map[string]any{"op": "say", "id": fmt.Sprintf("gs-%016x", id), "giant": giant, "text": text}
}

// I928: everyone online gets the Giant's words once, wherever they are, and Global keeps them as a line.
func TestAGiantSpeaksToEveryoneOnline(t *testing.T) {
	ws, base := startTeleportServer(t)
	code, out := siteCall(t, base, "giant_says", say(1, "zille", "Hello"), "")
	mustStatus(t, code, out, 200, "nobody") // and no wait starts

	ada := signIn(t, ws, 1, "Ada")
	ada.send(map[string]any{"t": "join", "street": "GA5TEST"})
	ada.next("street")
	bea := signIn(t, ws, 2, "Bea") // between streets

	code, out = siteCall(t, base, "giant_says", map[string]any{"op": "status"}, "")
	mustStatus(t, code, out, 200, "ok")
	if out["players"] != 2.0 || out["wait"] != 0.0 {
		t.Fatalf("status %v", out)
	}
	code, out = siteCall(t, base, "giant_says", say(2, "ti", "  Dig\n <b>deep</b>\u0007  little ones "), "")
	mustStatus(t, code, out, 200, "sent")
	if out["players"] != 2.0 {
		t.Fatalf("sent to %v", out)
	}
	for _, p := range []*peer{ada, bea} {
		m := p.next("giant_says")
		if m["giant"] != "ti" || m["text"] != "Dig <b>deep</b> little ones" || m["id"] != fmt.Sprintf("gs-%016x", 2) {
			t.Fatalf("got %v", m)
		}
	}
	// The same call again is the same message: nobody gets it twice. Another has to wait.
	code, out = siteCall(t, base, "giant_says", say(2, "ti", "Dig"), "")
	mustStatus(t, code, out, 200, "sent")
	code, out = siteCall(t, base, "giant_says", say(3, "lem", "Me too"), "")
	mustStatus(t, code, out, 200, "wait")
	if w := out["wait"].(float64); w < 590 || w > 600 {
		t.Fatalf("wait %v", w)
	}
	pong(t, ada, "giant_says")
	pong(t, bea, "giant_says")
}

// Only the site's signed call speaks: an unsigned or badly signed one is refused, and so is a page's.
func TestOnlyTheSiteSpeaksAsAGiant(t *testing.T) {
	ws, base := startTeleportServer(t)
	ada := signIn(t, ws, 1, "Ada")
	for _, header := range []string{"-", "v1 1 0000000000000000 00"} {
		if code, _ := siteCall(t, base, "giant_says", say(1, "zille", "Hello"), header); code != 401 && code != 403 {
			t.Fatalf("header %q answered %d", header, code)
		}
	}
	pong(t, ada, "giant_says")
	ada.send(map[string]any{"t": "giant_says", "op": "say", "id": "gs-0000000000000001", "giant": "zille", "text": "Hello"})
	if e := ada.next("error"); e["code"] != "bad_frame" {
		t.Fatalf("a page's own giant_says answered %v", e)
	}
}

func TestGiantSaysRefusesBadWords(t *testing.T) {
	h := NewHub(nil)
	for name, body := range map[string]string{
		"no such giant": `{"op":"say","id":"gs-0000000000000001","giant":"rook","text":"Hi"}`,
		"no words":      `{"op":"say","id":"gs-0000000000000001","giant":"lem","text":" \n "}`,
		"too long":      `{"op":"say","id":"gs-0000000000000001","giant":"lem","text":"` + strings.Repeat("é", giantSaysMax+1) + `"}`,
		"bad id":        `{"op":"say","id":"x","giant":"lem","text":"Hi"}`,
		"no op":         `{"id":"gs-0000000000000001","giant":"lem","text":"Hi"}`,
		"not json":      `[`,
	} {
		if code, _ := serviceHandlers["giant_says"](h, []byte(body)); code != 400 {
			t.Errorf("%s: %d", name, code)
		}
	}
	if code, _ := serviceHandlers["giant_says"](h, []byte(`{"op":"say","id":"gs-0000000000000001","giant":"lem","text":"`+strings.Repeat("é", giantSaysMax)+`"}`)); code != 200 {
		t.Errorf("the longest words: %d", code)
	}
	if len(giantNames) != 11 {
		t.Errorf("%d giants", len(giantNames))
	}
}

// Two administrators pressing Send at once: one message goes out.
func TestTwoGiantsAtOnceOneSpeaks(t *testing.T) {
	ws, base := startTeleportServer(t)
	ada := signIn(t, ws, 1, "Ada")
	headers := make([]string, 6)
	var wg sync.WaitGroup
	var mu sync.Mutex
	got := map[any]int{}
	for i := range headers {
		raw := []byte(fmt.Sprintf(`{"op":"say","id":"gs-%016x","giant":"pot","text":"Soup"}`, 50+i))
		header := signService(testSecret, "POST", serviceRoutePrefix+"giant_says", time.Now().Unix(), fmt.Sprintf("%016x", 0x61a0000+i), raw)
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, body := postGiant(t, base, raw, header)
			mu.Lock()
			got[body]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	if got["sent"] != 1 || got["wait"] != 5 {
		t.Fatalf("answers %v", got)
	}
	ada.next("giant_says")
	pong(t, ada, "giant_says")
}

func TestAGiantMaySpeakAgainAfterTenMinutes(t *testing.T) {
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	m := &giantSays{}
	if m.wait(now) != 0 {
		t.Fatal("the first waits")
	}
	m.last = now
	for after, want := range map[time.Duration]int{0: 600, 90 * time.Second: 510, giantSaysGap - time.Millisecond: 1, giantSaysGap: 0, time.Hour: 0} {
		if got := m.wait(now.Add(after)); got != want {
			t.Errorf("after %v: %d, want %d", after, got, want)
		}
	}
}

func TestAGiantsWordsGoToGlobal(t *testing.T) {
	h := NewHub(nil)
	srv := httptest.NewServer(NewServer(NewTickets(testSecret, nil), h, nil))
	t.Cleanup(srv.Close)
	var lines []string
	h.mu.Lock()
	h.provided["channels.notice"] = func(room, text string) {
		if strings.Contains(text, " says: ") { // other notices (the party table) go by it too
			lines = append(lines, room+": "+text)
		}
	}
	h.mu.Unlock()
	serviceHandlers["giant_says"](h, []byte(`{"op":"say","id":"gs-0000000000000001","giant":"ti","text":"Nobody hears"}`))
	signIn(t, "ws"+strings.TrimPrefix(srv.URL, "http")+"/ws", 1, "Ada")
	serviceHandlers["giant_says"](h, []byte(`{"op":"say","id":"gs-0000000000000002","giant":"ti","text":"Dig deep"}`))
	serviceHandlers["giant_says"](h, []byte(`{"op":"say","id":"gs-0000000000000003","giant":"ti","text":"Too soon"}`))
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(lines) != 1 || lines[0] != "global: Tii says: Dig deep" {
		t.Fatalf("Global got %q", lines)
	}
}

// postGiant is siteCall for goroutines: the header is made by the caller.
func postGiant(t *testing.T, base string, raw []byte, header string) (int, any) {
	req, _ := http.NewRequest(http.MethodPost, base+"/ws?call=giant_says", bytes.NewReader(raw))
	req.Header.Set("X-Groddle-Service", header)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Error(err)
		return 0, nil
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out["status"]
}

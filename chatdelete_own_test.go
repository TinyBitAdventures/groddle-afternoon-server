package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func (r *delRig) own(body map[string]any) (int, map[string]any) {
	r.t.Helper()
	b, _ := json.Marshal(body)
	code, out := chatDeleteOwnService(r.hub, b)
	raw, _ := json.Marshal(out)
	var m map[string]any
	json.Unmarshal(raw, &m)
	return code, m
}

func TestChatDeleteOwnTakesTheLineAndItsVersionsAwayAndKeepsTheEvidence(t *testing.T) {
	r := newDelRig(t)
	ada := r.game(7, "Ada", lists{chans: "global,newbie"})
	bo := r.game(9, "Bo", lists{chans: "global,newbie"})
	cy := r.web(11, "Cy", lists{chans: "global,newbie"})
	r.do(ada, map[string]any{"t": "channel_join", "channel": "help"})
	r.do(bo, map[string]any{"t": "channel_join", "channel": "help"})
	r.do(ada, map[string]any{"t": "channel_say", "channel": "help", "text": "nasty words"})
	lid := lidOf(t, drain(bo), "channel_said")
	r.now = r.now.Add(time.Minute)
	if code, out := r.edit(map[string]any{"lid": lid, "rooms": "newbie", "by": 7, "by_name": "Ada", "text": "sweet words"}); code != 200 {
		t.Fatalf("edit: %d %v", code, out)
	}
	drain(ada)
	drain(bo)
	drain(cy)

	// Ten minutes to the millisecond after it was said, not after the edit; and it never reached the site ("room" left out).
	r.now = r.now.Add(9 * time.Minute)
	code, out := r.own(map[string]any{"lid": lid, "rooms": "help,newbie", "by": 7, "by_name": "Ada"})
	if code != 200 || out["status"] != "deleted" || out["room"] != "newbie" || out["held"] != true {
		t.Fatalf("%d %v", code, out)
	}
	if out["text"] != nil {
		t.Fatalf("the words are not sent back: %v", out)
	}
	for who, cl := range map[string]*Client{"Ada": ada, "Bo": bo, "Cy (web)": cy} {
		if m := one(t, drain(cl), "chat_deleted"); m["channel"] != "help" || int64(m["lid"].(float64)) != lid {
			t.Fatalf("%s heard %v", who, m)
		}
	}
	di := r.game(13, "Di", lists{chans: "global,newbie"})
	r.do(di, map[string]any{"t": "channel_join", "channel": "help"})
	if got := historyLids(drain(di)); len(got) != 0 {
		t.Fatalf("a late joiner still gets it: %v", got)
	}

	// The site hears it after the line and the edit, by the author.
	if !r.cs.flush(0) {
		t.Fatal("flush")
	}
	var order []string
	for _, e := range r.sink.all() {
		if e.Lid == lid {
			order = append(order, e.K)
			if e.K == "delete" && e.By != 7 {
				t.Fatalf("delete entry %+v", e)
			}
		}
	}
	if strings.Join(order, ",") != "line,edit,delete" {
		t.Fatalf("store order %v", order)
	}

	// The console still finds both versions, each marked deleted by its author.
	for _, q := range []string{"nasty", "sweet"} {
		lines := r.log(map[string]any{"q": q})
		if len(lines) != 1 {
			t.Fatalf("%s: %v", q, lines)
		}
		d, _ := lines[0]["deleted"].(map[string]any)
		if d == nil || d["by"].(float64) != 7 || d["own"] != true {
			t.Fatalf("%s: mark %v", q, lines[0])
		}
	}
	// An administrator's delete is not marked so.
	r.do(ada, map[string]any{"t": "channel_say", "channel": "help", "text": "third thing"})
	other := lidOf(t, drain(bo), "channel_said")
	r.del(map[string]any{"lid": other, "rooms": "newbie", "by": 1, "by_name": "Austin"})
	if d := r.log(map[string]any{"q": "third"})[0]["deleted"].(map[string]any); d["own"] != nil {
		t.Fatalf("an administrator's delete: %v", d)
	}
}

func TestChatDeleteOwnRefusals(t *testing.T) {
	r := newDelRig(t)
	ada := r.game(7, "Ada", lists{chans: "global"})
	bo := r.game(9, "Bo", lists{chans: "global"})
	r.do(ada, map[string]any{"t": "channel_say", "channel": "global", "text": "mine"})
	lid := lidOf(t, drain(bo), "channel_said")
	at := r.now.UnixMilli()
	want := func(name string, body map[string]any, code int, status string) {
		t.Helper()
		if c, out := r.own(body); c != code || out["status"] != status {
			t.Fatalf("%s: %d %v", name, c, out)
		}
	}
	// Another player's line; what the call says about it does not matter while this server has the line.
	want("another's", map[string]any{"lid": lid, "rooms": "global", "by": 9}, 403, "not_yours")
	want("another's, a wrong author", map[string]any{"lid": lid, "rooms": "global", "by": 9, "room": "global", "author": 9, "at": at}, 403, "not_yours")
	// The site's row of a line this server no longer has.
	want("another's kept line", map[string]any{"lid": 5, "rooms": "global", "by": 9, "room": "global", "author": 7, "at": at}, 403, "not_yours")
	want("no author", map[string]any{"lid": 5, "rooms": "global", "by": 9, "room": "global", "at": at}, 403, "not_yours")
	want("no time", map[string]any{"lid": 5, "rooms": "global", "by": 7, "room": "global", "author": 7}, 403, "too_late")
	want("neither has it", map[string]any{"lid": 5, "rooms": "global", "by": 7}, 404, "unknown")
	for _, body := range []map[string]any{
		{"lid": 0, "rooms": "global", "by": 7},
		{"lid": lid, "rooms": "global", "by": 0},
		{"lid": lid, "rooms": "", "by": 7},
		{"lid": lid, "rooms": "local", "by": 7},
		{"lid": lid, "rooms": "group:12,global", "by": 7},
		{"lid": lid, "rooms": "global", "by": 7, "room": "trade"},
	} {
		want("bad", body, 400, "bad")
	}
	// Eleven minutes on, an edit a moment ago changes nothing.
	r.now = r.now.Add(11 * time.Minute)
	if code, _ := r.edit(map[string]any{"lid": lid, "rooms": "global", "by": 7, "by_name": "Ada", "text": "mine still"}); code != 200 {
		t.Fatal(code)
	}
	want("old", map[string]any{"lid": lid, "rooms": "global", "by": 7}, 403, "too_late")
	want("an old kept line", map[string]any{"lid": 6, "rooms": "global", "by": 7, "room": "global", "author": 7, "at": at}, 403, "too_late")
	if len(kinds(drain(bo), "chat_deleted")) != 0 {
		t.Fatal("a refusal takes nothing away")
	}
	// The server's own notice has no author.
	ch := r.hub.provided["channels.self"].(*channels)
	ch.rooms["global"].history = append(ch.rooms["global"].history, chanLine{Lid: 77, Text: "notice", Note: true, At: r.now.UnixMilli()})
	want("a notice", map[string]any{"lid": 77, "rooms": "global", "by": 7}, 403, "not_yours")
}

func TestChatDeleteOwnSilencedMayBannedMayNotAndTheRate(t *testing.T) {
	r := newDelRig(t)
	ada := r.game(7, "Ada", lists{chans: "global"})
	bo := r.game(9, "Bo", lists{chans: "global"})
	var lids []int64
	for i := 0; i < chanSayBurst+3; i++ {
		r.do(ada, map[string]any{"t": "channel_say", "channel": "global", "text": "line " + strings.Repeat("x", i+1)})
		lids = append(lids, lidOf(t, drain(bo), "channel_said"))
		r.now = r.now.Add(3 * chanSayEvery)
	}
	// "silence" is not even part of the call: a silenced player's own words may go.
	slow := false
	gone := 0
	for _, lid := range lids {
		code, out := r.own(map[string]any{"lid": lid, "rooms": "global", "by": 7})
		if code == 429 && out["status"] == "slow_down" {
			slow = true
			break
		}
		if code != 200 {
			t.Fatalf("%d %v", code, out)
		}
		gone++
	}
	if !slow || gone == 0 {
		t.Fatalf("the channel rate holds deletes too: %d gone, slow %v", gone, slow)
	}
	r.now = r.now.Add(time.Minute)
	b, _ := json.Marshal(map[string]any{"player": 7, "reason": "test"})
	if code, out := adminBan(r.hub, b); code != 200 {
		t.Fatalf("ban: %d %v", code, out)
	}
	if code, out := r.own(map[string]any{"lid": lids[len(lids)-1], "rooms": "global", "by": 7}); code != 403 || out["status"] != "banned" {
		t.Fatalf("banned: %d %v", code, out)
	}
}

func TestChatDeleteOwnGroupLineReplyAndFirstLine(t *testing.T) {
	r := newDelRig(t)
	ada := r.game(7, "Ada", lists{chans: "global"})
	bo := r.game(9, "Bo", lists{chans: "global"})
	for id, cl := range map[int64]*Client{7: ada, 9: bo} {
		r.do(cl, map[string]any{"t": "groups_watch", "token": r.groupsToken(id, []int64{12}, "global")})
		r.do(cl, map[string]any{"t": "channel_join", "channel": "group:12"})
	}
	drain(ada)
	drain(bo)
	r.do(ada, map[string]any{"t": "channel_say", "channel": "group:12", "text": "first line"})
	parent := lidOf(t, drain(bo), "channel_said")
	r.do(bo, map[string]any{"t": "thread_say", "channel": "group:12", "parent": parent, "text": "bo's reply"})
	r.now = r.now.Add(time.Second)
	r.do(ada, map[string]any{"t": "thread_say", "channel": "group:12", "parent": parent, "text": "ada's reply"})
	said := kinds(drain(ada), "thread_said")
	lid := func(m map[string]any) int64 { return int64(m["line"].(map[string]any)["lid"].(float64)) }
	drain(bo)
	if len(said) != 2 {
		t.Fatalf("replies %v", said)
	}
	if code, out := r.own(map[string]any{"lid": lid(said[0]), "rooms": "group:12", "by": 7}); code != 403 || out["status"] != "not_yours" {
		t.Fatalf("Bo's reply under Ada's line: %d %v", code, out)
	}
	if code, out := r.own(map[string]any{"lid": lid(said[1]), "rooms": "group:12", "by": 7}); code != 200 || int64(out["parent"].(float64)) != parent {
		t.Fatalf("her reply: %d %v", code, out)
	}
	if m := one(t, drain(bo), "chat_deleted"); m["channel"] != "group:12" || int64(m["parent"].(float64)) != parent || m["n"].(float64) != 1 {
		t.Fatalf("bo heard %v", m)
	}
	// Bo's reply keeps the first line (Austin 2026-12-25), on the screen too; once it is gone, Ada's own does not.
	if code, out := r.own(map[string]any{"lid": parent, "rooms": "group:12", "by": 7}); code != 409 || out["status"] != "answered" {
		t.Fatalf("a line Bo replied to: %d %v", code, out)
	}
	if n := len(kinds(drain(bo), "chat_deleted")); n != 0 {
		t.Fatalf("%d told of a line that stays", n)
	}
	if code, out := r.own(map[string]any{"lid": lid(said[0]), "rooms": "group:12", "by": 9}); code != 200 {
		t.Fatalf("Bo's own reply: %d %v", code, out)
	}
	r.now = r.now.Add(30 * time.Second) // past the rate
	r.do(ada, map[string]any{"t": "thread_say", "channel": "group:12", "parent": parent, "text": "ada again"})
	drain(ada)
	drain(bo)
	if code, _ := r.own(map[string]any{"lid": parent, "rooms": "group:12", "by": 7}); code != 200 {
		t.Fatal(code)
	}
	drain(bo)
	r.do(bo, map[string]any{"t": "thread_get", "channel": "group:12", "parent": parent})
	if th := one(t, drain(bo), "thread"); th["known"] != false || len(th["lines"].([]any)) != 0 {
		t.Fatalf("thread of a deleted line: %v", th)
	}
}

func TestChatDeleteOwnIsOnlyTheSitesSignedCall(t *testing.T) {
	h := NewHub(nil)
	t.Cleanup(h.Shutdown)
	srv := httptest.NewServer(NewServer(NewTickets(testSecret, nil), h, nil))
	t.Cleanup(srv.Close)
	body := map[string]any{"lid": 5, "rooms": "global", "by": 1, "room": "global", "author": 1, "at": time.Now().UnixMilli()}
	code, out := siteCall(t, srv.URL, "chat_delete_own", body, "-")
	mustStatus(t, code, out, 401, "refused")
	code, out = siteCall(t, srv.URL, "chat_delete_own", body, "")
	mustStatus(t, code, out, 200, "deleted")
	ada := signIn(t, "ws"+strings.TrimPrefix(srv.URL, "http")+"/ws", 1, "Ada")
	ada.send(map[string]any{"t": "chat_delete_own", "lid": 5, "rooms": "global", "by": 1})
	if e := ada.next("error"); e["code"] != "bad_frame" {
		t.Fatalf("socket chat_delete_own: %v", e)
	}
}

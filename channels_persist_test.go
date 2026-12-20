package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// newChanHistRig is a hub with channels, reactions and threads keeping channel history in path.
func newChanHistRig(t *testing.T, path string, now time.Time) *chanRig {
	t.Helper()
	r := &chanRig{t: t, now: now}
	savedSecret, savedFile, saved := chanSecretForTest, chanHistoryFileForTest, modules
	chanSecretForTest, chanHistoryFileForTest = chanTestSecret, path
	modules = []moduleFactory{func(h *Hub) Module { r.m = newChannels(h).(*channels); return r.m }, newReacts, newThreads}
	r.hub = NewHub(func() time.Time { return r.now })
	modules, chanSecretForTest, chanHistoryFileForTest = saved, savedSecret, savedFile
	r.hub.afterFunc = func(d time.Duration, fn func()) func() bool { return func() bool { return false } }
	return r
}

func (r *chanRig) joinHistory(cl *Client, ch string) []map[string]any {
	r.t.Helper()
	drain(cl)
	r.send(cl, map[string]any{"t": "channel_join", "channel": ch})
	joined := chanKind(drain(cl), "channel_joined")
	if len(joined) != 1 {
		r.t.Fatalf("channel_join %s: %d channel_joined", ch, len(joined))
	}
	var out []map[string]any
	for _, l := range joined[0]["history"].([]any) {
		out = append(out, l.(map[string]any))
	}
	return out
}

func (r *chanRig) say(cl *Client, ch, text string) int64 {
	r.t.Helper()
	r.now = r.now.Add(2 * time.Second)
	drain(cl)
	r.send(cl, map[string]any{"t": "channel_say", "channel": ch, "text": text})
	said := chanKind(drain(cl), "channel_said")
	if len(said) != 1 {
		r.t.Fatalf("channel_say %s %q: %d channel_said", ch, text, len(said))
	}
	return int64(said[0]["lid"].(float64))
}

// joinHistoryAs connects a reader with Global open and returns its history.
func (r *chanRig) joinHistoryAs(id int64, ch string) []map[string]any {
	cl := r.connect(id, "Cy")
	r.watch(cl, nil, ch, "")
	return r.joinHistory(cl, ch)
}

func histTexts(lines []map[string]any) []string {
	var out []string
	for _, l := range lines {
		out = append(out, l["text"].(string))
	}
	return out
}

// #1613: a restart keeps Global's and the Trade Channel's last lines with their lids and reactions;
// a group's chat is not kept; old lines still take reactions and replies.
func TestChannelHistoryKeptAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "realtime-channels.json")
	r := newChanHistRig(t, path, time.Unix(1_700_000_000, 0))
	ada := r.connect(7, "Ada")
	r.watch(ada, []int64{12}, "global,trade", "")
	r.joinHistory(ada, "global")
	r.joinHistory(ada, "trade")
	r.joinHistory(ada, "group:12")
	l1 := r.say(ada, "global", "hello everyone")
	l2 := r.say(ada, "global", "anyone selling cherries")
	r.say(ada, "trade", "WTS 10 cherries")
	r.say(ada, "group:12", "group secret")
	r.send(ada, map[string]any{"t": "react", "line": l1, "e": "heart", "on": true})
	r.m.noticeEvent("global", "A street project needs help.", nil)
	r.hub.Shutdown()

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "group secret") || strings.Contains(string(raw), "group:12") {
		t.Fatalf("a group's chat was saved: %s", raw)
	}

	r2 := newChanHistRig(t, path, r.now.Add(10*time.Second))
	ada2 := r2.connect(7, "Ada")
	bo := r2.connect(9, "Bo")
	r2.watch(ada2, []int64{12}, "global,trade", "")
	r2.watch(bo, nil, "global", "")
	hist := r2.joinHistory(bo, "global")
	if got := histTexts(hist); len(got) != 3 || got[0] != "hello everyone" || got[1] != "anyone selling cherries" || got[2] != "A street project needs help." {
		t.Fatalf("global after restart = %q", got)
	}
	if int64(hist[0]["lid"].(float64)) != l1 || int64(hist[1]["lid"].(float64)) != l2 || hist[0]["id"].(float64) != 7 || hist[0]["name"] != "Ada" {
		t.Fatalf("lines changed across the restart: %v", hist)
	}
	if rs, _ := hist[0]["r"].([]any); len(rs) != 1 || rs[0].(map[string]any)["e"] != "heart" {
		t.Fatalf("the reaction did not come back: %v", hist[0]["r"])
	}
	if note, _ := hist[2]["note"].(bool); !note {
		t.Fatalf("the notice lost its note mark: %v", hist[2])
	}
	if got := histTexts(r2.joinHistory(ada2, "trade")); len(got) != 1 || got[0] != "WTS 10 cherries" {
		t.Fatalf("trade after restart = %q", got)
	}
	if got := r2.joinHistory(ada2, "group:12"); len(got) != 0 {
		t.Fatalf("group chat came back: %v", got)
	}
	r2.joinHistory(ada2, "global")

	// A reaction to a line from before the restart, without asking the site.
	drain(bo)
	r2.send(bo, map[string]any{"t": "react", "line": l2, "e": "heart", "on": true})
	if got := chanKind(drain(bo), "reacted"); len(got) != 1 {
		t.Fatalf("reacting to an old line: %v", got)
	}
	// A reply under a line from before the restart.
	r2.send(bo, map[string]any{"t": "thread_say", "channel": "global", "parent": l1, "text": "hi Ada"})
	if got := chanKind(drain(bo), "thread_said"); len(got) != 1 {
		t.Fatalf("replying to an old line: %v", got)
	}
	// A new line gets a new lid.
	if l3 := r2.say(ada2, "global", "back again"); l3 <= l2 {
		t.Fatalf("new lid %d not past %d", l3, l2)
	}
}

// A line a moderator deleted, and lines purged, stay gone even when the server dies before its next
// timed save (no shutdown hook runs).
func TestChannelHistoryDeletedLinesStayGone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "realtime-channels.json")
	r := newChanHistRig(t, path, time.Unix(1_700_000_000, 0))
	ada := r.connect(7, "Ada")
	bo := r.connect(9, "Bo")
	r.watch(ada, nil, "global", "")
	r.watch(bo, nil, "global", "")
	r.joinHistory(ada, "global")
	r.joinHistory(bo, "global")
	keep := r.say(ada, "global", "nice day")
	bad := r.say(ada, "global", "a rude line")
	r.say(bo, "global", "spam one")
	r.say(bo, "global", "spam two")
	r.hub.Shutdown() // all four on disk

	if code, out := callService(t, chatDeleteService, r.hub, map[string]any{"lid": bad, "rooms": "global", "by": 1}); code != 200 {
		t.Fatalf("delete: %d %v", code, out)
	}
	// No Shutdown: the process is gone.
	if got := histTexts(newChanHistRig(t, path, r.now).joinHistoryAs(11, "global")); len(got) != 3 || strings.Contains(strings.Join(got, "|"), "rude") {
		t.Fatalf("global after delete and restart = %q", got)
	}
	if code, out := callService(t, modPurgeService, r.hub, map[string]any{"player": 9, "since": 0, "by": 1}); code != 200 {
		t.Fatalf("purge: %d %v", code, out)
	}
	// No Shutdown: the process is gone.
	r2 := newChanHistRig(t, path, r.now.Add(time.Minute))
	cy := r2.connect(11, "Cy")
	r2.watch(cy, nil, "global", "")
	hist := r2.joinHistory(cy, "global")
	if got := histTexts(hist); len(got) != 1 || got[0] != "nice day" || int64(hist[0]["lid"].(float64)) != keep {
		t.Fatalf("global after delete, purge and restart = %q", got)
	}
}

// A missing file starts empty; one that does not parse is moved aside, starts empty and is saved over;
// lines past chanHistoryKeepFor, a group's room and malformed lines are dropped on load.
func TestChannelHistoryMissingCorruptAndOld(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "realtime-channels.json")
	now := time.Unix(1_700_000_000, 0)

	r := newChanHistRig(t, path, now)
	cl := r.connect(7, "Ada")
	r.watch(cl, nil, "global", "")
	if got := r.joinHistory(cl, "global"); len(got) != 0 {
		t.Fatalf("missing file: %v", got)
	}

	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	r = newChanHistRig(t, path, now)
	cl = r.connect(7, "Ada")
	r.watch(cl, nil, "global", "")
	if got := r.joinHistory(cl, "global"); len(got) != 0 {
		t.Fatalf("corrupt file: %v", got)
	}
	if aside, _ := filepath.Glob(path + ".bad-*"); len(aside) != 1 {
		t.Fatalf("the bad file was not moved aside: %v", aside)
	}
	r.say(cl, "global", "after the bad file")
	r.hub.Shutdown()
	r = newChanHistRig(t, path, r.now.Add(time.Second))
	cl = r.connect(7, "Ada")
	r.watch(cl, nil, "global", "")
	if got := histTexts(r.joinHistory(cl, "global")); len(got) != 1 || got[0] != "after the bad file" {
		t.Fatalf("saved after a bad file = %q", got)
	}

	ms := now.UnixMilli()
	old := now.Add(-60 * 24 * time.Hour).UnixMilli()
	f := chanHistoryFile{V: 1, Rooms: map[string][]chanLine{
		"global": {
			{ID: 7, Name: "Ada", Text: "older line kept", At: old, Lid: old},
			{ID: 7, Name: "Ada", Text: "no lid", At: ms},
			{ID: 7, Name: "Ada", Text: "kept", At: ms, Lid: ms + 1},
			{ID: 7, Name: "Ada", Text: "twice", At: ms, Lid: ms + 1},
		},
		"group:12": {{ID: 7, Name: "Ada", Text: "group line", At: ms, Lid: ms + 2}},
		"party":    {{ID: 7, Name: "Ada", Text: "party line", At: ms, Lid: ms + 3}},
	}}
	b, _ := json.Marshal(f)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	r = newChanHistRig(t, path, now)
	if len(r.m.rooms) != 1 || r.m.rooms["global"] == nil {
		t.Fatalf("rooms loaded: %v", r.m.rooms)
	}
	cl = r.connect(7, "Ada")
	r.watch(cl, nil, "global", "")
	if got := histTexts(r.joinHistory(cl, "global")); len(got) != 2 || got[0] != "older line kept" || got[1] != "kept" {
		t.Fatalf("loaded = %q", got)
	}
}

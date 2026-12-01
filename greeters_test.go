package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

var greeterTestSecret = []byte("greeters-test-secret-greeters-test-secret")

// greeterRig is a hub with the channels, the greeters, the summons and a block list, a manual
// clock and manual timers.
type greeterRig struct {
	t      *testing.T
	hub    *Hub
	g      *greeters
	ch     *channels
	s      *summons
	ign    *fakeIgnores
	now    time.Time
	timers []*rigTimer
}

func newGreeterRig(t *testing.T) *greeterRig {
	r := &greeterRig{t: t, now: time.Unix(1_700_000_000, 0), ign: &fakeIgnores{ign: map[[2]int64]bool{}}}
	savedChan, savedGreet := chanSecretForTest, greeterSecretForTest
	chanSecretForTest, greeterSecretForTest = chanTestSecret, greeterTestSecret
	saved := modules
	modules = []moduleFactory{
		func(h *Hub) Module { r.ch = newChannels(h).(*channels); return r.ch },
		func(h *Hub) Module { r.g = newGreeters(h).(*greeters); return r.g },
		func(h *Hub) Module { r.s = newSummons(h).(*summons); return r.s },
		func(h *Hub) Module { return r.ign },
	}
	r.hub = NewHub(func() time.Time { return r.now })
	modules = saved
	chanSecretForTest, greeterSecretForTest = savedChan, savedGreet
	r.hub.afterFunc = func(d time.Duration, fn func()) func() bool {
		tm := &rigTimer{d: d, fn: fn}
		r.timers = append(r.timers, tm)
		return func() bool { was := !tm.stopped; tm.stopped = true; return was }
	}
	r.g.shuffle = func([]int64) {} // by id, so a test knows who is asked
	n := 0
	r.g.nonce = func() string { n++; return fmt.Sprintf("%016x", n) }
	return r
}

func (r *greeterRig) fire(d time.Duration) int {
	n := 0
	for _, tm := range append([]*rigTimer{}, r.timers...) {
		if tm.d == d && !tm.stopped {
			tm.stopped = true
			tm.fn()
			n++
		}
	}
	return n
}

func (r *greeterRig) do(cl *Client, msg map[string]any) {
	b, _ := json.Marshal(msg)
	r.hub.Handle(cl, b)
}

func (r *greeterRig) at(cl *Client, street string, x, y float64) {
	r.now = r.now.Add(2 * time.Second) // past the join rate
	r.do(cl, map[string]any{"t": "join", "street": street, "x": x, "y": y})
}

// player connects a character with the site's list: gr "f", "t" or "" (with the greeters room for a greeter).
func (r *greeterRig) player(id int64, name, gr string) *Client {
	cl := r.hub.Connect(Claims{Sub: id, Name: name})
	chans := "global,help"
	claims := map[string]any{"k": "groups", "sub": id, "g": "", "s": "", "iat": r.now.Unix(), "exp": r.now.Add(time.Hour).Unix()}
	if gr != "" {
		chans += ",greeters"
		claims["gr"] = gr
	}
	claims["c"] = chans
	r.do(cl, map[string]any{"t": "groups_watch", "token": chanSign(chanTestSecret, claims)})
	return cl
}

// ready is a full greeter on street, unmuted, in the greeters' chat.
func (r *greeterRig) ready(id int64, name, street string) *Client {
	cl := r.player(id, name, "f")
	r.do(cl, map[string]any{"t": "channel_join", "channel": "greeters"})
	r.do(cl, map[string]any{"t": "greeter_mute", "muted": false})
	r.at(cl, street, 0, 0)
	drain(cl)
	return cl
}

func greeterOne(t *testing.T, msgs []map[string]any, kind string) map[string]any {
	t.Helper()
	got := kinds(msgs, kind)
	if len(got) != 1 {
		t.Fatalf("want one %s, got %d in %v", kind, len(got), msgs)
	}
	return got[0]
}

// greetClaims checks a greet token as the site does (RealtimeTicket::sign's shape) and reads it.
func greetClaims(t *testing.T, token string) map[string]any {
	t.Helper()
	body, sig, ok := strings.Cut(token, ".")
	if !ok {
		t.Fatalf("token %q", token)
	}
	mac := hmac.New(sha256.New, greeterTestSecret)
	mac.Write([]byte(body))
	if base64.RawURLEncoding.EncodeToString(mac.Sum(nil)) != sig {
		t.Fatal("the greet token does not verify with the realtime secret")
	}
	raw, _ := base64.RawURLEncoding.DecodeString(body)
	var c map[string]any
	json.Unmarshal(raw, &c)
	if c["k"] != "greet" || c["exp"].(float64)-c["iat"].(float64) != 7*24*3600 || len(c["n"].(string)) != 16 {
		t.Fatalf("claims %v", c)
	}
	return c
}

func TestGreetersFreeRules(t *testing.T) {
	r := newGreeterRig(t)
	newbie := r.player(1, "Nia", "")
	r.at(newbie, "GNEW", 500, -100)
	free := r.ready(2, "Fay", "GA")
	trainee := r.player(3, "Tam", "t")
	r.do(trainee, map[string]any{"t": "channel_join", "channel": "greeters"})
	r.do(trainee, map[string]any{"t": "greeter_mute", "muted": false})
	// #868: a trainee may unmute (Glitch said "You can't do that yet.", bag_greeter_badge.js 250).
	if len(kinds(drain(trainee), "greeter_refused")) != 0 {
		t.Fatal("trainee unmute refused")
	}
	r.at(trainee, "GA", 0, 0)
	muted := r.player(4, "Mo", "f")
	r.do(muted, map[string]any{"t": "channel_join", "channel": "greeters"})
	r.at(muted, "GA", 0, 0)
	outOfRoom := r.player(5, "Ro", "f")
	r.do(outOfRoom, map[string]any{"t": "greeter_mute", "muted": false})
	r.at(outOfRoom, "GA", 0, 0)
	inRace := r.ready(6, "Ray", "RACE_7")
	_ = inRace
	atHome := r.ready(7, "Hal", "HOME_7")
	_ = atHome
	drain(newbie)

	r.do(newbie, map[string]any{"t": "greeter_check"})
	av := greeterOne(t, drain(newbie), "greeter_available")
	// Fay, Hal (a home street is no instance) and the trainee (#868); not the muted one, the one out of the chat, the racer.
	if av["free"] != float64(3) || av["here"] != false {
		t.Fatalf("available %v", av)
	}
	if !r.g.isFree(free) || !r.g.isFree(trainee) || r.g.isFree(muted) || r.g.isFree(outOfRoom) || r.g.isFree(inRace) {
		t.Fatal("isFree")
	}
	// A greeting location: Fay walks onto the street of a new player being greeted, and is no longer free.
	r.do(newbie, map[string]any{"t": "greeter_summon"})
	r.at(free, "GNEW", 0, 0)
	if r.g.isFree(free) {
		t.Fatal("free in a greeting location")
	}
	// And now a greeter is here.
	r.do(newbie, map[string]any{"t": "greeter_check"})
	if av := greeterOne(t, drain(newbie), "greeter_available"); av["here"] != true {
		t.Fatalf("here %v", av)
	}
}

func TestGreetersRoundsOfThreeEveryEightSeconds(t *testing.T) {
	r := newGreeterRig(t)
	newbie := r.player(1, "Nia", "")
	r.at(newbie, "GNEW", 500, -100)
	var gs []*Client
	for i := int64(2); i <= 6; i++ {
		gs = append(gs, r.ready(i, fmt.Sprintf("G%d", i), "GA"))
	}
	// #868: an unmuted trainee is paged too, after the full greeters.
	trainee := r.trainee(9, "Tam", "GA")
	drain(trainee)
	drain(newbie)

	r.do(newbie, map[string]any{"t": "greeter_summon"})
	for i, g := range gs {
		got := kinds(drain(g), "greeter_asked")
		if i < 3 {
			if len(got) != 1 || got[0]["timeout"] != float64(11) || got[0]["street"] != "GNEW" || got[0]["newbie"].(map[string]any)["name"] != "Nia" {
				t.Fatalf("greeter %d: %v", i, got)
			}
		} else if len(got) != 0 {
			t.Fatalf("greeter %d asked in the first round", i)
		}
	}
	// 11 s: the first three's pages run out.
	r.fire(greeterAskWait + greeterAskGrace)
	r.fire(greeterRound)
	for i, g := range gs {
		got := kinds(drain(g), "greeter_asked")
		if (i >= 3) != (len(got) == 1) {
			t.Fatalf("round two, greeter %d: %v", i, got)
		}
	}
	if len(kinds(drain(trainee), "greeter_asked")) != 1 {
		t.Fatal("the trainee was not asked in round two")
	}
	// They say no; the next round has nobody left: the apology.
	for _, g := range append(gs[3:], trainee) {
		r.do(g, map[string]any{"t": "greeter_answer", "uid": r.g.paged[g.ID()], "accept": false})
	}
	r.fire(greeterRound)
	if n := greeterOne(t, drain(newbie), "greeter_none"); n["text"] != "Oops! Really sorry about this but it looks like all the greeters are occupied right now." {
		t.Fatalf("none %v", n)
	}
	if r.g.summons[1] != nil {
		t.Fatal("the summons stayed open")
	}
	if len(kinds(drain(trainee), "greeter_asked")) != 0 {
		t.Fatal("a trainee was paged")
	}
}

func TestGreetersFirstAcceptWins(t *testing.T) {
	r := newGreeterRig(t)
	newbie := r.player(1, "Nia", "")
	r.at(newbie, "GNEW", 500, -100)
	a, b, c := r.ready(2, "Ann", "GA"), r.ready(3, "Bea", "GB"), r.ready(4, "Cal", "GC")
	drain(newbie)
	r.do(newbie, map[string]any{"t": "greeter_summon"})
	uids := map[int64]string{}
	for _, g := range []*Client{a, b, c} {
		uids[g.ID()] = greeterOne(t, drain(g), "greeter_asked")["uid"].(string)
	}
	r.do(b, map[string]any{"t": "greeter_answer", "uid": uids[3], "accept": true})
	bm := drain(b)
	gogo := greeterOne(t, bm, "greeter_go")
	if gogo["street"] != "GNEW" || gogo["x"] != float64(350) || gogo["y"] != float64(-100) || gogo["uid"] != uids[3] {
		t.Fatalf("go %v", gogo)
	}
	if said := greeterOne(t, bm, "channel_said"); said["text"] != "I got Nia!" || said["channel"] != "greeters" {
		t.Fatalf("said %v", said)
	}
	for _, g := range []*Client{a, c} {
		gone := greeterOne(t, drain(g), "greeter_ask_gone")
		if gone["uid"] != uids[g.ID()] {
			t.Fatalf("gone %v", gone)
		}
	}
	if co := greeterOne(t, drain(newbie), "greeter_coming"); co["greeter"].(map[string]any)["name"] != "Bea" {
		t.Fatalf("coming %v", co)
	}
	// Ann's Yes came too late.
	r.do(a, map[string]any{"t": "greeter_answer", "uid": uids[2], "accept": true})
	if late := greeterOne(t, drain(a), "greeter_late"); late["text"] != "Oops, someone else beat you to it." {
		t.Fatalf("late %v", late)
	}
	// Bea lands: the new player hears she arrived, with a token naming the two.
	r.at(b, "GNEW", 350, -100)
	arr := greeterOne(t, drain(newbie), "greeter_arrived")
	if arr["greeter"].(map[string]any)["id"] != float64(3) {
		t.Fatalf("arrived %v", arr)
	}
	cl := greetClaims(t, arr["token"].(string))
	if cl["kind"] != "newbie" || cl["rater"] != float64(1) || cl["greeter"] != float64(3) || cl["newbie"] != float64(1) {
		t.Fatalf("token %v", cl)
	}
	// She is in a greeting location now.
	if !r.g.greeting[3] {
		t.Fatal("greeter_state greeting")
	}
	// The greet ends when they are apart a minute: the new player is asked about her, with the same token.
	r.at(b, "GA", 0, 0)
	drain(newbie)
	r.fire(greetCheckEvery)
	r.now = r.now.Add(greetApart)
	r.fire(greetCheckEvery)
	rate := greeterOne(t, drain(newbie), "greeter_rate")
	if rate["kind"] != "newbie" || rate["who"].(map[string]any)["name"] != "Bea" || rate["token"] != arr["token"] {
		t.Fatalf("rate %v", rate)
	}
	if r.g.greets[1] != nil {
		t.Fatal("the greet stayed open")
	}
}

func TestGreetersGoneNewbieAndRefusals(t *testing.T) {
	r := newGreeterRig(t)
	newbie := r.player(1, "Nia", "")
	r.at(newbie, "GNEW", 500, -100)
	a := r.ready(2, "Ann", "GA")
	drain(newbie)
	r.do(newbie, map[string]any{"t": "greeter_summon"})
	uid := greeterOne(t, drain(a), "greeter_asked")["uid"].(string)
	r.do(newbie, map[string]any{"t": "greeter_summon"})
	if ref := greeterOne(t, drain(newbie), "greeter_summon_refused"); ref["why"] != "open" {
		t.Fatalf("open %v", ref)
	}
	// The new player leaves for a scene: the Yes finds them gone.
	r.do(newbie, map[string]any{"t": "leave"})
	r.do(a, map[string]any{"t": "greeter_answer", "uid": uid, "accept": true})
	if late := greeterOne(t, drain(a), "greeter_late"); late["text"] != "Wait, where'd they go?" {
		t.Fatalf("late %v", late)
	}
	// From an instance, and with a greeter already on the street.
	r.now = r.now.Add(10 * time.Second)
	r.at(newbie, "RACE_1", 0, 0)
	drain(newbie)
	r.do(newbie, map[string]any{"t": "greeter_summon"})
	if ref := greeterOne(t, drain(newbie), "greeter_summon_refused"); ref["why"] != "street" || ref["text"] != "You can't call a Greeter from here." {
		t.Fatalf("street %v", ref)
	}
	r.at(newbie, "GA", 0, 0)
	drain(newbie)
	r.do(newbie, map[string]any{"t": "greeter_summon"})
	if ref := greeterOne(t, drain(newbie), "greeter_summon_refused"); ref["why"] != "here" || ref["text"] != "There is already a Greeter here." {
		t.Fatalf("here %v", ref)
	}
	// A greeter who blocks the new player (or is blocked) is never paged.
	r.at(newbie, "GNEW", 0, 0)
	r.ign.ign[[2]int64{1, 2}] = true
	drain(newbie)
	drain(a)
	r.now = r.now.Add(10 * time.Second)
	r.do(newbie, map[string]any{"t": "greeter_summon"})
	if len(kinds(drain(a), "greeter_asked")) != 0 {
		t.Fatal("a blocked greeter was paged")
	}
	greeterOne(t, drain(newbie), "greeter_none")
}

func TestGreetersMentorRating(t *testing.T) {
	r := newGreeterRig(t)
	newbie := r.player(1, "Nia", "")
	r.at(newbie, "GNEW", 500, -100)
	full := r.ready(2, "Fay", "GA")
	trainee := r.player(3, "Tam", "t")
	r.at(trainee, "GB", 0, 0)
	drain(newbie)
	drain(trainee)
	r.do(newbie, map[string]any{"t": "greeter_summon"})
	uid := greeterOne(t, drain(full), "greeter_asked")["uid"].(string)
	r.do(full, map[string]any{"t": "greeter_answer", "uid": uid, "accept": true})
	r.at(full, "GNEW", 350, -100)
	drain(full)
	// The trainee comes too (a greeter's free summons, or walking): Fay is asked about Tam 5 s later.
	r.at(trainee, "GNEW", 300, -100)
	if len(kinds(drain(full), "greeter_rate")) != 0 {
		t.Fatal("asked at once; the source waits 5 s")
	}
	r.fire(greeterMentorWait)
	rate := greeterOne(t, drain(full), "greeter_rate")
	if rate["kind"] != "mentor" || rate["who"].(map[string]any)["id"] != float64(3) {
		t.Fatalf("rate %v", rate)
	}
	cl := greetClaims(t, rate["token"].(string))
	if cl["kind"] != "mentor" || cl["rater"] != float64(2) || cl["greeter"] != float64(3) || cl["newbie"] != float64(1) {
		t.Fatalf("token %v", cl)
	}
	if len(kinds(drain(trainee), "greeter_rate")) != 0 {
		t.Fatal("the trainee was asked")
	}
	// Once a pair a greet.
	r.at(trainee, "GB", 0, 0)
	r.at(trainee, "GNEW", 0, 0)
	r.fire(greeterMentorWait)
	if len(kinds(drain(full), "greeter_rate")) != 0 {
		t.Fatal("asked twice")
	}
	// The greeter going offline ends the greet: the new player is asked about her.
	drain(newbie)
	r.hub.Disconnect(full)
	if rate := greeterOne(t, drain(newbie), "greeter_rate"); rate["kind"] != "newbie" || rate["who"].(map[string]any)["id"] != float64(2) {
		t.Fatalf("newbie rate %v", rate)
	}
}

func TestGreetersBackup(t *testing.T) {
	r := newGreeterRig(t)
	newbie := r.player(1, "Nia", "")
	r.at(newbie, "GNEW", 500, -100)
	a := r.ready(2, "Ann", "GA")
	b, c := r.ready(3, "Bea", "GB"), r.ready(4, "Cal", "GC")
	drain(newbie)
	// Not while greeting nobody.
	r.do(a, map[string]any{"t": "greeter_backup"})
	if ref := greeterOne(t, drain(a), "greeter_refused"); ref["text"] != "You can ask for backup only where you are greeting." {
		t.Fatalf("refused %v", ref)
	}
	r.do(newbie, map[string]any{"t": "greeter_summon"})
	uid := greeterOne(t, drain(a), "greeter_asked")["uid"].(string)
	drain(b)
	drain(c)
	r.do(a, map[string]any{"t": "greeter_answer", "uid": uid, "accept": true})
	r.at(a, "GNEW", 350, -100)
	drain(a)
	drain(b)
	drain(c)
	r.do(a, map[string]any{"t": "greeter_backup"})
	var buid string
	for _, g := range []*Client{b, c} {
		ask := greeterOne(t, drain(g), "greeter_asked")
		if ask["timeout"] != float64(30) || ask["street"] != "GNEW" || ask["backup"].(map[string]any)["name"] != "Ann" {
			t.Fatalf("backup ask %v", ask)
		}
		buid = ask["uid"].(string)
	}
	// Both may come; each lands beside the new player.
	for _, g := range []*Client{b, c} {
		r.do(g, map[string]any{"t": "greeter_answer", "uid": buid, "accept": true})
		if gogo := greeterOne(t, drain(g), "greeter_go"); gogo["x"] != float64(350) || gogo["street"] != "GNEW" {
			t.Fatalf("backup go %v", gogo)
		}
	}
	// Once a minute.
	r.do(a, map[string]any{"t": "greeter_backup"})
	if e := greeterOne(t, drain(a), "error"); e["code"] != "slow_down" {
		t.Fatalf("gap %v", e)
	}
}

func TestGreetersAdminOverride(t *testing.T) {
	r := newGreeterRig(t)
	tam := r.player(3, "Tam", "t")
	fay := r.ready(2, "Fay", "GA")
	drain(tam)
	// Graduated on the site: the trainee hears so, may unmute, and is free.
	code, out := adminGreeter(r.hub, []byte(`{"player":3,"gr":"f"}`))
	if code != 200 || fmt.Sprint(out) != fmt.Sprint(statusOf("sent")) {
		t.Fatalf("admin %d %v", code, out)
	}
	if ch := greeterOne(t, drain(tam), "greeter_changed"); ch["gr"] != "f" {
		t.Fatalf("changed %v", ch)
	}
	r.do(tam, map[string]any{"t": "greeter_mute", "muted": false})
	if st := greeterOne(t, drain(tam), "greeter_state"); st["gr"] != "f" || st["muted"] != false {
		t.Fatalf("state %v", st)
	}
	// Revoked: Fay is muted and no greeter any more, even though her list (signed before) says f.
	adminGreeter(r.hub, []byte(`{"player":2,"gr":""}`))
	fm := drain(fay)
	if ch := greeterOne(t, fm, "greeter_changed"); ch["gr"] != "" {
		t.Fatalf("changed %v", ch)
	}
	if r.g.isGreeter(2) || r.g.unmuted[2] {
		t.Fatal("still a greeter")
	}
	// A list the site signs after that is the newest word.
	r.now = r.now.Add(5 * time.Second)
	r.do(fay, map[string]any{"t": "groups_watch", "token": chanSign(chanTestSecret, map[string]any{"k": "groups", "sub": 2, "g": "", "c": "global,help,greeters", "gr": "t", "s": "", "iat": r.now.Unix(), "exp": r.now.Add(time.Hour).Unix()})})
	if r.g.gr(2) != "t" {
		t.Fatalf("gr %q", r.g.gr(2))
	}
	if code, out := adminGreeter(r.hub, []byte(`{"player":99,"gr":"f"}`)); code != 200 || fmt.Sprint(out) != fmt.Sprint(statusOf("offline")) {
		t.Fatalf("offline %d %v", code, out)
	}
	if code, _ := adminGreeter(r.hub, []byte(`{"player":2,"gr":"boss"}`)); code != 400 {
		t.Fatal("a bad word taken")
	}
}

func TestGreetersRoster(t *testing.T) {
	r := newGreeterRig(t)
	fay := r.player(2, "Fay", "f")
	if ro := kinds(drain(fay), "greeter_roster"); len(ro) != 1 || fmt.Sprint(ro[0]["ids"]) != "[2]" {
		t.Fatalf("roster %v", ro)
	}
	tam := r.player(3, "Tam", "t")
	if ro := kinds(drain(fay), "greeter_roster"); len(ro) != 1 || fmt.Sprint(ro[0]["ids"]) != "[2 3]" {
		t.Fatalf("roster %v", ro)
	}
	nia := r.player(1, "Nia", "")
	if len(kinds(drain(nia), "greeter_roster")) != 0 {
		t.Fatal("a non-greeter got the roster")
	}
	r.hub.Disconnect(tam)
	if ro := kinds(drain(fay), "greeter_roster"); len(ro) != 1 || fmt.Sprint(ro[0]["ids"]) != "[2]" {
		t.Fatalf("roster %v", ro)
	}
}

// The badge's mute is the player's save: a reconnecting graduate's game says "unmuted" as the socket
// opens, often before the groups list; the server keeps it, and never sends a default "muted" first.
func TestGreetersUnmuteSurvivesReconnect(t *testing.T) {
	r := newGreeterRig(t)
	fay := r.ready(2, "Fay", "GA")
	if !r.g.isFree(fay) {
		t.Fatal("not free before the reconnect")
	}
	r.hub.Disconnect(fay)

	// The game's unmute first, then the groups list.
	cl := r.hub.Connect(Claims{Sub: 2, Name: "Fay"})
	r.do(cl, map[string]any{"t": "greeter_mute", "muted": false})
	r.do(cl, map[string]any{"t": "groups_watch", "token": chanSign(chanTestSecret, map[string]any{"k": "groups", "sub": 2, "g": "", "c": "global,help,greeters", "gr": "f", "s": "", "iat": r.now.Unix(), "exp": r.now.Add(time.Hour).Unix()})})
	r.do(cl, map[string]any{"t": "channel_join", "channel": "greeters"})
	r.at(cl, "GA", 0, 0)
	for _, st := range kinds(drain(cl), "greeter_state") {
		if st["muted"] == true {
			t.Fatalf("a muted state after the game said unmuted: %v", st)
		}
	}
	if !r.g.isFree(cl) {
		t.Fatal("the unmute said before the groups list was lost")
	}
	r.hub.Disconnect(cl)

	// The groups list first: the state on connect carries no mute until the game says it.
	cl = r.player(2, "Fay", "f")
	st := kinds(drain(cl), "greeter_state")
	if len(st) == 0 {
		t.Fatal("no greeter_state on connect")
	}
	for _, s := range st {
		if _, has := s["muted"]; has {
			t.Fatalf("a mute the player never said: %v", s)
		}
	}
	r.do(cl, map[string]any{"t": "greeter_mute", "muted": false})
	if s := greeterOne(t, drain(cl), "greeter_state"); s["muted"] != false || s["gr"] != "f" {
		t.Fatalf("state %v", s)
	}

	// An early unmute from a trainee is kept as a graduate's is (#868: trainees are paged too); one
	// from someone the list makes no greeter is dropped.
	tam := r.hub.Connect(Claims{Sub: 3, Name: "Tam"})
	r.do(tam, map[string]any{"t": "greeter_mute", "muted": false})
	r.do(tam, map[string]any{"t": "groups_watch", "token": chanSign(chanTestSecret, map[string]any{"k": "groups", "sub": 3, "g": "", "c": "global,help,greeters", "gr": "t", "s": "", "iat": r.now.Unix(), "exp": r.now.Add(time.Hour).Unix()})})
	if !r.g.unmuted[3] {
		t.Fatal("a trainee lost an early unmute")
	}
	nia := r.hub.Connect(Claims{Sub: 1, Name: "Nia"})
	r.do(nia, map[string]any{"t": "groups_watch", "token": chanSign(chanTestSecret, map[string]any{"k": "groups", "sub": 1, "g": "", "c": "global,help", "s": "", "iat": r.now.Unix(), "exp": r.now.Add(time.Hour).Unix()})})
	r.do(nia, map[string]any{"t": "greeter_mute", "muted": false})
	if r.g.unmuted[1] {
		t.Fatal("a non-greeter kept an unmute")
	}
}

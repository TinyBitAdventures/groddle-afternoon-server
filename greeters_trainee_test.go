package main

import (
	"testing"
)

// trainee is a greeter in training who has unmuted the badge and joined the greeters' chat, on street.
func (r *greeterRig) trainee(id int64, name, street string) *Client {
	cl := r.player(id, name, "t")
	r.do(cl, map[string]any{"t": "channel_join", "channel": "greeters"})
	r.do(cl, map[string]any{"t": "greeter_mute", "muted": false})
	r.at(cl, street, 0, 0)
	return cl
}

// Report #868 (d), Austin 2026-12-01: "New players' Great ratings count, trainees get called too."
// Glitch never paged a trainee (player.js isFreeGreeter 2797) and refused a trainee's unmute
// (bag_greeter_badge.js 248-254), so with only Austin's two seeds as full greeters no trainee could
// ever graduate. A trainee may unmute now, is paged, and the new player's rating names them.
func TestGreetersTraineeIsPagedAndRatedByTheNewPlayer(t *testing.T) {
	r := newGreeterRig(t)
	newbie := r.player(1, "Nia", "")
	r.at(newbie, "GNEW", 500, -100)
	tam := r.trainee(3, "Tam", "GA")
	st := kinds(drain(tam), "greeter_state")
	if len(st) == 0 || st[len(st)-1]["gr"] != "t" || st[len(st)-1]["muted"] != false {
		t.Fatalf("a trainee's unmute: %v", st)
	}
	if !r.g.isFree(tam) {
		t.Fatal("an unmuted trainee in the greeters' chat is not free")
	}
	drain(newbie)
	r.do(newbie, map[string]any{"t": "greeter_check"})
	if av := greeterOne(t, drain(newbie), "greeter_available"); av["free"] != float64(1) {
		t.Fatalf("available %v", av)
	}

	// Nobody else is online: the trainee is asked, comes, and the new player rates her.
	r.do(newbie, map[string]any{"t": "greeter_summon"})
	ask := greeterOne(t, drain(tam), "greeter_asked")
	r.do(tam, map[string]any{"t": "greeter_answer", "uid": ask["uid"], "accept": true})
	greeterOne(t, drain(tam), "greeter_go")
	r.at(tam, "GNEW", 350, -100)
	arr := greeterOne(t, drain(newbie), "greeter_arrived")
	cl := greetClaims(t, arr["token"].(string))
	if cl["kind"] != "newbie" || cl["rater"] != float64(1) || cl["greeter"] != float64(3) || cl["newbie"] != float64(1) {
		t.Fatalf("token %v", cl)
	}
	r.hub.Disconnect(tam)
	rate := greeterOne(t, drain(newbie), "greeter_rate")
	if rate["kind"] != "newbie" || rate["who"].(map[string]any)["id"] != float64(3) || rate["token"] != arr["token"] {
		t.Fatalf("rate %v", rate)
	}
}

// The order: a round asks free full greeters first and fills its three places with trainees.
func TestGreetersFullGreetersFirstThenTrainees(t *testing.T) {
	r := newGreeterRig(t)
	newbie := r.player(1, "Nia", "")
	r.at(newbie, "GNEW", 500, -100)
	// Trainees with the lowest ids, so an order by id alone would ask them first.
	t1, t2 := r.trainee(2, "Tam", "GA"), r.trainee(3, "Tia", "GA")
	f1, f2 := r.ready(8, "Fay", "GB"), r.ready(9, "Flo", "GB")
	for _, cl := range []*Client{t1, t2, newbie} {
		drain(cl)
	}
	r.do(newbie, map[string]any{"t": "greeter_summon"})
	for _, f := range []*Client{f1, f2} {
		greeterOne(t, drain(f), "greeter_asked")
	}
	ask1 := kinds(drain(t1), "greeter_asked")
	if len(ask1) != 1 {
		t.Fatal("the first trainee did not fill the third place")
	}
	if len(kinds(drain(t2), "greeter_asked")) != 0 {
		t.Fatal("four asked in one round")
	}
	// The first trainee is busy and the full greeters let their pages run out: the next round asks
	// the trainee left over, and her I am eager! wins as anyone's would.
	r.do(t1, map[string]any{"t": "greeter_answer", "uid": ask1[0]["uid"], "accept": false})
	r.fire(greeterAskWait + greeterAskGrace)
	r.fire(greeterRound)
	ask2 := greeterOne(t, drain(t2), "greeter_asked")
	if len(kinds(drain(f1), "greeter_asked"))+len(kinds(drain(f2), "greeter_asked"))+len(kinds(drain(t1), "greeter_asked")) != 0 {
		t.Fatal("asked again in one summons")
	}
	r.do(t2, map[string]any{"t": "greeter_answer", "uid": ask2["uid"], "accept": true})
	if r.g.greets[1] == nil || r.g.greets[1].greeter != 3 {
		t.Fatalf("greet %+v", r.g.greets[1])
	}
}

// A trainee who was in the greeters' chat but was taken off the list (opted out, removed) is muted again.
func TestGreetersTraineeRemovedIsMuted(t *testing.T) {
	r := newGreeterRig(t)
	tam := r.trainee(3, "Tam", "GA")
	if !r.g.unmuted[3] {
		t.Fatal("not unmuted")
	}
	adminGreeter(r.hub, []byte(`{"player":3,"gr":""}`))
	if r.g.unmuted[3] || r.g.isFree(tam) {
		t.Fatal("a removed trainee stays unmuted")
	}
}

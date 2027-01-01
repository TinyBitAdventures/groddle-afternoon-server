package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestAdminFireworksServiceEndToEnd(t *testing.T) {
	var mu sync.Mutex
	at := time.Date(2027, 1, 1, 5, 5, 0, 0, time.UTC)
	hub := NewHub(func() time.Time { mu.Lock(); defer mu.Unlock(); return at })
	srv := httptest.NewServer(NewServer(NewTickets(testSecret, nil), hub, nil))
	t.Cleanup(srv.Close)
	ws := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"

	ada := signIn(t, ws, 1, "Ada")
	bo := signIn(t, ws, 2, "Bo")
	ada.send(map[string]any{"t": "join", "street": "GIFUNGIBHQ1243A", "x": 100, "y": 100})
	ada.next("street")
	bo.send(map[string]any{"t": "join", "street": "GA5101F71372638", "x": 100, "y": 100})
	bo.next("street")

	// Unsigned call refused.
	if code, out := siteCall(t, srv.URL, "fireworks", map[string]any{}, "-"); code != http.StatusUnauthorized || out["status"] != "refused" {
		t.Fatalf("unsigned: %d %v", code, out)
	}
	// Bad street rejected.
	if code, out := siteCall(t, srv.URL, "fireworks", map[string]any{"street": "../bad"}, ""); code != http.StatusBadRequest || out["status"] != "bad" {
		t.Fatalf("bad street: %d %v", code, out)
	}

	// Street-scoped fireworks reaches only Ada on GIFUNGIBHQ1243A.
	code, out := siteCall(t, srv.URL, "fireworks", map[string]any{"street": "GIFUNGIBHQ1243A"}, "")
	mustStatus(t, code, out, 200, "sent")
	if out["scope"] != "street" || out["players"] != float64(1) || out["party"] != true {
		t.Fatalf("unexpected street response: %v", out)
	}
	fwAda := ada.next("new_ur_fireworks")
	if fwAda["street"] != "GIFUNGIBHQ1243A" || fwAda["party"] != true {
		t.Fatalf("ada frame: %v", fwAda)
	}
	pong(t, bo, "no-street-fw")

	// Immediate second call hits cooldown -> busy.
	code, out = siteCall(t, srv.URL, "fireworks", map[string]any{}, "")
	mustStatus(t, code, out, 200, "busy")

	// Advance past cooldown -> global fireworks reaches both Ada and Bo.
	mu.Lock()
	at = at.Add(newUrFireworksCooldown + time.Second)
	mu.Unlock()
	code, out = siteCall(t, srv.URL, "fireworks", map[string]any{}, "")
	mustStatus(t, code, out, 200, "sent")
	if out["scope"] != "all" || out["players"] != float64(2) {
		t.Fatalf("unexpected global response: %v", out)
	}
	ada.next("new_ur_fireworks")
	bo.next("new_ur_fireworks")
}

type paceTestLedger struct {
	inFlight    atomic.Int32
	maxInFlight atomic.Int32
	calls       atomic.Int32
	delay       time.Duration
}

func (l *paceTestLedger) feat(id string, user int64, got tradeGoods) ledgerAnswer {
	cur := l.inFlight.Add(1)
	for {
		prev := l.maxInFlight.Load()
		if cur <= prev || l.maxInFlight.CompareAndSwap(prev, cur) {
			break
		}
	}
	if l.delay > 0 {
		time.Sleep(l.delay)
	}
	l.inFlight.Add(-1)
	l.calls.Add(1)
	return ledgerAnswer{Status: "settled"}
}

func TestFeatCreditsRespectConcurrencyAndPacing(t *testing.T) {
	h := NewHub(nil)
	m := newFeats(h).(*feats)
	led := &paceTestLedger{delay: 15 * time.Millisecond}
	m.ledger = led
	m.creditMaxInFlight = featCreditMaxInFlight
	m.creditPace = 10 * time.Millisecond

	const total = 10
	h.mu.Lock()
	for i := 1; i <= total; i++ {
		id := "feat-r-test-" + string(rune('a'+i-1))
		c := &featCredit{ID: id, Player: int64(i), Currants: 100, Msg: json.RawMessage(`{"t":"feat_reward","rewards":{"currants":100}}`)}
		m.st.Credits[id] = c
		m.enqueueCredit(c)
	}
	h.mu.Unlock()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if led.calls.Load() == total {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := led.calls.Load(); got != total {
		t.Fatalf("settled %d of %d credits", got, total)
	}
	if peak := led.maxInFlight.Load(); peak > featCreditMaxInFlight {
		t.Fatalf("max concurrent feat credits = %d, want <= %d", peak, featCreditMaxInFlight)
	}
}

func TestLedgerCallStopsOnHTTP429(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte("429 Too Many Requests"))
	}))
	defer srv.Close()

	l := &httpLedger{
		base:   srv.URL,
		secret: []byte("0123456789abcdef0123456789abcdef"),
		client: srv.Client(),
		now:    time.Now,
		pause:  func(time.Duration) {},
	}
	ans := l.call(ledgerRouteFeat, map[string]any{"id": "x"})
	if ans.Status != "" {
		t.Fatalf("expected empty status on 429, got %q", ans.Status)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("expected 1 attempt on HTTP 429 (no rapid retry amplification), got %d", got)
	}
}

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestBroadcastEvictionDoesNotRecurseAndHandlesCascadingSlowClients(t *testing.T) {
	var leftOrder []int64
	var allSlowClosedBeforeFirstLeave bool
	checked := false

	var slowA, slowB, slowC *Client
	saved := modules
	modules = append(append([]moduleFactory{}, saved...), func(h *Hub) Module {
		return &funcModule{register: func(r *Registry) {
			r.OnLeave(func(cl *Client, _ string) {
				leftOrder = append(leftOrder, cl.ID())
				if !checked && (cl == slowA || cl == slowB) {
					checked = true
					// Both slowA and slowB overflowed during the initial broadcast loop, so both
					// must already be marked closed before the first leaveLocked runs.
					allSlowClosedBeforeFirstLeave = slowA.closed && slowB.closed
				}
			})
		}}
	})
	defer func() { modules = saved }()

	now := time.Unix(1_800_000_000, 0)
	h := NewHub(func() time.Time { return now })
	sender := h.Connect(Claims{Sub: 1, Name: "Sender"})
	slowA = h.Connect(Claims{Sub: 2, Name: "SlowA"})
	slowB = h.Connect(Claims{Sub: 3, Name: "SlowB"})
	slowC = h.Connect(Claims{Sub: 4, Name: "SlowC"})
	fast := h.Connect(Claims{Sub: 5, Name: "Fast"})

	for _, cl := range []*Client{sender, slowA, slowB, slowC, fast} {
		h.Handle(cl, []byte(`{"t":"join","street":"CROWD"}`))
	}
	drain(sender)
	drain(slowA)
	drain(slowB)
	drain(slowC)
	drain(fast)

	// Fill slowA and slowB completely (will overflow on the chat broadcast), and fill slowC to
	// cap-1 so the chat fills it and the deferred "left" from slowA/slowB cascades onto slowC.
	for i := 0; i < sendBuffer; i++ {
		slowA.send <- []byte(`{"t":"pad"}`)
		slowB.send <- []byte(`{"t":"pad"}`)
	}
	for i := 0; i < sendBuffer-1; i++ {
		slowC.send <- []byte(`{"t":"pad"}`)
	}

	h.Handle(sender, []byte(`{"t":"chat","text":"hello crowd"}`))

	if !slowA.closed || slowA.why != closeSlow {
		t.Fatalf("slowA not evicted as slow: closed=%v why=%d", slowA.closed, slowA.why)
	}
	if !slowB.closed || slowB.why != closeSlow {
		t.Fatalf("slowB not evicted as slow: closed=%v why=%d", slowB.closed, slowB.why)
	}
	if !slowC.closed || slowC.why != closeSlow {
		t.Fatalf("slowC not evicted via cascading left broadcast: closed=%v why=%d", slowC.closed, slowC.why)
	}
	if fast.closed || sender.closed {
		t.Fatalf("healthy clients were closed: fast=%v sender=%v", fast.closed, sender.closed)
	}
	if !allSlowClosedBeforeFirstLeave {
		t.Fatal("leaveLocked ran re-entrantly before the broadcast loop finished marking all slow clients")
	}
	if len(leftOrder) != 3 {
		t.Fatalf("expected 3 slow clients to leave, got %v", leftOrder)
	}
	h.mu.Lock()
	depth, queued := h.evictDepth, len(h.evictQueue)
	h.mu.Unlock()
	if depth != 0 || queued != 0 {
		t.Fatalf("eviction state not clean after broadcast: depth=%d queued=%d", depth, queued)
	}

	msgs := drain(fast)
	if len(kinds(msgs, "said")) != 1 {
		t.Fatalf("fast client missed chat: %v", msgs)
	}
	if lefts := kinds(msgs, "left"); len(lefts) != 3 {
		t.Fatalf("fast client got %d left frames, want 3: %v", len(lefts), lefts)
	}
}

type funcModule struct {
	register func(r *Registry)
}

func (f *funcModule) Register(r *Registry) { f.register(r) }

func TestEphemeralMovedFramesDropUnderBackpressureWithoutEvicting(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	h := NewHub(func() time.Time { return now })
	ada := h.Connect(Claims{Sub: 1, Name: "Ada"})
	bo := h.Connect(Claims{Sub: 2, Name: "Bo"})
	h.Handle(ada, []byte(`{"t":"join","street":"WALK"}`))
	h.Handle(bo, []byte(`{"t":"join","street":"WALK"}`))
	drain(ada)
	drain(bo)

	// Below half capacity, moved frames enqueue normally.
	h.Handle(ada, []byte(`{"t":"move","x":10,"y":20,"dir":1,"anim":"walk"}`))
	if got := kinds(drain(bo), "moved"); len(got) != 1 {
		t.Fatalf("expected 1 moved frame below threshold, got %d", len(got))
	}

	// Fill Bo's send queue to half capacity (sendBuffer/2).
	half := sendBuffer / 2
	for i := 0; i < half; i++ {
		bo.send <- []byte(`{"t":"pad"}`)
	}

	// Ephemeral moved frames must be dropped without evicting Bo.
	for i := 0; i < 10; i++ {
		h.Handle(ada, []byte(fmt.Sprintf(`{"t":"move","x":%d,"y":20,"dir":1,"anim":"walk"}`, 30+i)))
	}
	if bo.closed {
		t.Fatal("Bo was evicted by ephemeral moved frames under backpressure")
	}
	if len(bo.send) != half {
		t.Fatalf("expected Bo queue to stay at %d (moved dropped), got %d", half, len(bo.send))
	}

	// Stateful frames (e.g. chat/emote) still enqueue above half capacity.
	h.Handle(ada, []byte(`{"t":"chat","text":"important"}`))
	h.Handle(ada, []byte(`{"t":"emote","e":"wave"}`))
	if bo.closed {
		t.Fatal("Bo was closed with room remaining for stateful frames")
	}
	if len(bo.send) != half+2 {
		t.Fatalf("expected %d frames after stateful chat+emote, got %d", half+2, len(bo.send))
	}

	// Only when truly full does a stateful frame evict Bo.
	for len(bo.send) < sendBuffer {
		bo.send <- []byte(`{"t":"pad"}`)
	}
	h.Handle(ada, []byte(`{"t":"chat","text":"overflow"}`))
	if !bo.closed || bo.why != closeSlow {
		t.Fatalf("expected stateful overflow to evict Bo as closeSlow, closed=%v why=%d", bo.closed, bo.why)
	}
}

func TestSharedLedgerTransportPoolingAndSemaphore(t *testing.T) {
	rt1, err := sharedLedgerRoundTripper("")
	if err != nil {
		t.Fatal(err)
	}
	rt2, err := sharedLedgerRoundTripper("")
	if err != nil {
		t.Fatal(err)
	}
	if rt1 != rt2 {
		t.Fatal("sharedLedgerRoundTripper did not reuse the same RoundTripper")
	}
	lt, ok := rt1.(*ledgerLimitedTransport)
	if !ok {
		t.Fatalf("unexpected transport type %T", rt1)
	}
	if cap(lt.sem) != ledgerMaxInFlight {
		t.Fatalf("semaphore cap = %d, want %d", cap(lt.sem), ledgerMaxInFlight)
	}
	base, ok := lt.base.(*http.Transport)
	if !ok {
		t.Fatalf("unexpected base transport type %T", lt.base)
	}
	if base.MaxIdleConns != ledgerMaxIdleConns || base.MaxIdleConnsPerHost != ledgerMaxIdleConnsPerHost || base.IdleConnTimeout != ledgerIdleConnTimeout {
		t.Fatalf("pool config = (%d, %d, %v), want (%d, %d, %v)",
			base.MaxIdleConns, base.MaxIdleConnsPerHost, base.IdleConnTimeout,
			ledgerMaxIdleConns, ledgerMaxIdleConnsPerHost, ledgerIdleConnTimeout)
	}

	// Verify concurrency semaphore bounds in-flight requests and respects ctx.Done().
	entered := make(chan struct{}, 4)
	release := make(chan struct{})
	var inFlight, maxSeen atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cur := inFlight.Add(1)
		for {
			prev := maxSeen.Load()
			if cur <= prev || maxSeen.CompareAndSwap(prev, cur) {
				break
			}
		}
		entered <- struct{}{}
		<-release
		inFlight.Add(-1)
		w.Write([]byte(`ok`))
	}))
	defer srv.Close()

	limited := &ledgerLimitedTransport{base: srv.Client().Transport, sem: make(chan struct{}, 2)}
	client := &http.Client{Transport: limited}

	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := client.Get(srv.URL)
			if err != nil {
				t.Errorf("request failed: %v", err)
				return
			}
			io.ReadAll(res.Body)
			res.Body.Close()
		}()
	}
	<-entered
	<-entered

	// Third request must block on the semaphore and abort cleanly when its context expires.
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	if _, err := client.Do(req); err == nil {
		t.Fatal("third concurrent request bypassed semaphore")
	}

	close(release)
	wg.Wait()
	if maxSeen.Load() > 2 {
		t.Fatalf("max concurrent in-flight = %d, want <= 2", maxSeen.Load())
	}
	if len(limited.sem) != 0 {
		t.Fatalf("semaphore leaked %d permits", len(limited.sem))
	}
}

func TestToolsPositiveCachePersistsAcrossStreetChanges(t *testing.T) {
	r, l := usesRig(t)
	var rock1 *objSpot
	var street2 string
	var rock2 *objSpot
	for st, spots := range sharedWorld.streets {
		for _, sp := range spots {
			if sp.kind != "rock" || sp.class == "rock_metal_1" {
				continue
			}
			if st == defaultStreet && rock1 == nil {
				rock1 = sp
			} else if st != defaultStreet && rock2 == nil {
				street2, rock2 = st, sp
			}
		}
		if rock1 != nil && rock2 != nil {
			break
		}
	}
	if rock1 == nil || rock2 == nil {
		t.Skip("need two streets with rocks")
	}

	l.give(1, "pick", 1)
	ada := r.player(1, "Ada", defaultStreet, rock1.x, rock1.y)
	r.act(ada, 1, rock1.id, "mine", nil)
	r.advance(0)
	r.only(ada, "obj_ok")
	if n := strings.Count(strings.Join(l.calls, ","), "has 1"); n != 1 {
		t.Fatalf("expected 1 ledger/has call, got %d (%v)", n, l.calls)
	}

	// Move to a different street within toolFresh: positive cache must still be used.
	r.now = r.now.Add(10 * time.Second)
	r.send(ada, map[string]any{"t": "join", "street": street2, "x": rock2.x, "y": rock2.y})
	r.drain(ada)
	r.act(ada, 2, rock2.id, "mine", nil)
	r.advance(0)
	r.only(ada, "obj_ok")
	if n := strings.Count(strings.Join(l.calls, ","), "has 1"); n != 1 {
		t.Fatalf("street change invalidated positive ledger/has cache: %d calls (%v)", n, l.calls)
	}

	// After toolFresh elapses, the cache expires and asks the ledger again.
	r.now = r.now.Add(toolFresh + time.Second)
	r.act(ada, 3, rock2.id, "mine", nil)
	r.advance(0)
	r.only(ada, "obj_ok")
	if n := strings.Count(strings.Join(l.calls, ","), "has 1"); n != 2 {
		t.Fatalf("expected 2 ledger/has calls after toolFresh, got %d (%v)", n, l.calls)
	}
}

func TestCreditsOutboxConcurrentAddAndCompactionRace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "credits.jsonl")
	o := journalledOutbox(t, &fakeCreditSite{answer: allDone}, path)

	var wg sync.WaitGroup
	// Writer goroutine continuously adding credits while flusher compacts.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < creditCompactAt+200; i++ {
			o.add(creditEvent{
				ID:   fmt.Sprintf("cr-q-race-%d", i),
				User: 7,
				Why:  "quoin",
				Got:  tradeGoods{Currants: 1, Items: []tradeItem{}},
			})
		}
	}()
	for i := 0; i < 60; i++ {
		o.flushOnce()
	}
	wg.Wait()
	for o.pending() > 0 {
		if _, err := o.flushOnce(); err != nil {
			t.Fatal(err)
		}
	}
	reopened := journalledOutbox(t, &fakeCreditSite{answer: down}, path)
	if reopened.pending() != 0 {
		t.Fatalf("reopened had %d pending credits", reopened.pending())
	}
}

func TestProofJournalPeriodicPruneAndAsyncCompactionRace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "proofs.jsonl")
	now := int64(1_800_000_000)
	p := newProofJournal(path, func() time.Time { return time.Unix(now, 0) })
	if !p.spend("ticket", "short", now+5, now) {
		t.Fatal("first spend failed")
	}
	// After expiry, re-spending the same key succeeds even before the periodic sweep runs.
	if !p.spend("ticket", "short", now+100, now+10) {
		t.Fatal("expired proof should be spendable again")
	}
	// Concurrent spends triggering async compaction must be race-free.
	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < proofsCompactAt/4+50; i++ {
				p.spend("ticket", fmt.Sprintf("g%d-%d", g, i), now+500, now+10)
			}
		}(g)
	}
	wg.Wait()
	q := newProofJournal(path, func() time.Time { return time.Unix(now+10, 0) })
	if q.spend("ticket", "short", now+100, now+10) {
		t.Fatal("reopened journal forgot live proof after async compaction")
	}
}

func TestDebouncedOweSaveFlushesOnShutdown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "owed.json")
	wasPath := oweFileForTest
	wasDebounce := stateSaveDebounce
	oweFileForTest = path
	stateSaveDebounce = 500 * time.Millisecond
	defer func() {
		oweFileForTest = wasPath
		stateSaveDebounce = wasDebounce
	}()

	saved := modules
	modules = nil
	h := NewHub(func() time.Time { return time.Unix(1_800_000_000, 0) })
	modules = saved
	h.afterFunc = func(d time.Duration, fn func()) func() bool {
		return func() bool { return true } // timer does not fire on its own
	}

	h.mu.Lock()
	h.OweLocked(7, "radiate_done", "deb-1", map[string]any{"rad": "deb-1"})
	h.mu.Unlock()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected debounced save not to write immediately, stat err=%v", err)
	}

	h.Shutdown()
	flushStateWrites(path)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("Shutdown did not flush debounced owed save: %v", err)
	}
	var st map[int64][]oweEntry
	if err := json.Unmarshal(raw, &st); err != nil || len(st[7]) != 1 || st[7][0].ID != "radiate_done:deb-1" {
		t.Fatalf("unexpected flushed owed state: %s (%v)", raw, err)
	}
}

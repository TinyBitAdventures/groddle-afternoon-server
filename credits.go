package main

// Server outcomes as signed credits (G335 slice 3). What this server decides
// a player gets, it tells the site's ledger (groddle-afternoon-site
// src/LedgerCredits.php), so the player's next save can show it outside the
// earning budget:
//
//   - quoins.go: a currants quoin's grab, its benefit times the grabber's
//     multiplier (items/quoin.js 161-174; the multiplier as the client reports
//     it, at most what the ticket's level could have bought, quoinMultCeiling,
//     and never past the source's quoin_capacity_limit 100, config_base.js:252),
//     while the grabber has grabbed fewer than quoinCreditDaily quoins this
//     game day; and that grab's currants shards (quoin.js 107-118), each
//     receiver's first quoinCreditDaily of the game day.
//   - races.go: the winner's 100 currants (players/inc_games.js:1374
//     games_end_race, :1574 games_end_quoin_grab).
//   - objects.go: what a player takes from a shared rock, tree, Wood Tree or
//     resource node, as item counts (objCredit).
//   - rook.go: nothing. Every share of a Rook fight is iMG, energy, mood or
//     favor (rook_you), none of which the ledger holds.
//   - verbs.go: the 250 currants a Charades guess wins (main.js:1782).
//   - connected time (G335 slice 4, Austin 2026-10-28): each character's
//     minutes connected to this server, as "online" events with no goods
//     and the interval they cover, {"from":unix,"to":unix}. The site's
//     earning budget refills from these minutes at its rate
//     (src/LedgerCredits.php, Ledger::addOnline), not on the wall clock, so
//     an account nobody plays earns nothing. A connected character's time
//     is reported every onlineEvery and when it goes offline (a socket
//     replaced by a new one is the same session), and on shutdown, so a
//     deploy's restart loses none of it; the events go through the outbox
//     and its journal like every credit (at least once, the same ids), and
//     the site credits each second once (it keeps the end of the last
//     interval it took per character and counts only what lies after it).
//     A crash (no shutdown hook) loses at most the last onlineEvery.
//
// The call, signed as ledger.go signs (X-Groddle-Service over the body):
//
//	POST <site>/wp-json/groddle/v1/ledger/credits
//	     {"credits":[{"id":"cr-q-…","user":7,"why":"quoin","got":Goods,"at":1730000000},…]}  at most creditBatch
//	     200 {"done":["cr-q-…",…]}   every id the site has recorded, now or before, or will never take
//
// Idempotent per event id: the site keeps each id once, so sending one again
// (a lost answer, a retry) changes nothing. Delivery is at least once while
// this process runs: events wait in the outbox, oldest first, and a batch
// that gets no answer (the site down, a 5xx, a timeout) is sent again after a
// backoff that doubles from creditBackoffMin to creditBackoffMax, until the
// site answers. An id leaves the outbox only once the site names it done.
// The outbox holds at most creditQueueMax events; past that the oldest are
// dropped (logged).
//
// Across a restart of this server the outbox is kept: every event is
// written to a journal (-credits-file, default realtime-credits.jsonl beside
// -secret-file; off: memory only) as it is queued, one {"add":event} line,
// and each answer the site gives is a {"done":[ids]} line. A restart replays
// the journal and sends what the site has not named done, with the same ids,
// so nothing is lost and nothing is credited twice. Adds are written without
// an fsync (they happen under the hub lock, and what a process writes
// survives the process: a deploy's restart or a crash); the done lines,
// written off the hub lock, are synced. The journal is rewritten down to
// what still waits once it is creditCompactAt lines long, and when it is
// opened. A torn last line (a crash mid-write) is skipped. Past
// creditQueueMax the oldest events are dropped (logged): a credit lost so
// never reaches the site, and the player's save shows the outcome anyway, so
// the site pays for it from the earning budget as before slice 3: nothing is
// minted twice and nothing leaves the player's pack.
//
// Without the site's ledger (-trade-ledger off, no -ledger-url, tests) the
// module offers its hook but sends nothing.

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	ledgerRouteCredits = "/groddle/v1/ledger/credits"
	creditBatch        = 50
	creditGather       = 250 * time.Millisecond // a grab and its shards go in one call
	creditBackoffMin   = time.Second
	creditBackoffMax   = time.Minute
	creditQueueMax     = 20_000
	creditCompactAt    = 2000 // journal lines before it is rewritten to what still waits

	// quoinCreditDaily: the most quoins a player can collect in a game day,
	// 100 + 5 * 10 with daily_quoin_limit_5 (js/quoins.js quoinDailyLimitFor;
	// players/inc_stats.js:22 quoins_today top). Grabs past it in one game
	// day are not credited; the client's own limit stops it applying them.
	quoinCreditDaily = 150

	// raceWinCurrants: players/inc_games.js:1374 and :1574 stats_add_currants(100).
	raceWinCurrants = 100
)

var creditsFileFlag = flag.String("credits-file", "", "file that keeps the credits the site's ledger has not taken yet, so a restart sends them (default: realtime-credits.jsonl beside -secret-file; off: memory only)")

// creditsFileForTest lets a test give the module a journal; under go test the flag is ignored.
var creditsFileForTest string

// The why of each credit, and the letter its id carries (charades: verbs.go, a Charades guess's 250 currants;
// online: connected time, which carries no goods, sent by the module itself, never through add).
// garden: crops owed by mail from plots the gardens' layout no longer has (gardens_payout.go, G940).
// hall_goal: a Giant's Request reward or a mystery seed's share, owed by mail (hall_goals.go owe, #1166).
// cracker: a pulled Glitchmas Cracker's prizes, the puller's toy and the helper's joke or fun fact (cracker.go, #1257).
var creditWhy = map[string]string{"quoin": "q", "shard": "s", "race": "r", "take": "t", "charades": "c", "online": "o", "garden": "g", "hall_goal": "hg", "cracker": "k"}

// creditPutPrefixes: the id prefixes put accepts for a why whose callers make more than one kind of
// id (hall goals: cr-hgr- for a request's reward, cr-hgs- for a seed's share). Any other why takes
// cr-<its letter>-.
var creditPutPrefixes = map[string][]string{"hall_goal": {"cr-hgr-", "cr-hgs-"}}

// creditIDFits: id carries the prefix put takes for why.
func creditIDFits(id, why, letter string) bool {
	if ps, ok := creditPutPrefixes[why]; ok {
		for _, p := range ps {
			if strings.HasPrefix(id, p) {
				return true
			}
		}
		return false
	}
	return strings.HasPrefix(id, "cr-"+letter+"-")
}

const (
	// onlineEvery: how often a connected character's time goes to the site.
	onlineEvery = time.Minute
	// onlineMin: shorter than this is not sent (a socket that came and went).
	onlineMin = time.Second
)

// creditEvent is one outcome for one player.
type creditEvent struct {
	ID   string     `json:"id"`
	User int64      `json:"user"`
	Why  string     `json:"why"`
	Got  tradeGoods `json:"got"`
	At   int64      `json:"at"`
	// online: the connected interval, unix seconds.
	From int64 `json:"from,omitempty"`
	To   int64 `json:"to,omitempty"`
}

// creditSite is the site's ledger as credits use it: one call, no retries of its own.
type creditSite interface {
	credits(batch []creditEvent) (done []string, err error)
}

func (l *httpLedger) credits(batch []creditEvent) ([]string, error) {
	body, _ := json.Marshal(map[string]any{"credits": batch})
	var nb [8]byte
	rand.Read(nb[:])
	req, err := http.NewRequest(http.MethodPost, l.base+"/wp-json"+ledgerRouteCredits, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Groddle-Service", signService(l.secret, http.MethodPost, ledgerRouteCredits, l.now().Unix(), hex.EncodeToString(nb[:]), body))
	res, err := l.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	var a struct {
		Done []string `json:"done"`
	}
	if res.StatusCode != http.StatusOK || json.Unmarshal(raw, &a) != nil || a.Done == nil {
		return nil, fmt.Errorf("HTTP %d: %.200s", res.StatusCode, raw)
	}
	return a.Done, nil
}

// —— The outbox ——

type creditOutbox struct {
	site  creditSite
	sleep func(time.Duration)

	flushMu     sync.Mutex // serializes flushOnce so journal.f stays open during off-lock Sync/compact
	mu          sync.Mutex
	queue       []creditEvent
	dropped     int
	wake        chan struct{}
	journal     *creditJournal // nil: memory only
	compacting  bool
	compactAdds []creditEvent

	// Async journal writer (enabled in production by startJournalWriter): add/flushOnce only
	// touch memory under o.mu while one background goroutine batches writes, syncs and compactions.
	jAsync   bool
	jPending []creditLine
	jWake    chan struct{}
	jStop    bool
	jDone    chan struct{}
}

func newCreditOutbox(site creditSite) *creditOutbox {
	return &creditOutbox{site: site, sleep: time.Sleep, wake: make(chan struct{}, 1)}
}

// startJournalWriter moves journal disk writes and compaction off add()/flushOnce() onto a single
// background goroutine so callers (such as Hub.Handle / credits.tick under h.mu) never block on I/O.
func (o *creditOutbox) startJournalWriter() {
	o.mu.Lock()
	if o.jAsync || o.journal == nil {
		o.mu.Unlock()
		return
	}
	o.jAsync = true
	o.jWake = make(chan struct{}, 1)
	o.jDone = make(chan struct{})
	o.mu.Unlock()
	go o.runJournal()
}

// closeJournal drains any queued journal lines to disk and fsyncs before shutdown exits.
func (o *creditOutbox) closeJournal() {
	o.mu.Lock()
	if !o.jAsync {
		o.mu.Unlock()
		return
	}
	o.jStop = true
	done := o.jDone
	wake := o.jWake
	o.mu.Unlock()
	select {
	case wake <- struct{}{}:
	default:
	}
	<-done
}

func (o *creditOutbox) addLocked(ev creditEvent) {
	if len(o.queue) >= creditQueueMax {
		o.queue = o.queue[1:]
		o.dropped++
		if o.dropped == 1 || o.dropped%1000 == 0 {
			log.Printf("credits: the outbox is full, %d oldest dropped (their outcomes go through the budget)", o.dropped)
		}
	}
	o.queue = append(o.queue, ev)
	if o.journal != nil {
		if o.jAsync {
			e := ev
			o.jPending = append(o.jPending, creditLine{Add: &e})
		} else {
			if err := o.journal.write(creditLine{Add: &ev}, false); err != nil {
				log.Printf("credits journal: %v (credit %s kept in memory only)", err, ev.ID)
			}
			if o.compacting {
				o.compactAdds = append(o.compactAdds, ev)
			}
		}
	}
}

// add queues one event (any goroutine; it never blocks on the site).
func (o *creditOutbox) add(ev creditEvent) {
	o.mu.Lock()
	o.addLocked(ev)
	wakeJ := o.jAsync
	jWake := o.jWake
	o.mu.Unlock()
	if wakeJ {
		select {
		case jWake <- struct{}{}:
		default:
		}
	}
	select {
	case o.wake <- struct{}{}:
	default:
	}
}

// addBatch queues several events under a single lock acquisition (used by credits.tick / shutdown).
func (o *creditOutbox) addBatch(evs []creditEvent) {
	if len(evs) == 0 {
		return
	}
	o.mu.Lock()
	for _, ev := range evs {
		o.addLocked(ev)
	}
	wakeJ := o.jAsync
	jWake := o.jWake
	o.mu.Unlock()
	if wakeJ {
		select {
		case jWake <- struct{}{}:
		default:
		}
	}
	select {
	case o.wake <- struct{}{}:
	default:
	}
}

func (o *creditOutbox) runJournal() {
	defer close(o.jDone)
	j := o.journal
	for {
		o.mu.Lock()
		batch := o.jPending
		o.jPending = nil
		stop := o.jStop
		o.mu.Unlock()

		if len(batch) > 0 {
			needSync := false
			w := bufio.NewWriter(j.f)
			var err error
			for _, l := range batch {
				if len(l.Done) > 0 {
					needSync = true
				}
				b, merr := json.Marshal(l)
				if merr != nil {
					if err == nil {
						err = merr
					}
					continue
				}
				if _, werr := w.Write(append(b, '\n')); werr != nil && err == nil {
					err = werr
				}
				j.lines++
			}
			if err == nil {
				err = w.Flush()
			}
			if err != nil {
				log.Printf("credits journal: %v", err)
			} else if j.lines >= creditCompactAt {
				// Snapshot queue and clear pending lines atomically under o.mu; everything
				// queued after this point lands in o.jPending and is appended after rename.
				o.mu.Lock()
				snap := append([]creditEvent(nil), o.queue...)
				o.jPending = nil
				o.mu.Unlock()
				if cerr := j.rewrite(snap); cerr != nil {
					log.Printf("credits journal: %v", cerr)
				}
			} else if needSync || stop {
				if serr := j.f.Sync(); serr != nil {
					log.Printf("credits journal: %v", serr)
				}
			}
		} else if stop {
			if j.f != nil {
				_ = j.f.Sync()
			}
			return
		}

		if stop {
			o.mu.Lock()
			more := len(o.jPending) > 0
			o.mu.Unlock()
			if !more {
				return
			}
			continue
		}
		<-o.jWake
	}
}

func (o *creditOutbox) pending() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.queue)
}

// flushOnce sends the oldest batch and takes what the site names done out of
// the outbox. It returns how many are still waiting, and the error when the
// site gave no answer (the batch stays, to be sent again).
func (o *creditOutbox) flushOnce() (int, error) {
	o.flushMu.Lock()
	defer o.flushMu.Unlock()
	o.mu.Lock()
	n := min(len(o.queue), creditBatch)
	batch := append([]creditEvent(nil), o.queue[:n]...)
	o.mu.Unlock()
	if n == 0 {
		return 0, nil
	}
	done, err := o.site.credits(batch)
	if err != nil {
		return o.pending(), err
	}
	gone := make(map[string]bool, len(done))
	for _, id := range done {
		gone[id] = true
	}
	var doneBytes []byte
	if len(done) > 0 {
		doneBytes, _ = json.Marshal(creditLine{Done: done})
		doneBytes = append(doneBytes, '\n')
	}
	o.mu.Lock()
	kept := o.queue[:0]
	for _, ev := range o.queue {
		if !gone[ev.ID] {
			kept = append(kept, ev)
		}
	}
	o.queue = kept
	left := len(o.queue)
	var syncFile *os.File
	var compactPath string
	var compactSnap []creditEvent
	var wakeJ bool
	var jWake chan struct{}
	if o.journal != nil && len(done) > 0 {
		if o.jAsync {
			o.jPending = append(o.jPending, creditLine{Done: done})
			wakeJ = true
			jWake = o.jWake
		} else {
			if err := o.journal.writeRaw(doneBytes); err != nil {
				log.Printf("credits journal: %v", err)
			} else {
				syncFile = o.journal.f
			}
			if o.journal.lines >= creditCompactAt {
				compactPath = o.journal.path
				compactSnap = append([]creditEvent(nil), o.queue...)
				o.compacting = true
				o.compactAdds = nil
			}
		}
	}
	o.mu.Unlock()
	if wakeJ {
		select {
		case jWake <- struct{}{}:
		default:
		}
	}
	if compactPath != "" {
		if err := o.compactJournal(compactPath, compactSnap); err != nil {
			log.Printf("credits journal: %v", err)
		}
	} else if syncFile != nil {
		if err := syncFile.Sync(); err != nil {
			log.Printf("credits journal: %v", err)
		}
	}
	if len(gone) == 0 {
		// An answer that took none of them: keep them, but say so (a site that
		// refuses the shape would otherwise be retried in silence).
		return left, fmt.Errorf("the site took none of %d", n)
	}
	return left, nil
}

// compactJournal rewrites the journal to snap off o.mu (including fsync), then briefly acquires
// o.mu to append any events queued during compaction and atomically swap the file handle.
func (o *creditOutbox) compactJournal(path string, snap []creditEvent) error {
	clearCompacting := func() {
		o.mu.Lock()
		o.compacting = false
		o.compactAdds = nil
		o.mu.Unlock()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		clearCompacting()
		return err
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		clearCompacting()
		return err
	}
	w := bufio.NewWriter(f)
	for i := range snap {
		b, _ := json.Marshal(creditLine{Add: &snap[i]})
		if _, werr := w.Write(append(b, '\n')); werr != nil && err == nil {
			err = werr
		}
	}
	if err == nil {
		err = w.Flush()
	}
	if err == nil {
		err = f.Sync()
	}
	if err != nil {
		f.Close()
		os.Remove(tmp)
		clearCompacting()
		return err
	}
	o.mu.Lock()
	delta := o.compactAdds
	for i := range delta {
		b, _ := json.Marshal(creditLine{Add: &delta[i]})
		if _, werr := f.Write(append(b, '\n')); werr != nil && err == nil {
			err = werr
		}
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	var oldF *os.File
	if err == nil && o.journal != nil {
		oldF = o.journal.f
		o.journal.f = f
		o.journal.lines = len(snap) + len(delta)
	}
	o.compacting = false
	o.compactAdds = nil
	o.mu.Unlock()
	if err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if oldF != nil {
		oldF.Close()
	}
	return nil
}

// run sends batches for as long as the process lives: after a wake it waits
// creditGather for more, then sends until the outbox is empty, backing off
// while the site does not answer.
func (o *creditOutbox) run() {
	backoff := creditBackoffMin
	for range o.wake {
		o.sleep(creditGather)
		for {
			left, err := o.flushOnce()
			if err != nil {
				log.Printf("credits: %v (%d waiting, again in %s)", err, left, backoff)
				o.sleep(backoff)
				backoff = min(2*backoff, creditBackoffMax)
				continue
			}
			backoff = creditBackoffMin
			if left == 0 {
				break
			}
		}
	}
}

// —— The journal ——

// creditLine is one line of the journal: an event queued, or the ids the site named done.
type creditLine struct {
	Add  *creditEvent `json:"add,omitempty"`
	Done []string     `json:"done,omitempty"`
}

type creditJournal struct {
	path  string
	f     *os.File
	lines int
}

// openCreditJournal replays a journal (a missing file is an empty one) and
// rewrites it down to the events still waiting, oldest first, at most
// creditQueueMax (the newest kept).
func openCreditJournal(path string) (*creditJournal, []creditEvent, error) {
	var queue []creditEvent
	at := map[string]int{} // id -> index in queue, -1 once done
	f, err := os.Open(path)
	if err == nil {
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64*1024), 1<<20)
		bad := 0
		for sc.Scan() {
			var l creditLine
			if json.Unmarshal(sc.Bytes(), &l) != nil {
				bad++ // a torn last line from a crash
				continue
			}
			if ev := l.Add; ev != nil && ev.ID != "" && ev.User > 0 {
				if _, seen := at[ev.ID]; !seen {
					if ev.Got.Items == nil {
						ev.Got.Items = []tradeItem{}
					}
					at[ev.ID] = len(queue)
					queue = append(queue, *ev)
				}
			}
			for _, id := range l.Done {
				if i, ok := at[id]; ok && i >= 0 {
					queue[i].ID = ""
				}
				at[id] = -1
			}
		}
		f.Close()
		if err := sc.Err(); err != nil {
			return nil, nil, err
		}
		if bad > 0 {
			log.Printf("credits journal %s: %d lines did not read (skipped)", path, bad)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, nil, err
	}
	kept := queue[:0]
	for _, ev := range queue {
		if ev.ID != "" {
			kept = append(kept, ev)
		}
	}
	if len(kept) > creditQueueMax {
		log.Printf("credits journal %s: %d waiting, the oldest %d dropped (their outcomes go through the budget)", path, len(kept), len(kept)-creditQueueMax)
		kept = kept[len(kept)-creditQueueMax:]
	}
	j := &creditJournal{path: path}
	if err := j.rewrite(kept); err != nil {
		return nil, nil, err
	}
	return j, kept, nil
}

// rewrite replaces the file with one add line per event still waiting (a temp file and a rename).
func (j *creditJournal) rewrite(queue []creditEvent) error {
	if err := os.MkdirAll(filepath.Dir(j.path), 0o700); err != nil {
		return err
	}
	tmp := j.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	for i := range queue {
		b, _ := json.Marshal(creditLine{Add: &queue[i]})
		w.Write(append(b, '\n'))
	}
	err = w.Flush()
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if err := os.Rename(tmp, j.path); err != nil {
		return err
	}
	if j.f != nil {
		j.f.Close()
	}
	j.f, err = os.OpenFile(j.path, os.O_APPEND|os.O_WRONLY, 0o600)
	j.lines = len(queue)
	return err
}

func (j *creditJournal) writeRaw(b []byte) error {
	if j.f == nil {
		return errors.New("journal closed")
	}
	if _, err := j.f.Write(b); err != nil {
		return err
	}
	j.lines++
	return nil
}

func (j *creditJournal) write(l creditLine, sync bool) error {
	if j.f == nil {
		return errors.New("journal closed")
	}
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	if err := j.writeRaw(append(b, '\n')); err != nil {
		return err
	}
	if sync {
		return j.f.Sync()
	}
	return nil
}

// journalled gives the outbox a journal at path ("" leaves it in memory only)
// and queues what the journal kept; the run loop is woken for them.
func (o *creditOutbox) journalled(path string) error {
	if path == "" {
		return nil
	}
	j, kept, err := openCreditJournal(path)
	if err != nil {
		return err
	}
	o.mu.Lock()
	o.journal = j
	o.queue = append(kept, o.queue...)
	n := len(o.queue)
	o.mu.Unlock()
	if n > 0 {
		log.Printf("credits journal %s: %d credits from before the restart to send", path, n)
		select {
		case o.wake <- struct{}{}:
		default:
		}
	}
	return nil
}

// —— The module ——

type credits struct {
	h    *Hub
	out  *creditOutbox // nil: no site ledger, nothing is sent
	boot string
	seq  uint64

	online   map[int64]time.Time // a connected character: the start of its time not yet sent
	tickStop func() bool
}

func init() { modules = append(modules, newCredits) }

func newCredits(h *Hub) Module {
	var b [4]byte
	rand.Read(b[:])
	m := &credits{h: h, boot: hex.EncodeToString(b[:]), online: map[int64]time.Time{}}
	if !testing.Testing() {
		if site, _ := newLedgerFromFlags(); site != nil {
			if hl, ok := site.(*httpLedger); ok {
				m.out = newCreditOutbox(hl)
				path := statePath(creditsFileForTest, creditsFileFlag, "realtime-credits.jsonl")
				if err := m.out.journalled(path); err != nil {
					log.Printf("credits journal %s: %v (credits are kept in memory only)", path, err)
				}
				m.out.startJournalWriter()
				go m.out.run()
			}
		}
	}
	return m
}

func (m *credits) Register(r *Registry) {
	r.Provide("credits.add", m.add)
	r.Provide("credits.put", m.put)
	r.OnConnect(m.connected)
	r.OnDisconnect(m.disconnected)
	r.OnShutdown(m.flushOnline)
}

// —— Connected time ——

// connected starts a character's time (a replaced socket goes on with the same start).
func (m *credits) connected(cl *Client) {
	if m.out == nil {
		return
	}
	if _, on := m.online[cl.ID()]; !on {
		m.online[cl.ID()] = m.h.Now()
	}
	if m.tickStop == nil {
		m.tickStop = m.h.After(onlineEvery, m.tick)
	}
}

// disconnected sends what is left of the character's time.
func (m *credits) disconnected(cl *Client) {
	from, on := m.online[cl.ID()]
	if !on {
		return
	}
	delete(m.online, cl.ID())
	m.addOnline(cl.ID(), from, m.h.Now())
}

// tick sends every connected character's time since the last tick.
func (m *credits) tick() {
	m.tickStop = nil
	now := m.h.Now()
	if m.out != nil {
		evs := make([]creditEvent, 0, len(m.online))
		for id, from := range m.online {
			if ev, ok := m.onlineEvent(id, from, now); ok {
				evs = append(evs, ev)
				m.online[id] = now
			}
		}
		m.out.addBatch(evs)
	}
	if len(m.online) > 0 {
		m.tickStop = m.h.After(onlineEvery, m.tick)
	}
}

// flushOnline (shutdown) sends everyone's time up to now; a restart starts each again on connect.
func (m *credits) flushOnline() {
	now := m.h.Now()
	if m.out != nil {
		evs := make([]creditEvent, 0, len(m.online))
		for id, from := range m.online {
			if ev, ok := m.onlineEvent(id, from, now); ok {
				evs = append(evs, ev)
			}
		}
		m.out.addBatch(evs)
		m.out.closeJournal()
	}
	m.online = map[int64]time.Time{}
	if m.tickStop != nil {
		m.tickStop()
		m.tickStop = nil
	}
}

// onlineEvent builds one connected-time event; false when it was too short to send.
func (m *credits) onlineEvent(user int64, from, to time.Time) (creditEvent, bool) {
	if m.out == nil || user <= 0 || to.Sub(from) < onlineMin {
		return creditEvent{}, false
	}
	m.seq++
	return creditEvent{ID: "cr-o-" + m.boot + "-" + strconv.FormatUint(m.seq, 36), User: user, Why: "online", Got: tradeGoods{Items: []tradeItem{}}, At: to.Unix(), From: from.Unix(), To: to.Unix()}, true
}

// addOnline queues one interval of connected time; false when it was too short to send (it keeps its start).
func (m *credits) addOnline(user int64, from, to time.Time) bool {
	ev, ok := m.onlineEvent(user, from, to)
	if !ok {
		return false
	}
	m.out.add(ev)
	return true
}

// add records one outcome: its id is cr-<why letter>-<this process>-<n>,
// unique to the event, so a resend is the same id. Returns the id, or ""
// when nothing is sent (no ledger, nothing of value).
func (m *credits) add(user int64, why string, got tradeGoods) string {
	letter, ok := creditWhy[why]
	if m.out == nil || !ok || why == "online" || user <= 0 || got.Currants < 0 || got.empty() {
		return ""
	}
	m.seq++
	ev := creditEvent{ID: "cr-" + letter + "-" + m.boot + "-" + strconv.FormatUint(m.seq, 36), User: user, Why: why, Got: got, At: m.h.Now().Unix()}
	if ev.Got.Items == nil {
		ev.Got.Items = []tradeItem{}
	}
	m.out.add(ev)
	return ev.ID
}

// put records one outcome under an id its caller made (cr-<why letter>-…, the same for the same
// outcome across restarts: gardens_payout.go), so a resend after a restart is the same id and the
// site takes it once. False when nothing is queued (no ledger, a bad id, nothing of value): the
// caller keeps it.
func (m *credits) put(id string, user int64, why string, got tradeGoods) bool {
	letter, ok := creditWhy[why]
	if m.out == nil || !ok || why == "online" || user <= 0 || got.Currants < 0 || got.empty() || !creditIDRe.MatchString(id) || !creditIDFits(id, why, letter) {
		return false
	}
	if got.Items == nil {
		got.Items = []tradeItem{}
	}
	m.out.add(creditEvent{ID: id, User: user, Why: why, Got: got, At: m.h.Now().Unix()})
	return true
}

// creditIDRe is the site's credit id (src/LedgerCredits.php id): cr- and at most 37 of a-z, 0-9, -.
var creditIDRe = regexp.MustCompile(`^cr-[a-z0-9-]{1,37}$`)

// creditLocked hands the site one server outcome for a player, when the
// credits module runs (a hub built without it credits nothing). Under the hub lock.
func creditLocked(h *Hub, user int64, why string, got tradeGoods) {
	if fn, ok := h.ProvidedLocked("credits.add").(func(int64, string, tradeGoods) string); ok {
		fn(user, why, got)
	}
}

// creditItem is n of one class as goods (nothing at or under zero).
func creditItem(c string, n int) tradeGoods {
	if c == "" || n <= 0 {
		return tradeGoods{}
	}
	return tradeGoods{Items: []tradeItem{{C: c, N: n}}}
}

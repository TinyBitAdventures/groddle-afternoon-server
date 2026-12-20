package main

// One-use proofs outlive a restart (G335 slice 5). The site signs short-lived
// proofs that this server accepts once: a connect ticket (ticket.go, jti, 60
// s), a buddy add's "added you" (buddies.go, n, two minutes), a house key's
// tell (homes.go, n) and a tend claim (homes_help.go, n). Each kept the ids it
// had spent in memory, so a restart within a proof's life (a deploy) would
// have taken the same proof again. Now every spend goes through one journal,
// -proofs-file (default realtime-proofs.jsonl beside -secret-file; off:
// memory only), as persist.go's other state files do: one {"k":kind,"n":id,
// "exp":unix} line appended per spend, read back on start with the expired
// ones left out, and rewritten down to the live ones once it is
// proofsCompactAt lines long. Lines are written without an fsync, as the
// credits journal's adds are (what a process writes survives the process: a
// deploy's restart or a crash). A torn last line is skipped.

import (
	"bufio"
	"encoding/json"
	"flag"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	proofsCompactAt  = 4000
	proofsPruneEvery = 60 // seconds between expired-entry sweeps
)

var proofsFileFlag = flag.String("proofs-file", "", "file that keeps the one-use proofs already spent (tickets, buddy adds, house keys, tend claims), so a restart refuses them again (default: realtime-proofs.jsonl beside -secret-file; off: memory only)")

// proofsFileForTest lets a test give the journal a file; under go test the flag is ignored.
var proofsFileForTest string

type proofLine struct {
	K   string `json:"k"`
	N   string `json:"n"`
	Exp int64  `json:"exp"`
}

// proofJournal is the spent proofs, by kind and id, until each expires.
type proofJournal struct {
	mu          sync.Mutex
	path        string // "": memory only
	f           *os.File
	lines       int
	spent       map[string]int64 // kind + "\x00" + id -> exp
	prunedAt    int64
	compacting  bool
	compactAdds []proofLine
	now         func() time.Time
}

var proofCompacts struct {
	mu   sync.Mutex
	cond *sync.Cond
	busy map[string]int
}

func init() {
	proofCompacts.busy = map[string]int{}
	proofCompacts.cond = sync.NewCond(&proofCompacts.mu)
}

func beginProofCompact(path string) {
	proofCompacts.mu.Lock()
	proofCompacts.busy[path]++
	proofCompacts.mu.Unlock()
}

func endProofCompact(path string) {
	proofCompacts.mu.Lock()
	proofCompacts.busy[path]--
	if proofCompacts.busy[path] <= 0 {
		delete(proofCompacts.busy, path)
	}
	proofCompacts.cond.Broadcast()
	proofCompacts.mu.Unlock()
}

// waitProofCompacts waits until any background proof compaction for path ("" for all) finishes.
func waitProofCompacts(path string) {
	proofCompacts.mu.Lock()
	defer proofCompacts.mu.Unlock()
	for {
		if path == "" {
			if len(proofCompacts.busy) == 0 {
				return
			}
		} else if proofCompacts.busy[path] == 0 {
			return
		}
		proofCompacts.cond.Wait()
	}
}

var (
	theProofsOnce sync.Once
	theProofs     *proofJournal
)

// sharedProofs is the process's journal: the file under the flag, memory only under go test.
func sharedProofs() *proofJournal {
	if testing.Testing() && proofsFileForTest == "" {
		return newProofJournal("", time.Now)
	}
	theProofsOnce.Do(func() {
		theProofs = newProofJournal(statePath(proofsFileForTest, proofsFileFlag, "realtime-proofs.jsonl"), time.Now)
	})
	return theProofs
}

func newProofJournal(path string, now func() time.Time) *proofJournal {
	p := &proofJournal{path: path, spent: map[string]int64{}, now: now}
	if path == "" {
		return p
	}
	waitProofCompacts(path)
	if f, err := os.Open(path); err == nil {
		sc := bufio.NewScanner(f)
		at := now().Unix()
		for sc.Scan() {
			var l proofLine
			if json.Unmarshal(sc.Bytes(), &l) != nil || l.K == "" || l.N == "" || l.Exp < at {
				continue
			}
			p.spent[l.K+"\x00"+l.N] = l.Exp
		}
		f.Close()
	} else if !os.IsNotExist(err) {
		log.Printf("proofs %s: %v (kept in memory only)", path, err)
		p.path = ""
		return p
	}
	if err := p.rewriteLocked(); err != nil {
		log.Printf("proofs %s: %v (kept in memory only)", path, err)
		p.path = ""
	} else if len(p.spent) > 0 {
		log.Printf("proofs %s: %d one-use proofs still live after the restart", path, len(p.spent))
	}
	return p
}

// liveIDs is the ids of kind not yet expired by now (unix seconds): homes.go reads its key changes back
// from them, so a key taken back stays taken back across a restart.
func (p *proofJournal) liveIDs(kind string, now int64) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []string
	pre := kind + "\x00"
	for k, e := range p.spent {
		if e >= now && strings.HasPrefix(k, pre) {
			out = append(out, k[len(pre):])
		}
	}
	return out
}

func (p *proofJournal) pruneLocked(now int64) {
	for k, e := range p.spent {
		if e < now {
			delete(p.spent, k)
		}
	}
	p.prunedAt = now
}

// spend takes proof id of kind once: true the first time, false when it was spent before and
// has not expired by now (the caller's clock, unix seconds). exp is the proof's own expiry.
func (p *proofJournal) spend(kind, id string, exp, now int64) bool {
	p.mu.Lock()
	key := kind + "\x00" + id
	if e, seen := p.spent[key]; seen && e >= now {
		p.mu.Unlock()
		return false
	}
	if p.prunedAt == 0 {
		p.prunedAt = now
	} else if now-p.prunedAt >= proofsPruneEvery || now < p.prunedAt {
		p.pruneLocked(now)
	}
	p.spent[key] = exp
	var snap []proofLine
	var compactPath string
	if p.f != nil {
		line := proofLine{K: kind, N: id, Exp: exp}
		b, _ := json.Marshal(line)
		if _, err := p.f.Write(append(b, '\n')); err != nil {
			log.Printf("proofs %s: %v", p.path, err)
		}
		p.lines++
		if p.compacting {
			p.compactAdds = append(p.compactAdds, line)
		} else if p.lines >= proofsCompactAt {
			p.pruneLocked(now)
			snap = make([]proofLine, 0, len(p.spent))
			for sk, se := range p.spent {
				k, n, _ := cutNul(sk)
				snap = append(snap, proofLine{K: k, N: n, Exp: se})
			}
			p.compacting = true
			p.compactAdds = nil
			compactPath = p.path
			beginProofCompact(compactPath)
		}
	}
	p.mu.Unlock()
	if compactPath != "" {
		go p.compactAsync(compactPath, snap)
	}
	return true
}

// compactAsync writes snap to a temp file and fsyncs it off p.mu (and off h.mu), then briefly
// takes p.mu to append spends recorded during compaction and atomically swap the journal file.
func (p *proofJournal) compactAsync(path string, snap []proofLine) {
	defer endProofCompact(path)
	clearCompacting := func() {
		p.mu.Lock()
		p.compacting = false
		p.compactAdds = nil
		p.mu.Unlock()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		log.Printf("proofs %s: %v", path, err)
		clearCompacting()
		return
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		log.Printf("proofs %s: %v", path, err)
		clearCompacting()
		return
	}
	w := bufio.NewWriter(f)
	for i := range snap {
		b, _ := json.Marshal(snap[i])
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
		log.Printf("proofs %s: %v", path, err)
		clearCompacting()
		return
	}
	p.mu.Lock()
	delta := p.compactAdds
	for i := range delta {
		b, _ := json.Marshal(delta[i])
		if _, werr := f.Write(append(b, '\n')); werr != nil && err == nil {
			err = werr
		}
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	var oldF *os.File
	if err == nil {
		oldF = p.f
		p.f = f
		p.lines = len(snap) + len(delta)
	}
	p.compacting = false
	p.compactAdds = nil
	p.mu.Unlock()
	if err != nil {
		f.Close()
		os.Remove(tmp)
		log.Printf("proofs %s: %v", path, err)
		return
	}
	if oldF != nil {
		oldF.Close()
	}
}

// rewriteLocked writes the live proofs to a fresh file and appends from there.
func (p *proofJournal) rewriteLocked() error {
	if p.f != nil {
		p.f.Close()
		p.f = nil
	}
	var buf []byte
	for key, exp := range p.spent {
		k, n, _ := cutNul(key)
		b, _ := json.Marshal(proofLine{K: k, N: n, Exp: exp})
		buf = append(append(buf, b...), '\n')
	}
	if err := writeFileSynced(p.path, buf); err != nil {
		return err
	}
	f, err := os.OpenFile(p.path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	p.f, p.lines = f, len(p.spent)
	return nil
}

func cutNul(s string) (string, string, bool) {
	for i := 0; i < len(s); i++ {
		if s[i] == 0 {
			return s[:i], s[i+1:], true
		}
	}
	return s, "", false
}

package main

// The race record (ours, Austin 2026-12-31: "a page for you to see them"): how many races were played, by day
// and by course, for the administrators' console. The server kept no history of its races before this.
//
// It is counts only. No player, no name, no street and no time of day is ever written: a line is a day (UTC),
// what was run and how it ended.
//
//	kind   race      a Race Ticket's course (races.go)
//	       crowns    a round of the Game of Crowns (crowns.go), course it_game
//	       cubimal   a figure set racing on a street (cubimal_race.go), course cubimal
//	end    won       it finished
//	       off       somebody left, dropped or never pressed Click to Start, or the challenger took it back
//	       nobody    a challenge nobody answered in time
//	       asked     (races) the challenge asked everybody online (race_everybody.go); its own end is counted too
//	       far       (races) somebody on another street took it
//
// Where: -race-log-file (default realtime-race-log.jsonl beside -secret-file; off: memory only), append-only,
// one line an event:
//
//	{"since":"2026-12-31"}                                              the first line: the day the record began
//	{"d":"2026-12-31","k":"race","c":"canyon_run","e":"won","n":1}
//
// Read when the server starts and rewritten to one line a sum once it has grown, so it stays small for years.
//
// The site's signed call (GET groddle/v1/admin/races, src/AdminRaces.php):
//
//	POST /ws?call=race_log {"days":30}      1 to 400, today included
//	     200 {"status":"ok","since":"2026-12-31","days":30,"rows":[{"day","kind","course","won","off","nobody","asked","far"}]}

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"sort"
	"testing"
	"time"
)

const (
	raceLogDay     = "2006-01-02"
	raceLogMost    = 400 // days a call may ask for
	raceLogCompact = 500 // lines past the sums before the file is rewritten
)

var (
	raceLogFileFlag    = flag.String("race-log-file", "", "file that keeps how many races were played by day and course, counts only (default: realtime-race-log.jsonl beside -secret-file; off: memory only)")
	raceLogFileForTest string
)

func init() {
	modules = append(modules, newRaceLog)
	serviceHandlers["race_log"] = raceLogService
}

// raceLogKey is one sum: a day, what was run, how it ended.
type raceLogKey struct{ day, kind, course, end string }

type raceLogLine struct {
	Since  string `json:"since,omitempty"`
	Day    string `json:"d,omitempty"`
	Kind   string `json:"k,omitempty"`
	Course string `json:"c,omitempty"`
	End    string `json:"e,omitempty"`
	N      int    `json:"n,omitempty"`
}

type raceLog struct {
	h     *Hub
	path  string
	since string
	sums  map[raceLogKey]int
	lines int

	// Async append writer in production so noteRaceLocked never does file I/O under h.mu.
	ch   chan []byte
	done chan struct{}
}

func newRaceLog(h *Hub) Module {
	l := &raceLog{h: h, path: statePath(raceLogFileForTest, raceLogFileFlag, "realtime-race-log.jsonl"), sums: map[raceLogKey]int{}}
	l.load()
	if l.path != "" && !testing.Testing() {
		l.startWriter()
	}
	return l
}

func (l *raceLog) startWriter() {
	if l.ch != nil || l.path == "" {
		return
	}
	ch := make(chan []byte, 256)
	done := make(chan struct{})
	l.ch = ch
	l.done = done
	path := l.path
	go func() {
		defer close(done)
		for line := range ch {
			f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
			if err == nil {
				_, err = f.Write(line)
				for err == nil {
					select {
					case more, ok := <-ch:
						if !ok {
							_ = f.Close()
							return
						}
						_, err = f.Write(more)
					default:
						goto closeFile
					}
				}
			closeFile:
				if cerr := f.Close(); err == nil {
					err = cerr
				}
			}
			if err != nil {
				log.Printf("race log %s: %v", path, err)
			}
		}
	}()
}

func (l *raceLog) close() {
	if l.ch == nil {
		return
	}
	ch, done := l.ch, l.done
	l.ch = nil
	close(ch)
	<-done
}

func (l *raceLog) Register(r *Registry) {
	r.Provide("races.log", l)
	r.OnShutdown(l.close)
}

func (l *raceLog) today() string { return l.h.Now().UTC().Format(raceLogDay) }

// load reads the record; a line that does not parse (a write cut short) is passed over.
func (l *raceLog) load() {
	torn := false
	if l.path != "" {
		b, err := os.ReadFile(l.path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("race log %s: %v (memory only)", l.path, err)
			l.path = ""
		}
		torn = len(b) > 0 && b[len(b)-1] != '\n' // the next line would be lost at the end of a torn one
		sc := bufio.NewScanner(bytes.NewReader(b))
		for sc.Scan() {
			var ln raceLogLine
			if json.Unmarshal(sc.Bytes(), &ln) != nil {
				continue
			}
			l.lines++
			if ln.Since != "" {
				l.since = ln.Since
			}
			if ln.Day != "" && ln.N > 0 {
				l.sums[raceLogKey{ln.Day, ln.Kind, ln.Course, ln.End}] += ln.N
			}
		}
	}
	if l.since == "" {
		l.since = l.today()
		for k := range l.sums {
			l.since = min(l.since, k.day)
		}
		l.rewrite()
	} else if torn || l.lines > len(l.sums)+raceLogCompact {
		l.rewrite()
	}
}

// rewrite writes the sums, one line each, over the lines they came from.
func (l *raceLog) rewrite() {
	if l.path == "" {
		return
	}
	keys := make([]raceLogKey, 0, len(l.sums))
	for k := range l.sums {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return raceLogLess(keys[i], keys[j]) })
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.Encode(raceLogLine{Since: l.since})
	for _, k := range keys {
		enc.Encode(raceLogLine{Day: k.day, Kind: k.kind, Course: k.course, End: k.end, N: l.sums[k]})
	}
	if err := writeFileSynced(l.path, buf.Bytes()); err != nil {
		log.Printf("race log %s: %v", l.path, err)
		return
	}
	l.lines = 1 + len(keys)
}

func raceLogLess(a, b raceLogKey) bool {
	if a.day != b.day {
		return a.day < b.day
	}
	if a.kind != b.kind {
		return a.kind < b.kind
	}
	if a.course != b.course {
		return a.course < b.course
	}
	return a.end < b.end
}

// noteRaceLocked counts one end of a race. A write that fails is logged and the count stays in memory: a
// record must never hold up a race.
func noteRaceLocked(h *Hub, kind, course, end string) {
	l, _ := h.ProvidedLocked("races.log").(*raceLog)
	if l == nil {
		return
	}
	k := raceLogKey{l.today(), kind, course, end}
	l.sums[k]++
	if l.path == "" {
		return
	}
	b, _ := json.Marshal(raceLogLine{Day: k.day, Kind: kind, Course: course, End: end, N: 1})
	line := append(b, '\n')
	if l.ch != nil {
		select {
		case l.ch <- line:
			l.lines++
		default:
			log.Printf("race log %s: write queue full (count kept in memory)", l.path)
		}
		return
	}
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err == nil {
		_, err = f.Write(line)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}
	if err != nil {
		log.Printf("race log %s: %v", l.path, err)
		return
	}
	l.lines++
}

type raceLogRow struct {
	Day    string `json:"day"`
	Kind   string `json:"kind"`
	Course string `json:"course"`
	Won    int    `json:"won"`
	Off    int    `json:"off"`
	Nobody int    `json:"nobody"`
	Asked  int    `json:"asked"`
	Far    int    `json:"far"`
}

// rows are the sums of the last n days, newest day first.
func (l *raceLog) rows(n int) []raceLogRow {
	from := l.h.Now().UTC().Add(-time.Duration(n-1) * 24 * time.Hour).Format(raceLogDay)
	at := map[raceLogKey]*raceLogRow{}
	for k, c := range l.sums {
		if k.day < from {
			continue
		}
		id := raceLogKey{k.day, k.kind, k.course, ""}
		r := at[id]
		if r == nil {
			r = &raceLogRow{Day: k.day, Kind: k.kind, Course: k.course}
			at[id] = r
		}
		switch k.end {
		case "won":
			r.Won += c
		case "off":
			r.Off += c
		case "nobody":
			r.Nobody += c
		case "asked":
			r.Asked += c
		case "far":
			r.Far += c
		}
	}
	out := make([]raceLogRow, 0, len(at))
	for _, r := range at {
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Day != b.Day {
			return a.Day > b.Day
		}
		return a.Kind+" "+a.Course < b.Kind+" "+b.Course
	})
	return out
}

func raceLogService(h *Hub, body []byte) (int, any) {
	var c struct {
		Days int `json:"days"`
	}
	if json.Unmarshal(body, &c) != nil || c.Days < 1 || c.Days > raceLogMost {
		return http.StatusBadRequest, adminBad
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	l, _ := h.provided["races.log"].(*raceLog)
	if l == nil {
		return http.StatusServiceUnavailable, adminBad
	}
	return http.StatusOK, map[string]any{"status": "ok", "since": l.since, "days": c.Days, "rows": l.rows(c.Days)}
}

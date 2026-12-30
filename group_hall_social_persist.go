package main

// The open houses' state file (group_hall_social.go): a hall open to everyone stays open across a
// restart of this server (stage 1, Austin 2026-12-07: an open house used to be lost with the process).
// -hall-file (default realtime-halls.json beside -secret-file; off: memory only) is the whole state,
// written through writeStateSoon (statewrite.go) at once when a hall opens or closes and when the
// server stops. It keeps each open house (its hall job, the group, its shown name, who opened it and
// its end), each hall's last Global line (so a restart does not announce a hall again inside
// hallAnnounceEvery) and each hall's radio (hall_radio.go). Who stands where is not kept.
//
// After a start an open house whose end is still ahead lets visitors in at once (isOpen reads its
// end); its end timer, which tells everyone and walks the visitors out, is armed on the first
// connect after the start, or a second after it (resume), as party_persist.go does. One whose end
// passed while the server was down is dropped on load (nobody can be standing in it).

import (
	"encoding/json"
	"flag"
	"log"
	"sort"
	"testing"
	"time"
)

var hallFileFlag = flag.String("hall-file", "", "file that keeps the group halls' open houses and when each hall was last announced in Global (default: realtime-halls.json beside -secret-file; off: memory only)")

// hallFileForTest lets a test give the module a state file; under go test the flag is ignored.
var hallFileForTest string

type hallOpenRec struct {
	Until int64  `json:"until"` // Unix ms
	Group int64  `json:"group"`
	Name  string `json:"name"`
	By    string `json:"by,omitempty"`
}

type hallFile struct {
	V      int                     `json:"v"`
	Open   map[string]*hallOpenRec `json:"open,omitempty"`   // hall job -> its open house
	Spoken map[string]int64        `json:"spoken,omitempty"` // hall job -> Unix ms of its last Global line
	Radios map[string]*hallRadio   `json:"radios,omitempty"` // hall_radio.go: hall job -> its Hall Radio
}

// initPersist reads the state file (hall-file) into the module.
func (m *hallSocial) initPersist() {
	m.path = statePath(hallFileForTest, hallFileFlag, "realtime-halls.json")
	if m.path == "" {
		m.resumed = true
		return
	}
	if err := m.load(); err != nil {
		log.Printf("halls %s: %v (open houses are kept in memory only)", m.path, err)
		m.path = ""
	}
	if !testing.Testing() && len(m.open) > 0 {
		// Nobody may connect for a while: the open houses still end on time.
		m.h.After(time.Second, m.resume)
	}
}

func (m *hallSocial) load() error {
	var f hallFile
	ok, err := readStateFile("halls", m.path, &f)
	if err != nil || !ok {
		return err
	}
	now := m.h.Now()
	for job, rec := range f.Open {
		if rec == nil || rec.Group <= 0 || job == "" {
			continue
		}
		until := timeOf(rec.Until)
		if !until.After(now) {
			continue
		}
		if until.Sub(now) > hallOpenMax {
			until = now.Add(hallOpenMax)
		}
		m.open[job] = &hallOpen{Until: until, Group: rec.Group, Name: rec.Name, By: rec.By}
	}
	for job, ms := range f.Spoken {
		if at := timeOf(ms); job != "" && now.Sub(at) < hallAnnounceEvery {
			m.spoken[job] = at
		}
	}
	for job, r := range f.Radios {
		if r != nil && r.Group > 0 && (r.Pick == "" || validRadioPick(r.Pick)) {
			m.radios[job] = r
		}
	}
	m.resumed = len(m.open) == 0
	log.Printf("halls %s: %d open houses", m.path, len(m.open))
	return nil
}

// resume arms the end timers of the open houses the file brought back, once.
func (m *hallSocial) resume() {
	if m.resumed {
		return
	}
	m.resumed = true
	jobs := make([]string, 0, len(m.open))
	for job := range m.open {
		jobs = append(jobs, job)
	}
	sort.Strings(jobs)
	now := m.h.Now()
	for _, job := range jobs {
		o := m.open[job]
		if o == nil || o.stop != nil {
			continue
		}
		if !o.Until.After(now) {
			m.close(job)
			continue
		}
		m.armEnd(job, o)
	}
}

// armEnd closes open house o of hall job at its end.
func (m *hallSocial) armEnd(job string, o *hallOpen) {
	o.stop = m.h.After(o.Until.Sub(m.h.Now()), func() {
		if m.open[job] == o {
			m.close(job)
		}
	})
}

// save writes the open houses now; false when it could not.
func (m *hallSocial) save() bool {
	if m.path == "" {
		return true
	}
	now := m.h.Now()
	f := hallFile{V: 1}
	for job, o := range m.open {
		if o == nil || !o.Until.After(now) {
			continue
		}
		if f.Open == nil {
			f.Open = map[string]*hallOpenRec{}
		}
		f.Open[job] = &hallOpenRec{Until: msOf(o.Until), Group: o.Group, Name: o.Name, By: o.By}
	}
	for job, at := range m.spoken {
		if now.Sub(at) >= hallAnnounceEvery {
			continue
		}
		if f.Spoken == nil {
			f.Spoken = map[string]int64{}
		}
		f.Spoken[job] = msOf(at)
	}
	f.Radios = m.radios
	b, err := json.Marshal(f)
	if err == nil {
		err = writeStateSoon(m.path, b)
	}
	if err != nil {
		log.Printf("halls %s: %v", m.path, err)
		return false
	}
	return true
}

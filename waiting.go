package main

// Streets of homes that wait to open (I875, the Bottletree homes off Mucid Memes; Austin 2026-12-29: "keep in
// development only. Don't switch them on yet."). This server's own data names none of them, so by itself it refuses
// a join there (streetgate.go) and a claim, a sale or a move (quarter.go: no such block), whatever a client sends.
//
// GRODDLE_WAITING_HOMES names a file that adds them, written by the game's `node tools/waiting-streets.mjs --local`
// for groddle.localhost and nothing else:
//
//	{"streets": {"<tsid>": {"quarter": <a row of data/quarters.json>, "lab": false, "entries": [[x, y]]}}}
//
// "lab" is a home only the Testers' Lab leads to (labHomeClass): testers may join it and nobody else.
// A row with no quarter only adds places to arrive (the parent street, beside its new signpost). Unset, which is how
// live runs, nothing here does anything. A block that carries "waiting" in data/quarters.json itself (a build run too
// early) is dropped as well: parseQuarterData.

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
)

const waitingHomesEnv = "GRODDLE_WAITING_HOMES"

type waitingStreet struct {
	Quarter *quarterBlockData `json:"quarter"`
	Lab     bool              `json:"lab"`
	Entries [][2]float64      `json:"entries"`
}

// waitingHomes is what the file adds, read once when the server starts (nothing without the variable).
var waitingHomes = func() map[string]waitingStreet {
	path := os.Getenv(waitingHomesEnv)
	if path == "" {
		return nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		log.Printf("waiting homes: %v (none added)", err)
		return nil
	}
	out, err := parseWaitingHomes(raw)
	if err != nil {
		log.Printf("waiting homes: %s: %v (none added)", path, err)
		return nil
	}
	log.Printf("waiting homes: %d streets from %s, for a development site only", len(out), path)
	return out
}()

func parseWaitingHomes(raw []byte) (map[string]waitingStreet, error) {
	var d struct {
		Streets map[string]waitingStreet `json:"streets"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, err
	}
	for tsid, s := range d.Streets {
		if len(tsid) < 9 || tsid[0] != 'G' || (s.Quarter != nil && len(s.Quarter.Lots) == 0) {
			return nil, fmt.Errorf("%q is no street of homes", tsid)
		}
	}
	return d.Streets, nil
}

// withWaitingBlocks, withWaitingStreets and withWaitingEntries put them in the quarter's blocks, the street gate's index and the arrivals.
func withWaitingBlocks(d quarterData, add map[string]waitingStreet) quarterData {
	for tsid, s := range add {
		if s.Quarter != nil {
			d.Streets[tsid] = *s.Quarter
		}
	}
	return d
}

func withWaitingStreets(index map[string]bool, add map[string]waitingStreet) map[string]bool {
	for tsid, s := range add {
		if s.Quarter != nil || s.Lab {
			index[tsid] = true
		}
	}
	return index
}

// withWaitingLabHomes puts the Lab's own among the streets the gate refuses to all but testers.
func withWaitingLabHomes(refused map[string]string, add map[string]waitingStreet) map[string]string {
	for tsid, s := range add {
		if s.Lab {
			refused[tsid] = labHomeClass
		}
	}
	return refused
}

func withWaitingEntries(entries map[string][][2]float64, add map[string]waitingStreet) map[string][][2]float64 {
	for tsid, s := range add {
		entries[tsid] = append(entries[tsid], s.Entries...)
	}
	return entries
}

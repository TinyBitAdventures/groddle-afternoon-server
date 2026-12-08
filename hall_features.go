package main

// The group hall work landed for v0.91.0 and held back (Austin 2026-12-02: more feedback on the
// Ideas board first). While hallFeatures is off the server answers as v0.61.0 did for players:
// Doon Way's hall street (697), the eight template halls' (689-691, 693-696, 698), every
// hall's Community Machine Room (GHALLROOM...) and Hall Room (HALLCLUB_...) refuse a join (the
// other halls' streets, Archimedes Acres's among them, let their members in as before); the
// hall upgrade projects take nothing; the open house, the shared cabinet and the members' shop
// answer nothing (their messages ignored, the site's hall_open and hall_note calls 404); and
// hall_upgrades lists nothing. The data files keep the hall work (they are the game's builders'),
// so turning it on needs no rebuild. GRODDLE_HALL_FEATURES=1 turns it on (local QA); tests turn
// it on where they test the features (hallFeaturesFor). The game (js/group-hall-lot.js
// HALL_FEATURES) and the site (src/HallFeatures.php) keep their own switch, all three off.

import (
	"net/http"
	"os"
	"strings"
)

var hallFeatures = os.Getenv("GRODDLE_HALL_FEATURES") == "1"

// hallStreetsHeld are the halls whose street the hall work opened (Doon Way, lane doon1202; the
// eight laid from a template, lane hallstreets: the game's js/group-hall-template.js); the
// others' gate is as it was.
var hallStreetsHeld = map[string]bool{"689": true, "690": true, "691": true, "693": true, "694": true, "695": true, "696": true, "697": true, "698": true}

// hallShut: with the hall work off, street (a hall's street or one of its rooms, of hall job
// jobID) takes nobody.
func hallShut(street, jobID string) bool {
	if hallFeatures {
		return false
	}
	if len(street) > 1 && (strings.HasPrefix(street[1:], hallRoomPrefix) || strings.HasPrefix(street, hallClubPrefix)) {
		return true
	}
	return hallStreetsHeld[jobID]
}

// hallFeaturesOff is a service call's answer while the hall work is off: no such call.
func hallFeaturesOff() (int, any) {
	return http.StatusNotFound, map[string]string{"status": "unknown"}
}

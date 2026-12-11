package main

// The group hall work (lanes doon1202, hall1203, hallsocial1203, hallbooks1203 and stage 1, lane
// hallon): Doon Way's hall street (697), the eight template halls' (689-691, 693-696, 698, lane
// hallstreets), every hall's Community Machine Room (GHALLROOM...) and Hall
// Room (HALLCLUB_...), the hall upgrade projects, the open house, the shared cabinet, the members'
// shop and hall_upgrades. Held back for v0.91.0 (Austin 2026-12-02), on for stage 1 (2026-12-07),
// held back again (2026-12-08 morning), and released in v0.100.0 (Austin 2026-12-08: "Let's also land
// the Group Halls into this release").
//
// On by default since v0.100.0: GRODDLE_HALL_FEATURES=0 in the service's environment is the kill
// switch (hallSwitch). Off, the server answers as v0.61.0 did for players: Doon Way's street and every
// hall room refuse a join (the other halls' streets, Archimedes Acres's among them, let their members
// in as before); the hall upgrade projects take nothing; the open house, the shared cabinet and the
// members' shop answer nothing (their messages ignored, the site's hall_open, hall_note and
// hall_upgrade_start calls 404); and hall_upgrades lists nothing. The hello frame carries
// "halls": hallFeatures, so the game (js/group-hall-lot.js HALL_FEATURES) turns its own hall work on
// only with it. The data files keep the hall work (they are the game's builders'), so switching needs
// no rebuild. The site (src/HallFeatures.php) keeps its own switch. Tests turn it off where they test
// the switch (hallFeaturesOff) and on where they test the features (hallFeaturesFor).

import (
	"net/http"
	"os"
	"strings"
)

// hallSwitch: a hall switch is on unless its variable is "0" (released in v0.100.0; "0" is the kill switch).
func hallSwitch(name string) bool { return os.Getenv(name) != "0" }

var hallFeatures = hallSwitch("GRODDLE_HALL_FEATURES")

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
	if len(street) > 1 && (strings.HasPrefix(street[1:], hallRoomPrefix) || strings.HasPrefix(street, hallClubPrefix) || strings.HasPrefix(street, hallLibPrefix)) {
		return true
	}
	return hallStreetsHeld[jobID]
}

// hallFeaturesOffAnswer is a service call's answer while the hall work is off: no such call.
func hallFeaturesOffAnswer() (int, any) {
	return http.StatusNotFound, map[string]string{"status": "unknown"}
}

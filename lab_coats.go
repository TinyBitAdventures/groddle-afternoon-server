package main

import "encoding/json"

// The Testers' Lab's lab coats (ours, Austin 2026-12-26): four outfits any tester may wear anywhere. They come with
// the game (its js/lab-coats.js) and are named in a look by numbers from labCoatsFrom, far above the site's own
// pieces, which belong to one player each. A look naming one on somebody who is no tester goes on without it.

// labCoatsFrom is LAB_COATS_FROM in the game's js/lab-coats.js and the site's src/MadeForYou.php.
const labCoatsFrom = 1_000_000_000_000

// labCoatLook is look as cl may be seen in it. A look that is no object is left as it is: it names no piece.
func labCoatLook(cl *Client, look json.RawMessage) json.RawMessage {
	if len(look) == 0 || testerLabMay(cl) {
		return look
	}
	var parts map[string]json.RawMessage
	var made float64
	if json.Unmarshal(look, &parts) != nil || parts["made"] == nil || json.Unmarshal(parts["made"], &made) != nil || made < labCoatsFrom {
		return look
	}
	delete(parts, "made")
	bare, err := json.Marshal(parts)
	if err != nil {
		return nil
	}
	return bare
}

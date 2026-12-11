package main

// A Cup of Water set down (report #1194, Austin 2026-12-11: "match Glitch"): GameServerJS
// items/cup_of_water.js onContainerChanged 193-198 starts apiSetTimer('destroy', 5*60*1000) when the
// cup lands in a location (a container with a hubid: a street, a home street, a house, a Tower floor,
// a group hall), and onLoad / onPrototypeChanged 200-209 start it again for one already lying there
// after a restart; destroy (189-191) is apiDelete. It also set not_selectable, so nobody picks a cup up
// once it is down (the game greys Pick up: js/ground-rules.js).
//
// Here a cup on the shared ground (a public street, a home street, a house or Tower floor) goes as a
// Sno Cone melts (drops_cones.go meltLater, consume): five minutes after its drop the server takes it
// off the site's ground (POST groddle/v1/ledger/drop/eat; the stack is in nobody's ledger) and the place
// hears ground_gone with why "destroyed". The owner's own cup at home goes too: the home rule that
// keeps the owner's stacks past dropKeep (drops.go sweep) never applies to a cup, and no cup is ever
// sent back to a pack. The drop time is the site's, so on a load every cup older than five minutes
// goes at once: that is the sweep of the cups already lying around when this shipped.

import "time"

const cupOfWaterClass = "cup_of_water"

// cupOfWaterGone is the destroy timer (cup_of_water.js:196, 5*60*1000).
const cupOfWaterGone = 5 * time.Minute

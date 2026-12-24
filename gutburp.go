package main

// Out of the Giant's Gut with a BURP (systems audit 2026-11-29, B-world-modules.md row 3). GameServerJS
// locations/location.js 288-299, on every arrival ("dinosaur transit sound effect"): coming from one of
// the six gut streets (hub 142) onto its exit street, the location announces BURP to everyone there
// (announce_sound_to_all).
//
// Server to client:
//
//	{"t":"sound","key":"BURP"}   to the others on the exit street when a player comes out of the gut
//	{"t":"sound","key":"FART"}   to the others on Shim Shiri when a player drops in from above
//
// The second is that street's own player_enter (LA9BT2I0ILD340S.xml: pc.y < -500; W96, 2026-12-23): the
// street runs from -1000 to 0 there and from 0 to 1000 in the game, so -500 is 500.
//
// The arriving player's own game plays it on arrival (js/features/gut-burp-feature.js), so this goes to
// the others only. The street a player came from is the street the hub saw them leave last (a rejoin of
// the same street, for a new outfit, is no arrival from anywhere else).

func init() { modules = append(modules, newGutBurp) }

// gutExits: the street you come out on -> the gut street you came from (location.js 290-295, G ids).
var gutExits = map[string]string{
	"GA9T7IFRDIA2N0K": "GA9TKSRJ7LD3SGK", // Tambra Tiss, from Duodenal Browns
	"GA5GNCQ4T3137M7": "GA9UCEFP7LD3523", // Indulcet Fames, from Organish Chute
	"GA5AAB0VNKR2VRN": "GA931BPTNLD3E35", // Teobocci Shasha, from Glutton Greens
	"GIF153KDV872SE5": "GA9U27HN7LD3FVE", // Buna Belt, from Greyving Grays
	"GIFR1RLV0G43647": "GA9TCL1H7LD37DC", // Cinnabar Chibe, from Bilicious Blues
	"GIFF8A7EAO72NPH": "GA9UIKNQ7LD3SN0", // Hazy Gate 3, from Yellow Yawning
}

const (
	gutBurpSound  = "BURP"
	gutFartSound  = "FART"
	gutFartStreet = "GA9BT2I0ILD340S" // Shim Shiri
	gutFartY      = 500
)

type gutBurp struct {
	h    *Hub
	left map[int64]string // the street each character left last
}

func newGutBurp(h *Hub) Module { return &gutBurp{h: h, left: map[int64]string{}} }

func (m *gutBurp) Register(r *Registry) {
	r.OnLeave(func(cl *Client, street string) { m.left[cl.id] = street })
	r.OnDisconnect(func(cl *Client) { delete(m.left, cl.id) })
	r.OnJoin(func(cl *Client) {
		from := m.left[cl.id]
		if from != "" && gutExits[cl.street] == from {
			m.h.broadcastLocked(cl, map[string]any{"t": "sound", "key": gutBurpSound})
		} else if from != cl.street && cl.street == gutFartStreet && cl.player.Y < gutFartY {
			m.h.broadcastLocked(cl, map[string]any{"t": "sound", "key": gutFartSound})
		}
	})
}

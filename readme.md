# Groddle Afternoon realtime server

The Go server behind multiplayer in [Groddle Afternoon](https://github.com/TinyBitAdventures/groddle-afternoon),
a fresh take on Tiny Speck's Glitch. Play at [groddleafternoon.com](https://groddleafternoon.com).

It shares who is on each street and where they stand, chat and emotes, and the systems players
share: parties, quoins, rocks, resource nodes and trees, races, Rook attacks fought together, and
trading. Nothing here is a save: the [site](https://github.com/TinyBitAdventures/groddle-afternoon-site)
(a Minn theme and extension) keeps accounts and characters, and signs the ticket a player opens the
socket with.

## How the pieces fit

1. A signed-in player's game asks the site for a ticket (`POST /wp-json/groddle/v1/realtime`): one
   use, good for 60 seconds, signed with a secret the site and this server share.
2. The game opens a WebSocket at `https://<site>/ws`, which the web server passes to this server,
   and sends the ticket as its first frame.
3. The server checks the signature, never asks the site who anyone is, and from then on tells
   everyone on a street what the others do.

## Run it

Needs Go 1.25 or newer.

    go build -o bin/groddle-realtime .
    bin/groddle-realtime -addr 127.0.0.1:8793 -secret-file /path/to/realtime.secret

`run.sh` does both for a local site (the secret defaults to
`~/Cove/Sites/groddle.localhost/realtime.secret`; set `GRODDLE_REALTIME_SECRET_FILE` and
`GRODDLE_REALTIME_ADDR` to change them).

Options:

| Flag | Default | What it does |
|---|---|---|
| `-addr` | `127.0.0.1:8793` | Where to listen |
| `-secret-file` | | The shared secret, at least 32 bytes. `GRODDLE_REALTIME_SECRET` works instead |
| `-origins` | | Extra page origins allowed to connect (host patterns, comma separated). The socket's own host is always allowed |
| `-trade-journal` | `realtime-trades.jsonl` beside the secret | Keeps finished trades until both players' games have applied them. `off` keeps them in memory only |
| `-ledger-url` | | The Groddle site trades settle in (`POST groddle/v1/ledger/trade`, signed with the secret). Without it trades are refused |
| `-ledger-ca` | | A PEM file of extra roots for that site's certificate (a local Caddy CA) |
| `-trade-ledger` | `on` | `off` brings back the client-trusted swap, for development only |
| `-projects-file` | `realtime-projects.json` beside the secret | Keeps street projects (who put in how much, the contributions waiting for the ledger, the rewards not yet applied) across restarts. `off` keeps them in memory only |
| `-feats-file` | `realtime-feats.json` beside the secret | Keeps the shared Feat (who put in how much, who contributed to and was rewarded for each Feat, the rewards waiting for the ledger or an ack) across restarts. `off` keeps it in memory only |
| `-night-lights` | | The days of the Night Lights Feat (`feats_night.go`), first and last, e.g. `2027-01-06..2027-01-08`: each day is the Feat run that starts 05:00 UTC on that date. At most 14 days. Without it the Feat is off and nothing about it reaches a player. Set it a few days before: only Fireflies caught since then count. Nothing shows a player it is coming; the Calendar has its days once the first begins. The live unit has it (`deploy/groddle-realtime.service`). Taken out in the middle of a day, that day's Feat runs to its end |
| `-hi-file` | `realtime-hi.json` beside the secret | Keeps the day's hi signs, the tally and the street evasion records across restarts. `off` keeps them in memory only |
| `-feast-file` | `realtime-feast.json` beside the secret | Keeps Pot Luck Day's Harvest Table (its offerings and each player's last offering day) across restarts; packed away when the season ends. `off` keeps it in memory only |
| `-race-log-file` | `realtime-race-log.jsonl` beside the secret | Keeps how many races were played, by day and course, with how each ended (race_log.go, the console's Races tab); counts only, never a player. `off` keeps it in memory only |
| `-feast-day-file` | `realtime-feast-day.json` beside the secret | Keeps Thanksgiving Day's feast (G1009: its eat-in-place piles, what was put out, Pot's top-up and each player's bites) across restarts; packed away at midnight. `off` keeps it in memory only |
| `-new-ur-table-file` | `realtime-new-ur-table.json` beside the secret | Keeps Happy New Ur's party table at Unnu Slight (I1381: its dishes with their bites left, and each player's bites of the day) across restarts; packed away when the season ends. `off` keeps it in memory only |
| `-meteor-file` | `realtime-meteor.json` beside the secret | Keeps the one Glitch night whose own meteor shower an administrator turned off (Stop, or a hand-started shower in that night's sky), so a restart that night does not bring it back. The nightly shower itself needs no state: it is picked from the game day. `off` keeps it in memory only |
| `-pets-file` | `realtime-pets.json` beside the secret | Players' released animals on the Quarter's lot blocks (home_pets.go), so they stay while their owners are offline and after a restart. `off` keeps them in memory only |
| `-owed-file` | `realtime-owed.json` beside the secret | Keeps each player's results that their page has not yet acknowledged after saving (owe.go: Radiate's end, a Greeter summons ended, and the other owed kinds), sent again on every connect and street join; 14 days, 200 a player. `off` keeps them in memory only |
| `-hall-file` | `realtime-halls.json` beside the secret | Keeps the group halls' open houses (each hall open to everyone, its group, who opened it and its end) and when each hall was last announced in Global, so an open house survives a restart (group_hall_social_persist.go). `off` keeps them in memory only |
| `-hall-goals-file` | `realtime-hall-goals.json` beside the secret | Keeps the group halls' weekly Giant's Requests (who gave how much, fulfilled counts, rewards not yet acknowledged) and their mystery seeds (stage, who tended), hall_goals.go. The goals are off unless `GRODDLE_HALL_GOALS=1`. `off` keeps them in memory only |
| `-hall-shrine-file` | `realtime-hall-shrines.json` beside the secret | Keeps the group halls' shrines: each group's Giant, a vote under way and its ballots, the group's favor with each Giant and today's gifts and blessings (group_hall_shrine.go). `off` keeps them in memory only |
| `-season-date` | | QA: holds the seasons' calendar on that date (`YYYY-MM-DD`, the page's `?seasondate=`) |
| `-gate-log-only` | | Comma-separated gate names that log what they would refuse without refusing (e.g. `street`, or `all`). Empty by default: every enforcing gate refuses as normal. A new gate can also ship log-only by default with `Registry.GateJoinNamed(name, true, fn)` (`gatemode.go`) |
| `-health-dir` | `health/` beside the secret | Server health, one sample a minute (players online, streets, CPU, load, memory, disk, network, frames, the slowest frame), a JSON line each in a file a UTC month, kept forever (about 9 MB a month). `off` keeps none. The console reads it through the signed `health` call |

The secret is the same file the site reads (`realtime.secret` beside its webroot by default). Make
one with `openssl rand -hex 32 > realtime.secret` and keep it outside any webroot.

`GET /healthz` answers `{"players":N,"streets":N,"version":"..."}` (the release tag; `dev` for a local build).

### As a service

- Linux (the live host): `deploy/groddle-realtime.service` is a systemd unit (its header says how to install
  it). It restarts the server if it stops and keeps the trade journal in `/var/lib/groddle-realtime/`.
- macOS (a local Cove site): `deploy/install-local.sh [SRC]` builds SRC (default: this checkout), installs the
  binary in `~/Cove/Sites/groddle.localhost/realtime/` and loads the launchd agent
  `com.groddleafternoon.realtime`, which starts at login and restarts the server if it stops. Logs go to
  `realtime/realtime.log` there. Run it again after a change; `launchctl kickstart -k gui/$(id -u)/com.groddleafternoon.realtime`
  restarts the installed build.

### Behind the site's web server

The game connects to `/ws` on the site's own host. With Caddy:

    groddleafternoon.com {
        reverse_proxy /ws 127.0.0.1:8793
        # ... the Minn site
    }

### On a host of its own

When the site's web server cannot pass `/ws` on (managed WordPress hosting), run this server on a
host of its own and tell the site where it is: `define( 'GRODDLE_REALTIME_URL',
'wss://play.groddleafternoon.com/ws' );` in the site's `wp-config.php`. Each ticket then names that
address and the game connects there. Allow the site's pages with `-origins groddleafternoon.com`,
keep `-ledger-url https://groddleafternoon.com`, and give both sides the same secret (the site's
`GRODDLE_REALTIME_SECRET` constant, this server's `-secret-file`). With Caddy on that host:

    play.groddleafternoon.com {
        reverse_proxy /ws 127.0.0.1:8793
    }

`deploy/install-remote.sh root@<host> <tag>` builds that release for Linux from a temporary worktree and
installs it there. Releases are tagged `vX.Y.Z`.

With players online it first tells the running server (`SIGUSR1`, which only root or the service's own user
can send), waits out the 30 seconds everyone sees counting down, then restarts (`restart_notice.go`). In that
time no new trade, race, Game of Crowns or Math Mayhem starts, and open challenges are withdrawn with their
tickets given back. With nobody online, or a running server from before the notice, it restarts at once.
`NOW=1` skips the countdown, for a server in trouble. If the restart never comes (the script was stopped),
the server calls the notice off a minute later. Never send `SIGUSR1` by hand to a server whose `/healthz` has
no `notice`: it ends the process.

## Trust model

The server decides everything players could fight over, from data it owns: who got a quoin, how
much is left on a rock or a tree, race scores, the Rook's health and stuns, and the swap in a trade.
It never takes an amount from a client.

Each player's own rewards (iMG, currants, items, energy) are applied by that player's game to their
own save on the site, so saves are still trusted from the client. Moving inventory onto the server
is a later step. Trades are safe against loss or duplication: both sides hold their offer in their
save while the trade runs, and the journal keeps a finished trade until both have applied it.

## Protocol

JSON text frames over the WebSocket, one object per frame, `"t"` naming the kind. The core kinds
(`auth`, `join`, `move`, `chat`, `typing`, `emote`, `leave`, `ping`, and the server's `hello`, `street`,
`joined`, `left`, `moved`, `said`, `typing`, `emoted`, `error`, `pong`) are listed in the header of
[`hub.go`](hub.go). One character has one live session: a second socket for the same character
closes the first with code 4001. A bad or used ticket closes with 4003.

Every shared system is a module in a file of its own, with its message kinds in its header:

| File | System |
|---|---|
| `party.go` | Parties and party chat |
| `swears.go` | Swear words in chat: ordinary swearing goes out as typed, only to the game of a player whose account asked; slurs, hate and anything about minors never do, and what is kept or logged is unchanged |
| `party_spaces.go` | Party Spaces: a Party Pack opens one space for the party (spent through the site's ledger), with the shared clock, the Party ATM, party quoins and the creator's kick |
| `party_persist.go` | Parties and Party Spaces through a restart (`-party-file`): parties, invites, kicked lists, each space's clock and spends; members back within 2 minutes rejoin their party and space; a space that expired while the server was down closes as it would have; a space that cannot come back, or a spend with no answer, is given back once through the site's `ledger/spend/refund` |
| `group_hall_social_persist.go` | The group halls' open houses through a restart (`-hall-file`): a hall open to everyone stays open to the same end, its end timer re-armed on the first connect (or a second after the start); one that ended while the server was down is dropped; the last Global line per hall is kept so a restart does not announce it again |
| `hall_radio.go` | The Hall Radio (I948, ours): one shared radio in every Hall Room, the birthday party's radio kept for the hall. Anyone in the room starts, stops and picks it (`hall_radio`, ten seconds between one player's changes); the group's administrator and officers, by the site's signed groups list, lock it (`hall_radio_lock`); its last choice is kept in `-hall-file` |
| `hall_goals.go` | Group hall goals, stage 2B (ours, behind `GRODDLE_HALL_GOALS=1`): each game week a group's hall gets a Giant's Request (bring N of a class through the ledger, or do N of a verb, paced), every contributor rewarded when it is met (favor and mood to apply, items by mail through credits); the mystery seed the group plants once its Community Garden is built, tended by two members a stage over four stages, its fruit shared by the tenders at harvest. Table `data/hall-goals.json` from the game's `tools/build-realtime-hall-goals.mjs`; the site reads it with the signed `hall_goals` call |
| `group_hall_shrine.go` | A group hall's shrine (stage 2A, ours): the members' vote for the group's Giant (the founder or an officer opens it through the site, `hall_vote_open`; three days, one vote a member, `hall_vote`; most votes wins, a tie keeps the Giant; once a week), group favor from members' donations at the hall's shrine (`hall_shrine_give`, at most 1,000 a gift and 2,000 a member a game day, kept per Giant), the perks it unlocks (blessing 1,000, emblem 2,500, bonus 5,000, stronger blessing 10,000) and the daily blessing (`hall_shrine_bless`); its state in `-hall-shrine-file` |
| `quoins.go` | Shared street quoins: first to touch one gets it, players nearby get a shard |
| `graves.go` | Graves (G1022): a croak's Graveside Marker is the street's; the owner's game places it, everyone there sees it, another player may mourn or celebrate it once (first wins, 5 favor with its Giant), and the owner is told at once or at the next connect, so their game runs recognizeDeath (a Hell quest offer or a Diabolical Drink Ticket). Gone on resurrection, a join outside Naraka or after 60 minutes; memory only |
| `streettoys.go` | Street toys (G679): Lotha Harte's notes and heart, Icicle Dangles' lights and Koulato Cluster's firefly jars are the street's; the server keeps their state, counts every arrival on Koulato, lights its jars from the positions it has and puts the three Firefly Jars on the ground once when three players stand on them (`-toys-file`) |
| `streetsounds.go` | Street sounds (#715): a sound a street's own events play for every player (Piano Party's keys and stars) goes from the player whose game ran it to everyone else on the street (`street_sound`), only for an event the street lists in `data/street-sounds.json` (the game's `tools/build-realtime-street-sounds.mjs`), once a player per 200 ms |
| `objects.go` | Rocks, resource nodes and trees: what one player takes is gone for everyone until it comes back; Tree Poison, its antidote and a street tree's death are shared (a dead Wood Tree's Planks credited to its poisoner; a rooked tree at health 1 dies); Dirt Pile dig crews |
| `objects_pigs.go` | Street Piggies (`pig:<i>`): one mood, hunger and twice-daily tick for everyone; pet, nibble, feed and eating a tree's fruit decided by the server; food that sates one is taken through the site's signed `ledger/use` first |
| `objects_uses.go` | Jars, bottles and food a shared act uses up (Fertilidust, Tree Poison and Antidote, Piggy food, Rook Balm, Sneezing and Sparkle Powder) through the site's signed `ledger/use`; a use with no answer is given back through `ledger/use/void` (`-uses-file`) |
| `objects_tools.go` | The tool behind a shared take (pick, Hatchet, scraper, shovel, watering can) confirmed through the site's signed `ledger/has`, once per street visit |
| `proofs.go` | One-use proofs (connect tickets, buddy adds, house keys, tend claims) stay spent across a restart (`-proofs-file`) |
| `wordfilter.go` | The word filter (the remake's own addition; Glitch had none): a bad word in street, channel, party and Butler chat, a Butler message or a gift note becomes a grawlix of the same length (`fuck` to `#!@$`) before anyone gets it; a bad Charades word is refused. The list is `data/word-filter.json` from the game repo |
| `badge_news.go` | Badges told to the street (I820): "<name> just got the <badge> badge!" to everyone else there but blocked players (`badge_news`), each badge once, several as one line, with a limit on how often |
| `restart_notice.go` | The 30 second notice before a deploy restarts the server (I823): the countdown to everyone, what may not start meanwhile, and calling it off |
| `chat_lines.go` | Line breaks in chat (I899): what people say keeps up to eight lines (Local, channels, groups, threads, parties, IMs, the website's `/chat/` and edits); empty lines go, the words past the eighth join it. Names and notes stay one line |
| `crowd_quests.go` | Quests that need a crowd (I787): how many others online have the same quest (a number, never who), and one line in Global Chat that asks for company, written here and held to one an hour for an account (`crowd_watch`, `crowd_call`; the hello says `crowd`) |
| `chatlog.go` | The chat log for moderation: every street, channel and party line as typed (a filtered one marked `filtered`, with what was `shown`), refused ones marked (`slow_down`, `silenced`), one JSON line each in a file a UTC day (`-chatlog-dir`, default `chatlog/` beside `-secret-file`), kept `-chatlog-days` (30; 0 turns it off); the console reads it through the signed `chatlog` call |
| `reports.go` | A player's report of another (G872): the site's signed `report_lines` call answers the public lines the reporter could see in the last 30 minutes, from the chat log (streets while they stood there, the Global, Live Help and Trade channels they are in, party lines sent to them; never an IM, never a group chat, never a refused line): the reported player's lines and the lines naming them with three lines of context either side, at most 50 |
| `chatdelete.go` | An administrator deletes a Global, Live Help or Trade Channel line (or a thread reply) for everyone through the site's signed `chat_delete`: it leaves the history, threads and reactions, the game and the website hear `chat_deleted` at once, the site's kept row is marked through the chat store, and the chat log keeps the line with who deleted it and when (`deleted.jsonl`) |
| `chatdelete_own.go` | A player deletes their own line (Global, Live Help, Trade, Greeters, a group's chat, a thread reply) within ten minutes of saying it, through the site's signed `chat_delete_own`: it goes as an administrator's delete does, and the chat log keeps every version, marked deleted by its author |
| `movewatch.go` | A watch on movement, log only: a move frame's step longer than any walk or fall could make (1,500 px/s plus 600 px, ours), and a join far from every entry point of the street (`data/entries.json`, the game's `tools/build-realtime-entries.mjs`) and from where the character was last seen, are noted in the process log at most once a minute per player and street (`realtime: move far …`, `realtime: join far …`; on the live machine `journalctl -u groddle-realtime | grep 'far player'`). A join or a message that places the player (a teleport, a summons, a follow, a game's room) starts the count afresh. Nothing is refused or pulled back |
| `streetgate.go` | The street gate: takes a join only to streets the game shares (`data/streets.json`), home scene keys (`RH_HOME_*`), Bureaucratic Halls, group hall rooms (`HALLCLUB_*`), homes (`HOME_`/`HOUSE_`/`TOWER_`/`APT_`/`TREE_`, the last two also `_<room>`, and `MODEL_<id>_<room>`, always with its room: `home_kinds.go`) and module instances (`PARTY_`/`RACE_`/`CROWNS_`/`MAYHEM_`/`TRAIN_`); refuses everything else with `street_unavailable` (administrators and admin teleports pass). Every legitimate street id the game sends is checked against `testdata/game-street-ids.json` (`streetgate_ids_test.go`) |
| `gatemode.go` | Log-only mode for join gates and new refusals: `-gate-log-only <names|all>` puts named gates (`street`, or any gate registered with `Registry.GateJoinNamed`) into log-only mode so refusals are logged at most once a minute per player without refusing the join; new gates can also pass `logOnly: true` to ship log-only first before enforcing |
| `health.go` | Server health over time for the console's Server tab: a sampler on every minute writes who is playing (players, website sockets, streets) beside the machine's CPU (and steal), load, memory, disk and network from /proc, this process's CPU, memory and goroutines, frames in and out and the slowest frame (`-health-dir`, a file a UTC month, kept forever; on macOS the /proc values are left out); the console reads it through the signed `health` call, bucketed to at most 1,500 rows |
| `tally.go` | The world's tallies for the console's Analytics tab: each act on the shared world that lands (a rock mined, a Piggy nibbled, a Butterfly milked, a garden plot harvested, a quoin grabbed) adds one to that act's count for the UTC day, everyone together and nobody named; they reach the site on the play-time batches (`counts`), taken once by the batch id |
| `rook.go` | Rook attacks fought by everyone on the street |
| `rook_admin.go` | The console's Rook calls: `rooks` lists every attack now, `rook_end` sends a Rook off its street as after its last wing beat, paying nothing |
| `meteor.go` | Meteor showers and lone shooting stars in the night sky (ours; the game's `js/meteor-shower.js`). One shower each Glitch night at a random time from 21:30 to 4:00 on Ur's clock, picked from the game day alone (the game's solo pages pick the same one), sent to every game online a game hour (10 real minutes) before it starts with the game's warning. The console's signed `meteor` call starts one by hand now or in up to five minutes (a hint first; a hand-started shower in a night's sky takes that night's place), stops it or asks what is on and when tonight's is due; every page draws the same streaks from one seed at the same moment, and a game asks for the event as it comes online (`meteor_sync`) to join one in progress. A hand-started event is memory only; the night turned off is kept (`-meteor-file`) |
| `home_pets.go` | Released animals on the Quarter's lot blocks, the same for everyone (idea I378, #1043; Glitch's released Piggy was one item on the location, hogtied_piggy.js 197-217). Each owner's game sends all of its animals on a block (`pets_put`, a replace, so sending again never doubles them); everyone on the block gets them on arrival and after each change and draws each on its own walk; kept while the owner is offline (`-pets-file`). A visitor's pet, nibble, massage, milk or squeeze runs on their own copy with their own daily uses, and `pets_act` tells the block so other pages play it; set free, feed, incubate, naming and capture stay the owner's |
| `rare_vendor.go` | The Extremely Rare Items Vendor on Haqiq Cedony (ours, the game's #949 and `js/rare-vendor.js`): there while it is night on Ur's clock (before 5:00 or from 21:00 Dametime), gone by day, the same for everyone. Tells a game on his street on arrival, at dusk and dawn, and on `rare_vendor_sync`; the game sells store 25 |
| `visitors.go` | Visitors (I829, the game's `js/street-visitors.js`): the Rube, a Juju Bandit and the mail Frog come to one player, and everyone on the street sees them. The visited player's game says where its visitor stands and what it does (`visitor`, `visitor_end`); the server puts the player's name on it, passes it on, keeps it for later arrivals (`visitors`) and says when it is gone (`visitor_gone`: ended, its player left, or 15 minutes). Only words of its own lists, only inside a street that kind may come to (`data/visitors.json`, the game's `tools/build-realtime-visitors.mjs`), paced, never between players where one blocks the other. Nothing is given or traded |
| `rare_stock.go` | The Extremely Rare Items Vendor's counted rows (Austin 2026-12-09): 99 Imitation Grichmas Yetis for the whole world (catalog_stores.js store 25, `total_quantity` 99, counted as inc_stores.js did). A take holds its units under the hub lock (two buyers never both get the 99th), asks the site's ledger whether the buyer holds the price (`ledger/has` with `currants`), then counts the sale and writes it synced before the page is told; `rare_stock` frames tell the page how many are left (`-rare-stock-file`) |
| `races.go` | Grab 'Em Good and the finish-line races between real players; the dead (a player on a Naraka street) cannot challenge and are left out of a starting game |
| `hoghaul.go` | The Great Hog Haul between real players on races.go's challenge: sacks, hogties, the pen and three wins decided from `data/hoghaul.json`; the winner credited through credits.go |
| `trade.go` | Trading items and currants |
| `projects.go` | Street projects everyone on a street builds together: contributions through the site's ledger, the source's reward shares, the road opening for everyone |
| `group_halls.go` | The ten group halls (G331): `project_claim` claims one for a group the site confirms you're in, paying the claim currants through the signed `ledger/hall`; the claimed phase has its minutes before `project_expired` resets it; when finished the site records the group as owner and `project_built` carries `hall.group`; pending site calls live in `-projects-file` under `halls` |
| `feats.go` | One Feat a day for everyone playing: contributions at the source's pace, the minimum, bonus and supermegabonus goals, ranks, rewards by place with their currants through the site's ledger; rewards by place: 1-13 a Large Petrified Rock (petrified_rock_large.js:8), 14-26 a Medium, 1-26 feats:top_26, 27-30 The Cigar |
| `feats_night.go` | Night Lights: a shared Feat on days of its own (`-night-lights`, off without it). A Firefly caught on a street and let out at night counts once, whoever lets it out; this server's own word, never the page's |
| `homes.go` | Visiting real players' homes: `HOME_<id>` and `HOUSE_<id>` gated by a pass the site signs, knocking and answering, house keys given and revoked live; a revoked key-holder, and anyone without a key when the owner goes offline, is walked out |
| `homes_help.go` | The owner's Butler takes a visitor's package and message from the home street through the site's signed `ledger/butler` (`butler_leave`, `butler_parcel` to the owner); relays key-holders' tending proofs (`home_tend_tell`, `home_tended`); tells an owner a hosted party (`home_hosted`) |
| `butler_im.go` | The Butler's IMs (G367): while an owner who has a Butler is away from their home street, `butler_im` tells them who comes onto it and what visitors say there (`butler_watch` carries their quit and eavesdrop choices); `butler_announce`, `butler_tell` and `butler_who` make the Butler speak to the street (`butler_said`) or answer; blocks keep both sides out |
| `hi.go` | Hi signs between players: the daily sign, the 400 px target, infection, the bonus, the day's tally with yesterday's winner and top spreader, street evasion records, and Sneezing and Sparkle Powder reaching the street |
| `street_potions.go` | Potions poured onto the street for everyone (#758): Rainbow Juice's rainbow (5 minutes), the Embiggenifying and De-Embiggenifying clouds (2 minutes) and Alphabet Sauce (5 minutes, its phrase to the street, a letter over each player within 450 px and each who walks in) stand where the server last saw the pourer, after one pour is used through the site's signed `ledger/use`; everyone there and anyone who arrives meanwhile gets them (`potion_state`), they end for everyone together (`potion_gone`), and a touch is told to the street so the others see the toucher big, small or lettered. Memory only |
| `portals.go` | Spacetime portal doors poured from a Door Drink (#1053), one chain for the whole world as Glitch's portal_group: a pour (after one of the bottle's three pours is used through the site's signed `ledger/use`) opens a door where the pourer stands that leads to the last door anyone poured, every older door now leads to the new one, and a door goes 10 s after it was made once two more have been poured; no pours in homes, instances or Naraka. Each street's doors go to everyone there when they change and to anyone arriving (`portal_doors`); entering is the player's own teleport (`-portals-file`) |
| `radiance.go` | Transcendental Radiation between players: range by rank and Radius cards, the rolled time, pulses every 3 s to everyone in range, the end and the Sharing the Oneness flag, from a rank the site signs (`radiance_watch`); who is meditating on a street (the orb bubble) and how many meditate together |
| `gifts.go` | Giving a stack, a written note or a wrapped Gift Box to a player on your street (`gift_give`, `gift_given`, `gift_got`), moved through the site's signed `ledger/gift` |
| `drops.go` | Stacks dropped on a public street for everyone (`ground_drop`, `ground_pickup`; `ground_state`, `ground_added`, `ground_dropped`, `ground_taken`, `ground_gone`, `ground_back`): the dropper's 100 px guard, the first pickup wins, kept by the site's signed `ledger/drop` and `ledger/drop/take`, loaded from `ledger/drops` at start; a stack left 7 days goes home |
| `boards.go` | Notice Boards shared by everyone on the street (`board_pin`, `board_take`; `board_state`, `board_added`, `board_pinned`, `board_taken`, `board_gone`): ten notes a board, the first take wins, words through the word filter and cut to 150 / 1000; kept by the site's signed `ledger/board/pin` and `ledger/board/take`, loaded from `ledger/boards` at start (which pins the opening notices from `data/boards.json` once); the console's `board_remove` |
| `verbs.go` | What one player does to another: the player menu's emotes (Hug, High five, Kiss, Moon, Splank), Soak and Play for (`verb_do`, `verb_done`, `verb_got`: same street, online, within 800 px, not blocked, no emotes in a race); Charades (the server keeps the word, hears street chat through Registry.OnChat, credits the guesser's 250 currants as why `charades`); Epic Blowout at a home with 12 players and 11 under the influence (`GRODDLE_VERBS_DEV=1`: 3 and 3) |
| `crowns.go` | Game of Crowns between real players: a ticket challenges the street, four play in a private arena, the server decides the holder, tags, locks and the clock below the play line from reported positions, and the winner's currants go through the site's signed `ledger/crowns`; a reload is a logout (out of the game, the rest play on); `crown_pending` tells a page a spent ticket's fate; owed rewards survive a restart (`-crowns-file`) |
| `mayhem.go` | Math Mayhem between real players (G397): a Game Pig puts players in one open game on the Game of Crowns arena (4 to 20), blue and red teams get numbers, the server does the math of every touch from reported positions (same team adds, two teams subtract, a 1 s lock) and the first answer at the 10-100 target wins; the winner's currants go through the site's signed `ledger/mayhem`; owed rewards survive a restart (`-mayhem-file`) |
| `credits.go` | What the server decides a player gets (currants quoins and their shards, race wins, takes from shared rocks, trees and nodes) goes to the site's ledger as signed batches (`POST /groddle/v1/ledger/credits`, idempotent per event id); at least once while the process runs (in-memory outbox, backoff 1 s to 60 s); needs `-ledger-url` |
| `follow.go` | Following another player: the ask and the leader's OK, the follower sent where the leader went (street to street and on a teleport), what ends it (any input, a private place, offline), streets followed (Stalker), teleports with followers counted at teleport_complete (Three's a Cloud, the Licensed Teleporter counters) and the Glitch Train chain |
| `summon.go` | Summoning another player (Teleportation V): the request and the Yes / No prompt, one at a time, where the summoner may summon from (no instance but a Party Space, no home), the summoner's game paying on Yes, and the target moved beside them or into the Party Space (joining the party) |
| `buddies.go` | Who on your buddy list is online and where, "added you", and the ignore hook party and trade ask |
| `im.go` | IMs between players (`im_send`, `im`, `im_state`, `im_read`, `im_close`): the sender is the socket's character, never blocked either way, through the word filter with markup taken out; kept for a player who is offline (a buddy, a reverse buddy or someone already in the conversation) and given when they are back, with each conversation's last 50 lines for 14 days (`-im-file`); never in the chat log |

[`owe.go`](owe.go) gives any module one way to hand a player a result that must reach them: `h.OweLocked(player, kind, id, msg)` keeps it for the character (not the socket) with an `oid`, sends it now when they are online and again on every connect and street join until the page answers `owed_ack` after the save that holds it (paced by `owed_pace.go`). [`delivery.go`](delivery.go) names how every message kind reaches the player (owed, acked by its module, kept at the site, an answer, a street's state, a game step, a moment); `delivery_test.go` fails on a kind it does not name.

[`modules.go`](modules.go) is how a module registers its kinds and its connect, join, leave and
offline hooks. The rules follow Tiny Speck's released server code
([glitch-GameServerJS](https://github.com/tinyspeck/glitch-GameServerJS)); each module cites the
files and lines it follows.

## Data

`data/*.json` holds what the server needs to know about the game's world: each street's quoins,
objects, Rook-ready shrines, race courses and the trade rules. They are generated from the game
repo, so the server and the game agree. With the game checked out beside this repo:

    cd ../groddle-afternoon
    node tools/build-realtime-quoins.mjs
    node tools/build-realtime-objects.mjs
    node tools/build-realtime-rook.mjs
    node tools/build-realtime-races.mjs
    node tools/build-realtime-projects.mjs
    node tools/build-realtime-feats.mjs
    node tools/build-realtime-trade.mjs
    node tools/build-realtime-crowns.mjs
    node tools/build-realtime-mayhem.mjs
    node tools/build-realtime-hoghaul.mjs
    node tools/build-realtime-boards.mjs
    node tools/build-realtime-visitors.mjs
    node tools/build-word-filter.mjs     (also testdata/word-filter-vectors.json, the cases the game and the site share)

The game's tests fail when this data is out of date.

## Tests

    go vet ./...
    go test -race ./...

One test compares tree fruit caps with the game's data, reading `../groddle-afternoon` (or
`GRODDLE_GAME_DIR`), and skips when the game isn't there. `GRODDLE_ROOK_DEV=1` turns on `rook_dev`
messages that start an attack or a wing beat on demand, for testing only, and `GRODDLE_PARTY_DEV=1`
turns on `party_space_dev`, which brings a Party Space's end near. `GRODDLE_FEATS_DEV=1` turns on `feat_dev`, which ends today's Feat soon or opens another now. `GRODDLE_TREES_DEV=1` lets `obj_act` carry `ms` for a poison's clock and turns on `obj_dev`, which sets a Piggy's hunger or mood or runs its tick. `GRODDLE_HALL_FEATURES=1` turns on the group hall work, which is still in development (hall_features.go: off by default, Austin 2026-12-08; off, Doon Way's hall street and every hall room refuse a join, the upgrades, open house, cabinet and shop answer nothing, and the hello frame's `halls` is false; on, the hello says `halls: true` and the game turns its own hall work on, which is how groddle.localhost tests the halls online).

State that outlives a restart: each system keeps a file beside `-secret-file` unless its flag names one, and `off` means memory only: `-trade-journal`, `-projects-file`, `-feats-file`, `-hi-file`, `-credits-file` (credits the ledger hasn't taken), `-objects-file` (dead and poisoned trees, street Piggies, rocks, nodes and trees), `-gardens-file` (the shared public gardens' plots and the picks a page has not saved yet; `-gardens off` stops sharing them), `-patches-file` (the shared street Patches, the plots dead street trees left and the grants a page has not saved yet; sharing is off until `-patches on`, G564; `-patches-seed` is the one-time payout's winners to plant, applied once each), `-rook-file` (rooked until revived, streets resting), `-quoins-file` (gone quoins, today's grabs), `-toys-file` (Koulato Cluster's arrival count and whether its jars are out), `-portals-file` (the spacetime portal doors poured from Door Drinks and their one chain), `-rare-stock-file` (how many of the rare vendor's counted rows the world has bought, and each sale), `-feast-file` (Pot Luck Day's Harvest Table), `-feast-day-file` (Thanksgiving Day's feast), `-new-ur-table-file` (Happy New Ur's party table), `-race-log-file` (how many races were played, counts only), `-meteor-file` (the night whose own meteor shower was turned off), `-pets-file` (released animals on the Quarter's lot blocks), `-owed-file` (players' results their page has not acknowledged, owe.go), `-hall-file` (the group halls' open houses), `-hall-goals-file` (the halls' weekly requests and mystery seeds), `-hall-shrine-file` (the group halls' shrines, votes and favor), `-crowns-file` (Game of Crowns rewards and wins the ledger hasn't answered), `-mayhem-file` (the same for Math Mayhem), `-party-file` (parties and Party Spaces), `-uses-file` (ledger uses not yet answered, given back after a restart), `-im-file` (players' IMs: offline delivery and each conversation's last 50 lines, 14 days) and `-proofs-file` (one-use proofs already spent: connect tickets, buddy adds, house keys, tend claims). The chat log is a directory, `-chatlog-dir` (`off`: no log), kept `-chatlog-days` days (chatlog.go). A bad file is moved aside and the system starts empty. Lane and dev servers must pass `off` (or their own paths) for every state flag, or they write over the live server's files.

## Licence

MIT, see [LICENSE](LICENSE). Groddle Afternoon is a fan project, not affiliated with or endorsed
by Tiny Speck or Slack.

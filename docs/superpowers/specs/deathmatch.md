# Deathmatch, King of the Hill and Capture the Flag

Status: built (`internal/livemap/gamemode.go`), in testing.

## Summary

Deathmatch (DM) is a fourth mode next to Default, PvE Only and Hybrid. It runs
timed matches, one arena at a time. Players get a random loadout, fight,
respawn with the loadout they hold, and are sent to a spawn point. When the
time is up the most kills wins; after a break everyone moves to the next arena.

## Arenas

- Each game has its own zones and groups, apart from Hybrid's and from each
  other's: `dmZones`/`dmGroups`, `kothZones`/`kothGroups` and
  `ctfZones`/`ctfGroups`. Switching games keeps every game's arenas, and the
  Zones tab and the map show the current game's.
  The Zones tab shows whichever set the mode uses.
- Each group is an arena; all its zones are one play area.
- Spawn points are map pins in a group (`+ Spawn`, then click the map). They
  are drawn as a green plus on a mint bubble.
- An arena is playable once it has a zone and a spawn point.

## Matches

- Match length: 15 minutes by default (1 to 180). Break: 30 s (1 to 600).
- With Deathmatch picked, the PvP/PvE tab lists the arenas. Drag them to set
  the order; Randomize picks a random other arena each match.
- Winner: the most kills. A tie goes to whoever reached that count first.
  Everyone online gets a popup with the result.
- After the break, everyone alive gets a new random loadout and is teleported
  into the next arena. Dead players go in when they respawn.
- "End match now" (or "Start next match" during the break) skips ahead.

## Joining and respawns

- Logging in gets a random loadout; after the join delay (5 s, 1 to 60) the
  player is teleported to a spawn point.
- A respawn gets the same loadout again, then the same teleport.
- Spawn points are picked at random, weighted toward the least used this
  match (weight 1/(1+k)³ for a point used k more times than the least used).
  Any point can come up on any spawn; the counts stay close. They reset each
  match.
- A player lands at a random spot within 5 m of the spawn point, so players
  sharing a point don't stack.
- Teleports use Y 0, which the mod puts on the ground. They go through the
  normal teleport command, so they don't set off "Possible Teleport".

## Leaving the arena

- Outside every zone of the arena (with its buffer) starts a 10 s countdown,
  with a warning popup. Walking back in cancels it.
- Otherwise the player is put on the edge of the zone they left through, on
  the line from its center through where they left.
- Logging off counts as leaving. The next login is a fresh join.

## Loadouts

- `loadouts.json` in ReCON's data folder: numbered slots (1 to 99), each with
  a name and its items in the mod's item shape (`type`, `slot`,
  `attachments`, `cargo`, `quantity`). See `examples/loadouts.json`.
- The Loadouts tab (Deathmatch only): "+ New loadout" makes a blank one at
  the next free number; Copy fills the loadout picked with what an online
  player has now, replacing what it had. A loadout can be renamed,
  renumbered or deleted; each saves at once. Its items are listed by body
  slot; an item opens in their place with what is on and in it, and Back
  goes up a level. Items aren't edited there.
- The file can also be edited by hand; ReCON reads it again when it changes.
  An unreadable file isn't written over from the Live Map.
- Loadouts replace the player's gear, every item pristine. Magazines are
  filled to full (their capacity comes with the copy).

## Chat commands

| Command | Effect |
|---|---|
| `!loadout list` | Shows the loadouts, e.g. "1 Sniper, 2 Rusher". |
| `!loadout #` | Swaps the player's gear for slot `#` now, kept for respawns. |

`!loadout` only works, and only shows in `!help`, while DM is on. The vehicle
commands (`!car`, `!truck`, `!boat`, `!vehicle`, `!remove`) are the opposite:
off and hidden while DM is on.

## Map

- The Settings button is now "Game Modes". The PvP/PvE tab's Mode menu has
  Deathmatch, which swaps the PvE cards for the match settings and shows the
  Loadouts tab.
- The pencil under Search unlocks every zone and spawn point to drag on the
  map. Esc or the bar at the top locks them again.
- While editing, a trash can shows under the pencil: dropping a zone's skull
  or a spawn point on it deletes it at once.

## King of the Hill and Capture the Flag

Two more modes in the same Mode menu. They use deathmatch's arenas,
loadouts, spawn points, rotation and match times; only the win differs.
Kills still count on the scoreboard in both.

### King of the Hill

- The arena's zones (with their buffers) are the hill. Each second a player
  is alive on it counts for them; the longest when the time is up wins.
- Ties: even time (whole seconds) goes to the most kills that match; even
  time and kills share the win ("Winners: A and B with 3:00 on the hill").
- Leaving the hill only stops the clock: nobody is returned to it, so spawn
  points can sit off the hill.
- A popup tells a player each full minute they reach ("On the hill: 2:00").

### Capture the Flag

- Each arena also needs flag points: + Flag in the Zones tab, drawn as a flag
  on a mint bubble. An arena without one isn't played in this mode.
- At the start of a match ReCON spawns a `StaticFlagPole` at each flag point.
  Poles already standing there (from an earlier match, or from before ReCON
  restarted) are removed and don't count.
- Players get their flags from their loadouts: put a `Flag_*` item in each
  loadout used for Capture the Flag. Any `Flag_*` item on a pole counts.
- The mod lists placed objects every 30 s, so a new pole shows up within
  30 s. From then ReCON watches it, and the mod sends what is on it every
  sync (about once a second).
- The first flag seen on a pole ends the match. The winner is whoever was
  last seen holding that flag: ReCON reads each player's inventory every 5 s,
  and every second within 30 m of a pole, and follows each flag by its item
  id, so two players with the same kind of flag, or a flag handed over or
  swapped, still count for the right player. A flag never seen in anyone's
  inventory goes to the live player nearest the pole, within 15 m; with
  nobody that close, the match ends without a winner.
- The poles are removed when the match ends.

## Open items

- Capture the Flag counts a flag as captured once it is on the pole, not
  once it is raised: the mod doesn't send the flag's height (`flag_mast`).
- `StaticFlagPole` has to be base building for the mod to list it as a
  placed object. Check that the poles show up on a test server.
- A leaderboard across matches.

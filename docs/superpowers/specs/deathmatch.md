# Deathmatch mode

Status: design agreed, not built. Open items are at the end.

## Summary

Deathmatch (DM) is a PvP mini-game on the Live Map. Players join a deathmatch
arena, get a random loadout, fight, respawn with the loadout they hold, and are
sent to a random spawn point. Players can switch loadouts at any time with
`!loadout`.

## Building blocks

- **PvP zones** are circles with a buffer percentage. Touching or overlapping
  zones form one area (`zoneGroups`), and the "Entering PvP Zone" and "Leaving
  PvP Zone" notices use areas.
- **PvP groups** (`PvPGroup`) only keep the zone list tidy. Behavior does not
  depend on them, except for the spawn flag below.
- **Loadouts** reuse the existing snapshot and restore code: the `loadouts`
  table stores an admin's snapshot, and the restore command with
  `Condition: "pristine"` and `Clear: true` applies it.

## Loadouts

- An admin sets up their character and runs `!save`. This is the existing
  command, restricted to mods and admins. The `loadouts` table keeps one row per
  GUID, and each `!save` replaces it. The server runs on a clean database, so
  this is fine.
- A small script, `get_loadout.sh N`, reads the admin's saved row, gunzips and
  unpacks the nested item list, and writes it into slot `N` of
  `deathmatch.json`. Other slots are left alone. Rerunning the same slot
  overwrites it. The script runs outside ReCON; a Go version under `cmd/` is
  planned.
- `deathmatch.json` lives in ReCON's data folder (`DataDir`). ReCON only reads
  it, at startup and on reload. Slot numbers are keys, so an empty slot is simply
  missing and `!loadout list` shows only the filled ones.
- Each item uses the mod's item shape, with nested `attachments` and `cargo`.

## Chat commands

| Command | Effect |
|---|---|
| `!loadout list` | Shows the numbered loadouts that are filled. |
| `!loadout #` | Replaces the player's gear with slot `#` immediately. No confirm step. |

`!loadout #` uses the restore code that `!equip` uses, without the confirm step.
`!save` and `!equip` are not used as player commands in this mode.

## Joining and loadouts

- A player who enters the match from outside gets a random loadout. That covers
  logging into the server and walking back in after leaving. Respawns do not
  reroll.
- Respawns keep the player's current loadout, including one picked with
  `!loadout #`.
- After the loadout is given, the player is teleported after a join delay. The
  delay is an admin setting, 5 seconds by default, allowed from 1 to 60 seconds.

## Spawns

- Arena spawns come from groups flagged as spawns (`PvPGroup.spawn`), set with
  a Spawns checkbox in the group header.
- Zones in a spawn group are markers only. They are ignored by the PvP rules, so
  they are not arena and do not merge into an arena through touching.
- Each spawn picks a random spawn zone, then a random point inside it. A point
  must be at least a minimum distance from every live player, an admin setting in
  meters. If no point fits, the spawn farthest from the nearest player is used.
- Spawns are used for the first join, every respawn, and every return after
  leaving.

- On the Live Map, spawn zones are drawn with a green heal icon (a plus) and a mint
  green bubble, to match the color palette.

## Leaving the arena

- Leaving is defined by the existing "Leaving PvP Zone" trigger: a player passes
  the outer buffer of every zone in the area.
- The notice starts a 10-second countdown, and warnings share the existing
  10-second cooldown (`pveNoticeEvery`). The current code applies that cooldown
  only to unbuffered zones, so deathmatch needs its own check for buffered arenas.
- If the player walks back inside before the countdown ends, nothing happens.
- Otherwise they are teleported to the circumference of the zone they left
  through, on the ray from that zone's center through their exit point. From
  there they can walk back in.
- Without a buffer, leaving means crossing the circle itself.
- Logging off counts as leaving. The next join gets a new random loadout.

## Rules inside the arena

- Arenas are PvP zones, so mixed mode must be on. Strict mode punishes every
  kill.
- Kills inside an arena skip PvE punishments and the death teleport-back.
- Deathmatch teleports must not trigger the "Possible Teleport" flag in
  `activity.go`.
- The `Always` punishment does not apply to kills inside an arena.

## Defaults not yet confirmed

- Gear is snapshotted on entry and restored on exit, including on disconnect.
  This prevents losing real gear to the arena.
- Scoring is kill counts shown in the arena. No leaderboard yet.

## Settings and UI

- The Settings button is to be renamed "Game Modes", and the dialog heading
  with it. A "Deathmatch" tab is added next to the PvP/PvE tab.
- The PvP Zones tab is called "Zones".
- The group header's show button is replaced by a Spawns checkbox. The zones'
  own show buttons stay.

## Open items

- **Teleport height.** The mod's handling of Y in a teleport command is not
  confirmed. If it does not snap to the ground, a height rule is needed.
- **Where the join delay setting lives.** It is part of the Game Modes dialog,
  alongside the Deathmatch tab.
- **Scoring.** Kill counts only, or a leaderboard as well.
- **Minimum spawn distance.** The default value is not chosen yet.

# !map: a player's own map code and link

2026-12-05. ReCON, branch `claude-mod`.

## Why

A separate site, ReCON-Map (its own domain), will show a player only
themselves and the zones. ReCON has no login, so players must never reach
ReCON: ReCON-Map calls ReCON from the private side and asks for one
player's data by a code that player got in game.

## Goals

- `!map` (everyone, needs recon-mod) whispers the player who types it:
  - `!map code`: their code, e.g. `a6adsf43`
  - `!map url`: their link, e.g. `https://reconlink.app/a6adsf43`
  - `!map`: both
- The code is random, 8 characters, lowercase letters and digits without
  look-alikes (no `0 o 1 l i`). It is made on the first ask and is the same
  for the rest of that game session: it survives server restarts (ReCON's
  restart grace keeps the session) and ReCON restarts (stored with the
  open session in the database). It ends when the session really ends.
- One endpoint for ReCON-Map: a code in, only that player's live map data
  out (name, world, x/z, heading, alive, health), or "not found" (unknown
  or ended code) / "offline".
- Wrong codes are rate limited per visitor.

## Non-goals

- ReCON-Map itself. Any change to the Live Map.
- `!code`, `!kick`, `!ban`, `!warning`: unchanged.
- Zones: ReCON-Map reads the existing `/api/mod/gas` and `/api/mod/tiers`.

## Approaches

- **Random code per game session, from a chat command (chosen).** Nothing
  to remember, ends by itself at logout, can't be worked out from public
  data.
- GUID-based code (today's `!code`): rejected, anyone can work it out from
  a Steam profile.
- Match the visitor's IP to the game session's: rejected, breaks on mobile
  data, VPNs and shared IPs.
- A long code that never changes: rejected, a shared link would leak the
  player's position for good.

## Decided

- Command name `!map`, subcommands `code` and `url` (user).
- The link is set in the chat commands settings (user): `!map` has message
  fields like the other commands; the link field defaults to empty, e.g.
  `Your map: https://reconlink.app/{code}`. Empty link field: `!map url`
  says the map isn't set up. Placeholders: `{code}`, `{player_name}`.
- Code stored as a column on `active_sessions` (moves with the session
  across a restart, gone when it closes). (My call.)

## Left to the builder

- Endpoint path and JSON shape (e.g. `GET /api/mod/mapcode/{code}`).
- Rate limit: ReCON-Map passes the visitor's IP in `X-Forwarded-For`;
  ReCON allows a few wrong codes per IP per minute, then 429.
- README: the `!map` row in the chat commands table, a note that ReCON-Map
  must reach ReCON privately.

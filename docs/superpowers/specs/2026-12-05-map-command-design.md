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
  for the rest of that game session, server restarts included (ReCON's
  restart grace keeps the session). Kept in ReCON's memory only, against
  the player: it ends when the session really ends, and a ReCON restart
  gives everyone a new code.
- One endpoint for ReCON-Map: a code and the visitor's IP in; only when the
  code is that player's and the IP is their game session's IP does it
  return that player's live map data (name, world, x/z, heading, alive,
  health). Anything else is one error, and ReCON-Map shows an error page.
- No rate limit: the code+IP pair is the check (user).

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
- Code in memory, keyed by the player's GUID (user); dropped when their
  session closes for good. The code+IP pair must both match (user): a
  player on another network (mobile data, VPN) can't use it.

## Left to the builder

- Endpoint path and JSON shape (e.g. `GET /api/mod/mapcode/{code}`).
- How ReCON-Map passes the visitor's IP (a query parameter or header).
- README: the `!map` row in the chat commands table, a note that ReCON-Map
  must reach ReCON privately.

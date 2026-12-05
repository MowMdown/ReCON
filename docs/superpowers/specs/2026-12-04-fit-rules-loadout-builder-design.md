# Fit rules, loadout builder and equipping players

2026-12-04. ReCON (branch `gaszone`) + recon-mod (branch `gaszone`).

## Why

Admins want to (1) build loadouts for game types (deathmatch today) from
scratch instead of only copying what an online player wears, and (2) put
items straight into a live player's slots from the player inventory page or
from a loadout: a scope on their rifle, a battery in the scope, a pistol in
the plate carrier's holster, a magazine in its pouch. Both need ReCON to know
what the game allows to go where. Nothing that doesn't fit should ever be
offered.

## Goals

- ReCON knows, for every spawnable item on the server (vanilla and the
  server's mods): the slots it can go in, the attachment slots it has and so
  what fits each, its cargo space and its size; for weapons the magazines
  they take, what they chamber and their internal capacity; for magazines and
  ammo piles which rounds and how many.
- Loadout builder: make a new, empty loadout and fill it slot by slot; edit
  copied loadouts the same way.
- Player inventory page: put an item into a player's empty or taken slot, or
  inside one of their containers.
- Every picker only lists items that fit.
- Inside space is drawn as the game's grid: each container's columns × rows,
  each item a gray block over the tiles it covers, labeled (e.g. "Cleaning
  Kit 2×3"). In loadouts items are dragged to where they go and rotated.

## Non-goals

- Item condition, wetness, food stage, liquids: items are given pristine, as
  loadouts are today. Magazines are given full.
- New game types. Loadouts stay deathmatch's `loadouts.json`.
- The offline tool (below) in this build.

## Anti-goals

- Offering an item where the game will refuse it, or claiming it worked when
  the server refused.
- A second, hand-kept list of rules that drifts from the game.

## Constraints

- recon-mod changes can't be run here (no DayZ server); the first server
  start with the new mod is the real test. The game files on this PC are
  readable (`~/.local/share/Steam/steamapps/common/DayZ/Addons`, 236 PBOs)
  and a throwaway reader for them exists (scratchpad `cfg/dzcfg.py`).
- Some fit rules live in game scripts, not config (e.g. CanReceiveAttachment
  overrides). Config gives the slots; the server's attach is the final check.
- Slot names differ in case between config entries (`weaponHandguardM4` vs
  `WeaponHandguardM4`): match case-insensitively.

## Approaches

- **A. The mod reads the rules from the loaded config at server start and
  sends them (chosen).** Matches the actual server, its mods and game
  updates. Needs a mod release; untestable until the server runs it.
- B. A rules file built from the game files on this PC, shipped with ReCON.
  Testable now, but vanilla-only and stale after updates.
- C. Both, B as the stand-in. Most work.

The user chose A: "if we can get the appropriate data from the game that is
all that matters." Later (not now): a small tool the user runs against their
game files that writes the same rules file, as a backup for when the server
hasn't sent its data.

## Design

### What the mod sends

The rules ride on the existing item catalog (`ReCON_Catalog`, sent in pages
of 1000 with the sync). Each `ReCON_CatalogItem` gains, read with
`ConfigGet*` from the same config path, with inheritance as the engine
resolves it:

| field | config | for |
|---|---|---|
| `slots` | `inventorySlot[]` (string or array) | where it can go |
| `att` | `attachments[]` | its attachment slots |
| `cargo` | `itemsCargoSize[]` [w, h], omitted when none or 0 | its inside space |
| `size` | `itemSize[]` [w, h] | room it takes inside something |
| `mags` | weapons: `magazines[]` | magazines it takes |
| `chamber` | weapons: `chamberableFrom[]` | rounds (and clips) it loads directly |
| `cap` | weapons: `chamberSize`; magazines and ammo: `count` | internal rounds / rounds held / stack |
| `ammo` | magazines: `ammoItems[]` | rounds it holds |

Empty fields are left out to keep the sync small. `cargo` is columns ×
rows as the game draws it (`itemsCargoSize[] = {6, 4}`: 6 across, 4 down);
`size` is width × height, before any turn. Plus one list for the
whole server: each slot name with its `CfgSlots Slot_<name> displayName`
(e.g. `VestHolster` → "Holster"), for labels.

Examples from vanilla config: `Mag_STANAG_30Rnd` cap 30, ammo
`Ammo_556x45`, `Ammo_556x45Tracer`; M4A1 mags include it, chamber the same
rounds. `PlateCarrierVest` att `VestHolster`, `VestPouch`, `VestGrenadeA..D`;
`PlateCarrierHolster` slots `VestHolster`/`Belt_Right`, att `Pistol`;
`PlateCarrierPouches` slot `VestPouch`, cargo 5×3. Mosin: no mags, chamber
`Ammo_762x54`(+Tracer) and `Mag_CLIP762x54_5Rnd`, cap 5.
`UniversalLight`, `NVGoggles`, `PersonalRadio` att `BatteryD`;
`Battery9V` slot `BatteryD`. `Crowbar` slot `Backpack_1`; backpacks att
`Backpack_1`.

Live inventory (`ReCON_Item`, sent with each player) gains `flip` (the item
is turned: width and height swapped), from its `InventoryLocation`. Without
it a turned item can't be drawn: in a sample snapshot a 3×1 Plastic Bottle
Suppressor sits at row 0, column 3 of 5×4 cargo pants with a battery at
column 4, so it must stand 1×3.

### ReCON: the rules

- Stored with the catalog (`CatalogItem` gains the fields); served by
  `GET /api/mod/items` as now, so the browser has them wherever it has the
  catalog. Kept in memory only, like the loot tiers: while the mod is away
  the page gets the list it last sent (`live` false); nothing until it first
  sends one after ReCON starts. (No `fitrules.json`: dropped 2026-12-05.)
- One browser helper answers "what fits here":
  - attachment slot S of item P: items whose `slots` contain S (any case)
    and S is in P's `att`; and for a weapon's magazine slot, only items in
    its `mags`;
  - a body slot (Head, Vest, Back…): items whose `slots` contain it;
  - inside a container: any item that isn't a vehicle, animal or infected
    and whose size (either way round) fits the container's grid.
- A weapon's magazine slot is the `mags` list; its own internal rounds come
  from `chamber` (rounds only) up to `cap`.

### The grid

- Drawn for every item with `cargo`: its columns × rows of tiles. Each item
  inside is a gray block covering its tiles (width × height, swapped when
  turned), labeled with a short name and its size; hover gives the full
  name. Free tiles are empty.
- Live player: read-only, from the positions and `flip` the mod sends; it
  shows exactly what the game has.
- Loadouts: an added item goes in the first free spot scanning rows top to
  bottom, columns left to right, upright first, then turned; if neither
  fits anywhere it's listed under the grid as "won't fit: dropped on the
  ground when given". Click and drag moves an item: the tiles it would
  cover show green where it can drop and red where it can't; pressing
  Space while dragging turns it. Dropping on a red spot puts it back.
  Dragging into another container's grid in the same loadout moves it
  there if it fits.
- Positions (row, column, turned) are saved with the loadout and the mod
  gives each item exactly there (`CreateEntityInCargoEx` with row, col,
  flip); a spot the game refuses falls back to best fit, then the ground.
- Space only acts during a drag (no page-wide shortcut otherwise).
- Touch (phones, tablets): tapping an item turns it where it stands. If the
  turned item fits there it's saved at once. If not, it shows red and is
  "unplaced": drag it to a spot where it fits (green) to lock it in, or tap
  it again to turn it back to where it was. Anything else (opening another
  item, leaving the page) also puts it back. Nothing unplaced is ever saved.
  Touch drag works as mouse drag; a long press isn't needed. Tiles stay at
  least 28 px on small screens; a wide grid scrolls sideways in its box.

### Loadout builder (Settings › Loadouts)

- "New loadout" makes an empty one (next free number, no name); copying from
  a player stays.
- The loadout shows the body slots as today. An empty slot has an Add
  button: a picker (the spawn list's search, kind filter, variant dropdowns)
  of only the items that fit. Picking fills it.
- An item opens as today; its attachment slots are listed, filled or empty,
  each empty one with Add (only fitting items). Under them its grid, with
  Add (any carryable item that fits it, with a count: each copy placed in
  the next free spot).
- Every filled slot and inside item has Remove; Replace is Remove then Add.
- Magazines are given full; a magazine whose ammo list has more than one
  round type gets a round dropdown (default the first: plain before tracer).
  A weapon's mag slot offers its magazines; a weapon with no mags but
  cap > 1 gets "Loaded with" (its rounds, full).
- Saved at once, as renames are today. Same `loadouts.json` format the mod
  reads, plus `row`, `col`, `flip` on items inside something. Copied
  loadouts take positions from the player's live inventory.

### Player inventory page

- In the item detail, each attachment slot of the item is listed; empty and
  filled ones have Add/Swap, which opens the fitting-items picker. The body
  slot list gets the same for empty body slots. Containers get "Put inside".
- Each sends one new mod command:
  `equip {guid, parent item id (0 = the player), slot ("" = inside), type,
  round type (optional)}`.
- Mod side: a slot that's taken has its item dropped on the ground at the
  player, or deleted if the game can't drop it in the same action (the
  builder says which it did); then `CreateAttachmentEx(type, slot)` or
  `CreateInInventory` for inside, which finds the best fit; inside with no
  room puts it on the ground. Magazines are made full. A refusal (the game's
  scripts said no) comes back as an error shown in the dialog, like other
  actions.
- Giving a whole loadout to a live player uses the existing restore path:
  their inventory is cleared and rebuilt from the loadout.

## Left to the builder

- Exact field names on the wire, page sizes, how slot labels are shown when
  `CfgSlots` has none (use the slot name, split at capitals).
- Whether "Put inside" also offers the player's hands.
- Moving items in a live player's grid (would need a mod move command):
  not in this build; their grid is read-only.
- Whether rounds loaded into a weapon's chamber are offered for weapons
  with magazines (default: no; the magazine fills it as the restore does).
- Recording which mod version sends the rules, and hiding the new buttons
  (with a "needs recon-mod X" note) when the connected mod is older.

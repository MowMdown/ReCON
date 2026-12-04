# Fit Rules, Loadout Builder and Equipping Players Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** recon-mod sends the game's fit rules (slots, attachments, cargo grids, sizes, magazines, rounds); ReCON uses them to build loadouts slot by slot with a drag-and-rotate cargo grid, and to equip live players.

**Architecture:** The mod adds the rules to each catalog item it already sends; ReCON keeps them with the catalog (and in `fitrules.json`), serves them in `/api/mod/items`, and the browser answers "what fits here" from them. Placing items uses one new mod command (`equip`) for live players and the existing `restore` path (now with cargo positions and round types) for loadouts.

**Tech Stack:** Enforce Script (recon-mod, branch `recon-sa`), Go 1.27 (ReCON, branch `claude-mod`), classic browser JS/CSS (Live Map), Node 22 (podman image `docker.io/library/node:22-alpine`, already pulled) for JS tests.

**Spec:** `docs/superpowers/specs/2026-12-04-fit-rules-loadout-builder-design.md`

## Global Constraints

- ReCON commits go to `claude-mod`; recon-mod commits to `recon-sa` (in `~/Projects/ReCON-Mod`). Commit and push after each task. No releases unless the user asks.
- recon-mod version becomes `1.1.0`; ReCON `MinMod` becomes `"1.1.0"` and `recon-mod.version` stays until a release.
- American English in UI text, docs, comments, commit messages. Identifiers, data keys and game class names unchanged.
- Live Map JS: classic scripts in one global scope, joined in `order.txt` order; a new file is added to `internal/livemap/static/js/players/order.txt`. Top-level code may only use what loads before it.
- Never redraw a whole dialog when data updates: patch changed parts (`setHTML` only-when-changed, `patchRows`), so scroll, focus, open menus and drags survive the 1 s refresh.
- Slot names match case-insensitively everywhere (`weaponHandguardM4` = `WeaponHandguardM4`).
- `cargo` is [columns, rows] (`itemsCargoSize[] = {6, 4}`: 6 across, 4 down); `size` is [width, height] upright; turned (`flip`) swaps them.
- Items are given pristine; magazines full; internal magazines full.
- Space acts only during a grid drag; no page-wide key handlers otherwise.
- Touch: tap turns an item in place; fits → saved; else red "unplaced" until dragged to a green spot or tapped back; leaving restores it. Nothing unplaced is saved. Tiles ≥ 28 px; wide grids scroll sideways in their box.
- recon-mod scripts can't be compiled or run here: each mod task ends with a self-review against the DayZ scripts in `~/Projects/DayZ-Script-Diff/scripts` for every engine call used, and the user's first server start is the real test.

## Review Focus

- A turned item from a live player (`flip`) drawn at its turned size; an item hanging past the grid edge (bad data) clipped, not breaking the grid. → Task 6 test `gridHTML draws turned and clips overflow`.
- A slot taken when equipping: the old item ends up on the ground or deleted, never both lost and the new one refused. → Task 3 self-review checklist item.
- Dragging onto a spot partly covered by the item itself (moving one tile over) is allowed. → Task 5 test `canPlace ignores the item being moved`.
- An item bigger than the container both ways is never offered for "inside". → Task 5 test `insideItems leaves out what can't fit either way`.
- A loadout saved by an older ReCON (no `pos`) still loads and places by first fit. → Task 4 test `TestLoadItemsWithoutPos`.

---

## File Structure

recon-mod (`~/Projects/ReCON-Mod/ReCON/scripts`):
- `3_Game/ReCON/ReCON_Protocol.c` — `ReCON_CatalogItem` fit fields, `ReCON_SlotName`, sync `slots`, `ReCON_Item.flip`/`ammo`, `ReCON_Command.ammo`, `equip` doc.
- `4_World/ReCON/ReCON_Catalog.c` — read the fit fields and slot labels.
- `4_World/ReCON/ReCON_Module.c` — send `slots` with the first catalog page; `PAGE` 250.
- `4_World/ReCON/ReCON_Inventory.c` — `flip` for cargo items.
- `4_World/ReCON/ReCON_Restore.c` — cargo positions, round types.
- `4_World/ReCON/ReCON_Equip.c` (new) — the `equip` command.
- `4_World/ReCON/ReCON_Actions.c` — dispatch `equip`.
- `config.cpp` / version constant — `1.1.0` (wherever `1.0.9` is now).

ReCON (`~/Projects/ReCON/internal/livemap`):
- `modtypes.go` — `CatalogItem` fit fields, `SlotName`, `Item.Flip`/`Ammo`, `Command.Ammo`.
- `modlink.go` — keep `slots`, save/load `fitrules.json`, `Queue` checks `equip`, `MinMod`.
- `fitrules.go` (new) + `fitrules_test.go` — the saved copy.
- `handlers.go` — `/api/mod/items` adds `slots`, `live`.
- `loadouts.go` — `loadItem.Pos`, `Ammo`; give-a-loadout route.
- `static/js/players/fit.js` (new) — rules helpers and grid math.
- `static/js/players/grid.js` (new) — grid drawing and drag/rotate.
- `static/js/players/picker.js` (new) — "pick an item that fits" modal.
- `static/js/players/dialog.js`, `static/js/app.js`, `static/css/player.css`, `templates/live.html`.
- `jstest/fit.test.js`, `jstest/grid.test.js`, `jstest/load.js` (new) — Node tests loading the static scripts.

---

### Task 1: Mod sends the fit rules

**Files:**
- Modify: `ReCON-Mod/ReCON/scripts/3_Game/ReCON/ReCON_Protocol.c:183-188` (and the sync class near line 25-29)
- Modify: `ReCON-Mod/ReCON/scripts/4_World/ReCON/ReCON_Catalog.c`
- Modify: `ReCON-Mod/ReCON/scripts/4_World/ReCON/ReCON_Module.c:240-250`
- Modify: the mod version (`grep -rn 1.0.9` in ReCON-Mod) → `1.1.0`

**Interfaces:**
- Produces (JSON per catalog item, empty ones omitted by leaving arrays empty/ints 0): `slots: string[]`, `att: string[]`, `cargo: [cols, rows]`, `size: [w, h]`, `mags: string[]`, `chamber: string[]`, `cap: int`, `ammo: string[]`; sync gains `slots: [{name, label}]`, sent only when `catalogAt == 0`.

- [ ] **Step 1: Add fields** to `ReCON_CatalogItem`: `ref TStringArray slots, att, mags, chamber, ammo; ref TIntArray cargo, size; int cap;` and class `ReCON_SlotName { string name; string label; }`; sync class gains `ref array<ref ReCON_SlotName> slots`.
- [ ] **Step 2: Read them** in `ReCON_Catalog.Section` after `kind`, from `path`: `inventorySlot` (if `ConfigIsExisting` and `ConfigGetType == CT_ARRAY` use `ConfigGetTextArray`, else one `ConfigGetText`, skip ""), `attachments`, `itemsCargoSize` / `itemSize` (`ConfigGetIntArray`; keep cargo only when both > 0), weapons `magazines`, `chamberableFrom`, `chamberSize` → `cap`; magazines/ammo `count` → `cap`, `ammoItems`. Skip vehicles/animals/infected (rules are for items). Add `static void Slots(array<ref ReCON_SlotName> out)`: each child of `CfgSlots` named `Slot_X` → name from its `name` entry, label from `displayName` (keep "" when it starts with `$` and `Widget.TranslateString` isn't available — ReCON makes a label).
- [ ] **Step 3: Send** — `ReCON_Catalog.PAGE` 1000 → 250 (each entry is ~5× larger); `ReCON_Module` fills `sync.slots` when `sync.catalogAt == 0`, read once at start beside `ReCON_Catalog.Read`.
- [ ] **Step 4: Self-review** every `ConfigGet*` call against `DayZ-Script-Diff/scripts/1_core` / `3_game` signatures (`grep -rn "proto native.*ConfigGet" ~/Projects/DayZ-Script-Diff/scripts`), and check with the PBO reader that the paths exist: `python3 -I /tmp/claude-1000/s/835515752088/scratchpad/cfg/q3.py ~/.local/share/Steam/steamapps/common/DayZ/Addons` lists `inventorySlot`, `attachments`, `itemsCargoSize`, `itemSize`, `magazines`, `chamberableFrom`, `chamberSize`, `count`, `ammoItems` for M4A1, PlateCarrierVest, Mag_STANAG_30Rnd. (If the scratchpad is gone, skip the reader check and say so.)
- [ ] **Step 5: Commit** in ReCON-Mod: `git commit -am "Catalog: send fit rules (slots, attachments, cargo, sizes, magazines, rounds) and slot labels; version 1.1.0"` and push `recon-sa`.

### Task 2: Mod sends turned items and gives positions and round types

**Files:**
- Modify: `ReCON_Protocol.c` (`ReCON_Item`: `bool flip; string ammo;`), `ReCON_Inventory.c:51-70`, `ReCON_Restore.c:150-195`

**Interfaces:**
- Produces: live `ReCON_Item.flip`; restore honors `row`/`col`/`flip` (row ≥ 0 means "in cargo at"), and `ammo` (a round item class, e.g. `Ammo_556x45Tracer`).

- [ ] **Step 1:** In `Cargo()`, set `it.flip` from `e.GetInventory().GetCurrentInventoryLocation(il)` → `il.GetFlip()`.
- [ ] **Step 2:** In `Make()`, when `parent && !attach && it.row >= 0`: `parent.GetInventory().CreateEntityInCargoEx(it.type, 0, it.row, it.col, it.flip)` first; falls back to today's `CreateEntityInCargo`, then `InInventory`, then ground.
- [ ] **Step 3:** In `Apply()`, when `it.ammo != ""`: a `Magazine` → `ServerSetAmmoCount(0)` then `ServerStoreCartridge(0, bullet)` `GetAmmoMax()` times, `bullet` = `ConfigGetText("CfgMagazines " + it.ammo + " ammo")`; a `Weapon_Base` with `HasInternalMagazine(-1)` → `SpawnAmmo(it.ammo, WeaponWithAmmoFlags.CHAMBER)`. Without `ammo`, today's behavior.
- [ ] **Step 4: Self-review** `GetFlip`, `CreateEntityInCargoEx`, `ServerStoreCartridge`, `SpawnAmmo`, `HasInternalMagazine` against `DayZ-Script-Diff` (`3_game/systems/inventory/inventorylocation.c:95`, `inventory.c:151`, `4_world/entities/firearms/weapon_base.c:768`).
- [ ] **Step 5: Commit** `"Inventory: send turned items; restore: cargo positions and round types"`, push.

### Task 3: Mod `equip` command

**Files:**
- Create: `ReCON-Mod/ReCON/scripts/4_World/ReCON/ReCON_Equip.c`
- Modify: `ReCON_Actions.c` (switch near line 154), `ReCON_Protocol.c` (`ReCON_Command`: `string ammo;` + doc line)

**Interfaces:**
- Consumes: Task 2's `Apply`-style filling (reuse `ReCON_Actions.FillUp`, and the ammo logic factored as `static void ReCON_Restore.LoadRounds(EntityAI e, string ammo)`).
- Produces: command `equip` on a player: `text` class, `stat` slot name ("" = inside), `target` parent item id as a string ("" or "0" = the player; a string because ids can pass 2^24 and `value` is a float), `ammo` optional round class. Error strings: `"<type> doesn't go in <slot>"`, `"no item <id> on them"`, `"the game wouldn't put <type> there"`.

- [ ] **Step 1:** `static string ReCON_Equip.Run(PlayerBase p, string type, string slot, int parentId, string ammo)`: find the parent (the player, or the entity with `GetID() == parentId` from `p.GetInventory().EnumerateInventory(InventoryTraversalType.PREORDER, list)`). Slot given: `id = InventorySlots.GetSlotIdFromString(slot)`; taken → `p.ServerDropEntity(old)`; if `parent.GetInventory().FindAttachment(id)` is still set → `old.Delete()` and run the create 500 ms later (`CallLater`, like `RunLater`). Then `CreateAttachmentEx(type, id)`. Inside: `parent.GetInventory().CreateInInventory(type)`, else `ReCON_Actions.OnGround(p, type, 0, 1)`. Then `FillUp`, `LoadRounds`.
- [ ] **Step 2:** Dispatch `case "equip": err = ReCON_Equip.Run(p, c.text, c.stat, c.target.ToInt(), c.ammo);`.
- [ ] **Step 3: Self-review** checklist: `ServerDropEntity`, `FindAttachment`, `GetSlotIdFromString`, `CreateAttachmentEx`, `EnumerateInventory` signatures in DayZ-Script-Diff; old item is never deleted when the drop worked; the new item never created twice.
- [ ] **Step 4: Commit** `"equip: put an item in a player's slot or inside one of their items; a taken slot's item is dropped"`, push.

### Task 4: ReCON keeps and serves the rules; loadouts keep positions

**Files:**
- Modify: `internal/livemap/modtypes.go:122-126, 180-200` and `Command`
- Create: `internal/livemap/fitrules.go`, `internal/livemap/fitrules_test.go`
- Modify: `internal/livemap/modlink.go:33, 407-434, 785-805`, `handlers.go:66-70`, `loadouts.go:41-75`, `loadouts_test.go`

**Interfaces:**
- Produces: `CatalogItem{Type, Name, Kind, Slots, Att []string; Cargo, Size []int; Mags, Chamber []string; Cap int; Ammo []string}` (json `slots,att,cargo,size,mags,chamber,cap,ammo`, all `omitempty`); `SlotName{Name, Label string}`; `Item.Flip bool "flip"`, `Item.Ammo string "ammo,omitempty"`; `Command.Ammo string "ammo,omitempty"`; `loadItem.Pos []int "pos,omitempty"` = [row, col, flip 0|1] for items in cargo, `loadItem.Ammo`; `GET /api/mod/items` → `{ok, items, complete, slots, live}`; `func saveFitRules(items []CatalogItem, slots []SlotName) error`, `func loadFitRules() ([]CatalogItem, []SlotName, bool)` in `fitrules.go` (file `fitrules.json` in `dataDir`).

- [ ] **Step 1: Write failing tests**
  - `TestFitRulesRoundTrip`: `saveFitRules` then `loadFitRules` gives the same `Mags`, `Cargo`, slot labels.
  - `TestQueueEquipChecksSlot`: with a catalog where `PlateCarrierHolster` has `Slots ["VestHolster","Belt_Right"]`, `Queue` of `equip` `{Text:"PlateCarrierHolster", Stat:"vestholster"}` succeeds and `{Stat:"Back"}` fails with `"PlateCarrierHolster doesn't go in Back"`; unknown type fails as `spawn` does.
  - `TestLoadItemsWithoutPos`: `fromLoadItems` of an item with no `pos` in cargo gives `Row -1, Col -1`; with `pos [2,3,1]` gives `Row 2, Col 3, Flip true`; `toLoadItems` writes `pos` only for `Slot == "" && Row >= 0`.
  - `TestModItemsServesSavedRules`: mod not connected, `fitrules.json` present → `/api/mod/items` has `complete true, live false` and the saved items.
- [ ] **Step 2: Run** `cd ~/Projects/ReCON && go test ./internal/livemap -run 'FitRules|QueueEquip|LoadItemsWithoutPos|ModItemsServes'` — expect FAIL (undefined).
- [ ] **Step 3: Implement** fields; `takeCatalog` keeps `req.Slots` and calls `saveFitRules` (log, don't fail, on error) when complete; `Catalog()` falls back to `loadFitRules()` when not connected (returns `live=false`); `Queue` `equip` like `spawn` plus the slot check (case-insensitive) and `Target` digits-only; `MinMod = "1.1.0"`.
- [ ] **Step 4: Run** the same `go test` → PASS; then `go test ./internal/livemap` → PASS; `go vet ./...` clean.
- [ ] **Step 5: Commit** `"Fit rules: keep and serve the mod's rules (and fitrules.json); equip command; loadouts keep cargo positions and round types; needs recon-mod 1.1.0"`, push `claude-mod`.

### Task 5: Browser rules helpers and grid math

**Files:**
- Create: `internal/livemap/static/js/players/fit.js` (add after `players/tools.js` in `players/order.txt`)
- Create: `internal/livemap/jstest/load.js`, `internal/livemap/jstest/fit.test.js`
- Modify: `players/tools.js` `fetchCatalog` to keep `d.slots` in `slotNames` (`{name lower → label}`)

**Interfaces:**
- Produces (globals): `fitsSlot(type, slot) → bool`; `slotItems(parentType, slot) → catalog items` (attachment slot; a weapon's `magazine` slot → only its `mags`); `bodyItems(slot) → items`; `insideItems(containerType) → items` (not vehicle/animal/infected, fits upright or turned); `cargoOf(type) → [cols, rows] | null`; `sizeOf(type, flip) → [w, h]` (default [1,1]); `roundsFor(type) → string[]` (mag `ammo`, or weapon `chamber` of kind `ammo` when no `mags` and `cap > 1`); `canPlace(cols, rows, placed, w, h, row, col, skip) → bool` (`placed`: `[{key,row,col,w,h}]`, `skip` a key); `firstFit(cols, rows, placed, type) → {row, col, flip} | null` (rows top→bottom, cols left→right, upright pass then turned pass); `slotName(slot) → label` (from `slotNames`, else `slotLabel`).
- `jstest/load.js`: `module.exports = files => vm context` that runs the listed static files with stubs (`document` minimal, `esc`, `item = t => t`) and returns the context.

- [ ] **Step 1: Write failing tests** (`node --test`), with a small fixture catalog (M4A1 att `weaponOptics`, mags `Mag_STANAG_30Rnd`; ACOGOptic slots `WeaponOptics`; PlateCarrierPouches cargo [5,3]; ALICE cargo [8,8]; WeaponCleaningKit size [2,3]; ImprovisedSuppressor size [3,1]; CargoPants cargo [5,4]):
  - `fitsSlot is case-insensitive`: `fitsSlot('ACOGOptic','weaponOptics') === true`.
  - `slotItems magazine slot`: `slotItems('M4A1','magazine').map(t=>t.type)` equals `['Mag_STANAG_30Rnd']`.
  - `firstFit turns when needed`: in CargoPants with suppressors at (0,0) and (1,0) and a 9V at (0,4),(1,4), `firstFit(5,4,placed,'ImprovisedSuppressor')` → `{row:2,col:0,flip:false}`; in a 1×3 column grid `firstFit(1,3,[], 'ImprovisedSuppressor')` → `{row:0,col:0,flip:true}`.
  - `canPlace ignores the item being moved`: a 2×3 kit at (0,0) can move to (0,1) when `skip` is its key; not without `skip`.
  - `insideItems leaves out what can't fit either way`: a 3×3 T-shirt's list has the cleaning kit (2×3) but not the ALICE bag (6×7).
- [ ] **Step 2: Run** `cd ~/Projects/ReCON && podman run --rm --network none -v "$PWD":/w:ro,Z -w /w docker.io/library/node:22-alpine node --test internal/livemap/jstest/` → FAIL.
- [ ] **Step 3: Implement** `fit.js`.
- [ ] **Step 4: Run** the same → PASS.
- [ ] **Step 5: Commit** `"Live Map: fit rules helpers and cargo grid math (fit.js), with Node tests"`, push.

### Task 6: The grid: drawing, drag, rotate, touch

**Files:**
- Create: `internal/livemap/static/js/players/grid.js` (after `fit.js` in order.txt)
- Modify: `internal/livemap/static/css/player.css`
- Create: `internal/livemap/jstest/grid.test.js`

**Interfaces:**
- Consumes: Task 5 `sizeOf`, `canPlace`.
- Produces: `gridHTML(key, cols, rows, items) → string` where `items` = `[{key, type, label, row, col, flip}]`: a `.cgrid` box (`data-grid=key`, CSS grid `cols × rows`, tile ≥ 28 px, `overflow-x:auto` wrapper `.cgridbox`), each item a `.cgitem` (`data-gi=item.key`, `grid-row`/`grid-column` spans from `sizeOf(type, flip)`, clipped to the grid), labeled `label + ' ' + w + '×' + h`, `title` = full name. `enableGridDrag(root, onDrop)` attaches pointer handlers under `root` once: drag shows `.ok`/`.bad` tile overlays; Space during a drag toggles `flip`; touch tap (no move > 6 px) turns in place → if `canPlace`, `onDrop({gi, grid, row, col, flip})`, else marks `.unplaced`, next tap turns back, a drag to an ok spot drops it; `cancelUnplaced(root)` restores. `onDrop` gets the target grid key (cross-grid moves).

- [ ] **Step 1: Write failing tests**: `gridHTML draws turned and clips overflow` — a 3×1 item with `flip:true` at (0,3) in a 5×4 grid spans 1 column and 3 rows; an item at col 4 with width 3 spans only 1 column; the label reads `Plastic Bottle Suppressor 3×1` turned shows `1×3`.
- [ ] **Step 2: Run** the Node command → FAIL.
- [ ] **Step 3: Implement** `gridHTML`, `enableGridDrag`, CSS (`.cgrid`, `.cgitem` gray, `.cgtile.ok` green, `.cgtile.bad` red, `.unplaced` red outline; American "gray").
- [ ] **Step 4: Run** → PASS. Manual check after Task 8 (below).
- [ ] **Step 5: Commit** `"Live Map: cargo grid with drag, Space to turn, tap to turn on touch"`, push.

### Task 7: Player inventory: grid, Add/Swap, Put inside, give a loadout

**Files:**
- Create: `internal/livemap/static/js/players/picker.js` (after `grid.js`), modal markup `#fitModal` in `templates/live.html`
- Modify: `players/dialog.js` (`itemDetail` call at ~line 437, `renderInvBody` ~404-438, `cmdText` ~470), `loadouts.go` (route), `livemap.go` (route list)

**Interfaces:**
- Consumes: Task 5 helpers, Task 6 `gridHTML`, Task 4 `equip` and `Item.Flip`.
- Produces: `openFitPicker({title, items, rounds?, count?}) → Promise<{type, ammo, count} | null>` (search + kind filter + variant dropdowns via `itemRows`; `rounds(type)` shows a round dropdown when >1; `count` shows a 1-20 count); route `POST /api/mod/players/{guid}/loadout/{slot}` queues the loadout's restore command (as deathmatch builds it: `Condition "pristine", Clear true`); `cmdText` case `equip`: `'Put ' + name + (stat ? ' on ' + slotName(stat) : ' inside')`.

- [ ] **Step 1: Write failing Go test** `TestGiveLoadoutQueuesRestore`: a saved loadout 3, POST `/api/mod/players/{guid}/loadout/3` → one queued `restore` with its items and `Clear true`; unknown slot → 404 `"no loadout 9"`.
- [ ] **Step 2: Run** `go test ./internal/livemap -run GiveLoadout` → FAIL; implement the route; → PASS.
- [ ] **Step 3: Implement the page**: item detail lists every slot in the item's `att` (from the catalog), filled or `Empty`, each with Add (empty) or Swap (filled) → `openFitPicker({items: slotItems(type, slot)})` → `act('equip', {text, stat: slot, target: String(parentId), ammo})`. Body slot rows get the same with `bodyItems(slot)` and target "0". Items with `cargoOf(type)` show `gridHTML` (read-only, positions from `row`/`col`/`flip`) and "Put inside" → `insideItems(type)`. Player Tools get "Give loadout" (select of `lds` + Give, confirm in place, `inlineConfirm`). All through `setHTML`/`patchRows` (no full redraws).
- [ ] **Step 4: Verify** `go test ./internal/livemap` PASS, Node tests PASS, `go build ./...` OK.
- [ ] **Step 5: Commit** `"Live Map: equip players from their inventory (Add/Swap, Put inside), cargo grids, give a loadout"`, push.

### Task 8: Loadout builder

**Files:**
- Modify: `internal/livemap/static/js/app.js:790-945` (Loadouts section), `templates/live.html` (Loadouts pane: Add buttons area)

**Interfaces:**
- Consumes: Tasks 5-7 (`slotItems`, `bodyItems`, `insideItems`, `firstFit`, `canPlace`, `roundsFor`, `gridHTML`, `enableGridDrag`, `openFitPicker`), `ldSave`.
- Produces: loadout items with `row`/`col`/`flip` for cargo, `ammo` for magazines/internal weapons.

- [ ] **Step 1:** Top level: empty body slots get Add (`bodyItems`). Item view: every `att` slot listed (filled: Remove/Swap; empty: Add with `slotItems`; a weapon's `magazine` slot offers `mags` with a round dropdown). Weapons with no `mags` and `cap > 1` show "Loaded with" (`roundsFor`) saving `ammo`. Magazines show a round dropdown when `roundsFor` has > 1 (default first). Containers show `gridHTML` with drag (`enableGridDrag` → update `row/col/flip`, move between grids by address) and Add inside (`insideItems`, count: each copy via `firstFit`; none → listed under the grid "Won't fit: dropped on the ground when given", kept with `row -1`). Each change calls `ldSave` once (no save while an item is unplaced).
- [ ] **Step 2: Manual check** (run ReCON locally with a saved `fitrules.json` from the Node fixture or the user's server): build a loadout with M4A1 + ACOG + STANAG (tracer), plate carrier + holster + CZ75 + pouches with 3 mags dragged into place, one turned with Space; on a phone-width window (devtools touch) tap-turn an item into a spot where it doesn't fit, see red, tap back. Reload: positions kept.
- [ ] **Step 3: Verify** `go test ./internal/livemap`, Node tests, `go build ./...`.
- [ ] **Step 4: Commit** `"Live Map: loadout builder: add by slot, cargo grid with drag and turn, round types"`, push.

### Task 9: Whole-branch check

- [ ] **Step 1:** `go test ./...`, `go vet ./...`, Node tests — all pass.
- [ ] **Step 2:** Re-read the spec; tick each section against the tasks; note anything left (the offline game-files tool is a later step, not here).
- [ ] **Step 3:** Update `~/.claude/projects/-var-home-mowmdown-Projects/memory/recon-open-items.md` with: mod 1.1.0 untested on a server; what to check first (catalog sync size, `equip` swap, cargo positions, turned items, tracer rounds).

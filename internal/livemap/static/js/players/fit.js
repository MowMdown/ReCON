// ---- Fit rules: what goes where, from the game (recon-mod 1.1.0 on) ----

// Each catalog item may carry: slots (where it can go), att (the slots it
// has), cargo ([columns, rows] inside), size ([width, height] upright),
// mags (a weapon's magazines), chamber (what a weapon loads directly), cap
// (a weapon's internal rounds; a magazine's or ammo's count), ammo (a
// magazine's rounds). Slot names match in any case.

// slotNames is each slot's name in the game, by lower-case slot name
// (set with the catalog; a var so it is shared with the page's other scripts).
var slotNames = {};

function slotName(slot) {
	const n = slotNames[String(slot).toLowerCase()];
	return n && n[0] !== '#' && n[0] !== '$' ? n : slotLabel(slot);
}

function lc(list) { return (list || []).map(s => s.toLowerCase()); }

// fitsSlot says whether type can go in slot.
function fitsSlot(type, slot) {
	const it = catalogBy[type];
	return !!it && lc(it.slots).includes(String(slot).toLowerCase());
}

// slotItems is the catalog items that fit parentType's slot: its magazine
// slot takes only its magazines.
function slotItems(parentType, slot) {
	const p = catalogBy[parentType];
	if (!p || !catalog) return [];
	if (String(slot).toLowerCase() === 'magazine' && p.mags) return p.mags.map(t => catalogBy[t]).filter(Boolean);
	if (!lc(p.att).includes(String(slot).toLowerCase())) return [];
	return catalog.filter(it => fitsSlot(it.type, slot));
}

// bodyItems is the catalog items that go in one of a player's slots (Body,
// Back…); Hands takes anything carryable.
function bodyItems(slot) {
	if (!catalog) return [];
	if (String(slot).toLowerCase() === 'hands') return catalog.filter(it => it.kind !== 'vehicle' && it.kind !== 'animal' && it.kind !== 'infected');
	return catalog.filter(it => fitsSlot(it.type, slot));
}

function cargoOf(type) {
	const it = catalogBy[type];
	return it && it.cargo && it.cargo[0] > 0 && it.cargo[1] > 0 ? [it.cargo[0], it.cargo[1]] : null;
}

// sizeOf is type's [width, height] in a grid, turned (flip) or not.
function sizeOf(type, flip) {
	const it = catalogBy[type], s = it && it.size && it.size[0] > 0 && it.size[1] > 0 ? it.size : [1, 1];
	return flip ? [s[1], s[0]] : [s[0], s[1]];
}

// insideItems is what can go inside containerType: carryable items that fit
// its grid upright or turned.
function insideItems(containerType) {
	const g = cargoOf(containerType);
	if (!g || !catalog) return [];
	return catalog.filter(it => {
		if (it.kind === 'vehicle' || it.kind === 'animal' || it.kind === 'infected') return false;
		const [w, h] = sizeOf(it.type, false);
		return (w <= g[0] && h <= g[1]) || (h <= g[0] && w <= g[1]);
	});
}

// roundsFor is the rounds type can be filled with: a magazine's, or the
// rounds (not clips) of a weapon with an internal magazine; else none.
function roundsFor(type) {
	const it = catalogBy[type];
	if (!it) return [];
	if (it.kind === 'magazine') return it.ammo || [];
	if (it.kind === 'weapon' && !(it.mags && it.mags.length) && it.cap > 1)
		return (it.chamber || []).filter(t => catalogBy[t] && catalogBy[t].kind === 'ammo');
	return [];
}

// canPlace says whether a w × h item fits at row, col of a cols × rows grid
// holding placed ([{key, row, col, w, h}]), leaving out the one keyed skip
// (the item being moved).
function canPlace(cols, rows, placed, w, h, row, col, skip) {
	if (row < 0 || col < 0 || col + w > cols || row + h > rows) return false;
	return !placed.some(p => (skip == null || p.key !== skip) && overlaps(p));
	function overlaps(p) { return col < p.col + p.w && p.col < col + w && row < p.row + p.h && p.row < row + h; }
}

// firstFit is where the game would put type in the grid: the first free
// spot scanning rows top to bottom and columns left to right, upright
// first, then turned; null when it fits nowhere.
function firstFit(cols, rows, placed, type) {
	for (const flip of [false, true]) {
		const [w, h] = sizeOf(type, flip);
		for (let row = 0; row + h <= rows; row++)
			for (let col = 0; col + w <= cols; col++)
				if (canPlace(cols, rows, placed, w, h, row, col, null)) return { row, col, flip };
	}
	return null;
}

// fitReady says whether the item list carries fit rules (recon-mod 1.1.0 on).
function fitReady() { return !!catalog && catalog.some(it => it.slots || it.att || it.cargo); }

// newItem is a loadout item of type in slot ("" inside), its rounds (ammo,
// else the first it takes) set for a magazine or internal magazine.
function newItem(type, slot, ammo, battery) {
	const it = { type, slot: slot || '', row: -1, col: -1, flip: false, attachments: [], cargo: [] };
	const r = roundsFor(type);
	if (r.length) it.ammo = ammo && r.includes(ammo) ? ammo : r[0];
	const b = battery ? batteryFor(type) : null;
	if (b) it.attachments.push(newItem(b.type, b.slot));
	return it;
}

// batteryFor is the battery an item (flashlight, NVGs, GPS, radio…) comes
// with when its battery slot takes only one kind (the 9V): {type, slot}, else
// null. Car batteries, spark plugs and the like sit in other slots.
function batteryFor(type) {
	const p = catalogBy[type], slot = p && (p.att || []).find(s => String(s).toLowerCase() === 'batteryd');
	if (!slot) return null;
	const o = slotItems(type, slot);
	return o.length === 1 ? { type: o[0].type, slot } : null;
}

// cargoPlaced is a loadout container's placed cargo as canPlace takes it.
function cargoPlaced(cargo) {
	return (cargo || []).map((x, i) => {
		const [w, h] = sizeOf(x.type, x.flip);
		return { key: String(i), row: x.row, col: x.col, w, h };
	}).filter(p => p.row >= 0 && p.col >= 0);
}

// addInside puts count copies of type in container, each where the game
// would (firstFit); a copy that fits nowhere is kept unplaced (row -1: given
// on the ground). It returns how many didn't fit.
function addInside(container, type, ammo, count, battery) {
	const g = cargoOf(container.type) || [0, 0];
	container.cargo = container.cargo || [];
	let left = 0;
	for (let i = 0; i < count; i++) {
		const it = newItem(type, '', ammo, battery), at = firstFit(g[0], g[1], cargoPlaced(container.cargo), type);
		if (at) Object.assign(it, at); else left++;
		container.cargo.push(it);
	}
	return left;
}

// packCargo places a container's unplaced cargo (given on the ground) in its
// grid, biggest first. It tries two ways, keeping what is placed and filling
// the gaps, or repacking everything; it keeps whichever places more (the
// first on a tie, so a hand-made layout survives). It returns how many more
// items are placed than before.
function packCargo(container) {
	const g = cargoOf(container.type), cargo = container.cargo || [];
	if (!g) return 0;
	const area = x => { const [w, h] = sizeOf(x.type, false); return w * h; };
	const fill = keep => {
		const at = cargo.map(x => keep && x.row >= 0 && x.col >= 0 ? { row: x.row, col: x.col, flip: !!x.flip } : null);
		const order = cargo.map((x, i) => i).filter(i => !at[i]).sort((a, b) => area(cargo[b]) - area(cargo[a]) || a - b);
		for (const i of order) {
			const placed = [];
			at.forEach((p, j) => { if (p) { const [w, h] = sizeOf(cargo[j].type, p.flip); placed.push({ key: String(j), row: p.row, col: p.col, w, h }); } });
			at[i] = firstFit(g[0], g[1], placed, cargo[i].type);
		}
		return at;
	};
	const n = a => a.filter(Boolean).length, before = cargo.filter(x => x.row >= 0 && x.col >= 0).length;
	const gaps = fill(true), fresh = fill(false), best = n(fresh) > n(gaps) ? fresh : gaps;
	cargo.forEach((x, i) => Object.assign(x, best[i] || { row: -1, col: -1, flip: false }));
	return n(best) - before;
}

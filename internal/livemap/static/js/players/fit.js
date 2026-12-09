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

// packExact looks for a way to place every item of idxs (indexes into cargo)
// around the ones already in at, with none left out; it fills the first empty
// square each step, so a layout is found (or ruled out) fast. Items of one
// shape (turned or not: 2×3 is 3×2) are one kind, and each kind is tried
// with its long side along the container's long side first (tall: the
// container is taller than wide), since blocks of items lined up the way the
// container is shaped pack tightest. Squares may stay empty only as far as
// the free squares exceed what the items need. It returns the filled at, or
// null (none found, or the step limit) or undefined (the items need more squares than are free).
// shapeWeight ranks a w × h item by how hard it is to place: its area, more
// the longer and thinner it is (a 9×2 outranks a 4×4: it only goes where a long
// free strip is, a square goes anywhere).
function shapeWeight(w, h) { return w * h * Math.sqrt(Math.max(w, h) / Math.min(w, h)); }

function packExact(cargo, g, at, idxs, tall, limit) {
	const [cols, rows] = g, occ = new Uint8Array(cols * rows);
	at.forEach((p, j) => {
		if (!p) return;
		const [w, h] = sizeOf(cargo[j].type, p.flip);
		for (let r = 0; r < h; r++) for (let c = 0; c < w; c++) occ[(p.row + r) * cols + p.col + c] = 1;
	});
	const kinds = new Map();
	let need = 0;
	for (const i of idxs) {
		const [a, b] = sizeOf(cargo[i].type, false), w = Math.min(a, b), h = Math.max(a, b), k = w + 'x' + h;
		if (!kinds.has(k)) kinds.set(k, { w, h, area: w * h, list: [], used: 0 });
		kinds.get(k).list.push(i);
		need += w * h;
	}
	let free = 0;
	for (const v of occ) if (!v) free++;
	if (need > free) return undefined; // not enough squares: no search needed
	const list = [...kinds.values()].sort((x, y) => shapeWeight(y.w, y.h) - shapeWeight(x.w, x.h) || y.h - x.h);
	const out = at.slice(), dead = new Set();
	let waste = free - need, nodes = 0, left = idxs.length;
	const fits = (r, c, w, h) => {
		if (r + h > rows || c + w > cols) return false;
		for (let y = 0; y < h; y++) for (let x = 0; x < w; x++) if (occ[(r + y) * cols + c + x]) return false;
		return true;
	};
	const mark = (r, c, w, h, v) => { for (let y = 0; y < h; y++) for (let x = 0; x < w; x++) occ[(r + y) * cols + c + x] = v; };
	const go = pos => {
		if (!left) return true;
		while (pos < occ.length && occ[pos]) pos++;
		if (pos >= occ.length || ++nodes > limit) return false;
		const key = occ.join('') + '|' + list.map(k => k.list.length - k.used).join();
		if (dead.has(key)) return false;
		const r = Math.floor(pos / cols), c = pos % cols;
		for (const k of list) {
			if (k.used >= k.list.length) continue;
			const [a, b] = sizeOf(cargo[k.list[k.used]].type, false);
			// long side vertical first in a tall container, else horizontal first
			const turns = k.w === k.h ? [[k.w, k.h]] : tall ? [[k.w, k.h], [k.h, k.w]] : [[k.h, k.w], [k.w, k.h]];
			for (const [w, h] of turns) {
				if (!fits(r, c, w, h)) continue;
				const i = k.list[k.used++];
				out[i] = { row: r, col: c, flip: w !== a || h !== b };
				mark(r, c, w, h, 1); left--;
				if (go(pos)) return true;
				mark(r, c, w, h, 0); left++; k.used--; out[i] = null;
			}
		}
		if (waste > 0) { // leave this square empty
			occ[pos] = 1; waste--;
			if (go(pos)) return true;
			occ[pos] = 0; waste++;
		}
		if (nodes <= limit) dead.add(key);
		return false;
	};
	return go(0) ? out : null;
}

// packCargo places a container's unplaced cargo (given on the ground) in its
// grid. It tries ways to do it, keeping what is placed and filling the gaps, or
// repacking everything, each by quick greedy passes (biggest, widest or
// tallest first) and then a search that turns items to find room for all. It
// keeps whichever places most (the first on a tie, so a hand-made layout
// survives). With fresh, it only repacks everything from scratch (the Repack
// button), and returns how many are placed (0: it would hold fewer, so nothing
// changed). Otherwise it returns how many more items are placed than before.
function packCargo(container, fresh) {
	const g = cargoOf(container.type), cargo = container.cargo || [];
	if (!g) return 0;
	const dims = x => sizeOf(x.type, false);
	const keys = {
		area: x => dims(x)[0] * dims(x)[1],
		weight: x => shapeWeight(dims(x)[0], dims(x)[1]),
		long: x => Math.max(...dims(x)) * 100 + dims(x)[0] * dims(x)[1],
		tall: x => dims(x)[1] * 100 + dims(x)[0],
		wide: x => dims(x)[0] * 100 + dims(x)[1],
	};
	const start = keep => cargo.map(x => keep && x.row >= 0 && x.col >= 0 ? { row: x.row, col: x.col, flip: !!x.flip } : null);
	const sorted = (at, key) => cargo.map((x, i) => i).filter(i => !at[i]).sort((a, b) => key(cargo[b]) - key(cargo[a]) || a - b);
	const greedy = (keep, key) => {
		const at = start(keep);
		for (const i of sorted(at, key)) {
			const placed = [];
			at.forEach((p, j) => { if (p) { const [w, h] = sizeOf(cargo[j].type, p.flip); placed.push({ key: String(j), row: p.row, col: p.col, w, h }); } });
			at[i] = firstFit(g[0], g[1], placed, cargo[i].type);
		}
		return at;
	};
	// huddle places the items (by key, biggest first) each where it touches the most edge and other items, turned or not, so the long ones line up along the walls and the free squares are left together in one piece for the square items.
	const huddle = (keep, key) => {
		const at = start(keep), occ = new Uint8Array(g[0] * g[1]);
		const fill = (p, i, v) => { const [w, h] = sizeOf(cargo[i].type, p.flip); for (let y = 0; y < h; y++) for (let x = 0; x < w; x++) occ[(p.row + y) * g[0] + p.col + x] = v; };
		at.forEach((p, i) => { if (p) fill(p, i, 1); });
		const solid = (r, c) => r < 0 || c < 0 || r >= g[1] || c >= g[0] || occ[r * g[0] + c];
		for (const i of sorted(at, key)) {
			let top = null;
			for (const flip of [false, true]) {
				const [w, h] = sizeOf(cargo[i].type, flip);
				if (flip && w === h) continue;
				for (let r = 0; r + h <= g[1]; r++) for (let c = 0; c + w <= g[0]; c++) {
					let free = true;
					for (let y = 0; y < h && free; y++) for (let x = 0; x < w; x++) if (occ[(r + y) * g[0] + c + x]) { free = false; break; }
					if (!free) continue;
					let touch = 0;
					for (let x = 0; x < w; x++) { if (solid(r - 1, c + x)) touch++; if (solid(r + h, c + x)) touch++; }
					for (let y = 0; y < h; y++) { if (solid(r + y, c - 1)) touch++; if (solid(r + y, c + w)) touch++; }
					if (!top || touch > top.touch) top = { row: r, col: c, flip, touch };
				}
			}
			if (top) { at[i] = { row: top.row, col: top.col, flip: top.flip }; fill(at[i], i, 1); }
		}
		return at;
	};
	// roomLeft is the biggest empty rectangle a layout leaves, in squares: how well the free space is kept together.
	const roomLeft = a => {
		const occ = new Uint8Array(g[0] * g[1]);
		a.forEach((p, i) => { if (!p) return; const [w, h] = sizeOf(cargo[i].type, p.flip); for (let y = 0; y < h; y++) for (let x = 0; x < w; x++) occ[(p.row + y) * g[0] + p.col + x] = 1; });
		const heights = new Array(g[0]).fill(0);
		let top = 0;
		for (let r = 0; r < g[1]; r++) {
			for (let c = 0; c < g[0]; c++) heights[c] = occ[r * g[0] + c] ? 0 : heights[c] + 1;
			for (let c = 0; c < g[0]; c++) { let m = heights[c]; for (let k = c; k < g[0] && heights[k]; k++) { m = Math.min(m, heights[k]); top = Math.max(top, m * (k - c + 1)); } }
		}
		return top;
	};
	const n = a => a.filter(Boolean).length, before = cargo.filter(x => x.row >= 0 && x.col >= 0).length;
	// A layout's worth is the weight of what it holds (shapeWeight: long thin items count more than squares), so one 9×2 beats a 4×4 when only one fits.
	const worth = a => a.reduce((t, p, i) => t + (p ? keys.weight(cargo[i]) : 0), 0);
	const nowAt = cargo.map(x => x.row >= 0 && x.col >= 0 ? { row: x.row, col: x.col, flip: !!x.flip } : null);
	let best = null;
	// the one holding more wins; with the same, the one that leaves the most free squares together
	const take = at => { if (at && (!best || worth(at) > worth(best) + 1e-9 || (Math.abs(worth(at) - worth(best)) < 1e-9 && roomLeft(at) > roomLeft(best)))) best = at; };
	const modes = fresh ? [false] : [true, false];
	for (const keep of modes) for (const key of Object.values(keys)) { take(greedy(keep, key)); take(huddle(keep, key)); }
	if (n(best) < cargo.length) {
		const tall = g[1] >= g[0]; // the container's aspect: build the items to match it
		for (const keep of modes) {
			const at = start(keep);
			// all of them; if they need more squares than there are, the smallest are left out one by one
			let tries = 0;
			const idxs = sorted(at, keys.weight); // the hardest to place first: when not all fit, the easy ones are left out
			for (let m = idxs.length; m > 0; m--) {
				let got = packExact(cargo, g, at, idxs.slice(0, m), tall, 60000);
				if (got === undefined) continue;
				if (!got) got = packExact(cargo, g, at, idxs.slice(0, m), !tall, 60000);
				if (got) { take(got); break; }
				if (++tries >= 4) break; // searched and found none: a few smaller sets, then the quick passes' best stands
			}
		}
	}
	if (fresh && worth(best) < worth(nowAt)) return 0; // a repack that holds fewer than the layout now: leave it
	cargo.forEach((x, i) => Object.assign(x, best[i] || { row: -1, col: -1, flip: false }));
	return fresh ? n(best) : n(best) - before;
}

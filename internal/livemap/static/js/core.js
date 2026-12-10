// ---- Shared state: the mod data last read, the open dialogs, polling flags ----

let mod = null, players = [], commands = [], byGuid = {};

let selGuid = null, detail = null; // the player in the dialog, and their /api/mod/players/{guid} reply

let polling = false, onlineKey = null;

// On a narrow screen the inventory dialogs are one column, details under the row picked.
const NARROW_INV = matchMedia('(max-width: 700px)');

// ---- Small helpers: escaping, padding, compass, item and vehicle lookups ----

function esc(s) { return String(s == null ? '' : s).replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c]); }

function pad(n, w) { return String(Math.max(0, Math.floor(n))).padStart(w || 2, '0'); }

// GRID_UP lists the maps whose in-game grid counts north from the bottom edge
// (CfgWorlds Grid offsetY at the bottom, stepY negative). The rest count south
// from the top edge, like Chernarus, Sakhal, Nasdara, Namalsk and Deer Isle (checked in game).
const GRID_UP = { enoch: true };

// GRID_ORIGIN is the corner every map's grid counts from, whatever the game does (the lines then sit on
// whole km from that corner): 'bottom-left' (00,00 there, as a chart does), 'top-right' (numbers count down
// from the top and leftward from the right), or 'game' (each map as the game counts it, see GRID_UP; the default).
const GRID_ORIGIN = 'game';

// gridZ0 is the z the map's grid counts its second number from.
function gridZ0() { return GRID_ORIGIN === 'top-right' ? size || 15360 : GRID_ORIGIN === 'bottom-left' || GRID_UP[world] ? 0 : size || 15360; }

// gridX0 is the x it counts the first number from: the right edge with a top-right origin.
function gridX0() { return GRID_ORIGIN === 'top-right' ? size || 15360 : 0; }

// grid is DayZ's 100 m map grid reference: "067 112", as the game shows it.
function grid(x, z) { return pad(Math.abs(x - gridX0()) / 100, 3) + ' ' + pad(Math.abs(z - gridZ0()) / 100, 3); }

// gridXs lists the x of each north-south grid line from lo to hi, step apart.
function gridXs(lo, hi, step) {
	const x0 = gridX0(), out = [];
	for (let g = x0 - Math.floor((x0 - lo) / step) * step; g <= hi; g += step) out.push(g);
	return out;
}

// gridZs lists the z of each east-west grid line from lo to hi, step apart,
// lined up with the game's grid.
function gridZs(lo, hi, step) {
	const z0 = gridZ0(), out = [];
	for (let g = z0 - Math.floor((z0 - lo) / step) * step; g <= hi; g += step) out.push(g);
	return out;
}

const COMPASS = ['N', 'NE', 'E', 'SE', 'S', 'SW', 'W', 'NW'];

function compass(deg) { return COMPASS[Math.round(((deg % 360) + 360) % 360 / 45) % 8]; }

// item makes a class name readable: "MountainBag_Blue" -> "MountainBag Blue".
function item(s) { return s ? s.replace(/_/g, ' ') : ''; }

function handsOf(p) { return p.handsName || item(p.hands); }

function vehicleOf(p) { return p.vehicleName || item(p.vehicle); }

// ---- Stat levels and colors: HUD, temperature ----

function colorOf(guid) {
	let h = 0;
	for (const c of guid) h = (h * 31 + c.charCodeAt(0)) >>> 0;
	return 'hsl(' + (h % 360) + ', 70%, 65%)';
}

// hud is DayZ's HUD color (and blink) for a stat, per PlayerBase.GetStatLevel
// and PlayerConstants.SL_* (critical, low, normal).
const LEVELS = { health: [15, 30, 50], blood: [3000, 3500, 4000], energy: [0, 300, 800], water: [0, 300, 1000] };

function hud(stat, v) {
	const l = LEVELS[stat];
	if (!l) return ['#888', false];
	if (v <= l[0]) return ['var(--hud-red)', true];
	if (v <= l[1]) return ['var(--hud-red)', false];
	if (v <= l[2]) return ['var(--hud-yellow)', false];
	return ['var(--hud-white)', false];
}

// temp is the HUD's heat comfort (-1 to 1), per PlayerConstants.THRESHOLD_HEAT_COMFORT_*.
function temp(h) {
	if (h > 0.45) return ['var(--hud-red)', h >= 0.75, 'Hot'];
	if (h > 0.15) return ['var(--hud-yellow)', false, 'Warm'];
	if (h < -0.45) return ['var(--hud-blue)', h <= -0.75, 'Freezing'];
	if (h < -0.15) return ['var(--hud-lblue)', false, 'Cold'];
	return ['var(--hud-white)', false, 'Normal'];
}

// ---- The page's requests to ReCON ----

async function api(method, path, body) {
	const r = await fetch(path, { method, cache: 'no-store', headers: body ? { 'Content-Type': 'application/json' } : {}, body: body ? JSON.stringify(body) : undefined });
	let d = {};
	try { d = await r.json(); } catch (e) { }
	if (!r.ok || d.ok === false) throw new Error(d.error || ('HTTP ' + r.status));
	return d;
}

// ---- Layer preferences kept in the browser ----

function layerPref(k, dflt) { try { const v = localStorage.getItem('live.' + k); return v == null ? dflt : v; } catch (e) { return dflt; } }

function setLayerPref(k, v) { try { localStorage.setItem('live.' + k, v); } catch (e) { } }

// ---- Confirm in place: the inline Confirm/Cancel pair ----

// confirmPair is a red button that, clicked, turns into Cancel and Confirm
// in place. key names what it is for (one at a time); go is the
// onclick JavaScript that does it.
let confirming = null;

function confirmPair(key, label, go, title) {
	if (confirming === key)
		return '<button type="button" onclick="event.stopPropagation(); cancelConfirm()">Cancel</button>' +
			'<button type="button" class="danger go" onclick="event.stopPropagation(); confirming = null; ' + go + '">Confirm</button>';
	return '<button type="button" class="danger" onclick="event.stopPropagation(); askConfirm(\'' + key + '\')"' + (title ? ' title="' + esc(title) + '"' : '') + '>' + label + '</button>';
}

// inlineConfirm does the same for a button that isn't redrawn.
function inlineConfirm(btn, label, go) {
	if (!btn || btn.dataset.asking) return;
	btn.dataset.asking = '1';
	const wrap = document.createElement('span');
	wrap.className = 'askpair';
	wrap.innerHTML = '<button type="button">Cancel</button><button type="button" class="danger go">Confirm</button>';
	const done = () => { wrap.remove(); btn.hidden = false; delete btn.dataset.asking; };
	wrap.children[0].onclick = e => { e.stopPropagation(); done(); };
	wrap.children[1].onclick = e => { e.stopPropagation(); done(); go(); };
	btn.hidden = true;
	btn.after(wrap);
}

function askConfirm(key) { confirming = key; rerenderConfirms(); }

function cancelConfirm() { confirming = null; rerenderConfirms(); }

// rerenderConfirms redraws whatever may hold a confirmPair.
function rerenderConfirms() {
	for (const f of [renderPredator, renderVehicle, renderVehicleInfo, renderPlacedPopup, renderGroupInfo])
		try { f(); } catch (e) { }
}

// ---- Reads every online player's live state ----

async function poll() {
	if (polling) return;
	polling = true;
	try {
		const d = await api('GET', '/api/mod/players');
		mod = d.mod; players = d.players || []; commands = d.commands || [];
		byGuid = {};
		players.forEach(p => byGuid[p.guid] = p);
		// The first poll, or someone joined or left: (re)load the offline list,
		// so its count is right before that list is opened.
		const on = players.map(p => p.guid).sort().join();
		if (on !== onlineKey) loadOffline();
		onlineKey = on;
		render();
		weatherFx();
		extendTrail(); // a trail shown keeps drawing behind them
	} catch (e) {
		mod = null;
	} finally { polling = false; }
}

// ---- Item and container rows shared by the inventory dialogs ----

// A player's inventory, a vehicle and placed objects share one layout: rows
// on the left (data-obj for a whole object, data-item for an item), the
// details of what is picked on the right. On a narrow screen the details
// open under the picked row instead.

// irow is one row of an inventory list: label, name, extra and a condition dot.
function irow(attrs, label, name, extra, [cn, cc], sel, cls) {
	return '<button type="button" class="irow' + (cls ? ' ' + cls : '') + (sel ? ' sel' : '') + '" ' + attrs + '>' +
		'<span class="sl">' + esc(label) + '</span><span class="nm">' + esc(name) + '</span>' +
		'<span class="ex">' + esc(extra || '') + '<span class="cond" style="background:' + cc + '" title="' + cn + '"></span></span></button>';
}

function itemRow(it, label, extra, sel, attrs) { return irow(attrs || 'data-item="' + it.id + '"', label, itemName(it), extra, condOf(it), sel); }

function objRow(id, label, name, extra, cond, sel) { return irow('data-obj="' + id + '"', label, name, extra, cond, sel, 'gobj'); }

// containerRows is items as rows (fitted first, then cargo in grid order),
// drawn by row(it, label, extra).
function containerRows(items, row) {
	return (items || []).slice().sort((a, b) => !!b.slot - !!a.slot || a.row - b.row || a.col - b.col).map(it => {
		const n = countIn(it);
		return row(it, it.slot ? slotLabel(it.slot) : 'Cargo', n ? itemsText(n) : qty(it));
	}).join('');
}

// itemDetail is the details of the last item in path: crumbs (from root, a
// link to the whole object, if given), its facts, Set condition (setCond),
// and what is on and in it, drawn by rows.
function itemDetail(path, { root, attrs = x => 'data-item="' + x.id + '"', rows, setCond, fit, edit = true }) {
	const it = path[path.length - 1], [cn, cc] = condOf(it);
	const links = (root ? [root] : []).concat(path.slice(0, -1).map(x => '<a ' + attrs(x) + '>' + esc(itemName(x)) + '</a>'));
	let h = links.length ? '<div class="crumbs">' + links.map(l => l + ' ›').join(' ') + '</div>' : '';
	h += '<h3>' + esc(itemName(it)) + '</h3><div class="ty">' + esc(it.type) + '</div>';
	const facts = [['Where', esc(it.slot ? slotLabel(it.slot) + (path.length > 1 ? ' (attached)' : '') : 'Cargo, row ' + (it.row + 1) + ', column ' + (it.col + 1))],
		['Condition', '<span style="color:' + cc + '">' + cn + '</span>' + (it.healthMax ? ' · ' + num(it.health) + ' / ' + num(it.healthMax) : '')]];
	if (it.quantityMax) facts.push([it.unit === 'rounds' ? 'Rounds' : 'Quantity', esc(qty(it))]);
	if (it.wet != null) facts.push(['Wetness', it.wet > 0 ? Math.round(100 * it.wet) + '%' : 'Dry']);
	if (it.temperature != null) facts.push(['Temperature', (Math.round(it.temperature * 10) / 10) + ' °C']);
	h += props(facts);
	if (setCond) {
		const lvl = Math.max(0, Math.min(4, it.healthLevel | 0));
		h += '<div class="setcond"><span class="k">Set condition</span>' + CONDITION.map(([n, c], i) =>
			'<button type="button" data-cond="' + i + '" data-cond-item="' + it.id + '" style="--c:' + c + '"' + (i === lvl ? ' class="on" aria-pressed="true"' : '') + '>' + n + '</button>').join('') + '</div>';
	}
	const att = it.attachments || [], cargo = it.cargo || [];
	if (fit) return h + fitParts(it, rows, path.length === 1, edit);
	if (att.length) h += '<h5>Attachments · ' + att.length + '</h5><div class="sub-items">' + rows(att) + '</div>';
	if (cargo.length) h += '<h5>Contents · ' + cargo.length + '</h5><div class="sub-items">' + rows(cargo) + '</div>';
	return h;
}

// fitBtn is a button that opens the fit picker: what (add, swap, inside),
// the slot, and the item it goes on or in (of: its id, 0 the player; type).
// No icon (data-noicon), so Add and Swap are the same width.
function fitBtn(what, slot, of, type) {
	return '<button type="button" class="fitbtn" data-noicon data-fit="' + what + '" data-fit-slot="' + esc(slot || '') + '" data-fit-of="' + of + '" data-fit-type="' + esc(type || '') + '">' +
		({ add: 'Add', swap: 'Swap', inside: 'Add Item' })[what] + '</button>';
}

// fitParts is an item's slots (every one it has, filled or empty, each
// with Add or Swap) and its inside (the grid, the list, Add Item), for a
// live player's item (top: it is in one of their body slots: Swap it). Without
// edit (an offline player's last inventory) it has no buttons.
function fitParts(it, rows, top, edit) {
	const c = catalogBy[it.type] || {}, att = it.attachments || [], cargo = it.cargo || [];
	let h = edit && top && it.slot ? '<div class="fitrow">' + fitBtn('swap', it.slot, 0, '') + '</div>' : '';
	const slots = (c.att || []).slice();
	if (c.mags && c.mags.length) slots.unshift('magazine');
	const used = new Set();
	const slotRows = slots.map(s => {
		const x = att.find((a, i) => !used.has(i) && String(a.slot).toLowerCase() === s.toLowerCase() && used.add(i));
		return '<div class="fitslot">' + (x ? rows([x]) : '<div class="irow none"><span class="sl">' + esc(slotName(s)) + '</span><span class="nm">Empty</span><span class="ex"></span></div>') +
			(edit ? fitBtn(x ? 'swap' : 'add', s, it.id, it.type) : '') + '</div>';
	});
	const others = att.filter((a, i) => !used.has(i));
	if (slotRows.length || others.length) h += '<h5>Attachments · ' + att.length + '</h5><div class="sub-items">' + slotRows.join('') + (others.length ? rows(others) : '') + '</div>';
	const g = cargoOf(it.type);
	if (g || cargo.length) {
		h += '<h5>Contents · ' + cargo.length + (g ? ' <span class="muted">' + g[0] + '×' + g[1] + '</span>' : '') + '</h5>';
		if (g) h += gridHTML('i' + it.id, g[0], g[1], cargo.map(x => ({ key: String(x.id), type: x.type, label: itemName(x), name: itemName(x), row: x.row, col: x.col, flip: !!x.flip })));
		if (cargo.length) h += '<div class="sub-items">' + rows(cargo) + '</div>';
		if (g && edit) h += '<div class="fitrow">' + fitBtn('inside', '', it.id, it.type) + '</div>';
	}
	return h;
}

// placeDetails puts a dialog's details under row on a narrow screen (hidden
// there without one), beside the list otherwise. A move redraws them, so
// they are moved only when they aren't already in place.
function placeDetails(list, det, row) {
	const narrow = NARROW_INV.matches;
	if (!narrow) row = null;
	det.classList.toggle('under', !!row);
	if (row) { if (row.nextElementSibling !== det) row.after(det); }
	else if (det.parentElement !== list.parentElement) list.parentElement.appendChild(det);
	const disp = narrow && !row ? 'none' : '';
	if (det.style.display !== disp) det.style.display = disp;
}

// picked is what a click in an inventory dialog was on: an action button
// (data-act), an item (data-item, with data-of: whose) or a whole object
// (data-obj, with inList when it was its row in the list).
function picked(e, listId) {
	const a = e.target.closest('[data-act]');
	if (a) return { act: a.dataset.act, of: a.dataset.of };
	const it = e.target.closest('[data-item]');
	if (it) return { item: +it.dataset.item, of: it.dataset.of, inList: it.parentElement && it.parentElement.id === listId };
	const ob = e.target.closest('[data-obj]');
	if (ob) return { obj: ob.dataset.obj, inList: ob.parentElement && ob.parentElement.id === listId };
	return {};
}

function vItemRows(items) {
	return containerRows(items, (it, label, extra) => itemRow(it, label, extra, it.id === vehItemSel));
}

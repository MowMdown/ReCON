// ---- The player dialog's mini-map ----

// The player's surroundings: it follows them until moved (Recenter goes back),
// + and − zoom in MINI_STEPS (the wheel 20% a click, a pinch anywhere, all from
// 25 m to 500 m); a click picks a teleport spot, a double click goes there.
const MINI_STEPS = [25, 50, 100, 200, 500], MINI_HOME = 50;

let miniMap = null, miniPic = null, miniGrid = null, miniMarks = null, miniW = 0, mini = { follow: true }, tpPick = null;

function resetMini() {
	mini = { follow: true };
	if (miniMap) miniMap.setZoom(zoomForBar(MINI_HOME), { animate: false });
}

function miniBar() { return SCALE_PX / Math.pow(2, miniMap.getZoom()); }

function miniSpan() { return miniMap.getSize().x / Math.pow(2, miniMap.getZoom()); }

// ensureMini makes the mini-map once it is on screen (a Leaflet map made
// while hidden has no size), and keeps it sized.
function ensureMini() {
	const el = document.getElementById('mini');
	if (!el.clientWidth) return null;
	if (!miniMap) {
		miniMap = L.map(el, { crs: L.CRS.Simple, minZoom: zoomForBar(MINI_STEPS[MINI_STEPS.length - 1]), maxZoom: zoomForBar(MINI_STEPS[0]), zoomSnap: 0,
			center: [0, 0], zoom: zoomForBar(MINI_HOME), attributionControl: false, zoomControl: false, scrollWheelZoom: false, doubleClickZoom: false,
			keyboard: false, boxZoom: false, dragging: !TOUCH, bounceAtZoomLimits: false, zoomAnimation: false });
		L.control.zoom({ position: 'bottomleft' }).addTo(miniMap);
		miniMap.zoomIn = function () { stepMini(1); return this; };
		miniMap.zoomOut = function () { stepMini(-1); return this; };
		miniGrid = L.layerGroup().addTo(miniMap);
		miniMarks = L.layerGroup().addTo(miniMap);
		miniMap.on('dragstart', () => { mini.follow = false; });
		miniMap.on('moveend zoomend', drawMiniGrid);
		miniMap.on('zoomend', miniHud);
		miniMap.on('click', e => miniPick(e.latlng.lng, e.latlng.lat));
		miniMap.on('dblclick', e => miniTeleport(e.latlng.lng, e.latlng.lat));
		miniMap.on('mousemove', e => {
			const x = e.latlng.lng, z = e.latlng.lat;
			document.getElementById('miniXY').textContent = x >= 0 && z >= 0 ? Math.round(x) + ', ' + Math.round(z) + ' · ' + grid(x, z) : '';
		});
		miniMap.on('mouseout', () => { document.getElementById('miniXY').textContent = ''; });
		// The wheel as on the big map: about the cursor, or the player while following them.
		smoothWheel(miniMap, el, () => mini.follow);
		el.addEventListener('touchstart', e => { if (e.touches.length > 1) mini.follow = false; }, { passive: true });
		watchTouches(el, 'miniHint', () => true);
		setMiniPicture();
		miniW = el.clientWidth;
	} else if (el.clientWidth !== miniW) {
		miniW = el.clientWidth;
		miniMap.invalidateSize({ pan: false });
	}
	return miniMap;
}

// The mini-map is a square as tall as the stats beside it (bars, ailments
// and buttons), 220 to 390 px; on a narrow screen it sits below them at
// full width (CSS).
new ResizeObserver(() => {
	const el = document.getElementById('mini'), col = document.querySelector('.pbox .statgrid > div:first-child');
	if (!col || matchMedia('(max-width: 900px)').matches) { el.style.width = el.style.height = ''; return; }
	const side = Math.round(Math.max(220, Math.min(390, col.offsetHeight))) + 'px';
	if (el.style.height !== side) { el.style.width = el.style.height = side; ensureMini(); }
}).observe(document.querySelector('.pbox .statgrid > div:first-child'));

// stepMini zooms one step, about the point given unless following the player.
function stepMini(dir, around) {
	if (!miniMap) return;
	const cur = miniBar();
	const next = dir > 0 ? [...MINI_STEPS].reverse().find(m => m < cur * 0.99) : MINI_STEPS.find(m => m > cur * 1.01);
	if (!next) return;
	if (around && !mini.follow) miniMap.setZoomAround(around, zoomForBar(next)); else miniMap.setZoom(zoomForBar(next));
}

function setMiniPicture() {
	if (!miniMap) return;
	if (miniPic) { miniPic.remove(); miniPic = null; }
	if (!pic) return;
	const P = placement();
	miniPic = new PictureLayer({ bounds: [[P.N - P.L, P.W], [P.N, P.W + P.L]] }).addTo(miniMap);
	miniPic.bringToBack();
}

// drawMiniGrid draws grid lines sized to the view, every km brighter, and the map's edge.
function drawMiniGrid() {
	if (!miniMap) return;
	miniGrid.clearLayers();
	const span = miniSpan(), b = miniMap.getBounds(), step = miniStep(span), major = step < 100 ? 100 : 1000;
	const ms = size || 15360;
	const line = (pts, g) => L.polyline(pts, { color: g % major ? '#232a24' : '#3a463c', weight: 1, interactive: false }).addTo(miniGrid);
	if (gridOn) {
		for (let g = Math.ceil(b.getWest() / step) * step; g <= b.getEast(); g += step) line([[b.getSouth(), g], [b.getNorth(), g]], g);
		for (const g of gridZs(b.getSouth(), b.getNorth(), step)) line([[g, b.getWest()], [g, b.getEast()]], g - gridZ0());
	}
	L.rectangle([[0, 0], [ms, ms]], { color: '#4a5a4d', weight: 1, fill: false, interactive: false }).addTo(miniGrid);
	miniHud();
}

// miniHud shows the scale, and Recenter while off the player or MINI_HOME.
function miniHud() {
	if (!miniMap) return;
	const span = Math.round(miniSpan()), step = miniStep(span);
	document.getElementById('miniScale').textContent = (step >= 1000 ? step / 1000 + ' km' : step + ' m') + ' grid · ' + (span >= 1000 ? (span / 1000).toFixed(1).replace(/\.0$/, '') + ' km' : span + ' m') + ' across';
	document.getElementById('miniFollow').hidden = mini.follow && Math.abs(miniBar() - MINI_HOME) < 0.5;
}

function miniStep(span) { return span <= 1500 ? 100 : span <= 6000 ? 500 : 1000; }

function drawMini(p) {
	if (!ensureMini()) return;
	if (mini.follow && !miniMap._wheeling) miniMap.setView([p.z, p.x], miniMap.getZoom(), { animate: false });
	miniMarks.clearLayers();
	const w = miniMap.getSize().x, b = miniMap.getBounds();
	const markAs = (className, x, z, html) => L.marker([z, x], { icon: L.divIcon({ className, html, iconSize: [0, 0] }), interactive: false, keyboard: false }).addTo(miniMarks);
	const mark = (x, z, html) => markAs('mmark', x, z, html);
	// The big map's overlays that are on, drawn the same way.
	const inView = (x, z) => b.contains([z, x]);
	if (townsOn && places) for (const t of places) {
		const ty = townType(t.type);
		if (ty && inView(t.x, t.z)) markAs('town t-' + ty.toLowerCase(), t.x, t.z, '<span>' + esc(t.name) + '</span>');
	}
	if (eventsWanted()) for (const s of shownSpots()) {
		if (s.radius) spotCircle(s).addTo(miniMarks);
		if (inView(s.e.x, s.e.z)) markAs('emark', s.e.x, s.e.z, s.html);
	}
	if (deathsOn) for (const k of deathList) if ((k.x || k.z) && inView(k.x, k.z)) markAs('dmark', k.x, k.z, DEATH_SVG);
	if (placedWanted()) for (const o of placedList) if (placedKindOn[placedKind(o)] && inView(o.x, o.z)) markAs('omark', o.x, o.z, placedSVG(vehCondition(o.health)[1]));
	if (vehOn) for (const v of vehicles) if (inView(v.x, v.z)) markAs('vmark', v.x, v.z, vehSVG(v));
	if (predOn) for (const a of predators) if (inView(a.x, a.z)) markAs('amark', a.x, a.z, predSVG(a));
	if (playersOn) players.forEach(o => {
		if (o.guid === p.guid || !inView(o.x, o.z)) return;
		const d = Math.round(Math.hypot(o.x - p.x, o.z - p.z)), right = miniMap.latLngToContainerPoint([o.z, o.x]).x > w - 110;
		mark(o.x, o.z, '<svg width="10" height="10" viewBox="-5 -5 10 10" style="left:-5px;top:-5px"><circle r="4.5" fill="' + colorOf(o.guid) + '" stroke="#111"/></svg>' +
			'<span style="' + (right ? 'right:8px' : 'left:8px') + '">' + esc(o.name) + ' · ' + (d >= 1000 ? (d / 1000).toFixed(1) + ' km' : d + ' m') + '</span>');
	});
	if (tpPick) mark(tpPick[0], tpPick[1], '<svg width="24" height="24" viewBox="-12 -12 24 24" style="left:-12px;top:-12px"><circle r="6" fill="none" stroke="#8ab4f8" stroke-width="2"/>' +
		'<path d="M-10 0 H10 M0 -10 V10" stroke="#8ab4f8"/></svg>');
	mark(p.x, p.z, '<svg width="20" height="20" viewBox="-10 -10 20 20" style="left:-10px;top:-10px"><path transform="rotate(' + p.heading + ')" d="M0,-9 L6.3,7.2 L0,3.2 L-6.3,7.2 Z" fill="' + colorOf(p.guid) + '" stroke="#111" stroke-width="1.2"/></svg>');
	miniHud();
}

// setMiniOffline blanks the mini-map with "Offline" in the middle (nobody to show).
function setMiniOffline(off) { document.querySelector('.miniwrap').classList.toggle('off', off); }

function redrawMini() { const p = byGuid[selGuid]; if (p) drawMini(p); }

// miniPick picks a teleport spot, or while calibrating where the player really is.
function miniPick(x, z) {
	if (calMode) { calPick({ x, z }); return; }
	if (!byGuid[selGuid]) return; // offline: nobody to send there
	tpPick = [x, z];
	document.getElementById('tpX').value = Math.round(x);
	document.getElementById('tpZ').value = Math.round(z);
	setTpMode('spot');
	renderPlayer();
}

// miniTeleport (a double click) teleports them to the spot its clicks picked.
function miniTeleport(x, z) {
	if (calMode || Date.now() - calPicked < 1000) return; // a calibration click
	if (!(x > 0) || !(z > 0) || (size && (x > size || z > size))) { document.getElementById('pErr').textContent = 'That spot is off the map.'; return; }
	document.getElementById('tpTo').value = '';
	act('teleport', { x, z, y: 0 }).then(ok => { if (ok) clearTeleport(); });
}

// Calibrating: a mini-map click is where the player really is on the
// picture, which moves (and with two points far apart, resizes) to match.
let calMode = false, calPicked = 0, calNote = '';

function calUI() {
	const b = document.getElementById('miniCal'), box = document.getElementById('miniCalBox');
	b.hidden = !pic;
	if (!pic) calMode = false;
	b.textContent = calMode ? 'Cancel' : 'Calibrate';
	b.classList.toggle('on', calMode);
	const p = byGuid[selGuid], n = calPoints.length;
	let msg = calNote;
	if (calMode) msg = 'Click where ' + (p ? p.name : 'they') + ' really are' + (n ? ' (' + (n === 1 ? '1 point so far' : '2 points so far') + ')' : '');
	box.hidden = !msg;
	document.getElementById('miniCalMsg').textContent = msg;
	document.getElementById('miniCalReset').hidden = !calMode || !n;
}

function setCalMode(on) {
	calMode = on; calNote = '';
	if (on) { mini.follow = true; redrawMini(); }
	calUI();
}

document.getElementById('miniCal').addEventListener('click', () => setCalMode(!calMode));

// saveCal saves the map's points, then says note.
function saveCal(points, note) {
	const w = world;
	calMode = false; calNote = 'Saving…'; calUI();
	return api('POST', '/api/mod/map/' + encodeURIComponent(w) + '/calibration', { points }).then(d => {
		if (w !== world) return;
		calPoints = d.points || [];
		calMode = false; calNote = note;
		placePicture();
		setTimeout(() => { if (calNote === note) { calNote = ''; calUI(); } }, 8000);
	}).catch(err => { if (w === world) { calNote = 'Not saved: ' + err.message; calUI(); } });
}

// calPick adds a point; it replaces one within CAL_MIN, else the older of two.
function calPick(at) {
	const p = byGuid[selGuid];
	if (!p) { calMode = false; calNote = "Not saved: the player isn't online."; calUI(); return; }
	calPicked = Date.now();
	const P = placement();
	const pt = { x: p.x, z: p.z, u: (at.x - P.W) / P.L, v: (P.N - at.z) / P.L };
	let pts = calPoints.filter(q => Math.hypot(q.x - pt.x, q.z - pt.z) >= CAL_MIN);
	if (pts.length >= 2) pts = pts.slice(-1);
	pts.push(pt);
	saveCal(pts, pts.length === 1
		? 'Moved the picture. To fix its size too, calibrate again 1 km or more away (the farther the better).'
		: 'Moved and resized the picture from 2 points ' + (Math.hypot(pts[1].x - pts[0].x, pts[1].z - pts[0].z) / 1000).toFixed(1) + ' km apart.');
}

document.getElementById('miniCalReset').addEventListener('click', e => {
	inlineConfirm(e.currentTarget, 'Reset', () => saveCal([], 'Calibration reset.'));
});

document.getElementById('miniFollow').addEventListener('click', () => { mini.follow = true; if (miniMap) miniMap.setZoom(zoomForBar(MINI_HOME), { animate: false }); redrawMini(); });

// ---- Spawn item: the catalog and giving one ----

let catalog = null, catalogBy = {}, spSel = null;

const KIND_TEXT = { weapon: 'Weapon', magazine: 'Magazine', ammo: 'Ammo', clothing: 'Clothing', food: 'Food & drink', tool: 'Tool', explosive: 'Explosive', building: 'Base building', container: 'Container', vehicle: 'Vehicle', animal: 'Animal', infected: 'Infected', item: 'Item' };

function catName(it) { return it.name && it.name[0] !== '$' ? it.name : item(it.type); }

// fullName is an item's list name plus its variant: "Armband (Red)".
function fullName(it) { return (it.label || catName(it)) + (it.group && it.variant !== 'Default' ? ' (' + it.variant + ')' : ''); }

// fetchCatalog loads the item list, sorted by name, once the mod has sent all of it.
async function fetchCatalog() {
	if (catalog) return;
	try {
		const d = await api('GET', '/api/mod/items');
		if (d.complete) {
			catalog = d.items;
			slotNames = Object.fromEntries((d.slots || []).map(x => [x.name.toLowerCase(), x.label]));
			groupVariants(catalog);
			for (const it of catalog) Object.assign(it, { find: (it.label + ' ' + it.type).toLowerCase(), letter: letterOf(it) });
			catalog.sort((a, b) => a.label.localeCompare(b.label, undefined, { sensitivity: 'base' }) || a.gi - b.gi || variantOrder(a, b));
			catalogBy = Object.fromEntries(catalog.map(it => [it.type, it]));
		}
	} catch (e) { }
}

// groupVariants gives each item its list name (label) and joins variants of
// one item into a group (it.group, the members in dropdown order; it.variant,
// the dropdown's text). Variants share the class name's first word and the
// same name: Armband_Red and Armband_Blue, CZ527 and CZ527_Black, but not
// Mag_AKM_30Rnd and Mag_STANAG_30Rnd. Infected go by the class name's second
// word, male and female together: ZmbF_Clerk_Normal_Blue is Clerk, Normal Blue.
// A group whose variants can't be told apart isn't made: those stay one row each.
function groupVariants(items) {
	const by = new Map();
	for (const it of items) {
		const zmb = it.kind === 'infected' && it.type.match(/^Zmb([MF])_([^_]+)(?:_(.+))?$/i);
		let key, rest;
		if (zmb) {
			it.label = zmb[2].replace(/^./, c => c.toUpperCase()).replace(/([a-z])([A-Z])/g, '$1 $2');
			key = 'zmb|' + zmb[2].toLowerCase();
			rest = zmb[3] || '';
			it.sex = zmb[1].toUpperCase();
		} else {
			it.label = catName(it);
			const i = it.type.indexOf('_');
			key = (i > 0 ? it.type.slice(0, i) : it.type).toLowerCase() + '|' + it.label.toLowerCase();
		}
		it.rest = rest;
		if (!by.has(key)) by.set(key, []);
		by.get(key).push(it);
	}
	let gi = 0;
	for (const g of by.values()) {
		gi++;
		for (const x of g) x.gi = gi; // keeps one group's members together in the list
		if (g.length < 2) continue;
		const zmb = g[0].sex !== undefined, both = zmb && g.some(x => x.sex !== g[0].sex);
		let pre = '';
		if (!zmb) { // the class names' shared start, cut back to an _ unless one of them is all of it
			pre = g.reduce((p, x) => { let i = 0; while (i < p.length && p[i] === x.type[i]) i++; return p.slice(0, i); }, g[0].type);
			if (!g.some(x => x.type === pre)) pre = pre.slice(0, pre.lastIndexOf('_') + 1);
		}
		const labels = g.map(x => {
			const v = (zmb ? x.rest : x.type.slice(pre.length)).replace(/^_+/, '').replace(/_/g, ' ');
			return (v ? v[0].toUpperCase() + v.slice(1) : 'Default') + (both ? (x.sex === 'F' ? ', female' : ', male') : '');
		});
		if (new Set(labels.map(l => l.toLowerCase())).size < labels.length) continue;
		g.forEach((x, i) => { x.variant = labels[i]; x.group = g; });
		g.sort(variantOrder);
	}
	for (const it of items) { delete it.rest; delete it.sex; }
}

// variantOrder puts Default first, then the variants A-Z.
function variantOrder(a, b) {
	if (!a.group || a.group !== b.group) return 0;
	return (a.variant === 'Default' ? 0 : 1) - (b.variant === 'Default' ? 0 : 1) || a.variant.localeCompare(b.variant, undefined, { sensitivity: 'base' });
}

// fillGiveLoadouts lists the loadouts in the Spawn Item tab's Give row
// (asked for once if the settings haven't loaded them).
async function fillGiveLoadouts() {
	if (!lds.length) { try { lds = (await api('GET', '/api/mod/loadouts')).loadouts || []; } catch (e) { } }
	const sel = document.getElementById('glSel');
	const h = lds.length ? lds.map(l => '<option value="' + esc(l.slot) + '">' + esc(l.slot + (l.name ? ' · ' + l.name : '')) + '</option>').join('') : '<option value="">No loadouts</option>';
	if (sel._h !== h) { const v = sel.value; sel.innerHTML = h; sel._h = h; if (lds.some(l => l.slot === v)) sel.value = v; }
	document.getElementById('glBtn').disabled = !lds.length;
}

// giveLoadout replaces what the player has with the loadout picked (asks again in place).
function giveLoadout(btn) {
	const slot = document.getElementById('glSel').value, g = selGuid;
	if (!slot) return;
	inlineConfirm(btn, 'Replace all', async () => {
		const err = document.getElementById('pErr');
		err.textContent = '';
		try { const d = await api('POST', '/api/mod/players/' + g + '/loadout/' + encodeURIComponent(slot)); lastBatch = d.command ? [d.command.id] : []; poll(); }
		catch (e) { err.textContent = e.message; }
	});
}

async function loadItems() {
	fillGiveLoadouts();
	if (catalog) { renderItems(); return; }
	await fetchCatalog();
	renderItems();
	if (!catalog) setTimeout(() => { if (pTab === 'spawn' && isOpen('pModal')) loadItems(); }, 2000); // still coming from the mod
}

// letterOf is an item's A-Z bar letter (# for anything but A-Z).
const AZ = '#ABCDEFGHIJKLMNOPQRSTUVWXYZ'.split('');

function letterOf(it) { const c = (it.label[0] || '').toUpperCase(); return c >= 'A' && c <= 'Z' ? c : '#'; }

function renderItems() {
	const list = document.getElementById('spList'), az = document.getElementById('spAZ');
	if (!catalog) { list.innerHTML = '<div class="empty">Loading…</div>'; az.innerHTML = ''; renderPick(); return; }
	const words = document.getElementById('spFind').value.toLowerCase().split(/\s+/).filter(Boolean);
	const kind = document.getElementById('spKind').value;
	const hits = catalog.filter(it => (!kind || it.kind === kind) && words.every(w => it.find.includes(w)));
	const seen = {};
	list.innerHTML = hits.length ? itemRows(hits, spSel, seen, words.length > 0) : '<div class="empty">No item matches.</div>';
	list.scrollTop = 0;
	spSel = followSel(list, spSel);
	az.innerHTML = azBar(seen);
	renderPick();
}

// itemRows is the spawn list's rows; the first of each letter is marked
// (and noted in seen) for the A-Z bar. A group of variants is one row with a
// dropdown (allow, a Set of types, limits it to those). While searching it shows the first variant the search matches
// (Default when the search matches them all); else the selected one, else
// the one last picked, else Default.
const varPick = {};

function itemRows(hits, sel, seen, searched, allow) {
	const hit = new Set(hits), done = new Set(), out = [];
	for (const h of hits) {
		const g = h.group;
		if (g && done.has(g)) continue;
		if (g) done.add(g);
		const ok = x => !allow || allow.has(x.type);
		let last = g && catalogBy[varPick[g[0].type]];
		let cur = g && catalogBy[sel] && catalogBy[sel].group === g ? catalogBy[sel] : null;
		if (last && !ok(last)) last = null;
		if (cur && !ok(cur)) cur = null;
		const it = g && !searched ? [cur, last].find(x => x && hit.has(x)) || h : h;
		const first = !seen[it.letter]; seen[it.letter] = true;
		const attrs = ' class="sprow' + (g ? ' grp' : '') + (it.type === sel ? ' sel' : '') + '" data-type="' + esc(it.type) + '"' + (first ? ' data-first="' + it.letter + '"' : '');
		const nm = esc(it.label) + '<small>' + esc(it.type) + '</small>', kd = '<span class="kd">' + KIND_TEXT[it.kind] + '</span>';
		out.push(g
			? '<div' + attrs + '><button type="button" class="nm">' + nm + '</button><select class="spvar" aria-label="' + esc(it.label) + ' variant">' +
				g.filter(ok).map(x => '<option value="' + esc(x.type) + '"' + (x === it ? ' selected' : '') + '>' + esc(x.variant) + '</option>').join('') + '</select>' + kd + '</div>'
			: '<button type="button"' + attrs + '><span class="nm">' + nm + '</span>' + kd + '</button>');
	}
	return out.join('');
}

// followSel is the selection after a redraw: if the search shows the
// selected item's group set to another variant, that variant (highlighted).
function followSel(list, sel) {
	const it = catalogBy[sel];
	if (!it || !it.group) return sel;
	for (const r of list.querySelectorAll('.sprow.grp')) {
		if (catalogBy[r.dataset.type].group !== it.group) continue;
		r.classList.add('sel');
		return r.dataset.type;
	}
	return sel;
}

// onVariant calls pick(row) once a row's dropdown has changed it to another variant.
function onVariant(listId, pick) {
	document.getElementById(listId).addEventListener('change', e => {
		const s = e.target.closest('select.spvar');
		if (!s) return;
		const row = s.closest('.sprow'), it = catalogBy[s.value];
		varPick[it.group[0].type] = s.value;
		row.dataset.type = s.value;
		row.querySelector('.nm small').textContent = s.value;
		pick(row);
	});
}

function azBar(seen) {
	return AZ.map(l => '<button type="button" data-az="' + l + '"' + (seen[l] ? '' : ' disabled') + ' title="' + (l === '#' ? 'Digits and symbols' : l) + '">' + l + '</button>').join('');
}

for (const [bar, lst] of [['spAZ', 'spList'], ['sAZ', 'sList'], ['cAZ', 'cList']]) document.getElementById(bar).addEventListener('click', e => {
	const b = e.target.closest('[data-az]');
	if (!b || b.disabled) return;
	const list = document.getElementById(lst), row = list.querySelector('[data-first="' + b.dataset.az + '"]');
	if (row) list.scrollTop += row.getBoundingClientRect().top - list.getBoundingClientRect().top;
});

function renderPick() {
	const it = spSel && catalogBy[spSel];
	const vehicle = it && it.kind === 'vehicle', animal = it && (it.kind === 'animal' || it.kind === 'infected');
	const whereEl = document.getElementById('spWhere'), where = vehicle || animal ? 'ground' : whereEl.value;
	const WHERE_TEXT = { ground: ', on the ground in front of them', inventory: ', into their inventory (what doesn\'t fit goes on the ground)', hands: ', into their hands (they must be empty)' };
	document.getElementById('spPick').textContent = it
		? fullName(it) + (vehicle ? ', whole (parts and fluids), 8 m in front of them' : animal ? ', on the ground 4 m in front of them' : WHERE_TEXT[where])
		: (catalog ? catalog.length.toLocaleString() + ' items' : '');
	// A vehicle or animal goes on the ground; a vehicle or anything for their hands, one at a time.
	if (vehicle || animal) whereEl.value = 'ground';
	whereEl.disabled = !!(vehicle || animal);
	const one = vehicle || where === 'hands', cnt = document.getElementById('spCount');
	if (one) cnt.value = 1;
	cnt.disabled = one;
}

document.getElementById('spWhere').addEventListener('change', renderPick);

document.getElementById('spFind').addEventListener('input', renderItems);

document.getElementById('spKind').addEventListener('change', renderItems);

function pickSpawnRow(t) {
	spSel = t.getAttribute('data-type');
	// Only the highlight moves: a redraw would lose the list's scroll.
	document.querySelectorAll('#spList .sprow.sel').forEach(r => r.classList.remove('sel'));
	t.classList.add('sel');
	renderPick();
}

document.getElementById('spList').addEventListener('click', e => {
	const t = e.target.closest('[data-type]');
	if (t && !e.target.closest('select')) pickSpawnRow(t);
});

onVariant('spList', pickSpawnRow);

function doSpawn() {
	const err = document.getElementById('pErr');
	if (!byGuid[selGuid]) { err.textContent = 'They aren\'t on the server now.'; return; }
	if (!spSel) { err.textContent = 'Pick an item to spawn.'; return; }
	const n = parseInt(document.getElementById('spCount').value, 10);
	if (!(n >= 1 && n <= 20)) { err.textContent = 'Spawn 1 to 20 at a time.'; return; }
	act('spawn', { text: spSel, value: n, stat: document.getElementById('spWhere').value });
}

// ---- Kill, teleport, message ----

// act queues an action for the player in the dialog (or for guid).
async function act(action, body, guid) {
	const err = document.getElementById('pErr');
	err.textContent = '';
	try {
		const d = await api('POST', '/api/mod/players/' + (guid || selGuid) + '/' + action, body || {});
		lastBatch = d.command ? [d.command.id] : [];
		poll();
		return true;
	} catch (e) { err.textContent = e.message; return false; }
}

function killPlayer(btn) { inlineConfirm(btn, 'Kill', () => act('kill')); }

// The God mode, AI ignore and Freeze buttons turn them on; their status
// chip (while on) turns them off.
function turnOn(action) { act(action, { value: 1 }); }

// Clicking an ailment chip cures just that one (wet: dries them).
document.addEventListener('click', e => {
	const b = e.target.closest('#pChips [data-cure]');
	if (!b) return;
	if (b.dataset.cure.startsWith('off:')) act(b.dataset.cure.slice(4), { value: 0 });
	else if (b.dataset.cure === 'wet') act('dry');
	else act('cure', { text: b.dataset.cure, value: +b.dataset.bit || 0 });
});

// Teleport: to a spot (typed or a mini-map click), to another player (to),
// or another player here (from); typing in one selects it.
function tpMode() { const r = document.querySelector('#fTeleport input[name=tpMode]:checked'); return r ? r.value : 'spot'; }

function setTpMode(m) { document.querySelector('#fTeleport input[name=tpMode][value=' + m + ']').checked = true; tpReady(); }

// tpReady enables Teleport once the way picked has what it needs.
function tpReady() {
	const m = tpMode(), v = id => document.getElementById(id).value;
	const ok = m === 'to' ? !!v('tpTo') : m === 'from' ? !!v('tpFrom') : parseFloat(v('tpX')) > 0 && parseFloat(v('tpZ')) > 0;
	document.getElementById('bTeleport').disabled = !ok;
}

function clearTeleport() {
	tpPick = null;
	for (const id of ['tpX', 'tpZ', 'tpTo', 'tpFrom']) document.getElementById(id).value = '';
	setTpMode('spot');
}

for (const [id, m] of [['tpX', 'spot'], ['tpZ', 'spot'], ['tpTo', 'to'], ['tpFrom', 'from']]) {
	const el = document.getElementById(id);
	el.addEventListener('focus', () => setTpMode(m));
	el.addEventListener('input', () => setTpMode(m));
	el.addEventListener('change', () => setTpMode(m));
}

document.querySelectorAll('#fTeleport input[name=tpMode]').forEach(r => r.addEventListener('change', tpReady));

function doTeleport() {
	const err = document.getElementById('pErr'), m = tpMode();
	if (m === 'to' || m === 'from') {
		const other = document.getElementById(m === 'to' ? 'tpTo' : 'tpFrom').value;
		if (!other) { err.textContent = 'Pick a player.'; return; }
		const done = ok => { if (ok) clearTeleport(); };
		if (m === 'to') act('teleportTo', { target: other }).then(done);
		else act('teleportTo', { target: selGuid }, other).then(done);
		return;
	}
	const x = parseFloat(document.getElementById('tpX').value), z = parseFloat(document.getElementById('tpZ').value);
	if (!(x > 0) || !(z > 0)) { err.textContent = 'Enter where to (X and Y, in meters) or click the mini-map.'; return; }
	act('teleport', { x, z, y: 0 }).then(ok => { if (ok) clearTeleport(); });
}

function doMessage() {
	const t = document.getElementById('msgText').value.trim();
	if (!t) { document.getElementById('pErr').textContent = 'Type a message.'; return; }
	act('message', { text: t, title: 'Server', seconds: 10 }).then(ok => { if (ok) document.getElementById('msgText').value = ''; });
}

document.getElementById('msgText').addEventListener('keydown', e => { if (e.key === 'Enter') doMessage(); });

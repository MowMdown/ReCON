// ---- Markers drawn on top of one another ----

// Clicking a marker whose drawn shape touches others' on screen (and those
// touching them) opens a list of them all; picking one opens its own popup in
// its place, with ‹ Back to the list. A vehicle brings who is in it, listed
// under it. A marker touching nothing opens its own popup as before.

// var: drawMarkers and drawVehicles call renderStack, maybe before this line runs.
var stackPopup = L.popup({ autoPan: false, offset: [0, -6] });

var stack = null, stackBack = false; // stack: { at: latlng, items: [{ k, id, crew }] }

// shapeBox is the screen box of what a marker draws: not its label, nor a
// hidden part (a dead player's arrow, the selected ring).
function shapeBox(m) {
	const el = m.getElement(), svg = el && el.querySelector('svg');
	if (!svg) return null;
	let r = null;
	for (const s of svg.querySelectorAll('path, rect, circle')) {
		if (s.getAttribute('fill') === 'none') continue;
		const b = s.getBoundingClientRect();
		if (!b.width || !b.height) continue;
		r = r ? [Math.min(r[0], b.left), Math.min(r[1], b.top), Math.max(r[2], b.right), Math.max(r[3], b.bottom)] : [b.left, b.top, b.right, b.bottom];
	}
	return r;
}

// Marks that touch stack (1 px apart with a mouse). On a touch screen a
// finger can't pick between near-touching marks, so those STACK_TOUCH_PX
// apart stack too.
const STACK_TOUCH_PX = 4;

function boxesTouch(a, b, pad) { return a[0] <= b[2] + pad && b[0] <= a[2] + pad && a[1] <= b[3] + pad && b[1] <= a[3] + pad; }

// stackOf is what marker m's stack lists: vehicles (each with its crew),
// players, predators, placed objects, placed groups.
function stackOf(m) {
	const first = shapeBox(m);
	if (!first) return [m._st];
	const left = [];
	for (const set of [markers, vehMarkers, predMarkers, placedMarkers])
		for (const id in set) { const x = set[id]; if (x !== m && x._st && map.hasLayer(x)) { const b = shapeBox(x); if (b) left.push([x, b]); } }
	const got = [m], boxes = [first], pad = matchMedia('(pointer: coarse)').matches ? STACK_TOUCH_PX : 1;
	for (let i = 0; i < boxes.length; i++)
		for (let j = left.length - 1; j >= 0; j--)
			if (boxesTouch(boxes[i], left[j][1], pad)) { got.push(left[j][0]); boxes.push(left[j][1]); left.splice(j, 1); }
	const rank = { veh: 0, ply: 1, pred: 2, obj: 3, grp: 4 }, items = [], seen = new Set();
	const add = it => { const k = it.k + ':' + it.id; if (!seen.has(k)) { seen.add(k); items.push(it); } };
	for (const st of got.map(x => x._st).sort((a, b) => rank[a.k] - rank[b.k])) {
		add({ k: st.k, id: st.id });
		const v = st.k === 'veh' && vehicles.find(x => x.id === st.id);
		if (v) for (const p of crewOf(v)) add({ k: 'ply', id: p.guid, crew: true });
		const p = st.k === 'ply' && byGuid[st.id]; // a crew's car (Vehicles off): everyone in it
		if (p && !inShownVehicle(p)) for (const c of crewWith(p)) add({ k: 'ply', id: c.guid, crew: c !== p });
	}
	return items;
}

// stackOr opens marker m's stack, or (alone) its own popup with open().
function stackOr(m, open) {
	stackBack = false;
	const items = stackOf(m);
	if (items.length < 2) { open(); return; }
	stack = { at: m.getLatLng(), items };
	if (renderStack(true)) stackPopup.openOn(map);
}

// stackThing is a stack item's player, vehicle, animal, object or group (null: gone).
function stackThing(it) {
	if (it.k === 'ply') return byGuid[it.id] || null;
	if (it.k === 'veh') return vehicles.find(v => v.id === it.id) || null;
	if (it.k === 'pred') return predators.find(a => a.id === it.id) || null;
	if (it.k === 'obj') return placedList.find(o => o.id === it.id) || null;
	const objs = groupOf(it.id);
	return objs.length ? objs : null;
}

function stackHas(k, id) { return !!stack && stack.items.some(it => it.k === k && it.id === id); }

// plyIcon is a player's arrow, pointing up; faded if dead.
function plyIcon(p) {
	return '<svg viewBox="-9 -9 18 18"' + (p.alive ? '' : ' opacity=".45"') + '><path d="M0,-8 L5.6,6.4 L0,2.8 L-5.6,6.4 Z" fill="' + colorOf(p.guid) + '" stroke="#111" stroke-width="1.2"/></svg>';
}

function stackRow(it, i) {
	const t = stackThing(it);
	if (!t) return '';
	let ico, nm, ct = '', title = '';
	if (it.k === 'veh') { ico = vehShape(vehColor(t), 0, vehRuined(t)); nm = catLabel(t); ct = vehCondition(t.health)[0]; title = t.type; }
	else if (it.k === 'ply') { ico = plyIcon(t); nm = t.name; ct = it.crew ? (t.driver ? 'driving' : 'passenger') : !t.alive ? 'dead' : t.unconscious ? 'unconscious' : ''; }
	else if (it.k === 'pred') { const [n, c] = PRED[t.kind] || [item(t.type), '#ccc']; ico = predShape(c, 0); nm = n; ct = Math.round(t.health * 100) + '%'; title = t.type; }
	else if (it.k === 'obj') { ico = placedSVG(vehCondition(t.health)[1]); nm = placedName(t); ct = vehCondition(t.health)[0]; title = t.type; }
	else { ico = groupSVG(vehCondition(worstHealth(t))[1]); nm = t.length + ' placed objects'; ct = 'group'; }
	return '<button type="button"' + (it.crew ? ' class="crew"' : '') + ' onclick="event.stopPropagation(); stackPick(' + i + ')"' + (title ? ' title="' + esc(title) + '"' : '') + '>' +
		ico + '<span class="nm">' + esc(nm) + '</span><span class="ct">' + esc(ct) + '</span></button>';
}

// renderStack redraws the open stack popup (or, with force, the closed one
// about to open); false when nothing in it is left.
function renderStack(force) {
	if (!stack || (!force && !stackPopup.isOpen())) return false;
	const n = stack.items.filter(stackThing).length;
	if (!n) { map.closePopup(stackPopup); return false; }
	const h = '<div class="vpop gpop spop" data-noicon><h4>' + n + ' Objects</h4><div class="ty">' + grid(stack.at.lng, stack.at.lat) + '</div>' +
		'<div class="glist">' + stack.items.map(stackRow).join('') + '</div></div>';
	stackPopup.setLatLng(stack.at);
	if (h === stackPopup._html) return true;
	stackPopup._html = h;
	const el = stackPopup.getElement(), list = el && el.querySelector('.glist'), top = list ? list.scrollTop : 0;
	stackPopup.setContent(h);
	const nl = stackPopup.getElement() && stackPopup.getElement().querySelector('.glist');
	if (nl) nl.scrollTop = top;
	return true;
}

function stackPick(i) {
	const it = stack && stack.items[i];
	if (!it || !stackThing(it)) return;
	stackBack = true;
	if (it.k === 'ply') openPlayerPopup(it.id);
	else if (it.k === 'veh') openVehicle(it.id);
	else if (it.k === 'pred') openPredator(it.id);
	else if (it.k === 'obj') openPlacedPopup(it.id);
	else if (keyParts(it.id)[0] === GROUP_M) openGroupPopup(it.id);
	else { stackBack = false; map.closePopup(stackPopup); zoomToBlock(it.id); }
}

// backLink is ‹ Back to the stack, atop the popup of something picked from it.
function backLink(k, id) {
	if (!stackBack || !stackHas(k, id)) return '';
	return '<a href="#" class="stback" onclick="event.preventDefault(); event.stopPropagation(); stackReturn()">‹ Back</a>';
}

function stackReturn() { stackBack = false; if (renderStack(true)) stackPopup.openOn(map); }

// ---- Right-click menus: the map, a player, a vehicle ----

// One menu (#ctx); its items' data-a go to the handler that opened it.

let ctxAt = null, ctxHandle = null;

function closeCtx() {
	document.getElementById('ctx').hidden = true; ctxAt = null; ctxHandle = null;
	const wrap = document.getElementById('ctxWrap');
	if (wrap) wrap.hidden = true;
}

// On a small map the menu opens as a card in the middle of the screen, like
// the popups (see POPUP_SMALL_W). A tap beside it closes it.
function openCtx(pt, at, html, handle) {
	const el = document.getElementById('ctx'), s = map.getSize();
	ctxAt = at; ctxHandle = handle;
	el.innerHTML = html + '<div class="msg" id="ctxMsg"></div>';
	el.hidden = false;
	if (s.x < POPUP_SMALL_W || s.y < POPUP_SMALL_H) {
		let wrap = document.getElementById('ctxWrap');
		if (!wrap) {
			wrap = document.createElement('div');
			wrap.id = 'ctxWrap';
			document.body.appendChild(wrap);
		}
		wrap.appendChild(el);
		wrap.hidden = false;
		el.style.left = el.style.top = '';
		return;
	}
	if (el.parentNode.id === 'ctxWrap') { el.parentNode.hidden = true; document.querySelector('.mapwrap').appendChild(el); }
	const wrap = document.querySelector('.mapwrap').getBoundingClientRect(), w = el.offsetWidth, h = el.offsetHeight;
	el.style.left = Math.max(4, Math.min(pt.x, wrap.width - w - 4)) + 'px';
	el.style.top = Math.max(4, Math.min(pt.y, wrap.height - h - 4)) + 'px';
}

function ctxMsg(text, bad) { const m = document.getElementById('ctxMsg'); if (m) { m.style.color = bad ? '#f28b82' : ''; m.textContent = text; } }

// ctxConfirm turns menu item a into Cancel and the red action, whose click
// comes back as a + '!'. True when it handled the click.
function ctxConfirm(clicked, a, label) {
	const menu = document.getElementById('ctx'), row = menu.querySelector('[data-a="' + a + '"]');
	if (clicked === a && row) {
		row.outerHTML = '<div class="ctxpair">' + ctxItem(a + '?no', 'Cancel') + ctxItem(a + '!', label, 'bad go') + '</div>';
		return true;
	}
	if (clicked === a + '?no') {
		const pair = menu.querySelector('.ctxpair');
		if (pair) pair.outerHTML = ctxItem(a, label, 'bad');
		return true;
	}
	return false;
}

function ctxItem(a, text, cls) { return '<button type="button" data-a="' + a + '"' + (cls ? ' class="' + cls + '"' : '') + '>' + text + '</button>'; }

function ctxTeleportList(label, except) {
	const alive = players.filter(p => p.alive && p.guid !== except).sort((a, b) => a.name.localeCompare(b.name));
	return '<div class="lbl">' + label + '</div><div class="plist">' + (alive.length
		? alive.map(p => ctxItem('tp:' + p.guid, esc(p.name))).join('') : '<div class="muted">Nobody is online.</div>') + '</div>';
}

// ctxAsk turns a teleport list's player into Confirm/Cancel (one slip would
// move the wrong player). True when it handled a (tp: or tpno:).
function ctxAsk(a) {
	const menu = document.getElementById('ctx');
	const restore = row => { const g = row.dataset.ask, p = byGuid[g]; row.outerHTML = ctxItem('tp:' + g, esc(p ? p.name : g)); };
	if (a.startsWith('tp:')) {
		menu.querySelectorAll('.ask').forEach(restore);
		const g = a.slice(3), b = menu.querySelector('[data-a="tp:' + g + '"]'), p = byGuid[g];
		if (b) b.outerHTML = '<div class="ask" data-ask="' + g + '"><span>' + esc(p ? p.name : g) + '</span>' +
			'<button type="button" data-a="tpno:' + g + '">Cancel</button><button type="button" data-a="tpok:' + g + '" class="ok">Confirm</button></div>';
		return true;
	}
	if (a.startsWith('tpno:')) {
		const row = menu.querySelector('.ask[data-ask="' + a.slice(5) + '"]');
		if (row) restore(row);
		return true;
	}
	return false;
}

async function ctxRun(text, path, body) {
	const at = ctxAt;
	ctxMsg(text + '…');
	try {
		await api('POST', path, body || {});
		poll();
		setTimeout(() => { if (ctxAt === at) closeCtx(); }, 900);
	} catch (err) { ctxMsg(err.message, true); }
}

document.getElementById('ctx').addEventListener('click', e => {
	const b = e.target.closest('[data-a]');
	if (b && ctxHandle) ctxHandle(b.dataset.a);
});

document.addEventListener('mousedown', e => { if (ctxAt && !e.target.closest('#ctx')) closeCtx(); });

function showCtx(e) {
	const x = e.latlng.lng, z = e.latlng.lat;
	if (!(x > 0 && z > 0) || (size && (x > size || z > size))) { closeCtx(); return; }
	openCtx(e.containerPoint, { x, z },
		'<div class="hd">' + Math.round(x) + ', ' + Math.round(z) + ' · ' + grid(x, z) + '</div>' + ctxTeleportList('Teleport here') +
		'<div class="lbl">This spot</div>' + ctxItem('spawn', 'Spawn an item here…'),
		a => {
			if (ctxAsk(a)) return;
			if (a.startsWith('tpok:')) { const p = byGuid[a.slice(5)]; ctxRun('Teleporting ' + (p ? p.name : 'them'), '/api/mod/players/' + a.slice(5) + '/teleport', { x, z, y: 0 }); }
			else if (a === 'spawn') { closeCtx(); openSpawnAt(x, z); }
		});
}

function showPlayerCtx(guid, e) {
	const p = byGuid[guid];
	if (!p) return;
	const following = track && track.kind === 'player' && track.id === guid;
	openCtx(e.containerPoint, { guid },
		'<div class="hd">' + esc(p.name) + ' · ' + grid(p.x, p.z) + (p.alive ? '' : ' · dead') + '</div>' +
		ctxItem('tab:stats', 'Stats') + ctxItem('tab:inventory', 'Inventory') + ctxItem('tab:spawn', 'Spawn Item') + ctxItem('tab:activity', 'Activity') +
		'<div class="lbl">Map</div>' + ctxItem('follow', following ? 'Stop following' : 'Follow Player') + ctxItem('send', 'Teleport to…') +
		'<div class="lbl">Actions</div>' + ctxItem('heal', 'Heal') + ctxItem('dry', 'Dry') + ctxItem('message', 'Message…'),
		a => {
			const tab = t => { closeCtx(); openPlayer(guid); showPTab(t); };
			if (a.startsWith('tab:')) tab(a.slice(4));
			else if (a === 'message') { tab('stats'); document.getElementById('msgText').focus(); }
			else if (a === 'follow') { closeCtx(); setTrack(following ? null : { kind: 'player', id: guid }); }
			else if (a === 'send') { closeCtx(); startPick(guid); }
			else if (a === 'heal') ctxRun('Healing ' + p.name, '/api/mod/players/' + guid + '/heal');
			else if (a === 'dry') ctxRun('Drying ' + p.name, '/api/mod/players/' + guid + '/dry');
		});
}

function showVehicleCtx(id, e) {
	const v = vehicles.find(x => x.id === id);
	if (!v) return;
	const following = followingVeh(v), d = vehDriver(v);
	openCtx(e.containerPoint, { id },
		'<div class="hd">' + esc(catLabel(v)) + ' · ' + grid(v.x, v.z) + '</div>' +
		ctxItem('info', 'Info…') + (following ? ctxItem('follow', 'Stop following') : d ? ctxItem('follow', 'Follow ' + esc(d.name)) : '') +
		ctxTeleportList('Teleport a player beside it') + '<div class="lbl">Vehicle</div>' + ctxItem('delete', 'Delete', 'bad'),
		a => {
			if (a === 'info') { closeCtx(); openVehicleInfo(id); }
			else if (a === 'follow') { closeCtx(); vehicleFollow(id); }
			else if (ctxAsk(a)) return;
			// Beside it (3 m east), not on top of it.
			else if (a.startsWith('tpok:')) { const p = byGuid[a.slice(5)]; ctxRun('Teleporting ' + (p ? p.name : 'them'), '/api/mod/players/' + a.slice(5) + '/teleport', { x: v.x + 3, z: v.z, y: 0 }); }
			else if (ctxConfirm(a, 'delete', 'Delete')) return;
			else if (a === 'delete!') { closeCtx(); deleteVehicle(id); }
		});
}

// ---- Following a player or vehicle ----

let track = null; // { kind: 'player' | 'vehicle', id }

function trackPos() {
	if (!track) return null;
	return track.kind === 'player' ? byGuid[track.id] : vehicles.find(v => v.id === track.id);
}

function setTrack(t) {
	track = t;
	followTrack();
	renderTrack();
}

function followTrack() {
	if (!track) return;
	const p = trackPos();
	if (!p) { track = null; renderTrack(); return; }
	map.panTo([p.z, p.x], { animate: true, duration: 0.4 });
}

// trackLatLng is where who (or what) is followed is, or null.
function trackLatLng() { const p = trackPos(); return p ? L.latLng(p.z, p.x) : null; }

function renderTrack() {
	// A pinch zooms on the center (where they are) while following, without moving the map.
	if (map) map.options.touchZoom = track ? 'center' : true;
	const b = document.getElementById('trackBtn'), p = trackPos();
	b.hidden = !track;
	if (track) b.textContent = 'Following ' + (track.kind === 'player' ? (p ? p.name : '') : (p ? catLabel(p) : '')) + ' ✕';
}

// ---- Send a player to the next spot clicked ----

let pickSend = null; // the GUID of the player to send

function startPick(guid) {
	pickSend = guid;
	document.getElementById('map').classList.add('picking');
	const b = document.getElementById('pickBanner'), p = byGuid[guid];
	b.hidden = false;
	b.textContent = 'Click where to send ' + (p ? p.name : 'them') + ' · Esc cancels';
}

function endPick() {
	pickSend = null;
	document.getElementById('map').classList.remove('picking');
	document.getElementById('pickBanner').hidden = true;
}

async function pickClick(e) {
	if (!pickSend) return;
	const guid = pickSend, x = e.latlng.lng, z = e.latlng.lat, b = document.getElementById('pickBanner');
	if (!(x > 0 && z > 0) || (size && (x > size || z > size))) { b.textContent = 'That spot is off the map: click on it · Esc cancels'; return; }
	endPick();
	try { await api('POST', '/api/mod/players/' + guid + '/teleport', { x, z, y: 0 }); poll(); }
	catch (err) { b.hidden = false; b.textContent = 'Not sent: ' + err.message; setTimeout(() => { if (!pickSend) b.hidden = true; }, 5000); }
}

// ---- Spawn here (the map's menu) ----

let sAt = null, sSel = null, sFindWas = '';

async function openSpawnAt(x, z) {
	sAt = { x, z }; sSel = null;
	document.getElementById('sWhere').textContent = Math.round(x) + ', ' + Math.round(z) + ' · ' + grid(x, z);
	document.getElementById('sErr').textContent = '';
	document.getElementById('sLast').textContent = '';
	document.getElementById('sModal').style.display = 'flex';
	document.getElementById('sFind').focus();
	renderSpawnAt();
	if (!catalog) { await fetchCatalog(); renderSpawnAt(); }
}

function closeSpawnAt() { document.getElementById('sModal').style.display = 'none'; sAt = null; }

function renderSpawnAt() {
	const list = document.getElementById('sList');
	if (!catalog) { list.innerHTML = '<div class="empty">Loading…</div>'; document.getElementById('sAZ').innerHTML = ''; renderSpawnPick(); return; }
	const words = document.getElementById('sFind').value.toLowerCase().split(/\s+/).filter(Boolean);
	const kind = document.getElementById('sKind').value;
	const hits = catalog.filter(it => (!kind || it.kind === kind) && words.every(w => it.find.includes(w)));
	const seen = {}, q = words.join(' '), searched = !!q && q !== sFindWas;
	sFindWas = q;
	list.innerHTML = hits.length ? itemRows(hits, sSel, seen, searched) : '<div class="empty">No item matches.</div>';
	list.scrollTop = 0;
	sSel = followSel(list, sSel);
	document.getElementById('sAZ').innerHTML = azBar(seen);
	renderSpawnPick();
}

function renderSpawnPick() {
	const it = sSel && catalogBy[sSel], vehicle = it && it.kind === 'vehicle', cnt = document.getElementById('sCount');
	document.getElementById('sPick').textContent = it ? fullName(it) : (catalog ? catalog.length.toLocaleString() + ' items' : '');
	if (vehicle) cnt.value = 1;
	cnt.disabled = !!vehicle;
}

document.getElementById('sFind').addEventListener('input', renderSpawnAt);

document.getElementById('sKind').addEventListener('change', renderSpawnAt);

function pickSpawnAtRow(t) {
	sSel = t.getAttribute('data-type');
	document.querySelectorAll('#sList .sprow.sel').forEach(r => r.classList.remove('sel'));
	t.classList.add('sel');
	renderSpawnPick();
}

document.getElementById('sList').addEventListener('click', e => {
	const t = e.target.closest('[data-type]');
	if (t && !e.target.closest('select')) pickSpawnAtRow(t);
});

onVariant('sList', pickSpawnAtRow);

async function doSpawnAt() {
	const err = document.getElementById('sErr');
	err.textContent = '';
	if (!sAt) return;
	if (!sSel) { err.textContent = 'Pick an item to spawn.'; return; }
	const n = parseInt(document.getElementById('sCount').value, 10);
	if (!(n >= 1 && n <= 20)) { err.textContent = 'Spawn 1 to 20 at a time.'; return; }
	try {
		await api('POST', '/api/mod/world/spawnAt', { text: sSel, value: n, x: sAt.x, z: sAt.z });
		const it = catalogBy[sSel];
		document.getElementById('sLast').textContent = 'Sent: ' + (n > 1 ? n + ' × ' : '') + (it ? catName(it) : sSel) + ' · ' + new Date().toLocaleTimeString();
		poll();
	} catch (e) { err.textContent = e.message; }
}

// ---- Area cleanup: the box tool's second mode ----

let cleanRect = null, cleanBox = null, cleanFound = [], cleanSel = new Set();
// A find's category in the kind filter: the Spawn menu's (from the item
// list) for items, Vehicles, Animals, Infected, and Placed Items (bases,
// tents, storage, traps); "" for the rest (bodies, classes the item list
// hasn't), which only All shows. Its row shows what it is.
const CLEAN_KIND = { item: 'Item', body: 'Body', zombie: 'Infected', animal: 'Animal', vehicle: 'Vehicle', base: 'Base', tent: 'Tent', storage: 'Storage', trap: 'Trap' };
function cleanupCat(f) {
	switch (f.kind) {
		case 'zombie': return 'infected';
		case 'vehicle': case 'animal': return f.kind;
		case 'base': case 'tent': case 'storage': case 'trap': return 'placed';
		case 'item': { const it = catalogBy[f.type]; return it && ['weapon', 'magazine', 'ammo', 'clothing', 'item'].includes(it.kind) ? it.kind : ''; }
	}
	return '';
}

// askCleanArea shows the box just drawn, from a to b, with a popup on it:
// Redraw (drag another) or Search this Area (the cleanup dialog). Closing
// the popup any other way drops the box too.
const areaPopup = L.popup({ autoPan: false, offset: [0, -2], centered: true }); // always in the middle of the screen
let areaRect = null, areaAB = null;
areaPopup.on('remove', () => { if (areaRect) { areaRect.remove(); areaRect = null; } });

function askCleanArea(a, b) {
	if (areaRect) areaRect.remove();
	areaAB = [a, b];
	const x = Math.min(a.lng, b.lng), x2 = Math.max(a.lng, b.lng), z = Math.min(a.lat, b.lat), z2 = Math.max(a.lat, b.lat);
	areaRect = L.rectangle([[z, x], [z2, x2]], { color: '#f28b82', weight: 1.5, dashArray: '5 4', fillOpacity: 0.08, interactive: false }).addTo(map);
	areaPopup.setLatLng([z2, (x + x2) / 2]).setContent('<div class="vpop" data-noicon><h4>Object Search</h4><div class="ty">' +
		Math.round(x2 - x) + ' × ' + Math.round(z2 - z) + ' m · ' + grid(x, z) + '</div><div class="acts pairs">' +
		'<button type="button" onclick="event.stopPropagation(); map.closePopup(areaPopup)" title="Drop this box and drag another">Redraw</button>' +
		'<button type="button" class="on" onclick="event.stopPropagation(); searchCleanArea()" title="List what lies in this box">Search</button></div></div>');
	map.openPopup(areaPopup);
}

function searchCleanArea() {
	const ab = areaAB;
	map.closePopup(areaPopup);
	setBoxMode(false); // the search is picked: Search Mode is done
	if (ab) openCleanup(null, ab[0], ab[1]);
}

// openCleanup opens the cleanup dialog for the box from a to b (map
// points) and searches it at once: everything there but live players and
// what they carry (the mod's ReCON_Cleanup.Kind). Tick what to remove.
function openCleanup(pt, a, b) {
	cleanBox = { x: Math.min(a.lng, b.lng), z: Math.min(a.lat, b.lat), x2: Math.max(a.lng, b.lng), z2: Math.max(a.lat, b.lat) };
	if (cleanRect) cleanRect.remove();
	cleanRect = L.layerGroup().addTo(map);
	L.rectangle([[cleanBox.z, cleanBox.x], [cleanBox.z2, cleanBox.x2]], { color: '#f28b82', weight: 1, fillOpacity: 0.12, interactive: false }).addTo(cleanRect);
	cleanFound = []; cleanSel = new Set();
	document.getElementById('cWhere').textContent = Math.round(cleanBox.x2 - cleanBox.x) + ' × ' + Math.round(cleanBox.z2 - cleanBox.z) + ' m · ' + grid(cleanBox.x, cleanBox.z);
	document.getElementById('cErr').textContent = '';
	document.getElementById('cFind').value = '';
	document.getElementById('cKind').value = '';
	document.getElementById('cModal').style.display = 'flex';
	showCTab('list');
	cleanupSearch();
}

// ---- The cleanup dialog's Map tab: just the area searched, a dot for each
// find the find box and kind leave (filled when selected; click one to
// select it or not) ----

let cleanMap = null, cleanMapPic = null, cleanMapBox = null, cleanMapRect = null, cleanMarks = null, cleanMarkBy = {}, cleanTab = 'list';

function showCTab(t) {
	cleanTab = t;
	document.querySelectorAll('#cTabs [data-ctab]').forEach(b => { const on = b.dataset.ctab === t; b.classList.toggle('on', on); b.setAttribute('aria-selected', on); });
	document.querySelectorAll('#cModal [data-cpane]').forEach(p => { p.hidden = p.dataset.cpane !== t; });
	if (t === 'map') drawCleanMap(true);
}

document.getElementById('cTabs').addEventListener('click', e => {
	const b = e.target.closest('[data-ctab]');
	if (b) showCTab(b.dataset.ctab);
});

// drawCleanMap draws the Map tab (made the first time it is on screen: a
// Leaflet map made while hidden has no size); fit: zoom to the box.
function drawCleanMap(fit) {
	if (cleanTab !== 'map' || !cleanBox) return;
	const el = document.getElementById('cMap');
	if (!cleanMap) {
		// Zooms like the big map (the same wheel, limits and +/- steps), but
		// always about the middle: the search box stays there, and dragging
		// the map under it searches the new spot on release.
		cleanMap = L.map(el, { crs: L.CRS.Simple, preferCanvas: true, zoomSnap: 0, minZoom: -6, maxZoom: zoomForBar(SCALE_STEPS[0]),
			scrollWheelZoom: false, doubleClickZoom: false, attributionControl: false, boxZoom: false, keyboard: false, zoomControl: false });
		smoothWheel(cleanMap, el, () => true);
		cleanMap.on('dblclick', e => cleanMap.setZoom(cleanMap.getZoom() + (e.originalEvent.shiftKey ? -1 : 1)));
		cleanMap.on('move', () => { if (cleanMapRect) cleanMapRect.setBounds(centeredBox(false)); });
		cleanMap.on('dragend', () => {
			const b = centeredBox(true);
			if (cleanBox && (b.x !== cleanBox.x || b.z !== cleanBox.z)) moveCleanBox(b);
		});
		L.control.zoom({ position: 'bottomright' }).addTo(cleanMap);
		// Recenter: back to the whole box.
		const Recenter = L.Control.extend({
			options: { position: 'topright' },
			onAdd() {
				const bar = L.DomUtil.create('div', 'leaflet-bar recenter'), a = L.DomUtil.create('a', '', bar);
				a.href = '#'; a.setAttribute('role', 'button'); a.textContent = 'Recenter'; a.title = 'Zoom back out to the area searched';
				L.DomEvent.disableClickPropagation(bar);
				L.DomEvent.on(a, 'click', e => { L.DomEvent.preventDefault(e); if (cleanBox) cleanMap.fitBounds([[cleanBox.z, cleanBox.x], [cleanBox.z2, cleanBox.x2]], { padding: [16, 16] }); });
				return bar;
			},
		});
		new Recenter().addTo(cleanMap);
		cleanMapBox = L.layerGroup().addTo(cleanMap);
		cleanMarks = L.layerGroup().addTo(cleanMap);
	}
	cleanMap.invalidateSize({ pan: false });
	if (cleanMapPic) { cleanMapPic.remove(); cleanMapPic = null; }
	if (pic) {
		const P = placement();
		cleanMapPic = new PictureLayer({ bounds: [[P.N - P.L, P.W], [P.N, P.W + P.L]] }).addTo(cleanMap);
		cleanMapPic.bringToBack();
	}
	const bounds = [[cleanBox.z, cleanBox.x], [cleanBox.z2, cleanBox.x2]];
	cleanMapBox.clearLayers();
	cleanMapRect = L.rectangle(bounds, { color: '#f28b82', weight: 1.5, fillOpacity: 0.06, interactive: false }).addTo(cleanMapBox);
	if (fit) cleanMap.fitBounds(bounds, { padding: [16, 16], animate: false });
	drawCleanMarks();
}

// centeredBox is the search box's size around the Map tab's middle: as
// Leaflet bounds while dragging, or (snap) as a box kept inside the map.
function centeredBox(snap) {
	const c = cleanMap.getCenter(), w = cleanBox.x2 - cleanBox.x, h = cleanBox.z2 - cleanBox.z;
	let x = c.lng - w / 2, z = c.lat - h / 2;
	if (!snap) return [[z, x], [z + h, x + w]];
	const top = size || Infinity;
	x = Math.max(0, Math.min(top - w, x)); z = Math.max(0, Math.min(top - h, z));
	return { x, z, x2: x + w, z2: z + h };
}

// moveCleanBox searches box b instead (the Map tab's box dragged to a new spot).
function moveCleanBox(b) {
	cleanBox = b;
	cleanRect.clearLayers();
	L.rectangle([[b.z, b.x], [b.z2, b.x2]], { color: '#f28b82', weight: 1, fillOpacity: 0.12, interactive: false }).addTo(cleanRect);
	document.getElementById('cWhere').textContent = Math.round(b.x2 - b.x) + ' × ' + Math.round(b.z2 - b.z) + ' m · ' + grid(b.x, b.z);
	cleanMap.panTo([(b.z + b.z2) / 2, (b.x + b.x2) / 2], { animate: true, duration: 0.2 }); // onto the spot kept inside the map
	cleanMarks.clearLayers(); cleanMarkBy = {};
	cleanupSearch();
}

// drawCleanMarks makes a dot for each find shown (up to 1000: drawn on a
// canvas); a click selects it or not.
function drawCleanMarks() {
	if (!cleanMap || cleanTab !== 'map') return;
	cleanMarks.clearLayers();
	cleanMarkBy = {};
	for (const f of cleanupShown()) {
		cleanMarkBy[f.id] = L.circleMarker([f.z, f.x], { radius: 5 })
			.bindTooltip(esc(f.label) + ' <span class="muted">' + esc(f.type) + '</span>', { direction: 'top', offset: [0, -6] })
			.on('click', () => {
				if (cleanSel.has(f.id)) cleanSel.delete(f.id); else cleanSel.add(f.id);
				const c = document.querySelector('#cList [data-fid="' + f.id + '"]');
				if (c) { c.checked = cleanSel.has(f.id); c.closest('.sprow').classList.toggle('sel', c.checked); }
				cleanupCounts();
				styleCleanMarks();
			})
			.addTo(cleanMarks);
	}
	styleCleanMarks();
}

// styleCleanMarks colors the dots by what is selected, without remaking
// them: once anything is, the rest turn gray, and the selected are raised
// on top of them.
function styleCleanMarks() {
	if (!cleanMap || cleanTab !== 'map') return;
	const any = cleanSel.size > 0;
	for (const id in cleanMarkBy) {
		const on = cleanSel.has(+id), col = any && !on ? '#8a8a8a' : '#f28b82';
		cleanMarkBy[id].setStyle({ color: on ? '#fff' : col, weight: on ? 2 : 1.5, fillColor: col, fillOpacity: on ? 1 : any ? 0.3 : 0.15 });
		cleanMarkBy[id].setRadius(on ? 6 : 5);
	}
	for (const id of cleanSel) if (cleanMarkBy[id]) cleanMarkBy[id].bringToFront();
}

function closeCleanup() {
	document.getElementById('cModal').style.display = 'none';
	if (cleanRect) { cleanRect.remove(); cleanRect = null; }
	cleanBox = null;
}

async function cleanupSearch() {
	document.getElementById('cErr').textContent = '';
	document.getElementById('cList').innerHTML = '<div class="empty">Searching…</div>';
	document.getElementById('cAZ').innerHTML = '';
	const box = cleanBox, r = await cleanupRun(Object.assign({ value: 0 }, box));
	if (!r || cleanBox !== box) return;
	if (!catalog) await fetchCatalog(); // the categories of items
	cleanFound = (r.found || []).map(f => {
		const name = f.name || f.type, c = name[0] ? name[0].toUpperCase() : '';
		return Object.assign(f, { label: name, find: (name + ' ' + f.type).toLowerCase(), letter: c >= 'A' && c <= 'Z' ? c : '#', cat: cleanupCat(f) });
	}).sort((p, q) => p.label.localeCompare(q.label));
	cleanFound.more = r.command.count - cleanFound.length;
	cleanSel = new Set();
	// A dot on the map for each.
	cleanRect.eachLayer(l => { if (l instanceof L.CircleMarker) l.remove(); });
	for (const f of cleanFound) L.circleMarker([f.z, f.x], { radius: 3, color: '#f28b82', weight: 1, fillOpacity: 0.8, interactive: false }).addTo(cleanRect);
	renderCleanup();
}

// cleanupShown is what the find box and kind leave in the list.
function cleanupShown() {
	const words = document.getElementById('cFind').value.toLowerCase().split(/\s+/).filter(Boolean), kind = document.getElementById('cKind').value;
	return cleanFound.filter(f => (!kind || f.cat === kind) && words.every(w => f.find.includes(w)));
}

function renderCleanup() {
	const list = document.getElementById('cList'), seen = {}, shown = cleanupShown();
	list.innerHTML = (cleanFound.more > 0 ? '<div class="empty">Showing the first ' + cleanFound.length + ' of ' + (cleanFound.length + cleanFound.more) + '.</div>' : '') +
		(shown.length ? shown.map(f => {
			const first = !seen[f.letter]; seen[f.letter] = true;
			return '<label class="sprow crow' + (cleanSel.has(f.id) ? ' sel' : '') + '"' + (first ? ' data-first="' + f.letter + '"' : '') + '>' +
				'<span class="nm"><input type="checkbox" data-fid="' + f.id + '"' + (cleanSel.has(f.id) ? ' checked' : '') + '> ' + esc(f.label) + '<small>' + esc(f.type) + '</small></span>' +
				'<span class="kd">' + (f.kind === 'item' && f.cat ? KIND_TEXT[f.cat] : CLEAN_KIND[f.kind]) + ' · ' + grid(f.x, f.z) + '</span></label>';
		}).join('') : '<div class="empty">' + (cleanFound.length ? 'Nothing matches.' : 'Nothing found.') + '</div>');
	list.scrollTop = 0;
	document.getElementById('cAZ').innerHTML = azBar(seen);
	cleanupCounts();
	drawCleanMarks();
}

function cleanupCounts() {
	const n = cleanSel.size, b = document.getElementById('cRemove');
	b.disabled = !n;
	b.textContent = n ? 'Remove ' + n + ' selected' : 'Remove selected';
	document.getElementById('cCount').textContent = cleanFound.length ? n + ' of ' + cleanFound.length + ' selected' : '';
}

// Select all takes everything the list shows; Deselect all clears all.
function cleanupPick(all) {
	if (all) for (const f of cleanupShown()) cleanSel.add(f.id); else cleanSel.clear();
	document.querySelectorAll('#cList [data-fid]').forEach(c => { c.checked = cleanSel.has(+c.dataset.fid); c.closest('.sprow').classList.toggle('sel', c.checked); });
	cleanupCounts();
	styleCleanMarks();
}

document.getElementById('cFind').addEventListener('input', renderCleanup);
document.getElementById('cKind').addEventListener('change', renderCleanup);

document.getElementById('cList').addEventListener('change', e => {
	const c = e.target.closest('[data-fid]');
	if (!c) return;
	if (c.checked) cleanSel.add(+c.dataset.fid); else cleanSel.delete(+c.dataset.fid);
	c.closest('.sprow').classList.toggle('sel', c.checked);
	cleanupCounts();
});

function cleanupRemove(btn) {
	if (!cleanSel.size) return;
	inlineConfirm(btn, 'Remove', async () => {
		const r = await cleanupRun(Object.assign({ value: 1, ids: [...cleanSel] }, cleanBox));
		if (!r) return;
		document.getElementById('cErr').textContent = '';
		document.getElementById('cCount').textContent = 'Removed ' + r.command.count + '.';
		cleanupSearch();
	});
}

// cleanupRun sends a cleanup and waits for the mod's answer: {command, found}.
async function cleanupRun(body) {
	const err = document.getElementById('cErr');
	let id;
	try { id = (await api('POST', '/api/mod/world/cleanup', body)).command.id; }
	catch (e) { err.textContent = e.message; return null; }
	for (let i = 0; i < 40; i++) {
		await new Promise(r => setTimeout(r, 500));
		let d;
		try { d = await api('GET', '/api/mod/cleanup/' + id); } catch (e) { continue; }
		const c = d.command;
		if (c.status === 'done') return d;
		if (c.status === 'failed' || c.status === 'expired') { err.textContent = c.error || 'It didn\'t go through.'; return null; }
	}
	err.textContent = 'No answer from the mod.';
	return null;
}

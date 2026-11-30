// ---- Placed objects on the map, their popup, removal ----

// Thousands are possible, so markers are drawn only for what is in view, and
// only from a 200 m scale bar in. Nothing ticked: nothing is read.
const PLACED_KINDS = [['base', 'Base building'], ['tent', 'Tents & shelters'], ['storage', 'Storage'], ['trap', 'Traps'], ['other', 'Other']];

const PLACED_MIN_ZOOM = -1; // a 200 m scale bar

let placedList = [], placedMarkers = {}, placedOpen = null;

const placedKindOn = Object.fromEntries(PLACED_KINDS.map(([k]) => [k, layerPref('placed.' + k, '0') === '1']));

let placedExpanded = layerPref('placed.open', '0') === '1';

function placedWanted() { return PLACED_KINDS.some(([k]) => placedKindOn[k]); }

const plcPopup = L.popup({ autoPan: false, offset: [0, -4] });

function togglePlacedOpen() { placedExpanded = !placedExpanded; setLayerPref('placed.open', placedExpanded ? '1' : '0'); drawPlaced(); }

function togglePlacedKind(k) {
	const was = placedWanted();
	placedKindOn[k] = !placedKindOn[k]; setLayerPref('placed.' + k, placedKindOn[k] ? '1' : '0');
	drawPlaced();
	if (!was && placedWanted()) loadPlaced();
}

let placedBusy = false, placedKey = '';

// loadPlaced runs every second (app.js): one request at a time, and the
// map redraws only when the list changed.
async function loadPlaced() {
	if (!placedWanted() || placedBusy) return;
	placedBusy = true;
	try {
		const list = (await api('GET', '/api/mod/placed')).placed || [], key = JSON.stringify(list);
		if (key === placedKey) return;
		placedKey = key; placedList = list;
	} catch (e) { return; } finally { placedBusy = false; }
	drawPlaced();
}

function placedKind(o) { return PLACED_KINDS.some(([k]) => k === o.kind) ? o.kind : 'other'; }

function placedName(o) { return o.name && o.name[0] !== '$' ? o.name : item(o.type); }

function placedKindLabel(o) { return PLACED_KINDS.find(([k]) => k === placedKind(o))[1]; }

function drawPlaced() {
	const count = {};
	for (const o of placedList) count[placedKind(o)] = (count[placedKind(o)] || 0) + 1;
	const shown = PLACED_KINDS.reduce((n, [k]) => n + (placedKindOn[k] ? count[k] || 0 : 0), 0);
	const zoomedOut = map.getZoom() < PLACED_MIN_ZOOM - 1e-6, placedOn = placedWanted();
	layerButton('placedBtn', placedOn, 'Placed objects' + (placedOn ? ' ' + shown : ''),
		placedOn && zoomedOut ? 'Zoom in to see placed objects (200 m on the scale bar)' : 'What players placed: tick the kinds to show');
	const btn = document.getElementById('placedBtn');
	btn.classList.toggle('open', placedExpanded); btn.setAttribute('aria-expanded', placedExpanded ? 'true' : 'false');
	const sub = document.getElementById('placedKinds');
	sub.hidden = !placedExpanded;
	sub.innerHTML = PLACED_KINDS.map(([k, label]) => '<button type="button" class="' + (placedKindOn[k] ? 'on' : '') + '" onclick="togglePlacedKind(\'' + k + '\')">' +
		label + ' ' + (count[k] || 0) + '</button>').join('');
	const want = {};
	if (placedOn && !zoomedOut) {
		const b = map.getBounds().pad(0.2);
		for (const o of placedList) if (placedKindOn[placedKind(o)] && b.contains([o.z, o.x])) want[o.id] = o;
	}
	// Grouped by groupLevel(): a 100 m block zooms in when clicked, a 50 m
	// group opens its popup; closer in each object shows on its own.
	const level = groupLevel(), keep = {}, groups = {};
	for (const id in want) { const k = groupKey(want[id], level || GROUP_M); (groups[k] = groups[k] || []).push(want[id]); }
	for (const key in groups) {
		const objs = groups[key];
		if (objs.length === 1 || !level) {
			for (const o of objs) {
				const [, c] = vehCondition(o.health);
				const icon = L.divIcon({ className: 'omark', html: placedSVG(c), iconSize: [0, 0] });
				let m = placedMarkers[o.id];
				if (!m) {
					m = placedMarkers[o.id] = L.marker([o.z, o.x], { pane: 'vehicles', icon, keyboard: false, title: placedName(o) }).addTo(map);
					const oid = o.id;
					m._st = { k: 'obj', id: oid };
					m.on('click', () => stackOr(m, () => openPlacedPopup(oid)));
				} else { m.setLatLng([o.z, o.x]); m.setIcon(icon); }
				keep[o.id] = true;
			}
			continue;
		}
		const [, c] = vehCondition(worstHealth(objs)), at = centerOf(objs);
		const icon = L.divIcon({ className: 'gmark', iconSize: [0, 0], html: groupSVG(c) + '<span class="n">×' + objs.length + '</span>' });
		let m = placedMarkers['g' + key];
		if (!m) {
			m = placedMarkers['g' + key] = L.marker([at[1], at[0]], { pane: 'vehicles', icon, keyboard: false, title: objs.length + ' placed objects' }).addTo(map);
			m._st = { k: 'grp', id: key };
			m.on('click', () => stackOr(m, () => level === GROUP_M ? openGroupPopup(key) : zoomToBlock(key)));
		} else { m.setLatLng([at[1], at[0]]); m.setIcon(icon); m.options.title = objs.length + ' placed objects'; }
		if (m.getElement()) m.getElement().title = objs.length + ' placed objects' + (level === GROUP_M ? '' : ' · click to zoom in');
		keep['g' + key] = true;
	}
	for (const id in placedMarkers) if (!keep[id]) { placedMarkers[id].remove(); delete placedMarkers[id]; }
	if (placedOpen != null) { if (placedList.some(o => o.id === placedOpen)) renderPlacedPopup(); else map.closePopup(plcPopup); }
	if (groupOpen != null) renderGroupPopup();
	renderGroupInfo();
}

// placedSVG is one placed object's square; groupSVG a group's, white edged.
function placedSVG(c) { return '<svg width="10" height="10" viewBox="0 0 10 10"><rect x=".5" y=".5" width="9" height="9" rx="1.5" fill="' + c + '" stroke="#111" stroke-width="1"/></svg>'; }

function groupSVG(c) { return '<svg width="12" height="12" viewBox="0 0 12 12"><rect x="1" y="1" width="10" height="10" rx="2" fill="' + c + '" stroke="#fff" stroke-width="2"/></svg>'; }

function placedBy(o) { return o.placer ? esc(o.placer) : '<span class="muted">unknown</span>'; }

function openPlacedPopup(id) {
	placedOpen = id; groupOpen = null;
	renderPlacedPopup();
	plcPopup.openOn(map);
}

function renderPlacedPopup() {
	const o = placedList.find(x => x.id === placedOpen);
	if (!o) return;
	const [cn, cc] = vehCondition(o.health);
	const row = (k, v) => '<div class="row"><span>' + k + '</span><span>' + v + '</span></div>';
	plcPopup.setLatLng([o.z, o.x]).setContent('<div class="vpop" data-noicon>' + backLink('obj', o.id) + '<h4>' + esc(placedName(o)) + '</h4><div class="ty">' + grid(o.x, o.z) + '</div>' +
		row('Condition', '<span style="color:' + cc + '">' + cn + '</span>') + row('Placed by', placedBy(o)) +
		'<div class="acts"><button type="button" onclick="event.stopPropagation(); openPlacedInfo(' + o.id + ')" title="What is in and on it, and Remove">Info</button></div></div>');
}

// openPlacedInfo opens the group dialog with just that object (and those near it).
function openPlacedInfo(id) { openGroupInfo('id:' + id); }

// showOnMap centers the map on x, z, ZOOM_IN_M meters across.
function showOnMap(x, z) { map.setView([z, x], Math.min(map.getMaxZoom(), Math.log2(map.getSize().x / ZOOM_IN_M))); }

async function removePlaced(id) {
	const o = placedList.find(x => x.id === id);
	if (!o) return;
	const err = document.getElementById('gErr');
	err.textContent = '';
	try { await api('POST', '/api/mod/world/removeEntity', { text: o.pid, stat: o.type }); }
	catch (e) { err.textContent = 'Not removed: ' + e.message; rerenderConfirms(); return; }
	if (groupInfo != null && isOneKey(groupInfo)) closeGroupInfo();
	poll();
}

// The mod sends the list every 30 s; reading every 10 s shows a new one sooner.

// ---- Groups of placed objects ----

// A group is the shown objects in one GROUP_M (or, further out, BLOCK_M)
// square of the map. Its popup and dialog ask the mod for what is in each.
const GROUP_M = 50, BLOCK_M = 100, ZOOM_IN_M = 300;

let groupOpen = null, groupInfo = null, groupSel = null, groupItemSel = null, groupDetail = {}, groupRun = 0;

// groupKey names the square of size m (meters) an object is in: "50:12,40".
function groupKey(o, m) { m = m || GROUP_M; return m + ':' + Math.floor(o.x / m) + ',' + Math.floor(o.z / m); }

// isOneKey: "id:<n>" is the single object n.
function isOneKey(key) { return String(key).startsWith('id:'); }

function keyParts(key) { const [m, ij] = key.split(':'), [i, j] = ij.split(',').map(Number); return [+m, i, j]; }

// groupLevel is the square size placed objects group by at this zoom (0: none).
function groupLevel() {
	const bar = barMeters(map.getZoom());
	return bar >= 140 ? BLOCK_M : bar >= 70 ? GROUP_M : 0;
}

// nearbyOf is, for a single object's key, the other shown objects in its 50 m square.
function nearbyOf(key) {
	if (!isOneKey(key)) return [];
	const o = groupOf(key)[0];
	return o ? groupOf(groupKey(o, GROUP_M)).filter(x => x.id !== o.id) : [];
}

function groupOf(key) {
	if (isOneKey(key)) return placedList.filter(o => o.id === +key.slice(3));
	const [m] = keyParts(key);
	return placedList.filter(o => placedKindOn[placedKind(o)] && groupKey(o, m) === key)
		.sort((a, b) => placedName(a).localeCompare(placedName(b)) || a.id - b.id);
}

function worstHealth(objs) { return Math.min(...objs.map(o => o.health)); }

function centerOf(objs) { return [objs.reduce((n, o) => n + o.x, 0) / objs.length, objs.reduce((n, o) => n + o.z, 0) / objs.length]; }

function squareCenter(key) { const [m, i, j] = keyParts(key); return [(i + 0.5) * m, (j + 0.5) * m]; }

function groupGrid(key) {
	if (isOneKey(key)) { const o = groupOf(key)[0]; return o ? grid(o.x, o.z) : ''; }
	const [x, z] = squareCenter(key); return grid(x, z);
}

function objCount(d) { return (d.items || []).reduce((n, it) => n + 1 + countIn(it), 0); }

function itemsText(n) { return n ? n + (n === 1 ? ' item' : ' items') : 'empty'; }

function countText(id) { const d = groupDetail[id]; return !d ? 'Loading…' : d.failed ? '?' : itemsText(objCount(d)); }

// askGroup has the mod send what is in these objects and polls until all
// came (or 15 tries). stopGroup cancels it.
async function askGroup(ids) {
	ids = ids.slice(0, 200);
	const run = groupRun;
	ids.forEach(id => delete groupDetail[id]);
	renderGroupViews();
	for (let i = 0; i < 15 && run === groupRun; i++) {
		try {
			const d = await api('GET', '/api/mod/placed/details?ids=' + ids.join(',') + (i === 0 ? '&ask=1' : ''));
			if (run !== groupRun) return;
			for (const k in d.details || {}) groupDetail[k] = d.details[k];
		} catch (e) { break; }
		renderGroupViews();
		if (ids.every(id => groupDetail[id])) return;
		await new Promise(r => setTimeout(r, 1000));
	}
	if (run !== groupRun) return;
	ids.forEach(id => { if (!groupDetail[id]) groupDetail[id] = { failed: true }; });
	renderGroupViews();
}

function stopGroup() { groupRun++; groupDetail = {}; }

function renderGroupViews() { if (groupOpen != null) renderGroupPopup(); renderGroupInfo(); }

function openGroupPopup(key) {
	stopGroup();
	placedOpen = null; groupOpen = key;
	renderGroupPopup();
	plcPopup.openOn(map);
	askGroup(groupOf(key).map(o => o.id));
}

function renderGroupPopup() {
	const objs = groupOf(groupOpen);
	if (!objs.length) { map.closePopup(plcPopup); return; }
	if (objs.length === 1) { openPlacedPopup(objs[0].id); return; }
	const el = plcPopup.getElement(), list = el && el.querySelector('.glist'), top = list ? list.scrollTop : 0;
	const [x, z] = squareCenter(groupOpen), q = '\'' + groupOpen + '\'';
	plcPopup.setLatLng([z, x]).setContent('<div class="vpop gpop" data-noicon>' + backLink('grp', groupOpen) + '<h4>' + objs.length + ' placed objects</h4><div class="ty">' + groupGrid(groupOpen) + '</div>' +
		'<div class="glist">' + objs.map(o => '<button type="button" onclick="event.stopPropagation(); openPlacedPopup(' + o.id + ')" title="' + esc(o.type) + '">' +
			placedSVG(vehCondition(o.health)[1]) +
			'<span class="nm">' + esc(placedName(o)) + '</span><span class="ct">' + countText(o.id) + '</span></button>').join('') + '</div>' +
		'<div class="acts split"><button type="button" onclick="event.stopPropagation(); zoomToGroup(' + q + ')" title="Zoom in so each object shows">Zoom in</button>' +
		'<button type="button" onclick="event.stopPropagation(); openGroupInfo(' + q + ')" title="Each object and what is in it">Info</button></div></div>');
	const nl = plcPopup.getElement() && plcPopup.getElement().querySelector('.glist');
	if (nl) nl.scrollTop = top;
}

// zoomToGroup zooms to a group where each object shows; zoomToBlock to a
// block where its groups show.
function zoomToGroup(key) {
	map.closePopup(plcPopup);
	const [x, z] = squareCenter(key);
	map.setView([z, x], Math.min(map.getMaxZoom(), zoomForBar(50)));
}

function zoomToBlock(key) {
	const [x, z] = squareCenter(key);
	map.setView([z, x], Math.min(map.getMaxZoom(), zoomForBar(100)));
}

function openGroupInfo(key) {
	const ids = groupOf(key).concat(nearbyOf(key)).map(o => o.id), have = groupOpen === key;
	if (!have) stopGroup();
	groupInfo = key; // before closing the popup, so stopGroup keeps its counts
	map.closePopup(plcPopup);
	groupSel = ids[0] ?? null; groupItemSel = null; groupShut = ids.length > 1;
	document.getElementById('gErr').textContent = '';
	document.getElementById('gModal').style.display = 'flex';
	renderGroupInfo();
	const missing = ids.filter(id => !groupDetail[id] || groupDetail[id].failed);
	if (!have || missing.length) askGroup(have ? missing : ids);
}

function closeGroupInfo() { document.getElementById('gModal').style.display = 'none'; groupInfo = null; stopGroup(); }

function gItemRows(items, obj) {
	return containerRows(items, (it, label, extra) => itemRow(it, label, extra, it.id === groupItemSel && obj === groupSel, 'data-item="' + it.id + '" data-of="' + obj + '"'));
}

// groupShut: on a narrow screen, the picked object's row picked again closes its details.
let groupShut = false;

function renderGroupInfo() {
	if (groupInfo == null) return;
	const list = document.getElementById('gList');
	renderGroupInfoBody();
	placeDetails(list, document.getElementById('gDet'), groupShut || groupSel == null ? null : list.querySelector(':scope > .irow[data-obj="' + groupSel + '"]'));
}

NARROW_INV.addEventListener('change', renderGroupInfo);

function renderGroupInfoBody() {
	const objs = groupOf(groupInfo), list = document.getElementById('gList'), det = document.getElementById('gDet');
	document.getElementById('gWhere').textContent = groupGrid(groupInfo);
	if (!objs.length) {
		document.getElementById('gTitle').textContent = isOneKey(groupInfo) ? 'Placed object' : 'Placed objects';
		document.getElementById('gSum').textContent = '';
		setHTML(list, '<div class="empty">That isn\'t on the server any more.</div>'); setHTML(det, '');
		return;
	}
	document.getElementById('gTitle').textContent = objs.length === 1 ? placedName(objs[0]) : objs.length + ' placed objects';
	const pending = objs.some(o => !groupDetail[o.id]);
	const total = objs.reduce((n, o) => n + (groupDetail[o.id] && !groupDetail[o.id].failed ? objCount(groupDetail[o.id]) : 0), 0);
	document.getElementById('gSum').textContent = pending ? 'Loading…' : itemsText(total).replace('empty', 'nothing') + ' inside';
	const near = nearbyOf(groupInfo), all = objs.concat(near);
	if (!all.some(o => o.id === groupSel)) { groupSel = objs[0].id; groupItemSel = null; }
	const top = list.scrollTop;
	const row = o => objRow(o.id, placedKindLabel(o), placedName(o), countText(o.id), vehCondition(o.health), o.id === groupSel);
	setHTML(list, objs.map(row).join('') +
		(near.length ? '<div class="gnear">Nearby items · ' + near.length + '</div>' + near.map(row).join('') : ''));
	list.scrollTop = top;

	const o = all.find(x => x.id === groupSel), d = groupDetail[o.id], rows = its => gItemRows(its, o.id);
	const path = groupItemSel != null && d && !d.failed ? pathTo(d.items, groupItemSel) : null;
	let h = '';
	if (path) {
		h += itemDetail(path, { root: '<a data-obj="' + o.id + '">' + esc(placedName(o)) + '</a>', attrs: x => 'data-item="' + x.id + '" data-of="' + o.id + '"', rows });
	} else {
		groupItemSel = null;
		const [cn, cc] = vehCondition(o.health);
		h += '<h3>' + esc(placedName(o)) + '</h3><div class="ty">' + esc(o.type) + '</div>' +
			props([['Kind', esc(placedKindLabel(o))], ['Where', grid(o.x, o.z) + ' <span class="muted">' + Math.round(o.x) + ', ' + Math.round(o.z) + '</span>'],
				['Condition', '<span style="color:' + cc + '">' + cn + '</span>'], ['Placed by', placedBy(o)],
				['Placed', o.placedAt ? new Date(o.placedAt * 1000).toLocaleString() : '<span class="muted">unknown</span>'],
				['Inside', countText(o.id)]]);
		if (d && d.failed) h += '<div class="muted" style="margin-top:10px">recon-mod didn\'t send what is in it.</div>';
		else if (d) {
			h += damageBlock(d.zones);
			if (d.items.length) h += itemsBlock('cargo', 'Inventory', d.items, '', rows);
		}
	}
	h += '<div class="gacts"><button type="button" data-act="show" data-of="' + o.id + '">Show on map</button>' +
		'<button type="button" data-act="refresh" data-of="' + o.id + '">Refresh</button>' +
		confirmPair('plc:' + o.id, 'Remove', 'removePlaced(' + o.id + ')', 'Remove it, and everything in it') + '</div>';
	setHTML(det, h);
}

document.getElementById('gModal').addEventListener('click', e => {
	const p = picked(e, 'gList');
	if (p.act) {
		const id = +p.of, o = placedList.find(x => x.id === id);
		if (p.act === 'refresh') askGroup([id]);
		else if (o) { closeGroupInfo(); showOnMap(o.x, o.z); openPlacedPopup(id); }
	} else if (p.item != null) {
		groupSel = +p.of; groupItemSel = p.item; renderGroupInfo();
	} else if (p.obj != null) {
		const id = +p.obj;
		groupShut = p.inList && id === groupSel && groupItemSel == null && !groupShut && NARROW_INV.matches;
		groupSel = id; groupItemSel = null;
		renderGroupInfo();
	}
});

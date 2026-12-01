// ---- Vehicles on the map and their popup ----

let vehOn = layerPref('vehicles', '0') === '1', vehicles = [], vehLayer = null, vehMarkers = {}, vehOpen = null, vehPending = {}, vehDetail = null;

const vehPopup = L.popup({ autoPan: false, offset: [0, -6] });

function toggleVehicles() {
	vehOn = !vehOn;
	setLayerPref('vehicles', vehOn ? '1' : '0');
	if (!vehOn) map.closePopup(vehPopup);
	drawVehicles();
	loadVehicles();
}

// One request at a time each: a tick while one is still out is skipped.
let vehBusy = false, crewBusy = false;

async function loadVehicles() {
	if (!vehOn || vehBusy) return;
	vehBusy = true;
	try {
		const d = await api('GET', '/api/mod/vehicles');
		vehicles = d.vehicles || [];
	} catch (e) { return; } finally { vehBusy = false; }
	drawVehicles();
}

// loadCrewVehicles updates the occupied vehicles between full lists.
async function loadCrewVehicles() {
	if (!vehOn || crewBusy) return;
	crewBusy = true;
	try {
		const d = await api('GET', '/api/mod/vehicles?occupied=1');
		const at = new Map(vehicles.map((v, i) => [v.id, i]));
		for (const v of d.vehicles || []) { if (at.has(v.id)) vehicles[at.get(v.id)] = v; else vehicles.push(v); }
	} catch (e) { return; } finally { crewBusy = false; }
	drawVehicles();
}

// crewOf is who is in vehicle v, the driver first, then by seat.
function crewOf(v) {
	return players.filter(p => p.seat >= 0 && p.vehicleId === v.id)
		.sort((a, b) => (b.driver ? 1 : 0) - (a.driver ? 1 : 0) || a.seat - b.seat);
}

function drawArrowsShown() {
	for (const p of players) { const m = markers[p.guid], el = m && m.getElement(); if (el) el.style.display = arrowHidden(p) ? 'none' : ''; }
}

// crewWith is who shares p's vehicle (p too), the driver first, then by
// seat; it needs no vehicle list (Vehicles may be off).
function crewWith(p) {
	if (!(p.seat >= 0)) return [p];
	return players.filter(q => q.seat >= 0 && q.vehicleId === p.vehicleId)
		.sort((a, b) => (b.driver ? 1 : 0) - (a.driver ? 1 : 0) || a.seat - b.seat);
}

// arrowHidden: a shown vehicle's marker stands for p, or (Vehicles off) the
// car of whoever leads p's crew does.
function arrowHidden(p) { return inShownVehicle(p) || crewWith(p)[0] !== p; }

function inShownVehicle(p) { return vehOn && p.seat >= 0 && vehicles.some(v => v.id === p.vehicleId); }

// vehColor: the color of who leads its crew (the driver, else the first
// seat); blue with a crew not in the player list; green parked with the
// engine running; gray parked.
function vehColor(v) {
	const lead = crewOf(v)[0];
	if (lead) return colorOf(lead.guid);
	return v.crew || crewOf(v).length ? '#8ab4f8' : v.engine ? '#81c995' : '#e8eaed';
}

// vehShape is the car mark; ruined adds a small red X beside it, on the right
// (not turned with it).
function vehShape(color, heading, ruined) {
	return '<svg width="18" height="18" viewBox="-9 -9 18 18"><g transform="rotate(' + Math.round(heading || 0) + ')"' + (ruined ? ' opacity=".7"' : '') + '>' +
		'<rect x="-4.5" y="-7.5" width="9" height="15" rx="2.5" fill="' + color + '" stroke="#111" stroke-width="1.2"/>' +
		'<rect x="-3" y="-5" width="6" height="3.5" rx="1" fill="#111" opacity=".55"/></g>' +
		(ruined ? '<path d="M10-2.5L15 2.5M15-2.5L10 2.5" stroke="#111" stroke-width="3.2" stroke-linecap="round"/><path d="M10-2.5L15 2.5M15-2.5L10 2.5" stroke="#f44336" stroke-width="1.6" stroke-linecap="round"/>' : '') +
		'</svg>';
}

function vehRuined(v) { return v.health >= 0 && condLevel(v.health) === 4; }

function vehSVG(v) {
	const crew = crewOf(v);
	const ruined = vehRuined(v);
	return vehShape(vehColor(v), v.heading, ruined) +
		(crew.length ? '<span class="vname' + (ruined ? ' r' : '') + '">' + esc(crew[0].name) + (crew.length > 1 ? ' +' + (crew.length - 1) : '') + '</span>' : '');
}

function drawVehicles() {
	const btn = document.getElementById('vehBtn');
	btn.classList.toggle('on', vehOn);
	btn.textContent = 'Vehicles' + (vehOn ? ' ' + vehicles.length : '');
	if (!vehLayer) vehLayer = L.layerGroup();
	if (!vehOn) { vehLayer.remove(); drawArrowsShown(); return; }
	if (!map.hasLayer(vehLayer)) vehLayer.addTo(map);
	const seen = {};
	for (const v of vehicles) {
		seen[v.id] = true;
		const icon = L.divIcon({ className: 'vmark', html: vehSVG(v), iconSize: [0, 0] });
		let m = vehMarkers[v.id];
		if (!m) {
			m = vehMarkers[v.id] = L.marker([v.z, v.x], { pane: 'vehicles', icon, keyboard: false, title: catLabel(v) }).addTo(vehLayer);
			const vid = v.id;
			m._st = { k: 'veh', id: vid };
			m.on('click', () => stackOr(m, () => openVehicle(vid)));
			m.on('contextmenu', e => showVehicleCtx(vid, e));
		} else {
			m.setLatLng([v.z, v.x]);
			m.setIcon(icon);
		}
	}
	for (const id in vehMarkers) if (!seen[id]) { vehMarkers[id].remove(); delete vehMarkers[id]; }
	if (vehOpen != null) {
		if (seen[vehOpen]) renderVehicle(); else map.closePopup(vehPopup);
	}
	renderVehicleInfo();
	renderStack();
	if (track && track.kind === 'vehicle') followTrack();
}

function catLabel(v) { return v.name && v.name[0] !== '$' ? v.name : item(v.type); }

function openVehicle(id) {
	vehOpen = id;
	renderVehicle();
	vehPopup.openOn(map);
}

// ---- A vehicle's info: damage, parts, cargo ----

// The vehicle dialog: the vehicle on the left; its facts, damage, parts and
// cargo on the right (asked of the mod on open and Refresh), or the item
// picked in them (vehItemSel).
let vehInfo = null, vehAsk = 0, vehItemSel = null;

function openVehicleInfo(id) {
	map.closePopup(vehPopup);
	vehInfo = id; vehItemSel = null; vehShut = false;
	document.getElementById('vErr').textContent = '';
	document.getElementById('vModal').style.display = 'flex';
	askVehicle();
}

function closeVehicleInfo() { document.getElementById('vModal').style.display = 'none'; vehInfo = null; vehDetail = null; vehItemSel = null; vehAsk++; }

// askVehicle asks the mod once for the dialog's vehicle's damage, parts and
// cargo, then polls until they come (a sync or two).
async function askVehicle() {
	if (vehInfo == null) return;
	const id = vehInfo, ask = ++vehAsk;
	vehDetail = null;
	renderVehicleInfo();
	for (let i = 0; i < 15 && id === vehInfo && ask === vehAsk; i++) {
		try {
			const d = await api('GET', '/api/mod/vehicles/' + id + (i === 0 ? '?ask=1' : ''));
			if (id !== vehInfo || ask !== vehAsk) return;
			if (d.detail) { vehDetail = d.detail; break; }
		} catch (e) { break; }
		await new Promise(r => setTimeout(r, 1000));
	}
	if (id === vehInfo && ask === vehAsk) {
		if (!vehDetail) vehDetail = { failed: true };
		renderVehicleInfo();
	}
}

// zoneName makes a damage zone's name readable: FuelTank -> Fuel tank.
function zoneName(z) { const w = z.replace(/_/g, ' ').replace(/([a-z])([A-Z])/g, '$1 $2'); return w[0].toUpperCase() + w.slice(1).toLowerCase(); }

function partRow(name, level, extra) {
	const [cn, cc] = CONDITION[Math.max(0, Math.min(4, level))];
	return '<div class="part"><span class="dot" style="background:' + cc + '"></span><span class="nm">' + esc(name) + '</span>' +
		'<span class="lv" style="color:' + cc + '">' + cn + (extra ? ' · ' + extra : '') + '</span></div>';
}

// condLevel is the CONDITION index for a health of 0 to 1.
function condLevel(h) { return h > 0.7 ? 0 : h > 0.5 ? 1 : h > 0.3 ? 2 : h > 0 ? 3 : 4; }

function vehCondition(h) { return CONDITION[condLevel(h)]; }

// props is label/value rows as a .props grid.
function props(rows) { return '<div class="props">' + rows.map(([k, v]) => '<span class="k">' + k + '</span><span>' + v + '</span>').join('') + '</div>'; }

// vehFacts is what the vehicle list says about v, as label/value rows.
function vehFacts(v) {
	const [cn, cc] = vehCondition(v.health);
	return [['Where', grid(v.x, v.z) + ' <span class="muted">' + Math.round(v.x) + ', ' + Math.round(v.z) + '</span>'],
		['Condition', '<span style="color:' + cc + '">' + cn + '</span>'],
		['Fuel', v.fuel >= 0 ? Math.round(v.fuel * 100) + '%' : '—'],
		['Inside', crewOf(v).length ? crewOf(v).map(p => '<a href="#" onclick="event.preventDefault(); event.stopPropagation(); openCrew(\'' + p.guid + '\')" title="Their stats">' + esc(p.name) + '</a>' + (p.driver ? ' <span class="muted">driving</span>' : '')).join(', ')
			: v.crew ? v.crew + (v.crew === 1 ? ' person' : ' people') : 'Nobody'],
		['Engine', v.engine ? 'Running' : 'Off']];
}

// openCrew opens the dialog of someone in a vehicle on their Stats tab,
// from the vehicle's popup or dialog.
function openCrew(guid) {
	map.closePopup(vehPopup);
	if (vehInfo != null) closeVehicleInfo();
	openPlayer(guid);
	showPTab('stats');
}

function vehDeleteState(v) {
	const cmd = vehPending[v.id] && commands.find(c => c.id === vehPending[v.id]);
	if (cmd && (cmd.status === 'queued' || cmd.status === 'sent')) return '<span class="st" style="color:#fdd663">Deleting…</span>';
	if (cmd && cmd.status !== 'done') return '<span class="st" style="color:#f28b82">Not deleted: ' + esc(cmd.error || cmd.status) + '</span>';
	return '';
}

// deleteButton: allowed with people in it, as the mod puts them out first.
function deleteButton(v) {
	return confirmPair('veh:' + v.id, 'Delete', 'deleteVehicle(' + v.id + ')',
		v.crew ? v.crew + (v.crew === 1 ? ' person is' : ' people are') + ' in it: they get out first' : 'Delete it and everything in it');
}

// vehPopRows is the vehicle popup's facts: condition, engine and fuel, then
// a line and who is in it (each name opens their popup in its place).
function vehPopRows(v) {
	const row = (k, x) => '<div class="row"><span>' + k + '</span><span>' + x + '</span></div>', [cn, cc] = vehCondition(v.health), crew = crewOf(v);
	return row('Condition', '<span style="color:' + cc + '">' + cn + '</span>') + row('Engine', v.engine ? 'Running' : 'Off') + row('Fuel', v.fuel >= 0 ? Math.round(v.fuel * 100) + '%' : '—') +
		(crew.length ? '<hr>' + crew.map(p => row(p.driver ? 'Driver' : 'Passenger',
			'<a href="#" onclick="event.preventDefault(); event.stopPropagation(); crewPopup(\'' + p.guid + '\')" title="Their popup">' + esc(p.name) + '</a>')).join('')
			: v.crew ? '<hr>' + row('Inside', v.crew + (v.crew === 1 ? ' person' : ' people')) : '');
}

// crewPopup opens the popup of someone in the open vehicle, keeping the
// stack's Back if the vehicle came from one.
function crewPopup(guid) {
	const back = stackBack && stackHas('veh', vehOpen);
	openPlayerPopup(guid);
	if (back) { stackBack = true; plPopup._html = null; renderPlayerPopup(); }
}

function renderVehicle() {
	const v = vehicles.find(x => x.id === vehOpen);
	if (v) vehPopup.setLatLng([v.z, v.x]);
	const h = v && ('<div class="vpop" data-noicon>' + backLink('veh', v.id) + '<h4>' + esc(catLabel(v)) + '</h4><div class="ty">' + esc(v.type) + '</div>' +
		vehPopRows(v) +
		'<div class="acts pairs"><button type="button" onclick="event.stopPropagation(); openVehicleInfo(' + v.id + ')" title="Its parts, damage, cargo and Delete">Info…</button>' +
		// Follow (its driver) only with a driver, Stop while following; Info
		// alone spans the row, so the popup keeps its width.
		(followingVeh(v)
			? '<button type="button" class="on" onclick="event.stopPropagation(); vehicleFollow(' + v.id + ')" title="Stop keeping the map on them">Stop</button>'
			: vehDriver(v) ? '<button type="button" onclick="event.stopPropagation(); vehicleFollow(' + v.id + ')" title="Keep the map on ' + esc(vehDriver(v).name) + ', its driver, as they move">Follow</button>' : '') + '</div></div>');
	if (h && h !== vehPopup._html) { vehPopup._html = h; vehPopup.setContent(h); } // unchanged: not rebuilt
	renderVehicleInfo();
	drawArrowsShown();
}

// The details' folding sections (Damage, Parts, Inventory), each remembered.
const SEC_DEFAULT = { damage: '0', parts: '0', cargo: '1' };

const secOpen = Object.fromEntries(Object.keys(SEC_DEFAULT).map(k => [k, layerPref('sec.' + k, SEC_DEFAULT[k]) === '1']));

function toggleSec(k) { secOpen[k] = !secOpen[k]; setLayerPref('sec.' + k, secOpen[k] ? '1' : '0'); renderVehicleInfo(); renderGroupInfo(); }

function secHead(k, label) {
	const open = secOpen[k];
	return '<button type="button" class="irow sechead' + (open ? ' open' : '') + '" onclick="toggleSec(\'' + k + '\')" aria-expanded="' + open + '" title="' + (open ? 'Hide' : 'Show') + '">' +
		'<span class="sl">' + (open ? '▾' : '▸') + ' ' + label + '</span><span class="nm"></span><span class="ex"></span></button>';
}

function damageBlock(zones) {
	if (!zones || !zones.length) return '';
	const sorted = zones.slice().sort((a, b) => a.health - b.health);
	return secHead('damage', 'Damage') +
		(secOpen.damage ? '<div class="seclist dmglist">' + sorted.map(z => partRow(zoneName(z.name), condLevel(z.health), Math.round(z.health * 100) + '%')).join('') + '</div>' : '');
}

// itemsBlock is a folding section of item rows drawn by rows.
function itemsBlock(k, label, items, none, rows) {
	return secHead(k, label + ' · ' + items.length) +
		(secOpen[k] ? (items.length ? '<div class="sub-items seclist">' + rows(items) + '</div>' : '<div class="muted seclist">' + none + '</div>') : '');
}

// ---- A vehicle's dialog ----

// vehShut: on a narrow screen, the vehicle's row picked again closes its details.
let vehShut = false;

function renderVehicleInfo() {
	if (vehInfo == null) return;
	const list = document.getElementById('vList');
	renderVehicleInfoBody();
	placeDetails(list, document.getElementById('vDet'), vehShut ? null : list.querySelector(':scope > .irow[data-obj]'));
}

NARROW_INV.addEventListener('change', renderVehicleInfo);

// renderVehicleInfoBody draws the dialog, keeping the details' scroll (it is
// redrawn with every vehicle update).
function renderVehicleInfoBody() {
	const v = vehicles.find(x => x.id === vehInfo), list = document.getElementById('vList'), det = document.getElementById('vDet');
	if (!v) {
		document.getElementById('vTitle').textContent = 'Vehicle';
		document.getElementById('vWhere').textContent = ''; document.getElementById('vSum').textContent = '';
		setHTML(list, '<div class="empty">That vehicle isn\'t on the server any more.</div>'); setHTML(det, '');
		return;
	}
	const d = vehDetail, has = d && !d.failed, count = !d ? 'Loading…' : d.failed ? '?' : itemsText(objCount(d));
	document.getElementById('vTitle').textContent = catLabel(v);
	document.getElementById('vWhere').textContent = grid(v.x, v.z);
	document.getElementById('vSum').textContent = !d ? 'Loading…' : d.failed ? '' : itemsText(objCount(d)).replace('empty', 'nothing') + ' inside';
	setHTML(list, objRow('v', v.fuel < 0 ? 'Boat' : 'Vehicle', catLabel(v), count, vehCondition(v.health), vehItemSel == null));
	const top = det.scrollTop, path = vehItemSel != null && has ? pathTo(d.items, vehItemSel) : null;
	// Three parts, each redrawn only when it changes: its facts change as it
	// is driven, and redrawing the parts and cargo with them made them flicker.
	let head = '', body = '';
	if (path) {
		head = itemDetail(path, { root: '<a data-obj="v">' + esc(catLabel(v)) + '</a>', rows: vItemRows });
	} else {
		vehItemSel = null;
		head = '<h3>' + esc(catLabel(v)) + '</h3><div class="ty">' + esc(v.type) + '</div>' + props(vehFacts(v).concat([['Contents', count]]));
		if (!d) body = '<div class="muted" style="margin-top:10px">Loading…</div>';
		else if (d.failed) body = '<div class="muted" style="margin-top:10px">recon-mod didn\'t send its parts, damage and cargo.</div>';
		else {
			const parts = d.items.filter(it => it.slot), cargo = d.items.filter(it => !it.slot);
			body = damageBlock(d.zones) +
				itemsBlock('parts', 'Parts', parts, 'None fitted', vItemRows) + itemsBlock('cargo', 'Inventory', cargo, 'Empty', vItemRows);
		}
	}
	setParts(det, [head, body, '<div class="gacts">' + vehDeleteState(v) + '<button type="button" data-act="show">Show on map</button>' +
		'<button type="button" data-act="refresh" title="Read its parts, damage and cargo again">Refresh</button>' + deleteButton(v) + '</div>']);
	det.scrollTop = top;
}

document.getElementById('vModal').addEventListener('click', e => {
	const p = picked(e, 'vList'), v = vehicles.find(x => x.id === vehInfo);
	if (p.act === 'refresh') askVehicle();
	else if (p.act === 'show') { if (v) { closeVehicleInfo(); showOnMap(v.x, v.z); openVehicle(v.id); } }
	else if (p.item != null) { vehItemSel = p.item; renderVehicleInfo(); }
	else if (p.obj != null) { vehShut = p.inList && vehItemSel == null && !vehShut && NARROW_INV.matches; vehItemSel = null; renderVehicleInfo(); }
});

async function deleteVehicle(id) {
	const v = vehicles.find(x => x.id === id), err = document.getElementById('vErr');
	if (!v) return;
	err.textContent = '';
	try {
		const d = await api('POST', '/api/mod/world/deleteVehicle', { text: String(id) });
		if (d.command) vehPending[id] = d.command.id;
		await poll();
	} catch (e) { err.textContent = 'Not deleted: ' + e.message; if (vehInfo == null) openVehicleInfo(id); return; }
	renderVehicle();
}

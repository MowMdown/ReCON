// ---- Player markers: arrows, roles, drawing ----

function arrowSVG(color) {
	return '<svg width="18" height="18" viewBox="-9 -9 18 18"><circle r="8.5" fill="none" stroke="#8ab4f8" stroke-width="1.5" style="display:none"/>' +
		'<path class="arr" d="M0,-8 L5.6,6.4 L0,2.8 L-5.6,6.4 Z" fill="' + color + '" stroke="#111" stroke-width="1.2"/>' +
		'<g class="car" style="display:none"><rect x="-4.5" y="-7.5" width="9" height="15" rx="2.5" fill="' + color + '" stroke="#111" stroke-width="1.2"/>' +
		'<rect x="-3" y="-5" width="6" height="3.5" rx="1" fill="#111" opacity=".55"/></g>' +
		'<g class="dx" stroke="#111" stroke-width="1.6"><circle cy="-1.8" r="6" fill="#e8eaed"/><rect x="-3.6" y="2" width="7.2" height="4.6" rx="1.4" fill="#e8eaed"/>' +
		'<circle cx="-2.3" cy="-1.6" r="1.7" fill="#111" stroke="none"/><circle cx="2.3" cy="-1.6" r="1.7" fill="#111" stroke="none"/>' +
		'<path d="M0 0.6 L-0.9 2 L0.9 2 Z" fill="#111" stroke="none"/><path d="M-1.2 3.4 V6.2 M1.2 3.4 V6.2" stroke-width="1.4"/></g></svg>';
}

// ROLE_SVG is a crown: gold for a Mod (1) (the Players page's badge), red for an Admin (2) (the died X's red).
const ROLE_NAME = { 1: 'Mod', 2: 'Admin' };

function crownSVG(c) { return '<svg viewBox="0 0 12 12"><path d="M1.2 10 L.8 3.4 L3.8 6 L6 1.8 L8.2 6 L11.2 3.4 L10.8 10 Z" fill="' + c + '" stroke="#111" stroke-width="1"/></svg>'; }

const ROLE_SVG = {
	1: crownSVG('#fdd663'),
	2: crownSVG('#ea4335'),
};

function drawMarkers() {
	const seen = {};
	players.forEach(p => {
		seen[p.guid] = true;
		let m = markers[p.guid];
		if (!m) {
			const guid = p.guid;
			m = L.marker([p.z, p.x], { pane: 'players', icon: L.divIcon({ className: 'pmark', html: arrowSVG(colorOf(guid)) + '<span></span><i class="role"></i>', iconSize: [0, 0] }), keyboard: false });
			m._st = { k: 'ply', id: guid };
			m.on('click', () => stackOr(m, () => openPlayerPopup(guid)));
			m.on('contextmenu', e => showPlayerCtx(guid, e));
			m.addTo(map);
			markers[guid] = m;
		}
		m.setLatLng([p.z, p.x]);
		const el = m.getElement();
		if (el) {
			el.querySelector('.arr').setAttribute('transform', 'rotate(' + (p.heading || 0) + ')');
			el.querySelector('.car').setAttribute('transform', 'rotate(' + (p.heading || 0) + ')');
			const crew = crewWith(p);
			el.querySelector('span').textContent = p.name + (crew.length > 1 ? ' +' + (crew.length - 1) : '');
			const r = el.querySelector('.role'), role = p.role === 1 || p.role === 2 ? p.role : 0;
			if (r && r.dataset.role !== String(role)) { r.dataset.role = role; r.innerHTML = ROLE_SVG[role] || ''; r.title = ROLE_NAME[role] || ''; }
			el.classList.toggle('sel', p.guid === selGuid);
			el.classList.toggle('dead', !p.alive);
			el.classList.toggle('inveh', p.seat >= 0); // a car, not the arrow: in a vehicle even with Vehicles off
			// In a shown vehicle the vehicle's marker stands for them; else
			// the crew's driver (or first seat) stands for all of them.
			el.style.display = arrowHidden(p) ? 'none' : '';
		}
	});
	for (const g in markers) if (!seen[g]) { markers[g].remove(); delete markers[g]; }
	if (track && track.kind === 'player') followTrack();
	renderPlayerPopup();
	renderStack();
}

// ---- Fit and Fill: the whole map in view ----

// mapBounds is the whole map as drawn: its picture's edges, else the map's square.
function mapBounds() {
	if (pic) { const P = placement(); return L.latLngBounds([P.N - P.L, P.W], [P.N, P.W + P.L]); }
	const s = size || 15360;
	return L.latLngBounds([0, 0], [s, s]);
}

// fillLock: Fill was clicked last, so Fill's zoom is the furthest out the map
// goes (the map's left and right edges at the view's); Fit unlocks it.
let fillLock = false;

function atFit() { return map.getZoom() <= map.getMinZoom() + 1e-6; }

// fitZoom makes Fit's zoom (or Fill's, when locked) the furthest out the map goes. Not setMinZoom: it
// zooms in animated, and Leaflet drops a fit made while that runs.
function fitZoom() {
	map.options.minZoom = -20; // getBoundsZoom never answers below minZoom
	const fit = map.getBoundsZoom(mapBounds());
	map.options.minZoom = fillLock ? Math.max(fit, fillZoom()) : fit; // max: a hidden map has no width
	map.fire('zoomlevelschange');
	if (map.getZoom() < map.options.minZoom) map.setZoom(map.options.minZoom, { animate: false });
}

// fitMap shows the whole map, centered (Leaflet drops a fit made mid zoom
// animation, so it waits for one to end). Unanimated, it also resets the
// map's edges (see setEdges).
function fitMap(animate) {
	const v = map.getSize();
	if (!(v.x > 0 && v.y > 0)) return;
	if (map._animatingZoom) { map.once('zoomend', () => fitMap(animate)); return; }
	fillLock = false;
	const b = mapBounds();
	fitZoom();
	if (animate) { map.fitBounds(b); return; }
	setEdges(false);
	map.fitBounds(b, { animate: false });
	setEdges(true);
}

// setEdges makes the map picture's edges the limit: an edge drags a little way
// inside the view, with some give, and springs back when let go (maxBoundsViscosity);
// a map smaller than the view stays centered.
// Off while the view is set: Leaflet's pan back inside them is animated and
// would undo it.
function setEdges(on) { map.setMaxBounds(on ? mapBounds() : L.latLngBounds([])); }

// mapChanged keeps the view right after the map's edges change: fitted again
// when asked or already at Fit, otherwise only its limits are updated.
function mapChanged(refit) {
	if (refit || atFit()) { refloor(); return; }
	fitZoom();
	setEdges(true);
}

// fillZoom is the zoom at which the map's width just fills the view.
function fillZoom() { const b = mapBounds(); return Math.log2(map.getSize().x / (b.getEast() - b.getWest())); }

// refloor goes back to the furthest out: Fill when locked, else Fit.
function refloor() { if (fillLock) fillWidth(); else fitMap(); }

// fillWidth zooms so the map's width fills the view, keeping the center's
// north-south position (within the map).
function fillWidth() {
	if (!(map.getSize().x > 0)) return;
	fillLock = true;
	fitZoom();
	const b = mapBounds(), view = map.getSize(), s = b.getNorth() - b.getSouth();
	const z = fillZoom(), h = view.y / Math.pow(2, z); // meters the view is high
	const lat = h >= s ? (b.getNorth() + b.getSouth()) / 2 : Math.min(b.getNorth() - h / 2, Math.max(b.getSouth() + h / 2, map.getCenter().lat));
	map.setView([lat, (b.getWest() + b.getEast()) / 2], z, { animate: false });
}

// ---- Touch drag, zoom to an area, two-finger hint ----

// On a touch screen one finger scrolls the page and two move the map,
// except in full screen, where one finger moves it too.
const TOUCH = matchMedia('(pointer: coarse)').matches;

function setTouchDrag() {
	if (!map) return;
	if (boxMode && !clickMode()) map.dragging.disable(); // a drag draws a box instead (a zone or spawn point is placed by clicks)
	else if (!TOUCH || document.querySelector('.mapwrap').classList.contains('full')) map.dragging.enable();
	else map.dragging.disable();
}

// The button above + switches the map between moving it (drag) and zooming to
// an area (drag a box around it; letting go zooms to fit the box). It stays on
// until clicked again or Esc. Marks can't be clicked meanwhile.
let boxMode = false, boxEndedAt = 0;
// boxFor is what the box is for: 'zoom', or 'clean' (pick an area to clean up).
let boxFor = 'zoom';
// clickMode: the box mode places a zone, a spawn point or a flag point by clicks, not drags.
function clickMode() { return boxFor === 'zone' || boxFor === 'spawn' || boxFor === 'flag' || boxFor === 'gas'; }
const CLEAN_MAX = 1000; // meters: the largest side of a cleanup box (only this page limits it)

const BoxControl = L.Control.extend({
	options: { position: 'bottomright' },
	onAdd() {
		const bar = L.DomUtil.create('div', 'leaflet-bar zoombox'), a = L.DomUtil.create('a', '', bar);
		a.href = '#'; a.id = 'boxBtn'; a.setAttribute('role', 'button');
		a.innerHTML = '<svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true">' +
			'<rect x="2" y="2" width="12" height="12" rx="1" stroke-dasharray="2.5 2"/><path d="M8 5.5v5M5.5 8h5"/></svg>';
		const c = L.DomUtil.create('a', '', bar);
		c.href = '#'; c.id = 'cleanBtn'; c.setAttribute('role', 'button'); c.title = 'Search an area for loose items, bodies, zombies and animals to clean up';
		c.innerHTML = '<svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true">' +
			'<circle cx="6.5" cy="6.5" r="4"/><path d="M9.5 9.5l4.5 4.5" stroke-linecap="round"/></svg>';
		// The pencil unlocks every zone (and spawn point) to move and resize
		// on the map; again locks them (app.js).
		const z = L.DomUtil.create('a', '', bar);
		z.href = '#'; z.id = 'zEditBtn'; z.setAttribute('role', 'button'); z.hidden = true;
		z.innerHTML = '<svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round" aria-hidden="true">' +
			'<path d="M10.5 2.5l3 3L5.5 13.5H2.5v-3z"/><path d="M9 4l3 3"/></svg>';
		L.DomEvent.on(z, 'click', e => { L.DomEvent.preventDefault(e); toggleZoneEditAll(); });
		// The trash can, shown while editing: drop a zone or spawn point on it to remove it.
		const t = L.DomUtil.create('a', '', bar);
		t.href = '#'; t.id = 'spTrash'; t.setAttribute('role', 'button'); t.hidden = true; t.title = 'Drag here to delete';
		t.innerHTML = '<svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">' +
			'<path d="M2.5 4.5h11M6 4.5V3h4v1.5M4 4.5l.7 9h6.6l.7-9M6.7 7v4.5M9.3 7v4.5"/></svg>';
		L.DomEvent.on(t, 'click', e => L.DomEvent.preventDefault(e));
		L.DomEvent.disableClickPropagation(bar);
		L.DomEvent.on(a, 'click', e => { L.DomEvent.preventDefault(e); setBoxMode(!(boxMode && boxFor === 'zoom'), 'zoom'); });
		L.DomEvent.on(c, 'click', e => { L.DomEvent.preventDefault(e); setBoxMode(!(boxMode && boxFor === 'clean'), 'clean'); });
		return bar;
	},
	onRemove() { },
});

function setBoxMode(on, purpose) {
	if (on) stopZoneEdit(); // one thing at a time at the top of the map
	boxMode = on;
	if (purpose) boxFor = purpose;
	if (!on || boxFor !== 'clean') map.closePopup(areaPopup); // leaving Search Mode drops a box not searched
	const b = document.getElementById('boxBtn'), c = document.getElementById('cleanBtn');
	if (b) {
		const z = on && boxFor === 'zoom';
		b.classList.toggle('on', z);
		b.setAttribute('aria-pressed', z ? 'true' : 'false');
		b.title = z ? 'Drag a box to zoom to it; click to move the map again (Esc)' : 'Zoom to an area: drag a box around it';
	}
	if (c) {
		const k = on && boxFor === 'clean';
		c.classList.toggle('on', k);
		c.setAttribute('aria-pressed', k ? 'true' : 'false');
		c.title = k ? 'Drag a box around the area to search (Esc to stop)' : 'Search an area for loose items, bodies, zombies and animals to clean up';
	}
	map.getContainer().classList.toggle('boxing', on && !clickMode());
	map.getContainer().classList.toggle('zoning', on && clickMode());
	if (!on || (boxFor !== 'zone' && boxFor !== 'gas')) zoneDrawStop();
	// The status at the top of the map, like Following; a click stops it.
	const m = document.getElementById('modeBtn');
	m.hidden = !on;
	if (on) {
		m.textContent = ({ clean: 'Search Mode', zone: 'Zone: click its center', spawn: 'Spawn point: click where', flag: 'Flag point: click where', gas: 'Gas zone: click its center' }[boxFor] || 'Zoom Mode') + ' ✕';
		m.title = 'Stop (Esc)';
	}
	setTouchDrag();
	edgeBar();
}

// Drawing a PvP zone: the map still pans; a click sets the center, the
// circle then follows the pointer (pve.go allows 10 m to 20 km), and a
// second click sets the edge. A touch screen has no pointer to follow: the
// first tap makes a ZONE_TOUCH_R circle with a grip on its edge to drag in or
// out and its center mark to drag it about (as in edit mode); taps on the
// map then do nothing, and the status button adds it. Esc stops it.
const ZONE_TOUCH_R = 500;
// snap5 rounds a radius to the nearest 5 m: zones and gas zones size in 5s.
function snap5(r) { return Math.round(r / 5) * 5; }
let zoneDraw = null;
function zoneDrawStop() {
	if (!zoneDraw) return;
	for (const l of [zoneDraw.circle, zoneDraw.grip, zoneDraw.mid]) if (l) l.remove();
	zoneDraw = null;
}
function zoneDrawRadius(ll) {
	const c = zoneDraw.center, max = boxFor === 'gas' ? 2000 : 20000; // a gas zone: 10 to 2000 m
	return snap5(Math.max(10, Math.min(max, Math.hypot(ll.lng - c.lng, ll.lat - c.lat))));
}
function initZoneDraw() {
	// A pinch can end in a tap on the map: swallowed, as after a box (boxEndedAt),
	// so it doesn't set a zone's center or edge.
	let multi = false;
	const el = map.getContainer();
	el.addEventListener('touchstart', e => { if (e.touches.length > 1) multi = true; }, { passive: true });
	el.addEventListener('touchend', e => { if (multi) { boxEndedAt = Date.now(); if (!e.touches.length) multi = false; } }, { passive: true });
	map.on('click', e => {
		if (boxMode && (boxFor === 'spawn' || boxFor === 'flag')) { placeSpawn(e.latlng); return; }
		// A zone or a gas zone: click its center, then its edge.
		if (!boxMode || (boxFor !== 'zone' && boxFor !== 'gas')) return;
		const gas = boxFor === 'gas';
		if (!zoneDraw) {
			const r = TOUCH ? ZONE_TOUCH_R : 10, color = gas ? GAS_PLACED : '#f28b82';
			zoneDraw = { center: e.latlng, circle: L.circle(e.latlng, { radius: r, color, weight: 1.5, dashArray: '5 4', fillOpacity: 0.08, interactive: false })
				.bindTooltip(r + ' m', { permanent: true, direction: 'center', className: 'zonetip' }).addTo(map) };
			if (TOUCH) zoneHandles(color, gas);
			const m = document.getElementById('modeBtn');
			m.textContent = TOUCH ? '✓ Add ' + (gas ? 'gas zone' : 'zone') : (gas ? 'Gas zone' : 'Zone') + ': click its edge ✕';
			if (TOUCH) m.title = 'Add it as it is (Esc cancels)';
			return;
		}
		if (zoneDraw.grip) return; // touch: sized with its handles, added by the status button
		zoneDrawAdd(zoneDrawRadius(e.latlng));
	});
	map.on('mousemove', e => {
		if (!zoneDraw || zoneDraw.grip) return;
		const r = zoneDrawRadius(e.latlng);
		zoneDraw.circle.setRadius(r).setTooltipContent(r + ' m');
	});
}

// zoneDrawAdd adds the zone being drawn, with radius r.
function zoneDrawAdd(r) {
	const c = zoneDraw.center, gas = boxFor === 'gas';
	zoneDrawStop();
	if (gas) placeGas(c, r); else addPvPZone(c, r);
}

// zoneHandles adds the two handles of a zone being drawn on a touch screen:
// the grip on its edge sizes it (let go, it sits back on the edge), and its
// center mark (the skull, or a gas zone's biohazard) moves it, grip and all.
function zoneHandles(color, gas) {
	const z = zoneDraw, r0 = z.circle.getRadius();
	const done = () => { boxEndedAt = Date.now(); }; // the tap that ends a drag doesn't add the zone
	z.grip = L.marker([z.center.lat, z.center.lng + r0], { draggable: true, keyboard: false, zIndexOffset: 2000,
		icon: L.divIcon({ className: 'zdgrip', html: '<span style="border-color:' + color + '"></span>', iconSize: [32, 32] }) }).addTo(map);
	z.grip.on('drag', () => { const r = zoneDrawRadius(z.grip.getLatLng()); z.circle.setRadius(r).setTooltipContent(r + ' m'); });
	z.grip.on('dragend', () => {
		const c = z.center, ll = z.grip.getLatLng(), r = z.circle.getRadius(), d = Math.hypot(ll.lng - c.lng, ll.lat - c.lat) || 1;
		z.grip.setLatLng([c.lat + (ll.lat - c.lat) * r / d, c.lng + (ll.lng - c.lng) * r / d]);
		done();
	});
	z.mid = L.marker(z.center, { draggable: true, keyboard: false, zIndexOffset: 1900,
		icon: L.divIcon({ className: 'emark zgrab zdgrip', html: gas ? bioSVG(GAS_PLACED) : SKULL_SVG, iconSize: [0, 0] }) }).addTo(map);
	z.mid.on('drag', () => {
		const to = z.mid.getLatLng(), g = z.grip.getLatLng();
		z.grip.setLatLng([g.lat + to.lat - z.center.lat, g.lng + to.lng - z.center.lng]);
		z.center = to;
		z.circle.setLatLng(to);
	});
	z.mid.on('dragend', done);
}

// initBoxZoom draws the box while boxMode is on and zooms to it on release.
function initBoxZoom() {
	const el = map.getContainer();
	let start = null, rect = null;
	const at = e => { const r = el.getBoundingClientRect(); return L.point(e.clientX - r.left, e.clientY - r.top); };
	const stop = () => { if (rect) { rect.remove(); rect = null; } start = null; };
	el.addEventListener('pointerdown', e => {
		if (!boxMode || clickMode() || e.button !== 0) return;
		if (start) { stop(); return; } // a second finger: a pinch, not a box
		if (e.target.closest('.leaflet-control, .leaflet-popup')) return;
		start = { from: at(e), to: null, id: e.pointerId };
	});
	el.addEventListener('pointermove', e => {
		if (!start || e.pointerId !== start.id) return;
		const p = at(e);
		if (!rect && p.distanceTo(start.from) < 6) return; // not a drag yet: maybe a click on a marker
		if (!rect) { rect = L.DomUtil.create('div', 'zoomrect', el); el.setPointerCapture(e.pointerId); }
		let to = p, from = start.from;
		start.toLL = null;
		if (boxFor === 'clean') {
			// A cleanup box is CLEAN_MAX meters across at most, and says its size.
			const a = map.containerPointToLatLng(start.from), b = map.containerPointToLatLng(p);
			const lng = Math.max(a.lng - CLEAN_MAX, Math.min(a.lng + CLEAN_MAX, b.lng)), lat = Math.max(a.lat - CLEAN_MAX, Math.min(a.lat + CLEAN_MAX, b.lat));
			from = map.latLngToContainerPoint(a);
			to = map.latLngToContainerPoint([lat, lng]);
			start.fromLL = a; start.toLL = L.latLng(lat, lng); // exact: pixels would round the size
			rect.innerHTML = '<span class="zsize">' + Math.round(Math.abs(lng - a.lng)) + ' × ' + Math.round(Math.abs(lat - a.lat)) + ' m</span>';
		}
		start.to = to;
		const min = L.point(Math.min(to.x, from.x), Math.min(to.y, from.y));
		Object.assign(rect.style, { left: min.x + 'px', top: min.y + 'px', width: Math.abs(to.x - from.x) + 'px', height: Math.abs(to.y - from.y) + 'px' });
	});
	const end = e => {
		if (!start || e.pointerId !== start.id) return;
		const s = start, drew = !!rect;
		stop();
		if (!drew) return;
		boxEndedAt = Date.now(); // the click that follows the drag isn't a click on the map
		if (e.type !== 'pointerup') return;
		if (boxFor === 'clean') { if (s.toLL && s.toLL.lat !== s.fromLL.lat && s.toLL.lng !== s.fromLL.lng) askCleanArea(s.fromLL, s.toLL); } // a flat box finds nothing
		else map.fitBounds(L.latLngBounds(map.containerPointToLatLng(s.from), map.containerPointToLatLng(s.to)));
	};
	el.addEventListener('pointerup', end);
	el.addEventListener('pointercancel', end);
	el.addEventListener('click', e => { if (Date.now() - boxEndedAt < 400) { e.stopPropagation(); e.preventDefault(); } }, true);
}

// watchTouches shows the two-finger hint on a one-finger drag: never for a
// gesture that ever had two fingers, nor for a finger that has barely moved.
function watchTouches(el, hintId, applies) {
	let g = null;
	el.addEventListener('touchstart', e => {
		if (!g) g = { x: e.touches[0].clientX, y: e.touches[0].clientY, t: Date.now(), multi: false };
		if (e.touches.length > 1) { g.multi = true; hideHint(hintId); }
	}, { passive: true });
	el.addEventListener('touchmove', e => {
		if (!TOUCH || !applies() || !g || g.multi || e.touches.length !== 1) return;
		const t = e.touches[0];
		if (Date.now() - g.t < 150 || Math.hypot(t.clientX - g.x, t.clientY - g.y) < 12) return;
		twoFingerHint(hintId);
	}, { passive: true });
	const end = e => { if (!e.touches.length) g = null; };
	el.addEventListener('touchend', end, { passive: true });
	el.addEventListener('touchcancel', end, { passive: true });
}

const hintTimers = {};

function twoFingerHint(id) {
	const h = document.getElementById(id);
	h.classList.add('on');
	clearTimeout(hintTimers[id]);
	hintTimers[id] = setTimeout(() => h.classList.remove('on'), 1200);
}

function hideHint(id) { clearTimeout(hintTimers[id]); document.getElementById(id).classList.remove('on'); }

// ---- Side panel and full screen ----

// toggleSide hides the player list (wide screen), the map widening to the
// left over its place, or shows it again; remembered in this browser. What
// is on the map stays where it is on screen (at Fit it fits again).
function toggleSide(hide) {
	const live = document.querySelector('.live'), wrap = document.querySelector('.mapwrap');
	hide = hide === undefined ? !live.classList.contains('wide') : hide;
	const b = document.getElementById('sideBtn');
	b.innerHTML = hide ? '&gt;&gt;' : '&lt;&lt;';
	b.title = hide ? 'Show the player list' : 'Hide the player list and widen the map';
	b.setAttribute('aria-label', b.title);
	setLayerPref('side', hide ? '0' : '1');
	if (live.classList.contains('wide') === hide) return;
	const left = wrap.getBoundingClientRect().left, wasFit = atFit();
	live.classList.toggle('wide', hide);
	const dx = wrap.getBoundingClientRect().left - left;
	if (!map) return;
	setEdges(false);
	map.invalidateSize({ pan: false });
	if (wasFit) refloor();
	else if (dx) map.panBy([dx, 0], { animate: false });
	setEdges(true);
	drawScale();
}

// fitLive measures the space above the map and player list (nav, title
// row) and the status bar below, so they fill the window down to the bar.
function fitLive() {
	const live = document.querySelector('.live'), bar = document.querySelector('.statusbar');
	const room = Math.round(live.getBoundingClientRect().top + scrollY + (bar ? bar.offsetHeight : 0) + 16) + 'px';
	if (live.style.getPropertyValue('--live-room') === room) return;
	live.style.setProperty('--live-room', room);
	if (map) map.invalidateSize({ pan: false });
}
{
	const ro = new ResizeObserver(fitLive);
	for (const sel of ['nav', '.top', '.statusbar']) { const el = document.querySelector(sel); if (el) ro.observe(el); }
}

// toggleFull makes the map fill the window, at Fill, or puts it back.
function toggleFull(on) {
	const wrap = document.querySelector('.mapwrap');
	on = on === undefined ? !wrap.classList.contains('full') : on;
	const c = map.getCenter(), z = map.getZoom(), wasFit = atFit(), pastFill = z > fillZoom() + 1e-6;
	wrap.classList.toggle('full', on);
	document.body.style.overflow = on ? 'hidden' : '';
	const b = document.getElementById('fullBtn');
	b.textContent = on ? 'Exit' : 'Full';
	b.title = on ? 'Put the map back in the page (Esc)' : 'Make the map fill the window (Esc to go back)';
	// Leaflet fires moveend before resize, so with the edges on its pan back
	// inside them would start before the view is set. Full opens at Fill, or
	// zoomed in past Fill keeps the spot and zoom (at least Fill, so the wider
	// window has no empty sides); Exit fits again, or goes back to where it was.
	setEdges(false);
	map.invalidateSize({ pan: false });
	if (on && pastFill) map.setView(c, Math.max(z, fillZoom()), { animate: false });
	else if (on) fillWidth();
	else if (wasFit) refloor();
	else map.setView(c, Math.max(z, map.getMinZoom()), { animate: false });
	setEdges(true);
	drawScale();
	setTouchDrag();
}

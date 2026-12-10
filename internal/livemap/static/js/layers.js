// ---- The Layers and Legend menus ----

function layerButton(id, on, text, title) {
	const b = document.getElementById(id);
	b.classList.toggle('on', on);
	b.textContent = text;
	if (title) b.title = title;
}

// fitMenu keeps an open menu inside the map (which clips it): moved left and
// capped in width and height, scrolling inside. While one is open the bar
// goes above the map's zoom buttons.
function fitMenu(m) {
	document.querySelector('.mapbar').classList.toggle('menuopen', !document.getElementById('ovMenu').hidden || !document.getElementById('lgMenu').hidden);
	if (!m || m.hidden) return;
	const box = document.querySelector('.mapwrap').getBoundingClientRect(), wrap = m.parentElement.getBoundingClientRect();
	m.style.left = '0px';
	m.style.maxWidth = Math.max(160, box.width - 16) + 'px';
	const r = m.getBoundingClientRect();
	if (r.right > box.right - 8) m.style.left = Math.max(box.left + 8 - wrap.left, box.right - 8 - r.width - wrap.left) + 'px';
	m.style.maxHeight = Math.max(120, box.bottom - 8 - m.getBoundingClientRect().top) + 'px';
}

addEventListener('resize', () => { fitMenu(document.getElementById('ovMenu')); fitMenu(document.getElementById('lgMenu')); });

function toggleOvMenu(open) {
	const m = document.getElementById('ovMenu'), b = document.getElementById('ovBtn');
	open = open === undefined ? m.hidden : open;
	m.hidden = !open;
	fitMenu(m);
	b.classList.toggle('open', open);
	b.setAttribute('aria-expanded', open ? 'true' : 'false');
}

// Capture: the map stops its own mousedowns before they reach the page.
document.addEventListener('mousedown', e => {
	if (!e.target.closest('#ovMenu, #ovBtn')) toggleOvMenu(false);
	if (!e.target.closest('#lgWrap')) toggleLegend(false);
}, true);

// The Legend draws its marks with the map's own functions, so it can't drift from them.
function toggleLegend(open) {
	const m = document.getElementById('lgMenu'), b = document.getElementById('lgBtn');
	open = open === undefined ? m.hidden : open;
	if (open && !m.innerHTML) m.innerHTML = legendHTML();
	m.hidden = !open;
	fitMenu(m);
	b.classList.toggle('open', open);
	b.setAttribute('aria-expanded', open ? 'true' : 'false');
}

function legendHTML() {
	const row = (icon, text, wide) => '<div class="lgrow' + (wide ? ' wide' : '') + '"><span class="lgi">' + icon + '</span><span class="lgt">' + text + '</span></div>';
	const sec = (title, rows) => '<div class="lgsec"><h5>' + title + '</h5>' + rows.join('') + '</div>';
	const pristine = CONDITION[0][1], worst = CONDITION[3][1];
	const EVENT_NAMES = { heli: 'Heli crash', convoy: 'Convoy', police: 'Police', medical: 'Medical', wrecks: 'Wreck', boats: 'Boat',
		containers: 'Locked container', camps: 'Camp or body', seasonal: 'Seasonal', other: 'Other' };
	const col = html => '<div class="lgcol">' + html + '</div>';
	return col(sec('Players', [
			row(arrowSVG('#c58af9'), 'Player'),
			row('<span class="lgdead">' + arrowSVG('#c58af9') + '</span>', 'Dead player'),
			row('<span class="role">' + ROLE_SVG[1] + '</span>', 'Mod'),
			row('<span class="role">' + ROLE_SVG[2] + '</span>', 'Admin'),
			row(DEATH_SVG, 'Where a player died')]) +
		sec('Vehicles', [
			row(vehShape('#e8eaed'), 'Parked; Engine off'),
			row(vehShape('#81c995'), 'Parked; Engine running'),
			row(vehShape('#c58af9'), 'Occupied by player'),
			row(vehShape('#e8eaed', 0, true), 'Ruined')]) +
		sec('Predators', Object.values(PRED).map(([name, c]) => row(predShape(c, 0), name === 'Dog' ? 'Guard dog' : name))) +
		sec('Placed objects', [
			row(placedSVG(pristine), 'Placed object'),
			row(groupSVG(worst) + '<span class="lgname" style="color:#fff">×5</span>', 'Several in one 50 m square', true)]) +
		sec('Condition', CONDITION.map(([n, c]) => row(placedSVG(c), n)))) +
		col(sec('Events', EVENT_CATS.filter(([k]) => k !== 'gas').map(([k, , c]) => row(spotSVG(c, true), EVENT_NAMES[k] || k)).concat([
			row(spotSVG('#7a7a7a', false), 'Inactive')])) +
		sec('Gas zones', [
			row(bioSVG(GAS_STATIC), 'Static'),
			row(bioSVG(eventCat('gas')[2]), 'Dynamic'),
			row(bioSVG(GAS_PLACED), 'Placed'),
			row(bioSVG(GAS_OFF), 'Inactive')]) +
		sec('Zones', [
			row(SKULL_SVG, 'Active'),
			row(skullSVG(ZONE_OFF), 'Inactive')]));
}

// ---- Players and grid layers, fine grid ----

// Players are hidden by hiding their pane.
let playersOn = layerPref('players', '1') === '1';

function togglePlayers() { playersOn = !playersOn; setLayerPref('players', playersOn ? '1' : '0'); drawPlayersToggle(); }

function drawPlayersToggle() {
	layerButton('plyBtn', playersOn, 'Players');
	map.getPane('players').style.display = playersOn ? '' : 'none';
	if (!playersOn) map.closePopup(plPopup);
}

let gridOn = layerPref('grid', '1') === '1';

function toggleGrid() { gridOn = !gridOn; setLayerPref('grid', gridOn ? '1' : '0'); drawGridToggle(); }

function drawGridToggle() {
	layerButton('gridBtn', gridOn, 'Grid');
	for (const l of [gridLayer, labelLayer, fineGrid]) if (l) { if (gridOn) l.addTo(map); else l.remove(); }
	drawFineGrid();
	drawMiniGrid();
}

// drawFineGrid adds faint 100 m lines in view once the scale bar is 200 m or less.
const fineGrid = L.layerGroup();

function drawFineGrid() {
	fineGrid.clearLayers();
	if (!gridOn || !size || barMeters(map.getZoom()) > 200 * 1.01) return;
	const b = map.getBounds().pad(GRID_RENDER.options.padding), line = { className: 'gridfine', weight: 1, interactive: false, renderer: GRID_RENDER }; // as far out as GRID_RENDER draws
	const x0 = Math.max(0, b.getWest()), x1 = Math.min(size, b.getEast());
	const z0 = Math.max(0, b.getSouth()), z1 = Math.min(size, b.getNorth());
	for (const g of gridXs(x0, x1, 100)) if (Math.abs(g - gridX0()) % 1000) L.polyline([[Math.max(0, b.getSouth()), g], [Math.min(size, b.getNorth()), g]], line).addTo(fineGrid);
	for (const g of gridZs(z0, z1, 100)) if ((g - gridZ0()) % 1000) L.polyline([[g, Math.max(0, b.getWest())], [g, Math.min(size, b.getEast())]], line).addTo(fineGrid);
}

// ---- Town names ----

// Towns: the map's place names, sent once a connection.
let townsOn = layerPref('towns', '0') === '1', places = null, placesWorld = '';

const townLayer = L.layerGroup();

const TOWN_TYPES = { Capital: 1, City: 1, Village: 1, Local: 1, Marine: 1, Camp: 1, Ruin: 1, RailroadStation: 1, Hill: 1 };

// Other maps' names for those types (Deer Isle says NameCityCapital, NameCity...).
const TOWN_ALIAS = { CityCapital: 'Capital', Town: 'City', Settlement: 'Village', Hamlet: 'Village', Airport: 'Local', Airfield: 'Local',
	Military: 'Local', Base: 'Local', Port: 'Marine', Bay: 'Marine', Lake: 'Marine', Water: 'Marine',
	Mountain: 'Hill', Mount: 'Hill', Peak: 'Hill', ViewPoint: 'Hill', RockArea: 'Hill', StrongpointArea: 'Local' };

// Terrain helpers in CfgWorlds Names, not names to show (CityCenter repeats the
// town's name). Deer Isle names real places as StrongpointArea and RockArea.
const TOWN_SKIP = /^(FlatArea|Vegetation|CityCenter|BorderCrossing)/;

// townType is the style a place's name shows in: its type as Chernarus names
// it, else a local name, so no custom map's names go missing; '' leaves it out.
function townType(t) {
	t = String(t || '').replace(/^Name/, '');
	t = TOWN_ALIAS[t] || t;
	if (TOWN_TYPES[t]) return t;
	return TOWN_SKIP.test(t) ? '' : 'Local';
}

function toggleTowns() { townsOn = !townsOn; setLayerPref('towns', townsOn ? '1' : '0'); drawTowns(); loadPlaces(); }

async function loadPlaces() {
	if (!townsOn || (places && placesWorld === world)) return;
	try {
		const d = await api('GET', '/api/mod/places');
		if (!d.sent) { places = null; drawTowns(); return; }
		places = d.places || []; placesWorld = d.world;
	} catch (e) { return; }
	townLayer.clearLayers();
	for (const p of places) {
		const ty = townType(p.type);
		if (!ty) continue;
		L.marker([p.z, p.x], { pane: 'towns', icon: L.divIcon({ className: 'town t-' + ty.toLowerCase(), html: '<span>' + esc(p.name) + '</span>', iconSize: null }),
			interactive: false, keyboard: false }).addTo(townLayer);
	}
	drawTowns();
}

function drawTowns() {
	layerButton('townBtn', townsOn, 'Towns');
	if (townsOn && places) townLayer.addTo(map); else townLayer.remove();
}

function zoomBand() {
	const z = map.getZoom();
	document.getElementById('map').dataset.zb = z < -3.5 ? 'far' : z < -2 ? 'mid' : 'near';
}

setInterval(loadPlaces, 10000);

// ---- Loot tiers ----

// Loot tiers: where each tier's loot spawns (areaflags.map: from the mod,
// <data>/maps/<world>/areaflags.map, or ReCON's built-in copy), each tier on
// its own toggle, a cell drawn in the highest tier shown there.
const TIER_COLORS = ['#81c995', '#fdd663', '#f2a65a', '#f28b82', '#c58af9', '#8ab4f8', '#4ecde6', '#e0e0e0', '#f48fb1', '#a1887f'];

let tierGrid = null, tierImage = null, tiersExpanded = layerPref('tiers.open', '0') === '1';

const tierOn = i => layerPref('tiers.' + i, '0') === '1';

function tiersWanted() { return !!tierGrid && tierGrid.names.some((_, i) => tierOn(i)); }

function toggleTiersOpen() { tiersExpanded = !tiersExpanded; setLayerPref('tiers.open', tiersExpanded ? '1' : '0'); drawTiers(); loadTiers(); }

// tierPick is which of Select All / Select None was clicked last ('all',
// 'none'); a single tier clicked after it clears it ('').
let tierPick = layerPref('tiers.pick', '');

function toggleTier(i) { setLayerPref('tiers.' + i, tierOn(i) ? '0' : '1'); tierPick = ''; setLayerPref('tiers.pick', ''); paintTiers(); drawTiers(); }

function setAllTiers(on) {
	if (tierGrid) tierGrid.names.forEach((_, i) => setLayerPref('tiers.' + i, on ? '1' : '0'));
	tierPick = on ? 'all' : 'none'; setLayerPref('tiers.pick', tierPick);
	paintTiers(); drawTiers();
}

async function loadTiers() {
	if (!tiersExpanded && !tiersWanted() && tierGrid) return;
	try {
		const d = await api('GET', '/api/mod/tiers');
		const g = d.found ? d.grid : null;
		if (JSON.stringify(g) === JSON.stringify(tierGrid)) return;
		tierGrid = g;
	} catch (e) { return; }
	paintTiers(); drawTiers();
}

// paintTiers draws the tiers that are on into a picture over the map.
function paintTiers() {
	if (tierImage) { tierImage.remove(); tierImage = null; }
	if (!tiersWanted()) return;
	const g = tierGrid, n = g.n, cv = document.createElement('canvas');
	cv.width = cv.height = n;
	const ctx = cv.getContext('2d'), img = ctx.createImageData(n, n), rgb = TIER_COLORS.map(c => [1, 3, 5].map(i => parseInt(c.substr(i, 2), 16)));
	const shown = g.names.map((_, i) => tierOn(i));
	let cell = 0;
	for (let r = 0; r < g.runs.length; r += 2) {
		const v = g.runs[r];
		let col = null;
		for (let b = g.names.length - 1; b >= 0; b--) if (shown[b] && (v >> b) & 1) { col = rgb[b % rgb.length]; break; }
		for (let k = 0; k < g.runs[r + 1]; k++, cell++) {
			if (!col) continue;
			const p = ((n - 1 - Math.floor(cell / n)) * n + cell % n) * 4; // row 0 is the south edge
			img.data[p] = col[0]; img.data[p + 1] = col[1]; img.data[p + 2] = col[2]; img.data[p + 3] = 255;
		}
	}
	ctx.putImageData(img, 0, 0);
	tierImage = L.imageOverlay(cv.toDataURL(), [[0, 0], [g.sizeZ, g.sizeX]], { pane: 'tiers', opacity: 0.4, interactive: false }).addTo(map);
}

function drawTiers() {
	layerButton('tierBtn', tiersWanted(), 'Loot tiers');
	const btn = document.getElementById('tierBtn');
	btn.classList.toggle('open', tiersExpanded); btn.setAttribute('aria-expanded', tiersExpanded ? 'true' : 'false');
	const sub = document.getElementById('tierKinds');
	sub.hidden = !tiersExpanded;
	if (!tierGrid) { sub.innerHTML = '<div class="ovnote">No tier data for this map yet</div>'; return; }
	sub.innerHTML = '<button type="button" class="' + (tierPick === 'all' ? 'on' : '') + '" aria-pressed="' + (tierPick === 'all') + '" onclick="setAllTiers(true)">Select All</button>' +
		'<button type="button" class="' + (tierPick === 'none' ? 'on' : '') + '" aria-pressed="' + (tierPick === 'none') + '" onclick="setAllTiers(false)">Select None</button><div class="ovsep"></div>' + tierGrid.names.map((name, i) => '<button type="button" class="' + (tierOn(i) ? 'on' : '') + '" onclick="toggleTier(' + i + ')">' +
		'<span class="tsw" style="background:' + TIER_COLORS[i % TIER_COLORS.length] + '"></span>' + esc(String(name).replace(/^Tier(\d+)$/, 'Tier $1')) + '</button>').join('');
}

setInterval(loadTiers, 30000);

// ---- Events: heli crashes, convoys, gas ----

// Event spots: every place the mission spawns an event, active ones in their category's color.
const EVENT_CATS = [['heli', 'Heli crashes', '#f2a65a'], ['convoy', 'Convoys', '#8ab4f8'], ['police', 'Police', '#a78bfa'],
	['medical', 'Medical', '#f28b82'], ['gas', 'Gas zones', '#c5d86d'], ['wrecks', 'Wrecks', '#a1887f'], ['boats', 'Boats', '#4ecde6'],
	['containers', 'Locked containers', '#fdd663'], ['camps', 'Camps & bodies', '#81c995'], ['seasonal', 'Seasonal', '#f48fb1'], ['other', 'Other', '#e0e0e0']];

const EVENT_DEFAULT = { heli: '1', convoy: '1', gas: '1' };

let eventSpots = [], eventsExpanded = layerPref('events.open', '0') === '1';

const eventCatOn = Object.fromEntries(EVENT_CATS.map(([k]) => [k, layerPref('events.' + k, EVENT_DEFAULT[k] || '0') === '1']));

const eventStateOn = { active: layerPref('events.active', '1') === '1', inactive: layerPref('events.inactive', '1') === '1' };

const eventLayer = L.layerGroup();

function eventsWanted() { return (eventStateOn.active || eventStateOn.inactive) && EVENT_CATS.some(([k]) => eventCatOn[k]); }

function toggleEventsOpen() { eventsExpanded = !eventsExpanded; setLayerPref('events.open', eventsExpanded ? '1' : '0'); drawEvents(); }

function toggleEventCat(k) {
	const was = eventsWanted();
	eventCatOn[k] = !eventCatOn[k]; setLayerPref('events.' + k, eventCatOn[k] ? '1' : '0');
	drawEvents(); if (!was && eventsWanted()) loadEvents();
}

function toggleEventState(k) {
	const was = eventsWanted();
	eventStateOn[k] = !eventStateOn[k]; setLayerPref('events.' + k, eventStateOn[k] ? '1' : '0');
	drawEvents(); if (!was && eventsWanted()) loadEvents();
}

let eventsBusy = false, eventsKey = '';

// loadEvents runs every second (app.js): one request at a time, and the
// map redraws only when the spots changed.
async function loadEvents() {
	if (!eventsWanted() || eventsBusy) return;
	eventsBusy = true;
	try {
		const spots = (await api('GET', '/api/mod/eventspots')).spots || [], key = JSON.stringify(spots);
		if (key === eventsKey) return;
		eventsKey = key; eventSpots = spots;
	} catch (e) { return; } finally { eventsBusy = false; }
	drawEvents();
}

// skullSVG marks a PvP zone (app.js drawZones): red in Hybrid mode, where
// zones count; gray (ZONE_OFF) in the other modes, where they don't.
const ZONE_OFF = '#7a7a7a';
function skullSVG(fill) {
	return '<svg width="18" height="18" viewBox="-10 -10 20 20" style="filter: drop-shadow(0 0 1px #000)">' +
		'<path d="M0-8.5C-5.2-8.5-7.8-4.8-7.8-1c0 2.7 1.3 4.5 3.2 5.4V8h9.2V4.4C6.5 3.5 7.8 1.7 7.8-1 7.8-4.8 5.2-8.5 0-8.5Z" fill="' + fill + '" stroke="#111" stroke-width=".9"/>' +
		'<circle cx="-3.1" cy="-.6" r="2.1" fill="#111"/><circle cx="3.1" cy="-.6" r="2.1" fill="#111"/><path d="M0 2.1-1.1 4h2.2Z" fill="#111"/>' +
		'<path d="M-2.3 5.6V8M0 5.6V8M2.3 5.6V8" stroke="#111" stroke-width=".9"/></svg>';
}
const SKULL_SVG = skullSVG('#e53935');

function bioSVG(c) {
	const lobes = [0, 120, 240].map(r => '<g transform="rotate(' + r + ')"><circle cy="-3.7" r="4.3" fill="#fff"/><circle cy="-4.9" r="3.1" fill="#000"/></g>').join('');
	return '<svg width="20" height="20" viewBox="-10 -10 20 20"><defs><mask id="bioM" maskUnits="userSpaceOnUse" x="-10" y="-10" width="20" height="20">' + lobes +
		'</mask></defs><rect x="-10" y="-10" width="20" height="20" fill="' + c + '" mask="url(#bioM)" style="filter: drop-shadow(0 0 1px #000)"/></svg>';
}

function spotSVG(c, on) {
	const sz = on ? 14 : 10, h = sz / 2 - 1;
	return '<svg width="' + sz + '" height="' + sz + '" viewBox="' + (-sz / 2) + ' ' + (-sz / 2) + ' ' + sz + ' ' + sz + '"' + (on ? '' : ' opacity="0.75"') + '>' +
		'<path d="M0 ' + (-h) + ' L' + h + ' 0 L0 ' + h + ' L' + (-h) + ' 0 Z" fill="' + c + '" stroke="#111" stroke-width="1.2"/></svg>';
}

const GAS_STATIC = '#ea4335', GAS_OFF = '#9aa0a6', GAS_PLACED = '#ff9f43'; // placed: ReCON's own (Gas Zones tab)
// gasList: ReCON's placed gas zones (app.js loadGas), here so it exists before anything draws.
let gasList = [];
// gasUp: whether placed gas zone tag is on the server now: from the event
// spots (live, every second) while the Events layer loads them, else from
// gasList (loaded now and then).
function gasUp(tag) {
	if (eventsWanted()) return eventSpots.some(e => e.tag === tag);
	const z = gasList.find(x => x.tag === tag);
	return !!(z && z.up);
}

function eventCat(k) { return EVENT_CATS.find(c => c[0] === k) || EVENT_CATS[EVENT_CATS.length - 1]; }

function drawEvents() {
	const on = eventsWanted(), up = {}, all = {};
	for (const e of eventSpots) { all[e.category] = (all[e.category] || 0) + 1; if (e.on) up[e.category] = (up[e.category] || 0) + 1; }
	const shownUp = EVENT_CATS.reduce((n, [k]) => n + (eventCatOn[k] ? up[k] || 0 : 0), 0);
	layerButton('eventBtn', on, 'Events' + (on ? ' ' + shownUp : ''));
	const btn = document.getElementById('eventBtn');
	btn.classList.toggle('open', eventsExpanded); btn.setAttribute('aria-expanded', eventsExpanded ? 'true' : 'false');
	const sub = document.getElementById('eventKinds');
	sub.hidden = !eventsExpanded;
	sub.innerHTML = '<div class="ovpair">' + [['active', 'Active'], ['inactive', 'Inactive']].map(([k, label]) =>
		'<button type="button" class="' + (eventStateOn[k] ? 'on' : '') + '" onclick="toggleEventState(\'' + k + '\')">' + label + '</button>').join('') + '</div><div class="ovsep"></div>' +
		EVENT_CATS.map(([k, label]) => '<button type="button" class="' + (eventCatOn[k] ? 'on' : '') + '" onclick="toggleEventCat(\'' + k + '\')">' + label +
			(all[k] ? ' ' + (up[k] || 0) + '/' + all[k] : '') + '</button>').join('');
	eventLayer.clearLayers();
	if (!on) { eventLayer.remove(); return; }
	eventLayer.addTo(map);
	for (const s of shownSpots()) {
		if (s.radius) spotCircle(s, 'events').addTo(eventLayer);
		L.marker([s.e.z, s.e.x], { pane: 'events', icon: L.divIcon({ className: 'emark', html: s.html, iconSize: [0, 0] }), keyboard: false })
			.bindTooltip(s.tip, { direction: 'top', offset: [0, -8] }).addTo(eventLayer);
	}
}

// shownSpots is the event spots the filters show, with how each is drawn.
// Gas zones: red when static, the category's color while a dynamic one is
// up, gray (at its last known size) while down.
function shownSpots() {
	// While editing zones, ReCON's gas zones are drawn by the edit layer
	// (draggable) instead: this pane sits above it and would take the drag.
	// A placed one the server doesn't have now (its arena isn't played) is
	// shown inactive.
	const down = zEditAll ? [] : gasList.filter(z => !gasUp(z.tag)).map(z => ({ id: 'gas-' + z.tag, name: z.name || 'Gas zone', category: 'gas', x: z.x, z: z.z, radius: z.radius, on: false, tag: z.tag }));
	const named = Object.fromEntries(gasList.map(z => [z.tag, z.name]));
	return eventSpots.concat(down).filter(e => eventCatOn[e.category] && (e.on ? eventStateOn.active : eventStateOn.inactive) && !(e.tag && zEditAll)).map(e => {
		const gas = e.category === 'gas' && !e.hot, [, , c0] = eventCat(e.category);
		const c = gas ? (!e.on ? GAS_OFF : e.tag ? GAS_PLACED : e.static ? GAS_STATIC : c0) : e.on ? c0 : '#7a7a7a';
		return { e, c, html: gas ? bioSVG(c) : spotSVG(c, e.on), radius: (e.on || gas) && e.radius > 0 ? e.radius : 0,
			tip: esc(gas ? (e.tag ? (named[e.tag] || 'Gas zone') + (e.on ? ' (placed)' : ' (placed, inactive)') : e.static ? 'Static gas zone' : e.on ? 'Gas zone' : 'Gas zone (inactive)') : e.name) + ' · ' + grid(e.x, e.z) };
	});
}

function spotCircle(s, pane) {
	return L.circle([s.e.z, s.e.x], { radius: s.radius, color: s.c, weight: 1.5, dashArray: '5 4', fillColor: s.c, fillOpacity: s.e.on ? 0.15 : 0.06, pane, interactive: false });
}


// ---- Bears, wolves and guard dogs ----

// Predators: the bears, wolves and guard dogs on the server.
let predOn = layerPref('predators', '0') === '1', predators = [], predMarkers = {};

const predLayer = L.layerGroup();

const PRED = { bear: ['Bear', '#d08b5b'], wolf: ['Wolf', '#f28b82'], dog: ['Dog', '#fdd663'] };

function togglePredators() { predOn = !predOn; setLayerPref('predators', predOn ? '1' : '0'); drawPredators(); loadPredators(); }

let predBusy = false; // one request at a time: a tick while one is out is skipped

async function loadPredators() {
	if (!predOn || predBusy) return;
	predBusy = true;
	try {
		const d = await api('GET', '/api/mod/predators');
		predators = d.predators || [];
	} catch (e) { return; } finally { predBusy = false; }
	drawPredators();
}

const predPopup = L.popup({ autoPan: false, offset: [0, -6] });

let predOpen = null, predErr = '';

function openPredator(id) {
	if (!predators.some(x => x.id === id)) return;
	predOpen = id; predErr = ''; confirming = null;
	renderPredator();
	predPopup.openOn(map);
}

function renderPredator() {
	if (predOpen == null) return;
	const a = predators.find(x => x.id === predOpen);
	if (!a) { map.closePopup(predPopup); return; }
	const [name, c] = PRED[a.kind] || [item(a.type), '#ccc'];
	const row = (k, v) => '<div class="row"><span>' + k + '</span><span>' + v + '</span></div>';
	let h = '<div class="vpop" data-noicon>' + backLink('pred', a.id) + '<h4>' + esc(name) + '</h4><div class="ty">' + esc(a.type) + '</div>';
	const [, hc] = vehCondition(a.health);
	h += row('Health', '<span style="color:' + hc + '">' + Math.round(a.health * 100) + '%</span>');
	h += '<div class="err">' + esc(predErr) + '</div><div class="acts" style="justify-content:flex-end">' +
		confirmPair('pred:' + a.id, 'Remove', 'removePredator(' + a.id + ')', 'Remove this animal from the server') + '</div></div>';
	predPopup.setLatLng([a.z, a.x]).setContent(h);
}

async function removePredator(id) {
	predErr = '';
	try { await api('POST', '/api/mod/world/deleteAnimal', { text: String(id) }); }
	catch (e) { predErr = 'Not removed: ' + e.message; renderPredator(); return; }
	map.closePopup(predPopup);
	setTimeout(loadPredators, 1500);
}

// predShape is a dot with a notch on the side it faces.
function predShape(c, heading) {
	return '<svg width="12" height="12" viewBox="-6 -6 12 12"><g transform="rotate(' + Math.round(heading || 0) + ')"><path d="M0 -9 L3.5 -4.5 L-3.5 -4.5 Z" fill="' + c + '" stroke="#111" stroke-width="1"/></g>' +
		'<circle r="4.5" fill="' + c + '" stroke="#111" stroke-width="1.2"/></svg>';
}

// predSVG is a predator's mark: its dot and heading arrow, no name (the Legend
// names the colors; hovering names it).
function predSVG(a) {
	return predShape((PRED[a.kind] || [0, '#ccc'])[1], a.heading);
}

function drawPredators() {
	const n = {};
	for (const a of predators) n[a.kind] = (n[a.kind] || 0) + 1;
	layerButton('predBtn', predOn, 'Predators' + (predOn ? ' ' + predators.length : ''),
		predOn ? (n.bear || 0) + ' bears · ' + (n.wolf || 0) + ' wolves · ' + (n.dog || 0) + ' dogs' : 'Show the bears, wolves and guard dogs');
	if (!predOn) { predLayer.remove(); predLayer.clearLayers(); predMarkers = {}; return; }
	if (!map.hasLayer(predLayer)) predLayer.addTo(map);
	const seen = {};
	for (const a of predators) {
		seen[a.id] = true;
		const icon = L.divIcon({ className: 'amark', html: predSVG(a), iconSize: [0, 0] }), tip = esc((PRED[a.kind] || [item(a.type)])[0] + ' · ' + grid(a.x, a.z));
		let m = predMarkers[a.id];
		if (!m) {
			m = predMarkers[a.id] = L.marker([a.z, a.x], { pane: 'vehicles', icon, keyboard: false }).bindTooltip(tip, { direction: 'top', offset: [0, -8] }).addTo(predLayer);
			const pid = a.id;
			m._st = { k: 'pred', id: pid };
			m.on('click', () => stackOr(m, () => openPredator(pid)));
		} else { m.setLatLng([a.z, a.x]); m.setIcon(icon); m.setTooltipContent(tip); }
	}
	for (const id in predMarkers) if (!seen[id]) { predMarkers[id].remove(); delete predMarkers[id]; }
	renderPredator();
}

// ---- Where players died ----

let deathsOn = layerPref('deaths', '0') === '1', deathHours = +layerPref('deathHours', '24') || 24, deathList = [];

const deathLayer = L.layerGroup();

function toggleDeaths() { deathsOn = !deathsOn; setLayerPref('deaths', deathsOn ? '1' : '0'); drawDeaths(); loadDeaths(); }

document.getElementById('deathHours').addEventListener('change', e => { deathHours = +e.target.value; setLayerPref('deathHours', String(deathHours)); loadDeaths(); });

let deathsBusy = false, deathsKey = '';

// loadDeaths runs every second (app.js): one request at a time, and the
// map redraws only when the list (or the hours picked) changed.
async function loadDeaths() {
	if (!deathsOn || deathsBusy) return;
	deathsBusy = true;
	try {
		const list = (await api('GET', '/api/mod/deaths?hours=' + deathHours)).deaths || [], key = deathHours + JSON.stringify(list);
		if (key === deathsKey) return;
		deathsKey = key; deathList = list;
	} catch (e) { return; } finally { deathsBusy = false; }
	drawDeaths();
}

function deathText(k) {
	const cause = k.cause, c = CAUSES[cause], w = k.weapon ? item(k.weapon) : '';
	let how;
	if (cause === 'player') how = 'killed by ' + (k.killerName || 'a player') + (w ? ' with ' + w : '') + (k.distance ? ' at ' + Math.round(k.distance) + ' m' : '');
	else if (c) how = c[1][0].toLowerCase() + c[1].slice(1) + (cause === 'illness' && k.illnesses && k.illnesses.length ? ': ' + k.illnesses.join(', ') : w ? ' (' + w + ')' : '');
	else how = 'died' + (w ? ' (' + w + ')' : '');
	const d = new Date(k.at);
	return (k.victimName || 'Someone') + ' ' + how + ' · ' + d.toLocaleDateString(undefined, { month: 'short', day: 'numeric' }) + ' ' + pad(d.getHours()) + ':' + pad(d.getMinutes());
}

const DEATH_SVG = '<svg width="12" height="12" viewBox="-6 -6 12 12"><path d="M-4.5 -4.5 L4.5 4.5 M4.5 -4.5 L-4.5 4.5" stroke="#111" stroke-width="4" stroke-linecap="round"/>' +
	'<path d="M-4.5 -4.5 L4.5 4.5 M4.5 -4.5 L-4.5 4.5" stroke="#ea4335" stroke-width="2.4" stroke-linecap="round"/></svg>';

function drawDeaths() {
	layerButton('deathBtn', deathsOn, 'Deaths' + (deathsOn ? ' ' + deathList.length : ''));
	const sel = document.getElementById('deathHours');
	sel.hidden = !deathsOn;
	sel.value = String(deathHours);
	deathLayer.clearLayers();
	if (!deathsOn) { deathLayer.remove(); return; }
	deathLayer.addTo(map);
	for (const k of deathList) {
		if (!k.x && !k.z) continue;
		const m = L.marker([k.z, k.x], { pane: 'events', icon: L.divIcon({ className: 'dmark', html: DEATH_SVG, iconSize: [0, 0] }), keyboard: false })
			.bindTooltip(esc(deathText(k)), { direction: 'top', offset: [0, -6] }).addTo(deathLayer);
		if (k.victimGuid) m.on('click', () => { if (byGuid[k.victimGuid]) openPlayer(k.victimGuid); });
	}
}


// ---- The world dialog: time and weather ----

// Weather sliders: part, label, max, and how a value shows.
const WX = [
	['overcast', 'Overcast', 100, v => v + '%'], ['rain', 'Rain', 100, v => v + '%'], ['fog', 'Fog', 100, v => v + '%'], ['snow', 'Snow', 100, v => v + '%'],
	['windSpeed', 'Wind speed', 30, v => v + ' m/s'], ['windDir', 'Wind from', 359, v => compass(v) + ' ' + v + '°'],
];

const PRESETS = {
	Clear: { overcast: 5, rain: 0, fog: 0, snow: 0, windSpeed: 3 }, Cloudy: { overcast: 55, rain: 0, fog: 5, snow: 0 },
	Rain: { overcast: 80, rain: 60, fog: 10, snow: 0, windSpeed: 8 }, Thunderstorm: { overcast: 100, rain: 100, fog: 15, snow: 0, windSpeed: 16, lightning: 100 },
	Fog: { overcast: 40, rain: 0, fog: 85, snow: 0, windSpeed: 1 }, Snow: { overcast: 85, rain: 0, fog: 20, snow: 70, windSpeed: 6 },
};

let moved = {}, lightningMoved = false;

// wxNow is a part's value now (or its target) in slider units.
function wxNow(k, wx, target) {
	const v = wx[target ? k + 'Target' : k] || 0;
	if (k === 'windSpeed') return Math.round(v);
	if (k === 'windDir') return Math.round(v) % 360;
	return Math.round(v * 100);
}

function buildWorld() {
	document.getElementById('wRows').innerHTML = WX.map(([k, label, max]) =>
		'<div class="wrow"><span>' + label + '</span><input type="range" min="0" max="' + max + '" step="1" id="wx_' + k + '" aria-label="' + label + '"><span class="val" id="wv_' + k + '"></span><span class="now" id="wn_' + k + '"></span></div>').join('') +
		'<div class="wrow"><span>Lightning</span><input type="range" min="0" max="100" step="5" id="wx_lightning" value="0" aria-label="Lightning"><span class="val" id="wv_lightning">0%</span><span class="now">in heavy overcast</span></div>';
	WX.forEach(([k, , , fmt]) => document.getElementById('wx_' + k).addEventListener('input', e => {
		moved[k] = +e.target.value;
		const v = document.getElementById('wv_' + k);
		v.textContent = fmt(+e.target.value);
		v.classList.add('moved');
	}));
	document.getElementById('wx_lightning').addEventListener('input', e => {
		lightningMoved = true;
		const v = document.getElementById('wv_lightning');
		v.textContent = e.target.value + '%';
		v.classList.add('moved');
	});
	document.getElementById('presets').innerHTML = Object.keys(PRESETS).map(n => '<button type="button" data-p="' + n + '">' + n + '</button>').join('');
	document.getElementById('presets').addEventListener('click', e => {
		const n = e.target.getAttribute('data-p');
		if (!n) return;
		for (const [k, v] of Object.entries(PRESETS[n])) {
			const el = document.getElementById('wx_' + k);
			el.value = v;
			el.dispatchEvent(new Event('input'));
		}
	});
	document.getElementById('wMode').addEventListener('click', e => {
		const m = e.target.getAttribute('data-mode');
		if (m) worldAct('weatherMode', { text: m });
	});
}

function openWorld() {
	if (!mod || !mod.connected) return;
	moved = {}; lightningMoved = false;
	document.getElementById('wErr').textContent = '';
	showRaid(); loadRaid();
	const d = mod.date;
	document.getElementById('wDate').value = d[0] + '-' + pad(d[1]) + '-' + pad(d[2]);
	document.getElementById('wTime').value = pad(d[3]) + ':' + pad(d[4]);
	document.querySelectorAll('#wRows .val').forEach(v => v.classList.remove('moved'));
	const wx = mod.weather || {};
	WX.forEach(([k, , , fmt]) => {
		const v = wxNow(k, wx, false);
		document.getElementById('wx_' + k).value = v;
		document.getElementById('wv_' + k).textContent = fmt(v);
	});
	document.getElementById('wx_lightning').value = 0;
	document.getElementById('wv_lightning').textContent = '0%';
	document.getElementById('wModal').style.display = 'flex';
	renderWorld();
}

function closeWorld() { document.getElementById('wModal').style.display = 'none'; }

function renderWorld() {
	if (!mod) return;
	const wx = mod.weather || {}, d = mod.date;
	document.getElementById('wWorld').textContent = NAMES[(mod.world || '').toLowerCase()] || mod.world;
	document.getElementById('wNow').textContent = 'Now ' + pad(d[3]) + ':' + pad(d[4]) + ' on ' + dayMonth(d, 'long') + ' ' + d[0] + (wx.timeFrozen ? ', frozen.' : '.');
	const fb = document.getElementById('freezeBtn');
	fb.textContent = wx.timeFrozen ? 'Unfreeze time' : 'Freeze time';
	fb.classList.toggle('on', !!wx.timeFrozen);
	document.querySelectorAll('#wMode button').forEach(b => b.classList.toggle('on', b.getAttribute('data-mode') === wx.mode));
	renderTimePresets();
	WX.forEach(([k, , , fmt]) => {
		const now = wxNow(k, wx, false), tgt = wxNow(k, wx, true);
		document.getElementById('wn_' + k).textContent = 'now ' + fmt(now) + (tgt !== now ? ' → ' + fmt(tgt) : '');
	});
	const worldCmds = commands.filter(c => !c.guid);
	document.getElementById('wLast').innerHTML = worldCmds.length ? 'Last change: ' + cmdText(worldCmds[0]) + ' · ' + statusHTML(worldCmds[0]) : '';
}

async function worldAct(action, body) {
	document.getElementById('wErr').textContent = '';
	try { await api('POST', '/api/mod/world/' + action, body); poll(); return true; }
	catch (e) { document.getElementById('wErr').textContent = e.message; return false; }
}

function setDate() {
	const d = document.getElementById('wDate').value.split('-').map(Number), t = document.getElementById('wTime').value.split(':').map(Number);
	if (d.length !== 3 || t.length < 2 || d.some(isNaN) || t.some(isNaN)) { document.getElementById('wErr').textContent = 'Pick a date and a time.'; return; }
	worldAct('date', { year: d[0], month: d[1], day: d[2], hour: t[0], minute: t[1] });
}

// Time presets today: the map's sunrise, noon, its sunset, and 23:59.
function presetHour(t) {
	const wx = (mod && mod.weather) || {};
	return { dawn: wx.sunrise, day: 12, dusk: wx.sunset, night: 23 + 59 / 60 }[t];
}

function hhmm(h) { const m = Math.round(h * 60) % 1440; return pad(Math.floor(m / 60)) + ':' + pad(m % 60); }

function renderTimePresets() {
	document.querySelectorAll('#timePresets button').forEach(b => {
		const t = b.getAttribute('data-t');
		b.textContent = b.textContent.split(' ')[0] + ' ' + hhmm(presetHour(t));
		b.title = { dawn: 'Sunrise', day: 'Noon', dusk: 'Sunset', night: 'The end of the day' }[t];
	});
}

document.getElementById('timePresets').addEventListener('click', e => {
	const t = e.target.getAttribute('data-t');
	if (!t || !mod) return;
	const d = mod.date, m = Math.round(presetHour(t) * 60) % 1440;
	worldAct('date', { year: d[0], month: d[1], day: d[2], hour: Math.floor(m / 60), minute: m % 60 });
});

async function doBroadcast() {
	const t = document.getElementById('bcText');
	if (!t.value.trim()) { document.getElementById('wErr').textContent = 'Type a message.'; return; }
	if (await worldAct('broadcast', { text: t.value.trim(), title: 'Server', seconds: 10 })) t.value = '';
}

// Raid alerts: a server-wide setting kept by ReCON.
let raidOn = false;
function showRaid() { const b = document.getElementById('raidBtn'); b.classList.toggle('on', raidOn); b.setAttribute('aria-pressed', raidOn); b.textContent = 'Raid alerts: ' + (raidOn ? 'on' : 'off'); }
async function loadRaid() { try { raidOn = !!(await api('GET', '/api/mod/settings')).raidAlerts; showRaid(); } catch (e) { } }
async function toggleRaid() {
	try { raidOn = !!(await api('POST', '/api/mod/settings', { raidAlerts: !raidOn })).raidAlerts; showRaid(); }
	catch (e) { document.getElementById('wErr').textContent = e.message; }
}

function toggleFreeze() { worldAct('freezeTime', { value: mod.weather && mod.weather.timeFrozen ? 0 : 1 }); }

async function applyWeather() {
	const trans = parseFloat(document.getElementById('wTrans').value), holdMin = parseFloat(document.getElementById('wHold').value);
	if (!(trans >= 0) || !(holdMin >= 0)) { document.getElementById('wErr').textContent = 'Enter how long the change takes and how long it holds.'; return; }
	const parts = Object.keys(moved);
	if (!parts.length && !lightningMoved) { document.getElementById('wErr').textContent = 'Move a slider or pick a preset first.'; return; }
	for (const k of parts) {
		const v = k === 'windSpeed' || k === 'windDir' ? moved[k] : moved[k] / 100;
		if (!await worldAct('weather', { stat: k, value: v, transition: trans, hold: holdMin * 60 })) return;
	}
	if (lightningMoved && !await worldAct('storm', { value: +document.getElementById('wx_lightning').value / 100, min: 0.7, hold: 25 })) return;
	moved = {}; lightningMoved = false;
	document.querySelectorAll('#wRows .val').forEach(v => v.classList.remove('moved'));
}

function setRainRange() {
	const lo = parseFloat(document.getElementById('rMin').value), hi = parseFloat(document.getElementById('rMax').value), stop = parseFloat(document.getElementById('rStop').value);
	if (!(lo >= 0 && hi <= 100 && lo <= hi && stop >= 0)) { document.getElementById('wErr').textContent = 'The range is 0 to 100%, lowest first.'; return; }
	worldAct('rainThresholds', { min: lo / 100, max: hi / 100, transition: stop });
}

// ---- Startup, dialog closing and the refresh loop ----

// The dialogs, topmost first, and how each closes (Esc, or a click outside it).
const DIALOGS = [['cModal', closeCleanup], ['sModal', closeSpawnAt], ['vModal', closeVehicleInfo], ['rModal', closeRestore], ['gModal', closeGroupInfo], ['wModal', closeWorld], ['pModal', closePlayer]];

function isOpen(id) { return document.getElementById(id).style.display === 'flex'; }

document.addEventListener('keydown', e => {
	if (e.key !== 'Escape') return;
	if (drag) { endDrag(false); return; }
	if (ctxAt) { closeCtx(); return; }
	if (pickSend) { endPick(); return; }
	const open = DIALOGS.find(([id]) => isOpen(id));
	if (open) open[1]();
	else if (boxMode) setBoxMode(false);
	else if (document.querySelector('.mapwrap.full')) toggleFull(false);
});

for (const [id, close] of DIALOGS) document.getElementById(id).addEventListener('mousedown', e => { if (e.target.id === id) close(); });

initMap();

map.on('popupclose', e => {
	confirming = null;
	if (e.popup === plcPopup) {
		placedOpen = null;
		if (groupOpen != null) { groupOpen = null; if (groupInfo == null) stopGroup(); }
	}
	if (e.popup === vehPopup) vehOpen = null;
	if (e.popup === predPopup) predOpen = null;
	if (e.popup === plPopup) plOpen = null;
	if (e.popup !== stackPopup) setTimeout(() => { if (![plPopup, vehPopup, predPopup, plcPopup].some(x => x.isOpen())) stackBack = false; });
});

buildWorld();

drawVehicles();

loadVehicles();

zoomBand();

drawPlayersToggle();

drawGridToggle();

drawPlaced(); loadPlaced();

map.on('moveend zoomend', drawPlaced);

map.on('zoom zoomend resize', drawScale); drawScale();

// A new size (the window, Full, Exit): at Fit it fits again, otherwise Fit's
// zoom stays the furthest out. Leaflet fires resize before anything moves.
map.on('resize', () => mapChanged(false)); fitZoom();

if (layerPref('side', '1') === '0') toggleSide(true);

drawTowns(); loadPlaces(); drawTiers(); loadTiers();

drawEvents(); loadEvents();

drawPredators(); loadPredators();

drawDeaths(); loadDeaths();

poll();

// Players, predators and occupied vehicles refresh faster the further in the
// map is zoomed (by the scale bar), and every second while a player's dialog
// is open; the full vehicle list every 10 s.
const REFRESH_BANDS = [[1000, 10000], [500, 5000], [200, 2000], [0, 1000]];

const lastRun = { poll: Date.now(), crew: Date.now(), veh: Date.now(), pred: Date.now() };

function bandFor(bar) {
	for (const [m, ms] of REFRESH_BANDS) if (bar >= m * 0.99) return ms;
	return 1000;
}

function refreshEvery() {
	if (selGuid && isOpen('pModal')) return 1000;
	return bandFor(barMeters(map.getZoom()));
}

setInterval(() => {
	const every = refreshEvery(), now = Date.now();
	for (const [k, run, ms] of [['poll', poll, every], ['crew', loadCrewVehicles, every], ['pred', loadPredators, every], ['veh', loadVehicles, 10000]])
		if (now - lastRun[k] >= ms - 50) { lastRun[k] = now; run(); }
}, 1000);

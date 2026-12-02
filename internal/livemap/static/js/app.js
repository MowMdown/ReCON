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
// parseDur reads seconds, or hours, minutes and seconds together (1s, 1m, 1h,
// 1m30s, 1h5m47s) as seconds; null if it isn't one.
function parseDur(v) {
	const s = String(v == null ? '' : v).trim().toLowerCase().replace(/\s+/g, '');
	if (!s) return null;
	if (/^\d+$/.test(s)) return +s;
	const m = s.match(/^(?:(\d+)h)?(?:(\d+)m)?(?:(\d+)s)?$/);
	if (!m || !(m[1] || m[2] || m[3])) return null;
	return (+m[1] || 0) * 3600 + (+m[2] || 0) * 60 + (+m[3] || 0);
}
// fmtDur writes seconds as 1h5m47s, 5m, 30s.
function fmtDur(n) {
	const h = Math.floor(n / 3600), m = Math.floor(n % 3600 / 60), s = n % 60;
	return (h ? h + 'h' : '') + (m ? m + 'm' : '') + (s || !n ? s + 's' : '');
}
const RAID_COOL_MAX = 86400; // a day
function showRaidCool(secs) { const i = document.getElementById('raidCool'); i.value = secs ? fmtDur(secs) : ''; i.classList.remove('bad'); } // 0: blank, the mod's own
async function loadRaid() {
	try {
		const s = await api('GET', '/api/mod/settings');
		raidOn = !!s.raidAlerts; showRaid(); showRaidCool(s.raidCooldown);
	} catch (e) { }
}
async function toggleRaid() {
	try { raidOn = !!(await api('POST', '/api/mod/settings', { raidAlerts: !raidOn })).raidAlerts; showRaid(); }
	catch (e) { document.getElementById('setErr').textContent = e.message; }
}
async function saveRaidCool() {
	const i = document.getElementById('raidCool'), err = document.getElementById('setErr'), v = parseDur(i.value);
	err.textContent = '';
	if (i.value.trim() === '') { // blank: the mod's own setting
		try { showRaidCool((await api('POST', '/api/mod/settings', { raidCooldown: 0 })).raidCooldown); }
		catch (e) { i.classList.add('bad'); err.textContent = e.message; }
		return;
	}
	if (v == null || v < 1 || v > RAID_COOL_MAX) {
		i.classList.add('bad');
		err.textContent = 'Use 1s to 1d: seconds, or h m s such as 1m30s.';
		return;
	}
	try { showRaidCool((await api('POST', '/api/mod/settings', { raidCooldown: v })).raidCooldown); }
	catch (e) { i.classList.add('bad'); err.textContent = e.message; }
}

// PvE mode (pve.go): the settings as last saved.
let pve = { mode: 'off', punish: [], teleport: false, bleed: false, hitWarnings: false, reason: '', banMinutes: 0, zones: [], groups: [], zoneNotices: false };
const PVE_MODE_TEXT = { off: 'PvP is allowed everywhere; nothing here acts.', strict: 'PvE everywhere: acts when a player hurts or kills another player.', mixed: 'PvE, except inside the PvP zones (PvP Zones tab).' };
function showPvE() {
	document.querySelectorAll('#setModal input[data-pveflag]').forEach(c => { c.checked = !!pve[c.dataset.pveflag]; });
	document.querySelectorAll('#setModal input[data-punish]').forEach(c => { c.checked = pve.punish.includes(c.dataset.punish); });
	document.getElementById('pveMode').value = pve.mode;
	document.getElementById('pveModeText').textContent = pve.mode === 'mixed' && !pve.zones.length ? 'No PvP zones yet, so it acts as PvE Only until one is drawn.' : PVE_MODE_TEXT[pve.mode] || '';
	document.getElementById('zonesTab').hidden = pve.mode !== 'mixed';
	if (pve.mode !== 'mixed' && setTab === 'zones') showSetTab('pve');
	// The reason and ban time only with Kick or Ban checked.
	const kick = pve.punish.includes('kick'), ban = pve.punish.includes('ban');
	document.getElementById('pveKickBan').hidden = !kick && !ban;
	document.getElementById('pveBanRow').hidden = !ban;
	const r = document.getElementById('pveReason'), m = document.getElementById('pveBan');
	if (document.activeElement !== r) r.value = pve.reason === 'PvP is against server rules' ? '' : pve.reason;
	if (document.activeElement !== m) m.value = pve.banMinutes;
	m.classList.remove('bad');
	showZones();
	drawZones();
}
// showZones patches the zone list, drawn like a flow's steps: each group a
// block (its zones inside, down to End group) that folds open and closed
// (kept per browser), then the zones in no group. Rows and groups are added,
// moved or removed and values changed; a field being typed in is left alone.
// A group's color is one of the Flows step colors, picked by its ID (as
// player arrows are by GUID), so it keeps it; a zone takes its group's (red
// in none).
const ZONE_COLORS = { purple: '#c58af9', blue: '#8ab4f8', yellow: '#fdd663', orange: '#fcad70', red: '#f28b82' };
const ZONE_COLOR_NAMES = Object.keys(ZONE_COLORS);
function groupColorName(id) { return ZONE_COLOR_NAMES[(Math.imul(id, 2654435761) >>> 16) % ZONE_COLOR_NAMES.length]; }
function zoneColorName(z) { return z && z.group && pve.groups.some(x => x.id === z.group) ? groupColorName(z.group) : 'red'; }
function zoneColor(z) { return ZONE_COLORS[zoneColorName(z)]; }
const zClosed = new Set(layerPref('zoneGroupsClosed', '').split(',').filter(Boolean));
function zoneRow(z) {
	let row = document.querySelector('#setZones [data-zone="' + z.id + '"]');
	if (!row) {
		row = document.createElement('div');
		row.className = 'zstep'; row.dataset.zone = z.id;
		row.innerHTML = '<span class="zgrip" draggable="true" title="Drag into a group" aria-hidden="true"></span><span class="znum"></span><div class="zsent"><span class="zpill">Zone</span>' +
			'<input class="zname" data-zf="name" maxlength="40" placeholder="Zone name" aria-label="Zone name" title="The zone\'s name, shown on the map and in the enter and leave popups">' +
			'<span class="w">radius</span><span class="unit"><input type="number" data-zf="radius" min="10" max="20000" step="1" aria-label="Radius in meters"><span>m</span></span>' +
			'<span class="w">buffer</span><span class="unit"><input type="number" data-zf="buffer" min="0" max="100" step="1" aria-label="Buffer in percent" title="Added to its radius for the PvP check; 100% doubles it"><span>%</span></span></div>' +
			'<div class="ztools"><button type="button" data-zact="edit" title="Move or resize it on a map" aria-label="Edit zone">✎</button><button type="button" data-zact="show" title="Show it on the map" aria-label="Show zone">⌖</button><button type="button" data-zact="del" title="Remove" aria-label="Remove zone">✕</button></div>';
	}
	const n = row.querySelector('[data-zf="name"]'), rad = row.querySelector('[data-zf="radius"]'), buf = row.querySelector('[data-zf="buffer"]');
	if (document.activeElement !== n) n.value = z.name;
	row.querySelector('.zpill').className = 'zpill zc-' + zoneColorName(z);
	if (document.activeElement !== rad) rad.value = Math.round(z.radius);
	if (document.activeElement !== buf) buf.value = z.buffer || 0;
	return row;
}
function showZones() {
	const groups = document.getElementById('pveZoneGroups'), loose = document.getElementById('pveZoneList');
	const wantG = new Set(pve.groups.map(g => String(g.id))), wantZ = new Set(pve.zones.map(z => String(z.id)));
	for (const el of [...groups.children]) if (!wantG.has(el.dataset.group)) { el.querySelectorAll('[data-zone]').forEach(r => loose.appendChild(r)); el.remove(); }
	document.querySelectorAll('#setZones [data-zone]').forEach(r => { if (!wantZ.has(r.dataset.zone)) r.remove(); });
	document.getElementById('pveZoneEmpty').hidden = pve.zones.length > 0 || pve.groups.length > 0;
	let num = 0;
	for (const g of pve.groups) {
		let el = groups.querySelector('[data-group="' + g.id + '"]');
		if (!el) {
			el = document.createElement('section');
			el.className = 'zgroup'; el.dataset.group = g.id;
			el.innerHTML = '<div class="zstep zghead"><button type="button" class="zfold" data-gact="fold"></button><div class="zsent"><span class="zpill">Group</span>' +
				'<input class="zname" data-gf="name" maxlength="40" placeholder="Group name" aria-label="Group name"><span class="w zcount"></span></div>' +
				'<div class="ztools"><button type="button" class="zadd" data-gact="draw" title="Click the center on the map, then the edge">+ Zone</button><button type="button" data-gact="show" title="Show its zones on the map" aria-label="Show group">⌖</button>' +
				'<button type="button" data-gact="del" title="Remove the group (its zones move to No group)" aria-label="Remove group">✕</button></div></div>' +
				'<div class="zgbody"></div><div class="zgempty">No zones in this group yet: + Zone draws one.</div>' +
				'<div class="zstep zjoint"><span class="zgrip"></span><span class="znum"></span><div class="zsent"><span class="zpill">End group</span></div></div>';
			groups.appendChild(el);
		}
		const n = el.querySelector('[data-gf="name"]'), zs = pve.zones.filter(z => z.group === g.id), open = !zClosed.has(String(g.id)), fold = el.querySelector('.zfold');
		if (document.activeElement !== n) n.value = g.name;
		const col = groupColorName(g.id);
		el.querySelectorAll('.zghead .zpill, .zjoint .zpill').forEach(p => { p.className = 'zpill zc-' + col; });
		el.style.setProperty('--zc', ZONE_COLORS[col]);
		el.classList.toggle('closed', !open);
		fold.setAttribute('aria-expanded', open); fold.title = open ? 'Hide the zones inside' : 'Show the zones inside';
		fold.textContent = open ? '▾' : '▸';
		el.querySelector('.zcount').textContent = zs.length === 1 ? '1 zone' : zs.length + ' zones';
		el.querySelector('.zgempty').hidden = zs.length > 0;
		const body = el.querySelector('.zgbody');
		for (const z of zs) { const r = zoneRow(z); if (r.parentNode !== body) body.appendChild(r); r.querySelector('.znum').textContent = ++num; }
	}
	for (const z of pve.zones) if (!z.group) { const r = zoneRow(z); if (r.parentNode !== loose) loose.appendChild(r); r.querySelector('.znum').textContent = ++num; }
	loose.classList.toggle('titled', pve.groups.length > 0 && loose.children.length > 0);
}
function addZoneGroup() {
	savePvE({ groups: [...pve.groups, { id: 0, name: '' }] }).then(() => {
		const g = pve.groups[pve.groups.length - 1], n = g && document.querySelector('#pveZoneGroups [data-group="' + g.id + '"] [data-gf="name"]');
		if (n) { n.focus(); n.select(); }
	});
}
function showZoneArea(zs) {
	if (!zs.length) return;
	closeLiveSettings(); toggleZones(true);
	map.fitBounds([[Math.min(...zs.map(z => z.z - z.radius)), Math.min(...zs.map(z => z.x - z.radius))], [Math.max(...zs.map(z => z.z + z.radius)), Math.max(...zs.map(z => z.x + z.radius))]], { padding: [40, 40] });
}
document.getElementById('setZones').addEventListener('change', e => {
	const t = e.target, row = t.closest('[data-zone]'), grp = t.closest('[data-group]');
	if (t.dataset.zf && row) {
		const f = t.dataset.zf, id = +row.dataset.zone, v = f === 'name' ? t.value.trim() : Number(t.value);
		savePvE({ zones: pve.zones.map(z => z.id === id ? { ...z, [f]: v } : z) });
	} else if (t.dataset.gf && grp) {
		const id = +grp.dataset.group;
		savePvE({ groups: pve.groups.map(g => g.id === id ? { ...g, name: t.value.trim() } : g) });
	}
});
document.getElementById('setZones').addEventListener('click', e => {
	const gb = e.target.closest('[data-gact]');
	if (gb) {
		const id = +gb.closest('[data-group]').dataset.group, act = gb.dataset.gact;
		if (act === 'fold') {
			zClosed.has(String(id)) ? zClosed.delete(String(id)) : zClosed.add(String(id));
			setLayerPref('zoneGroupsClosed', [...zClosed].join(','));
			showZones();
		} else if (act === 'draw') drawPvPZone(id);
		else if (act === 'show') showZoneArea(pve.zones.filter(z => z.group === id));
		else if (act === 'del') savePvE({ groups: pve.groups.filter(g => g.id !== id), zones: pve.zones.map(z => z.group === id ? { ...z, group: 0 } : z) });
		return;
	}
	const b = e.target.closest('[data-zact]'), row = e.target.closest('[data-zone]');
	if (!b || !row) return;
	const id = +row.dataset.zone, z = pve.zones.find(x => x.id === id);
	if (!z) return;
	if (b.dataset.zact === 'del') savePvE({ zones: pve.zones.filter(x => x.id !== id) });
	else if (b.dataset.zact === 'edit') openZoneEdit(id);
	else showZoneArea([z]);
});
// Dragging a zone by its dotted handle onto a group (head, zones or End
// group, open or closed) puts it in that group; onto No group takes it out.
let zDragId = 0;
function zDropTarget(e) {
	const g = e.target.closest('#pveZoneGroups [data-group]');
	if (g) return { el: g, group: +g.dataset.group };
	const l = e.target.closest('#pveZoneList');
	return l ? { el: l, group: 0 } : null;
}
function zDropClear() { document.querySelectorAll('#setZones .zdrop').forEach(x => x.classList.remove('zdrop')); }
const zPanel = document.getElementById('setZones');
zPanel.addEventListener('dragstart', e => {
	const grip = e.target.closest && e.target.closest('.zgrip'), row = grip && grip.closest('[data-zone]');
	if (!row) return;
	zDragId = +row.dataset.zone;
	e.dataTransfer.effectAllowed = 'move';
	e.dataTransfer.setData('text/plain', String(zDragId));
	e.dataTransfer.setDragImage(row, 20, 20);
	row.classList.add('dragging'); zPanel.classList.add('zdragging');
});
zPanel.addEventListener('dragend', () => {
	zDragId = 0; zDropClear(); zPanel.classList.remove('zdragging');
	zPanel.querySelectorAll('.dragging').forEach(x => x.classList.remove('dragging'));
});
zPanel.addEventListener('dragover', e => {
	if (!zDragId) return;
	const t = zDropTarget(e);
	if (!t) { zDropClear(); return; }
	e.preventDefault(); e.dataTransfer.dropEffect = 'move';
	if (!t.el.classList.contains('zdrop')) { zDropClear(); t.el.classList.add('zdrop'); }
});
zPanel.addEventListener('drop', e => {
	const t = zDragId && zDropTarget(e), id = zDragId;
	if (!t) return;
	e.preventDefault(); zDropClear();
	const z = pve.zones.find(x => x.id === id);
	if (z && (z.group || 0) !== t.group) savePvE({ zones: pve.zones.map(x => x.id === id ? { ...x, group: t.group } : x) });
});
// drawPvPZone closes Settings for a drag on the map (view.js), the new zone
// going into group g (0: none); addPvPZone keeps the circle drawn and opens
// Settings again.
let zDrawGroup = 0;
function drawPvPZone(g) { zDrawGroup = g || 0; closeLiveSettings(); setBoxMode(true, 'zone'); }
async function addPvPZone(at, radius) {
	setBoxMode(false);
	const before = new Set(pve.zones.map(z => z.id));
	if (zClosed.delete(String(zDrawGroup))) setLayerPref('zoneGroupsClosed', [...zClosed].join(','));
	await savePvE({ zones: [...pve.zones, { id: 0, name: '', x: at.lng, z: at.lat, radius: radius, buffer: 10, group: zDrawGroup }] });
	toggleZones(true);
	openLiveSettings('zones');
	// The new zone's name, picked out to type over.
	const z = pve.zones.find(x => !before.has(x.id)), n = z && document.querySelector('#setZones [data-zone="' + z.id + '"] [data-zf="name"]');
	if (n) { n.focus(); n.select(); }
}
// drawZones shows the PvP zones on the map: a layer only in mixed mode,
// each zone with its buffer dashed around it.
let zoneLayer = null, zonesOn = layerPref('zones', '1') === '1';
function toggleZones(on) { zonesOn = on == null ? !zonesOn : on; setLayerPref('zones', zonesOn ? '1' : '0'); drawZones(); }
function drawZones() {
	if (!map) return;
	if (!zoneLayer) zoneLayer = L.layerGroup().addTo(map);
	zoneLayer.clearLayers();
	// Outside Hybrid mode the zones don't count: drawn gray, so admins still see them.
	const mixed = pve.mode === 'mixed';
	document.getElementById('zoneBtn').hidden = !pve.zones.length;
	layerButton('zoneBtn', zonesOn, 'PvP Zones', mixed ? 'Show the PvP zones' : 'Show the PvP zones (inactive: PvP/PvE Settings isn\'t on Hybrid)');
	if (!zonesOn) return;
	const skull = mixed ? SKULL_SVG : skullSVG(ZONE_OFF);
	for (const z of pve.zones) {
		const zc = mixed ? zoneColor(z) : ZONE_OFF;
		if (z.buffer > 0) L.circle([z.z, z.x], { radius: z.radius * (1 + z.buffer / 100), color: zc, weight: 1, dashArray: '4 4', fill: false, interactive: false }).addTo(zoneLayer);
		L.circle([z.z, z.x], { radius: z.radius, color: zc, weight: 1.5, fillOpacity: 0.1, interactive: false }).addTo(zoneLayer);
		L.marker([z.z, z.x], { icon: L.divIcon({ className: 'emark', html: skull, iconSize: [0, 0] }), keyboard: false, interactive: false })
			.bindTooltip(z.name, { permanent: true, direction: 'bottom', offset: [0, 10], className: 'zonetip' }).addTo(zoneLayer);
	}
}
// ---- Edit zone: a map of its own (like the cleanup's Map tab). The zone
// stays in the middle: dragging the map moves it; the dot on its edge sizes it.
let zEdit = null, zMap = null, zMapPic = null, zCircle = null, zHandle = null, zOthers = null, zDragged = false;
const ZONE_MIN = 10, ZONE_MAX = 20000;
function openZoneEdit(id) {
	const z = pve.zones.find(x => x.id === id);
	if (!z) return;
	zEdit = { ...z }; zDragged = false;
	closeLiveSettings();
	document.getElementById('zErr').textContent = '';
	document.getElementById('zName').value = z.name;
	document.getElementById('zModal').style.display = 'flex';
	drawZoneEdit();
}
function closeZoneEdit(saved) {
	document.getElementById('zModal').style.display = 'none';
	zEdit = null;
	if (!saved) openLiveSettings('zones');
}
function drawZoneEdit() {
	const el = document.getElementById('zMap');
	if (!zMap) {
		zMap = L.map(el, { crs: L.CRS.Simple, zoomSnap: 0, minZoom: -6, maxZoom: zoomForBar(SCALE_STEPS[0]),
			scrollWheelZoom: false, doubleClickZoom: false, attributionControl: false, boxZoom: false, keyboard: false, zoomControl: false });
		smoothWheel(zMap, el, () => true); // zooms about the middle: the zone stays put
		L.control.zoom({ position: 'bottomright' }).addTo(zMap);
		zOthers = L.layerGroup().addTo(zMap);
		zCircle = L.circle([0, 0], { radius: ZONE_MIN, color: '#f28b82', weight: 2, fillOpacity: 0.12, interactive: false }).addTo(zMap);
		zHandle = L.marker([0, 0], { draggable: true, keyboard: false, icon: L.divIcon({ className: 'zhandle', iconSize: [14, 14] }) }).addTo(zMap);
		zMap.on('dragstart', () => { zDragged = true; });
		zMap.on('move', () => {
			if (!zEdit || !zDragged) return; // opening and zooming keep the spot
			const c = zMap.getCenter(), top = size || Infinity;
			zEdit.x = Math.max(1, Math.min(top, c.lng)); zEdit.z = Math.max(1, Math.min(top, c.lat));
			placeZoneEdit(true);
		});
		zHandle.on('drag', e => { if (!zEdit) return; const p = e.target.getLatLng(); setZoneRadius(Math.hypot(p.lng - zEdit.x, p.lat - zEdit.z), true); });
		zHandle.on('dragend', () => placeZoneEdit(true));
		document.getElementById('zRadius').addEventListener('input', e => { const r = Number(e.target.value); if (zEdit && r >= ZONE_MIN && r <= ZONE_MAX) setZoneRadius(r); });
	}
	zMap.invalidateSize({ pan: false });
	if (zMapPic) { zMapPic.remove(); zMapPic = null; }
	if (pic) {
		const P = placement();
		zMapPic = new PictureLayer({ bounds: [[P.N - P.L, P.W], [P.N, P.W + P.L]] }).addTo(zMap);
		zMapPic.bringToBack();
	}
	zCircle.setStyle({ color: zoneColor(zEdit) });
	zOthers.clearLayers();
	for (const o of pve.zones) if (o.id !== zEdit.id)
		L.circle([o.z, o.x], { radius: o.radius, color: zoneColor(o), weight: 1, dashArray: '4 4', fillOpacity: 0.05, interactive: false })
			.bindTooltip(o.name, { permanent: true, direction: 'center', className: 'zonetip' }).addTo(zOthers);
	const r = zEdit.radius * 1.8;
	zMap.fitBounds([[zEdit.z - r, zEdit.x - r], [zEdit.z + r, zEdit.x + r]], { animate: false });
	placeZoneEdit(false);
}
// placeZoneEdit puts the circle and its dot where zEdit says (moved: keep
// the radius box alone if it's being typed in).
function placeZoneEdit() {
	zCircle.setLatLng([zEdit.z, zEdit.x]).setRadius(zEdit.radius);
	zHandle.setLatLng([zEdit.z, zEdit.x + zEdit.radius]);
	const ri = document.getElementById('zRadius');
	if (document.activeElement !== ri) ri.value = Math.round(zEdit.radius);
	document.getElementById('zWhere').textContent = Math.round(zEdit.radius) + ' m · ' + grid(zEdit.x, zEdit.z);
}
function setZoneRadius(r, dragging) {
	zEdit.radius = Math.round(Math.max(ZONE_MIN, Math.min(ZONE_MAX, r)));
	zCircle.setRadius(zEdit.radius);
	if (!dragging) zHandle.setLatLng([zEdit.z, zEdit.x + zEdit.radius]);
	const ri = document.getElementById('zRadius');
	if (document.activeElement !== ri) ri.value = zEdit.radius;
	document.getElementById('zWhere').textContent = zEdit.radius + ' m · ' + grid(zEdit.x, zEdit.z);
}
async function saveZoneEdit() {
	if (!zEdit) return;
	const err = document.getElementById('zErr'), r = Number(document.getElementById('zRadius').value);
	if (!(r >= ZONE_MIN && r <= ZONE_MAX)) { err.textContent = 'The radius is 10 to 20000 m.'; return; }
	const z = { ...zEdit, radius: Math.round(r), name: document.getElementById('zName').value.trim() };
	try {
		const next = { ...pve, zones: pve.zones.map(x => x.id === z.id ? z : x) };
		pve = await api('POST', '/api/mod/pve', next);
	} catch (e) { err.textContent = e.message; return; }
	closeZoneEdit(true);
	openLiveSettings('zones');
	showPvE();
}

async function loadPvE() {
	try { pve = await api('GET', '/api/mod/pve'); pveLoaded = true; showPvE(); } catch (e) { }
}
// pveLoaded: nothing is saved before the settings have loaded, so a change
// made too soon can't save the page's empty defaults over the zones.
let pveLoaded = false;
async function savePvE(change) {
	const err = document.getElementById('setErr'), m = document.getElementById('pveBan');
	const next = { ...pve, punish: [...pve.punish], zones: [...pve.zones], mode: document.getElementById('pveMode').value, ...change, reason: document.getElementById('pveReason').value.trim() };
	const mins = Number(m.value);
	if (!Number.isInteger(mins) || mins < 0 || mins > 525600) { m.classList.add('bad'); err.textContent = 'Ban minutes are 0 (permanent) to 525600.'; return; }
	next.banMinutes = mins;
	if (!pveLoaded) { err.textContent = 'Still loading the settings; try again in a moment.'; showPvE(); return; }
	err.textContent = '';
	try { pve = await api('POST', '/api/mod/pve', next); }
	catch (e) { err.textContent = e.message; }
	showPvE(); // a failed save puts the fields back
}
document.getElementById('setModal').addEventListener('change', e => {
	const c = e.target;
	if (c.dataset.pveflag) savePvE({ [c.dataset.pveflag]: c.checked });
	if (c.dataset.punish) { const k = c.dataset.punish; savePvE({ punish: c.checked ? [...pve.punish.filter(x => x !== k), k] : pve.punish.filter(x => x !== k) }); }
});
let setTab = 'raid';
function showSetTab(t) {
	setTab = t;
	document.querySelectorAll('#setTabs [data-stab]').forEach(b => { const on = b.dataset.stab === t; b.classList.toggle('on', on); b.setAttribute('aria-selected', on); });
	document.getElementById('setRaid').hidden = t !== 'raid';
	document.getElementById('setPvE').hidden = t !== 'pve';
	document.getElementById('setZones').hidden = t !== 'zones';
	document.getElementById('zoneFoot').hidden = t !== 'zones';
}
document.getElementById('setTabs').addEventListener('click', e => { const b = e.target.closest('[data-stab]'); if (b) showSetTab(b.dataset.stab); });

function openLiveSettings(tab) {
	document.getElementById('setErr').textContent = '';
	showRaid(); loadRaid(); showPvE(); loadPvE(); showSetTab(tab === 'pve' || (tab === 'zones' && pve.mode === 'mixed') ? tab : 'raid');
	document.getElementById('setModal').style.display = 'flex';
}
function closeLiveSettings() { document.getElementById('setModal').style.display = 'none'; }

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
const DIALOGS = [['cModal', closeCleanup], ['sModal', closeSpawnAt], ['vModal', closeVehicleInfo], ['rModal', closeRestore], ['gModal', closeGroupInfo], ['wModal', closeWorld], ['setModal', closeLiveSettings], ['zModal', () => closeZoneEdit()], ['pModal', closePlayer]];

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
loadPvE(); // the PvP zones on the map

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

// Players, predators, occupied vehicles, placed objects, events and deaths
// (and so the layer counts) refresh every second, like the mod's sync to
// ReCON; the full vehicle list every 10 s.
let lastVeh = Date.now();
setInterval(() => {
	poll(); loadCrewVehicles(); loadPredators(); loadPlaced(); loadEvents(); loadDeaths();
	if (Date.now() - lastVeh >= 9950) { lastVeh = Date.now(); loadVehicles(); }
}, 1000);

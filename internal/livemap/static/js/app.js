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
let pve = { mode: 'off', punish: [], always: '', teleport: false, bleed: false, hitWarnings: false, reason: '', banMinutes: 0, zones: [], groups: [], zoneNotices: false,
	dmZones: [], dmGroups: [], kothZones: [], kothGroups: [], ctfZones: [], ctfGroups: [], dmRandom: false, dmMatchMins: 15, dmBreakSecs: 30, dmJoinSecs: 5 };
// gmOn: whether an arena game is on (deathmatch, king of the hill or capture
// the flag, gamemode.go). They share the arenas, loadouts and match times.
const GM_MODES = ['deathmatch', 'koth', 'ctf'];
function gmOn() { return GM_MODES.includes(pve.mode); }
// GM_KEYS: each game's own zones and groups (gamemode.go's gmSet), so
// switching between games keeps every game's arenas.
const GM_KEYS = { deathmatch: ['dmZones', 'dmGroups'], koth: ['kothZones', 'kothGroups'], ctf: ['ctfZones', 'ctfGroups'] };
// dmStat is the deathmatch in play, as gamemode.go last said (GET /api/mod/gm).
let dmStat = { group: 0, name: '', phase: '', left: 0, scores: [], winner: '', loadouts: [] };
// zSet is the zones the Zones tab and the map show: deathmatch's own in
// Deathmatch mode, else Hybrid's (zk and gk: their keys in the settings).
function zSet() {
	const k = GM_KEYS[pve.mode];
	return k ? { zones: pve[k[0]] || [], groups: pve[k[1]] || [], zk: k[0], gk: k[1], dm: true }
		: { zones: pve.zones, groups: pve.groups, zk: 'zones', gk: 'groups', dm: false };
}
const PVE_MODE_TEXT = { off: 'PvP is allowed everywhere; nothing here acts.', strict: 'PvE everywhere: acts when a player hurts or kills another player.', mixed: 'PvE, except inside the PvP zones (PvP Zones tab).',
	deathmatch: 'Timed matches, one arena (zone group) at a time: the most kills wins. Draw arenas in the Zones tab.',
	koth: 'King of the Hill: timed matches, one arena at a time. Whoever spends the longest alive in its zones wins.',
	ctf: 'Capture the Flag: a flag pole stands at each of the arena\'s flag points. The first player to raise a flag on one wins.' };
function showPvE() {
	document.querySelectorAll('#setModal input[data-pveflag]').forEach(c => { c.checked = !!pve[c.dataset.pveflag]; });
	document.querySelectorAll('#setModal input[data-punish]').forEach(c => { c.checked = pve.punish.includes(c.dataset.punish); });
	// Mode is Default, PvE Mode or a game; PvE Mode picks PvE Only or Hybrid
	// in the next menu, and Hybrid its PvP rule in the one after.
	const pveOn = pve.mode === 'strict' || pve.mode === 'mixed', mk = document.getElementById('pveKind');
	document.getElementById('pveMode').value = pveOn ? 'pve' : pve.mode;
	mk.hidden = !pveOn;
	if (pveOn && document.activeElement !== mk) mk.value = pve.mode;
	const pr = document.getElementById('pvpRule');
	pr.hidden = pve.mode !== 'mixed';
	if (document.activeElement !== pr) pr.value = pve.pvpRule || 'strict';
	document.getElementById('pveModeText').textContent = pve.mode === 'mixed' && !pve.zones.length ? 'No PvP zones yet, so it acts as PvE Only until one is drawn.' : PVE_MODE_TEXT[pve.mode] || '';
	const dmOn = gmOn(), ctf = pve.mode === 'ctf', zonesOn = pve.mode !== 'off'; // Zones: every mode but Default
	document.getElementById('zonesTab').hidden = !zonesOn;
	document.getElementById('raidTab').hidden = dmOn; // base raids aren't part of the arena games
	if (dmOn && setTab === 'raid') showSetTab('pve');
	document.getElementById('setPvE').classList.toggle('dm', dmOn);
	document.getElementById('setPvE').classList.toggle('off', pve.mode === 'off'); // Default: nothing acts, so only the Mode card
	if (!zonesOn && setTab === 'zones') showSetTab('pve');
	document.getElementById('zoneHint').textContent = dmOn ? 'Each group is an arena: its zones are the play area' + (pve.mode === 'koth' ? ' and the hill' : '') + ', and + Spawn places where players are put in.' + (ctf ? ' + Flag places a flag pole.' : '')
		: 'PvP is allowed when both players engaging in combat are within a designated PvP zone, and the buffer radius, if enabled.';
	document.getElementById('zoneEmptyText').textContent = dmOn ? 'No arenas yet: + Add group, then draw its zones and place its spawn points.' : 'No zones yet: Hybrid acts as PvE Only.';
	document.getElementById('zoneNoticeOpt').hidden = dmOn;
	showDM();
	// On Kill: a hint with Punish but none checked, the reason with Kick or
	// Ban, the duration with Ban.
	const al = document.getElementById('pveAlways');
	if (document.activeElement !== al) al.value = pve.always || '';
	document.getElementById('pvePunishNone').hidden = pve.always !== 'punish' || pve.punish.length > 0;
	document.querySelector('#setPvE .pv-pun').hidden = pve.always !== 'punish';
	document.getElementById('setPvE').classList.toggle('nopun', pve.always !== 'punish');
	document.getElementById('pveKickBan').hidden = pve.always !== 'kick' && pve.always !== 'ban';
	document.getElementById('pveBanRow').hidden = pve.always !== 'ban';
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
function zoneColorName(z) { return z && z.group && zSet().groups.some(x => x.id === z.group) ? groupColorName(z.group) : 'red'; }
function zoneColor(z) { return ZONE_COLORS[zoneColorName(z)]; }
// Groups open this visit (each visit starts with every group closed).
const zOpen = new Set();
// zLocked: whether group id is locked (its zones, points and name can't change).
function zLocked(id) { const g = id && zSet().groups.find(x => x.id === id); return !!(g && g.locked); }
function zoneRow(z) {
	let row = document.querySelector('#setZones [data-zone="' + z.id + '"]');
	if (!row) {
		row = document.createElement('div');
		row.className = 'zstep'; row.dataset.zone = z.id;
		row.innerHTML = '<span class="zgrip" draggable="true" title="Drag into a group" aria-hidden="true"></span><span class="znum"></span><div class="zsent"><span class="zpill">Zone</span>' +
			'<input class="zname" data-zf="name" maxlength="40" placeholder="Zone name" aria-label="Zone name" title="The zone\'s name, shown on the map and in the enter and leave popups">' +
			'<span class="w">radius</span><span class="unit"><input type="number" data-zf="radius" min="10" max="20000" step="5" aria-label="Radius in meters"><span>m</span></span>' +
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
	const wantG = new Set(zSet().groups.map(g => String(g.id))), wantZ = new Set(zSet().zones.map(z => String(z.id)));
	for (const el of [...groups.children]) if (!wantG.has(el.dataset.group)) { el.querySelectorAll('[data-zone]').forEach(r => loose.appendChild(r)); el.remove(); }
	document.querySelectorAll('#setZones [data-zone]').forEach(r => { if (!wantZ.has(r.dataset.zone)) r.remove(); });
	document.getElementById('pveZoneEmpty').hidden = zSet().zones.length > 0 || zSet().groups.length > 0;
	document.getElementById('zoneDrawBtn').hidden = zSet().dm; // a deathmatch zone needs its arena: each group's + Zone
	let num = 0;
	for (const g of zSet().groups) {
		let el = groups.querySelector('[data-group="' + g.id + '"]');
		if (!el) {
			el = document.createElement('section');
			el.className = 'zgroup'; el.dataset.group = g.id;
			el.innerHTML = '<div class="zstep zghead"><button type="button" class="zfold" data-gact="fold"></button><div class="zsent"><span class="zpill">Group</span>' +
				'<input class="zname" data-gf="name" maxlength="40" placeholder="Group name" aria-label="Group name"><span class="w zcount"></span></div>' +
				'<div class="ztools"><button type="button" class="zadd" data-gact="draw" title="Click the center on the map, then the edge">+ Zone</button><button type="button" class="zadd zaddsp" data-gact="spawn" title="Click the map where players are put in">+ Spawn</button>' +
				'<button type="button" class="zadd zaddfl" data-gact="flag" title="Click the map where a flag pole stands">+ Flag</button>' +
				'<button type="button" data-gact="lock"></button><button type="button" data-gact="del" title="Remove the group (its zones move to No group)" aria-label="Remove group">✕</button></div></div>' +
				'<div class="zgbody"></div><div class="zgspawns"></div><div class="zgflags"></div><div class="zgempty">No zones in this group yet: + Zone draws one.</div>' +
				'<div class="zstep zjoint"><span class="zgrip"></span><span class="znum"></span><div class="zsent"><span class="zpill">End group</span></div></div>';
			groups.appendChild(el);
		}
		const n = el.querySelector('[data-gf="name"]'), zs = zSet().zones.filter(z => z.group === g.id), open = zOpen.has(String(g.id)), fold = el.querySelector('.zfold');
		if (document.activeElement !== n) n.value = g.name;
		const dm = zSet().dm;
		const ctf = dm && pve.mode === 'ctf';
		el.querySelector('[data-gact="spawn"]').hidden = !dm;
		el.querySelector('[data-gact="flag"]').hidden = !ctf;
		showSpawns(el.querySelector('.zgspawns'), g, dm ? g.spawns || [] : [], 'spawns');
		showSpawns(el.querySelector('.zgflags'), g, ctf ? g.flags || [] : [], 'flags');
		const col = groupColorName(g.id);
		el.querySelectorAll('.zghead .zpill, .zjoint .zpill').forEach(p => { p.className = 'zpill zc-' + col; });
		el.style.setProperty('--zc', ZONE_COLORS[col]);
		el.classList.toggle('closed', !open);
		fold.setAttribute('aria-expanded', open); fold.title = open ? 'Hide the zones inside' : 'Show the zones inside';
		fold.textContent = open ? '▾' : '▸';
		el.querySelector('.zcount').textContent = zs.length === 1 ? '1 zone' : zs.length + ' zones';
		el.querySelector('.zgempty').hidden = zs.length > 0 || (dm && ((g.spawns || []).length > 0 || (ctf && (g.flags || []).length > 0)));
		const body = el.querySelector('.zgbody');
		for (const z of zs) { const r = zoneRow(z); if (r.parentNode !== body) body.appendChild(r); r.querySelector('.znum').textContent = ++num; }
		zLockShow(el, !!g.locked);
	}
	for (const z of zSet().zones) if (!z.group) { const r = zoneRow(z); if (r.parentNode !== loose) loose.appendChild(r); r.querySelector('.znum').textContent = ++num; zLockShow(r, false); }
	loose.classList.toggle('titled', zSet().groups.length > 0 && loose.children.length > 0);
}
// zLockShow sets a group's lock (or, for a loose zone row, clears it): the
// lock button, and every field and button that changes it turned off (folds,
// ⌖ and the lock stay).
function zLockShow(el, on) {
	el.classList.toggle('zlocked', on);
	const lb = el.querySelector('[data-gact="lock"]');
	if (lb) {
		lb.textContent = on ? '🔒' : '🔓';
		lb.title = on ? 'Locked: click to unlock the group for edits' : 'Lock the group so it can\'t be changed by mistake';
		lb.setAttribute('aria-label', on ? 'Unlock group' : 'Lock group');
		lb.setAttribute('aria-pressed', on ? 'true' : 'false');
	}
	el.querySelectorAll('input, [data-gact="draw"], [data-gact="spawn"], [data-gact="flag"], [data-gact="del"], [data-zact="edit"], [data-zact="del"], [data-sact="del"]').forEach(x => { x.disabled = on; });
	el.querySelectorAll('[data-zone] .zgrip').forEach(x => { x.draggable = !on; });
}
// showSpawns patches an arena's spawn points or (kind 'flags', capture the
// flag) its flag points: a sub-section that folds open and closed (closed by
// default, each visit), its rows patched by index.
const spOpen = new Set();
const spKey = (g, kind) => (kind === 'flags' ? 'f' : '') + g;
function showSpawns(box, g, list, kind) {
	const flags = kind === 'flags', what = flags ? 'flag points' : 'spawn points';
	box.hidden = !list.length;
	box.dataset.pkind = kind;
	if (!box.firstChild) box.innerHTML = '<div class="zstep zsphead"><button type="button" class="zfold" data-gact="spfold"></button><div class="zsent"><span class="zpill zc-mint">' + (flags ? 'Flag points' : 'Spawn points') + '</span><span class="w zcount"></span></div></div><div class="zsplist"></div>';
	const open = spOpen.has(spKey(g.id, kind)), fold = box.querySelector('.zfold'), rows = box.querySelector('.zsplist');
	box.classList.toggle('closed', !open);
	fold.textContent = open ? '▾' : '▸'; fold.setAttribute('aria-expanded', open); fold.title = open ? 'Hide the ' + what : 'Show the ' + what;
	box.querySelector('.zcount').textContent = list.length === 1 ? '1 point' : list.length + ' points';
	while (rows.children.length > list.length) rows.lastChild.remove();
	list.forEach((p, i) => {
		let r = rows.children[i];
		if (!r) {
			r = document.createElement('div');
			r.className = 'zstep zsp'; r.dataset.spawn = i;
			r.innerHTML = '<span class="zgrip"></span><span class="znum zspplus">' + (flags ? '⚑' : '+') + '</span><div class="zsent"><span class="w zxy"></span></div>' +
				'<div class="ztools"><button type="button" data-sact="show" title="Show it on the map" aria-label="Show point">⌖</button><button type="button" data-sact="del" title="Remove" aria-label="Remove point">✕</button></div>';
			rows.appendChild(r);
		}
		r.querySelector('.zxy').textContent = (i + 1) + '.  ' + Math.round(p.x) + ' / ' + Math.round(p.z);
	});
}
function setSpawnsOpen(key, open) {
	open ? spOpen.add(key) : spOpen.delete(key);
}
// Spawn points: + Spawn closes Settings for a click on the map (view.js),
// placeSpawn saves it there and opens Settings again.
// + Flag places a flag point the same way (kind 'flags').
let spawnGroup = 0, spawnKind = 'spawns';
function addSpawn(g, kind) { spawnGroup = g; spawnKind = kind || 'spawns'; closeLiveSettings(); stopZoneEdit(); setBoxMode(true, spawnKind === 'flags' ? 'flag' : 'spawn'); }
async function placeSpawn(at) {
	setBoxMode(false);
	const g = spawnGroup, kind = spawnKind, set = zSet();
	if (!set.dm || !set.groups.some(x => x.id === g) || zLocked(g)) return;
	zOpen.add(String(g));
	setSpawnsOpen(spKey(g, kind), true);
	await saveSpawns(g, l => [...l, { x: at.lng, z: at.lat }], kind);
	toggleZones(true);
	openLiveSettings('zones');
}
function saveSpawns(g, f, kind) {
	const k = kind || 'spawns';
	const set = zSet();
	return savePvE({ [set.gk]: set.groups.map(x => x.id === g ? { ...x, [k]: f(x[k] || []) } : x) });
}
function addZoneGroup() {
	savePvE({ [zSet().gk]: [...zSet().groups, { id: 0, name: '' }] }).then(() => {
		const g = zSet().groups[zSet().groups.length - 1], n = g && document.querySelector('#pveZoneGroups [data-group="' + g.id + '"] [data-gf="name"]');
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
		const f = t.dataset.zf, id = +row.dataset.zone, v = f === 'name' ? t.value.trim() : f === 'radius' ? snap5(Number(t.value)) : Number(t.value);
		savePvE({ [zSet().zk]: zSet().zones.map(z => z.id === id ? { ...z, [f]: v } : z) });
	} else if (t.dataset.gf && grp) {
		const id = +grp.dataset.group, f = t.dataset.gf;
		savePvE({ [zSet().gk]: zSet().groups.map(g => g.id === id ? { ...g, [f]: t.value.trim() } : g) });
	}
});
document.getElementById('setZones').addEventListener('click', e => {
	const gb = e.target.closest('[data-gact]');
	if (gb) {
		const id = +gb.closest('[data-group]').dataset.group, act = gb.dataset.gact;
		if (act === 'fold') {
			zOpen.has(String(id)) ? zOpen.delete(String(id)) : zOpen.add(String(id));
			showZones();
		} else if (act === 'lock') savePvE({ [zSet().gk]: zSet().groups.map(g => g.id === id ? { ...g, locked: !g.locked } : g) });
		else if (act === 'spfold') { const key = spKey(id, gb.closest('[data-pkind]').dataset.pkind); setSpawnsOpen(key, !spOpen.has(key)); showZones(); }
		else if (zLocked(id)) return;
		else if (act === 'draw') drawPvPZone(id);
		else if (act === 'spawn') addSpawn(id, 'spawns');
		else if (act === 'flag') addSpawn(id, 'flags');
		else if (act === 'del') savePvE({ [zSet().gk]: zSet().groups.filter(g => g.id !== id), [zSet().zk]: zSet().zones.map(z => z.group === id ? { ...z, group: 0 } : z) });
		return;
	}
	const sb = e.target.closest('[data-sact]');
	if (sb) {
		const gid = +sb.closest('[data-group]').dataset.group, i = +sb.closest('[data-spawn]').dataset.spawn, kind = sb.closest('[data-pkind]').dataset.pkind;
		const g = zSet().groups.find(x => x.id === gid), p = g && (g[kind] || [])[i];
		if (!p) return;
		if (sb.dataset.sact === 'del' && zLocked(gid)) return;
		if (sb.dataset.sact === 'del') saveSpawns(gid, l => l.filter((_, j) => j !== i), kind);
		else { closeLiveSettings(); toggleZones(true); map.setView([p.z, p.x], Math.max(map.getZoom(), map.getMaxZoom() - 2)); }
		return;
	}
	const b = e.target.closest('[data-zact]'), row = e.target.closest('[data-zone]');
	if (!b || !row) return;
	const id = +row.dataset.zone, z = zSet().zones.find(x => x.id === id);
	if (!z) return;
	if (b.dataset.zact !== 'show' && zLocked(z.group)) return;
	if (b.dataset.zact === 'del') savePvE({ [zSet().zk]: zSet().zones.filter(x => x.id !== id) });
	else if (b.dataset.zact === 'edit') openZoneEdit(id);
	else showZoneArea([z]);
});
// Dragging a zone by its dotted handle onto a group (head, zones or End
// group, open or closed) puts it in that group; onto No group takes it out;
// onto another zone puts it above or below that one (in its group).
let zDragId = 0;
function zDropTarget(e) {
	const row = e.target.closest('#setZones [data-zone]');
	if (row && +row.dataset.zone !== zDragId) {
		const z = zSet().zones.find(x => x.id === +row.dataset.zone), b = row.getBoundingClientRect();
		if (!z || zLocked(z.group)) return null;
		return { el: row, group: z.group || 0, at: z.id, after: e.clientY > b.top + b.height / 2 };
	}
	const g = e.target.closest('#pveZoneGroups [data-group]');
	if (g) return zLocked(+g.dataset.group) ? null : { el: g, group: +g.dataset.group };
	const l = e.target.closest('#pveZoneList');
	return l ? { el: l, group: 0 } : null;
}
function zDropClear() { document.querySelectorAll('#setZones .zdrop, #setZones .zdropafter').forEach(x => x.classList.remove('zdrop', 'zdropafter')); }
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
	if (!t.el.classList.contains('zdrop') || t.el.classList.contains('zdropafter') !== !!t.after) { zDropClear(); t.el.classList.add('zdrop'); t.el.classList.toggle('zdropafter', !!t.after); }
});
zPanel.addEventListener('drop', e => {
	const t = zDragId && zDropTarget(e), id = zDragId;
	if (!t) return;
	e.preventDefault(); zDropClear();
	const z = zSet().zones.find(x => x.id === id);
	if (z && t.at) {
		const rest = zSet().zones.filter(x => x.id !== id), i = rest.findIndex(x => x.id === t.at) + (t.after ? 1 : 0);
		rest.splice(i, 0, { ...z, group: t.group });
		savePvE({ [zSet().zk]: rest });
	} else if (z && (z.group || 0) !== t.group) savePvE({ [zSet().zk]: zSet().zones.map(x => x.id === id ? { ...x, group: t.group } : x) });
});
// drawPvPZone closes Settings for a drag on the map (view.js), the new zone
// going into group g (0: none); addPvPZone keeps the circle drawn and opens
// Settings again.
let zDrawGroup = 0;
function drawPvPZone(g) { zDrawGroup = g || 0; closeLiveSettings(); setBoxMode(true, 'zone'); }
async function addPvPZone(at, radius) {
	setBoxMode(false);
	const before = new Set(zSet().zones.map(z => z.id));
	if (zDrawGroup) zOpen.add(String(zDrawGroup));
	await savePvE({ [zSet().zk]: [...zSet().zones, { id: 0, name: '', x: at.lng, z: at.lat, radius: radius, buffer: 10, group: zDrawGroup }] });
	toggleZones(true);
	openLiveSettings('zones');
	// The new zone's name, picked out to type over.
	const z = zSet().zones.find(x => !before.has(x.id)), n = z && document.querySelector('#setZones [data-zone="' + z.id + '"] [data-zf="name"]');
	if (n) { n.focus(); n.select(); }
}
// drawZones shows the zones on the map: Hybrid's (gray outside Hybrid), or
// in Deathmatch its arenas (gray but the one in play) with their spawn
// points, each zone with its buffer dashed around it.
let zoneLayer = null, zonesOn = layerPref('zones', '1') === '1';
function toggleZones(on) { zonesOn = on == null ? !zonesOn : on; setLayerPref('zones', zonesOn ? '1' : '0'); drawZones(); }
const SPAWN_SVG = '<svg width="22" height="22" viewBox="0 0 22 22" aria-hidden="true"><circle cx="11" cy="11" r="10" fill="#a8dab5" stroke="#0d652d"/>' +
	'<path d="M11 5.5v11M5.5 11h11" stroke="#188038" stroke-width="3" stroke-linecap="round"/></svg>';
// A capture the flag flag point: a flag on a mint bubble, like a spawn point.
const FLAG_SVG = '<svg width="22" height="22" viewBox="0 0 22 22" aria-hidden="true"><circle cx="11" cy="11" r="10" fill="#a8dab5" stroke="#0d652d"/>' +
	'<path d="M8 17V5" stroke="#0d652d" stroke-width="2" stroke-linecap="round"/><path d="M8.5 5.5h7l-2 2.75 2 2.75h-7z" fill="#188038"/></svg>';
// pointsOf: an arena's spawn points and (capture the flag) flag points, as
// [kind, list] for the map.
function pointsOf(g) { return pve.mode === 'ctf' ? [['spawns', g.spawns || []], ['flags', g.flags || []]] : [['spawns', g.spawns || []]]; }
function drawZones() {
	if (!map) return;
	if (!zoneLayer) zoneLayer = L.layerGroup().addTo(map);
	zoneLayer.clearLayers();
	const set = zSet(), mixed = pve.mode === 'mixed';
	const has = set.zones.length > 0 || set.groups.some(g => pointsOf(g).some(([, l]) => l.length > 0));
	document.getElementById('zoneBtn').hidden = !has && !gasList.length;
	layerButton('zoneBtn', zonesOn, set.dm ? 'Arenas' : 'PvP Zones', set.dm ? 'Show the deathmatch arenas' : mixed ? 'Show the PvP zones' : 'Show the PvP zones (inactive: PvP/PvE Settings isn\'t on Hybrid)');
	const pen = document.getElementById('zEditBtn');
	if (pen) {
		pen.hidden = !has && !gasList.length; // gas zones move and go in the trash here too
		pen.classList.toggle('on', zEditAll); pen.setAttribute('aria-pressed', zEditAll ? 'true' : 'false');
		pen.title = zEditAll ? 'Lock the zones in place (Esc)' : 'Unlock the zones to move and resize them on the map';
	}
	const bin = document.getElementById('spTrash');
	if (bin) { bin.hidden = !((zEditAll && (set.zones.length || gasList.length || set.dm && set.groups.some(g => pointsOf(g).some(([, l]) => l.length)))) || zEditId); bin.classList.remove('hot'); }
	if (!zonesOn) { stopZoneEdit(); return; }
	const live = z => set.dm ? z.group === dmStat.group : mixed, zEditAllNow = zEditAll;
	const colorOf = z => live(z) ? zoneColor(z) : ZONE_OFF;
	const editing = z => (zEditAll || z.id === zEditId) && !zLocked(z.group);
	for (const z of set.zones) {
		const zc = colorOf(z), ed = editing(z);
		const ring = z.buffer > 0 ? L.circle([z.z, z.x], { radius: z.radius * (1 + z.buffer / 100), color: zc, weight: 1, dashArray: '4 4', fill: false, interactive: false }).addTo(zoneLayer) : null;
		const circle = L.circle([z.z, z.x], { radius: z.radius, color: zc, weight: ed ? 2.5 : 1.5, fillOpacity: ed ? 0.18 : 0.1, interactive: false }).addTo(zoneLayer);
		const mark = L.marker([z.z, z.x], { icon: L.divIcon({ className: 'emark' + (ed ? ' zgrab' : ''), html: live(z) ? SKULL_SVG : skullSVG(ZONE_OFF), iconSize: [0, 0] }), keyboard: false, interactive: ed, draggable: ed, zIndexOffset: ed ? 1000 : 0 })
			.bindTooltip(z.name, { permanent: true, direction: 'bottom', offset: [0, 10], className: 'zonetip' }).addTo(zoneLayer);
		if (ed) zoneEditLayers(z, circle, ring, mark);
	}
	if (set.dm) for (const g of set.groups) for (const [kind, list] of pointsOf(g)) list.forEach((p, i) => {
		const flag = kind === 'flags', zEditAll = zEditAllNow && !g.locked;
		// A spawn point's dashed line to the center of its arena zone it's
		// nearest (by buffered edge, as the server picks): the way a player faces.
		const gz = flag ? [] : set.zones.filter(z => z.group === g.id);
		const nearZone = (x, zz) => gz.reduce((b, z) => { const d = Math.hypot(x - z.x, zz - z.z) - z.radius * (1 + (z.buffer || 0) / 100); return !b || d < b.d ? { z, d } : b; }, null);
		const nz = nearZone(p.x, p.z);
		const line = nz && L.polyline([[p.z, p.x], [nz.z.z, nz.z.x]], { color: '#9aa0a6', weight: 1.5, opacity: 0.8, dashArray: '6 6', interactive: false }).addTo(zoneLayer);
		const m = L.marker([p.z, p.x], { icon: L.divIcon({ className: 'spmark' + (g.id === dmStat.group ? '' : ' off') + (zEditAll ? ' zgrab' : ''), html: flag ? FLAG_SVG : SPAWN_SVG, iconSize: [0, 0] }),
			keyboard: false, interactive: zEditAll, draggable: zEditAll, zIndexOffset: zEditAll ? 900 : 0, title: g.name + (flag ? ': flag point' : ': spawn point') }).addTo(zoneLayer);
		if (zEditAll) {
			m.on('drag', () => {
				document.getElementById('spTrash').classList.toggle('hot', overTrash(m));
				const ll = m.getLatLng(), n = line && nearZone(ll.lng, ll.lat);
				if (n) line.setLatLngs([ll, [n.z.z, n.z.x]]);
			});
			m.on('dragend', e => {
				const ll = e.target.getLatLng(), drop = overTrash(m);
				saveSpawns(g.id, l => drop ? l.filter((_, j) => j !== i) : l.map((q, j) => j === i ? { x: ll.lng, z: ll.lat } : q), kind);
			});
		}
	});
	// Editing: ReCON's gas zones drag to move (placed again there) or onto
	// the trash can to remove.
	if (zEditAll) for (const gz of gasList) {
		const c = L.circle([gz.z, gz.x], { radius: gz.radius, color: gasUp(gz.tag) ? GAS_PLACED : GAS_OFF, weight: 2, dashArray: '5 4', fillOpacity: 0.12, interactive: false }).addTo(zoneLayer);
		const m = L.marker([gz.z, gz.x], { icon: L.divIcon({ className: 'emark zgrab', html: bioSVG(gasUp(gz.tag) ? GAS_PLACED : GAS_OFF), iconSize: [0, 0] }), keyboard: false, draggable: true, zIndexOffset: 950, title: (gz.name || 'Gas zone') + ': drag to move, or onto the trash to remove' }).addTo(zoneLayer);
		// The white dot on its edge resizes it, as a zone's does.
		const h = L.marker([gz.z, gz.x + gz.radius], { draggable: true, keyboard: false, zIndexOffset: 1000, icon: L.divIcon({ className: 'zhandle', iconSize: [14, 14] }), title: 'Drag to resize' }).addTo(zoneLayer);
		const tip = r => (gz.name || 'Gas zone') + ' · ' + r + ' m';
		m.bindTooltip(tip(gz.radius), { permanent: true, direction: 'bottom', offset: [0, 10], className: 'zonetip' });
		h.on('drag', () => {
			const cc = c.getLatLng(), p = h.getLatLng(), r = snap5(Math.max(10, Math.min(2000, Math.hypot(p.lng - cc.lng, p.lat - cc.lat))));
			c.setRadius(r); m.setTooltipContent(tip(r));
		});
		h.on('dragend', async () => { try { await api('PATCH', '/api/mod/gas/' + gz.tag, { radius: Math.round(c.getRadius()) }); } catch (err) { } loadGas(); });
		m.on('drag', () => { const p = m.getLatLng(); c.setLatLng(p); h.setLatLng([p.lat, p.lng + c.getRadius()]); document.getElementById('spTrash').classList.toggle('hot', overTrash(m)); });
		m.on('dragend', async () => {
			const ll = m.getLatLng();
			try {
				if (overTrash(m)) await api('DELETE', '/api/mod/gas/' + gz.tag);
				else await api('PATCH', '/api/mod/gas/' + gz.tag, { x: ll.lng, z: ll.lat });
			} catch (err) { }
			loadGas();
		});
	}
}
// overTrash: whether marker m (a spawn point or a zone's skull) is over the
// trash can, shown while editing.
function overTrash(m) {
	const bin = document.getElementById('spTrash');
	if (!bin || bin.hidden) return false;
	const p = map.latLngToContainerPoint(m.getLatLng()), c = map.getContainer().getBoundingClientRect(), r = bin.getBoundingClientRect();
	const x = c.left + p.x, y = c.top + p.y, pad = 6;
	return x >= r.left - pad && x <= r.right + pad && y >= r.top - pad && y <= r.bottom + pad;
}
// ---- Edit zones, on the big map: Settings closes and its skull drags to
// move a zone and the white dot on its edge to resize it (each drop saves).
// One zone (✎ on its row: the map goes to it) or, with the pencil under
// Search, every zone and spawn point. The status at the top of the map (or
// Esc) stops editing, locking them in place.
let zEditId = 0, zEditAll = false;
const ZONE_MIN = 10, ZONE_MAX = 20000;
function openZoneEdit(id) {
	const z = zSet().zones.find(x => x.id === id);
	if (!z) return;
	closeLiveSettings();
	if (boxMode) setBoxMode(false);
	zEditId = id; zEditAll = false;
	toggleZones(true); // draws it editable
	const r = z.radius * (1 + (z.buffer || 0) / 100) * 1.4;
	map.fitBounds([[z.z - r, z.x - r], [z.z + r, z.x + r]]);
	zoneEditBar();
}
function toggleZoneEditAll() {
	if (zEditAll) { stopZoneEdit(); return; }
	closeLiveSettings();
	if (boxMode) setBoxMode(false);
	zEditId = 0; zEditAll = true;
	toggleZones(true);
	zoneEditBar();
	loadGas();
	drawEvents();
}
function stopZoneEdit() {
	if (!zEditId && !zEditAll) return;
	zEditId = 0; zEditAll = false;
	zoneEditBar();
	drawZones();
	drawEvents();
}
function zoneEditBar() {
	const m = document.getElementById('modeBtn'), z = zEditId && zSet().zones.find(x => x.id === zEditId);
	if (zEditId && !z) { zEditId = 0; } // removed meanwhile
	if (zEditAll) { m.hidden = false; m.textContent = 'Edit Zones ✕'; m.title = 'Stop editing: the zones stay where they are (Esc)'; }
	else if (z) { m.hidden = false; m.textContent = 'Edit Zone ' + z.name + ' ✕'; m.title = 'Stop editing: the zone stays where it is (Esc)'; }
	else if (!boxMode) m.hidden = true;
}
// modeStop is the status button at the top of the map: it stops whatever it names.
function modeStop() { if (zEditId || zEditAll) stopZoneEdit(); else setBoxMode(false); }
// zoneEditLayers adds the edited zone's drag handles to the map (drawZones).
function zoneEditLayers(z, circle, ring, skull) {
	const saveAt = async (change) => {
		await savePvE({ [zSet().zk]: zSet().zones.map(x => x.id === z.id ? { ...x, ...change } : x) });
		zoneEditBar();
	};
	const grow = 1 + (z.buffer || 0) / 100;
	const handle = L.marker([z.z, z.x + z.radius], { draggable: true, keyboard: false, zIndexOffset: 1000,
		icon: L.divIcon({ className: 'zhandle', iconSize: [14, 14] }), title: 'Drag to resize' }).addTo(zoneLayer);
	skull.on('drag', e => {
		const p = e.target.getLatLng();
		circle.setLatLng(p); if (ring) ring.setLatLng(p);
		handle.setLatLng([p.lat, p.lng + circle.getRadius()]);
		document.getElementById('spTrash').classList.toggle('hot', overTrash(skull));
	});
	skull.on('dragend', async e => {
		const p = e.target.getLatLng(), top = size || Infinity;
		if (overTrash(skull)) { await savePvE({ [zSet().zk]: zSet().zones.filter(x => x.id !== z.id) }); zoneEditBar(); return; }
		saveAt({ x: Math.max(1, Math.min(top, p.lng)), z: Math.max(1, Math.min(top, p.lat)) });
	});
	handle.on('drag', e => {
		const c = circle.getLatLng(), p = e.target.getLatLng();
		const r = snap5(Math.max(ZONE_MIN, Math.min(ZONE_MAX, Math.hypot(p.lng - c.lng, p.lat - c.lat))));
		circle.setRadius(r); if (ring) ring.setRadius(r * grow);
		skull.setTooltipContent(z.name + ' · ' + r + ' m');
	});
	handle.on('dragend', () => saveAt({ radius: Math.round(circle.getRadius()) }));
}

// ---- Deathmatch (dm.go): the match in play, its times, and the arenas'
// order, dragged by their dotted handles.
async function loadDM() {
	try {
		const st = await api('GET', '/api/mod/gm'), redraw = st.group !== dmStat.group;
		dmStat = st;
		if (redraw) drawZones();
		showDMStatus();
	} catch (e) { }
}
function clock(secs) { return Math.floor(secs / 60) + ':' + pad(secs % 60); }
function showDM() {
	document.querySelectorAll('#setPvE [data-dmnum]').forEach(i => { if (document.activeElement !== i) { i.value = pve[i.dataset.dmnum]; i.classList.remove('bad'); } });
	document.getElementById('dmRandom').checked = !!pve.dmRandom;
	const box = document.getElementById('dmOrder'), groups = zSet().groups;
	const want = new Set(groups.map(g => String(g.id)));
	for (const r of [...box.children]) if (!want.has(r.dataset.arena)) r.remove();
	groups.forEach((g, i) => {
		let r = box.querySelector('[data-arena="' + g.id + '"]');
		if (!r) {
			r = document.createElement('div');
			r.className = 'zstep dmarena'; r.dataset.arena = g.id;
			r.innerHTML = '<span class="zgrip" draggable="true" title="Drag to reorder" aria-hidden="true"></span><span class="znum"></span>' +
				'<div class="zsent"><span class="zpill"></span><span class="w dmready"></span></div><span class="dmlive" hidden>In play</span>' +
				'<label class="dmon" title="In the rotation: off, it isn\'t picked next (a match on in it finishes)"><input type="checkbox" data-arenaon> On</label>';
		}
		if (box.children[i] !== r) box.insertBefore(r, box.children[i] || null);
		r.querySelector('.znum').textContent = i + 1;
		const p = r.querySelector('.zpill');
		p.className = 'zpill zc-' + groupColorName(g.id); p.textContent = g.name;
		const nz = zSet().zones.filter(z => z.group === g.id).length, ns = (g.spawns || []).length, ctf = pve.mode === 'ctf', nf = (g.flags || []).length;
		const ok = nz && ns && (!ctf || nf);
		r.querySelector('.dmready').textContent = (nz === 1 ? '1 zone' : nz + ' zones') + ' · ' + (ns === 1 ? '1 spawn point' : ns + ' spawn points') +
			(ctf ? ' · ' + (nf === 1 ? '1 flag point' : nf + ' flag points') : '') + (ok ? '' : ' · not playable');
		r.classList.toggle('off', !ok);
		r.classList.toggle('rest', !!g.off);
		const on = r.querySelector('[data-arenaon]');
		if (document.activeElement !== on) on.checked = !g.off;
	});
	document.getElementById('dmOrderEmpty').hidden = groups.length > 0;
	showDMStatus();
}
function showDMStatus() {
	const st = dmStat, t = clock(st.left || 0), btn = document.getElementById('dmNextBtn');
	document.querySelectorAll('#dmOrder [data-arena]').forEach(r => { r.querySelector('.dmlive').hidden = !st.group || +r.dataset.arena !== st.group; });
	const allOff = zSet().groups.length > 0 && zSet().groups.every(g => g.off);
	document.getElementById('dmNow').textContent = !st.group ? (allOff ? 'Every arena is switched off.' : 'Waiting for an arena with a zone and a spawn point' + (pve.mode === 'ctf' ? ' and a flag point.' : '.'))
		: st.phase === 'break' ? (st.winner ? st.winner + '. ' : '') + 'Next match in ' + t : st.name + ': ' + t + ' left';
	btn.disabled = !st.group;
	btn.textContent = st.phase === 'break' ? 'Start next match' : 'End match now';
	const box = document.getElementById('dmScores'), sc = st.scores || [];
	while (box.children.length > sc.length) box.lastChild.remove();
	sc.forEach((x, i) => {
		let r = box.children[i];
		if (!r) { r = document.createElement('div'); r.className = 'dmscore'; r.innerHTML = '<span class="n"></span><span class="k"></span>'; box.appendChild(r); }
		r.querySelector('.n').textContent = (i + 1) + '. ' + x.name;
		const kd = x.kills + ' kills · ' + x.deaths + ' deaths';
		r.querySelector('.k').textContent = st.mode === 'koth' ? clock(Math.floor(x.secs || 0)) + ' on the hill · ' + kd : st.mode === 'ctf' && x.captures ? 'Raised the flag · ' + kd : kd;
	});
	const none = document.getElementById('dmNoKills');
	none.hidden = sc.length > 0;
	none.textContent = pve.mode === 'koth' ? 'Nobody on the hill yet.' : pve.mode === 'ctf' ? 'No flag raised yet.' : 'No kills yet.';
	const l = document.getElementById('dmLoads');
	l.textContent = st.error && !/^no loadouts\.json/.test(st.error) ? st.error : st.loadouts && st.loadouts.length ? st.loadouts.join(', ') : 'No loadouts yet.';
	l.classList.toggle('bad', !!st.error && !/^no loadouts\.json/.test(st.error));
}
async function dmEndMatch() {
	try { await api('POST', '/api/mod/gm/next'); setTimeout(loadDM, 1500); }
	catch (e) { document.getElementById('setErr').textContent = e.message; }
}
document.getElementById('setPvE').addEventListener('change', e => {
	const t = e.target;
	if (t.id === 'dmRandom') { savePvE({ dmRandom: t.checked }); return; }
	if (t.dataset.arenaon !== undefined) {
		const set = zSet(), id = +t.closest('[data-arena]').dataset.arena;
		savePvE({ [set.gk]: set.groups.map(g => g.id === id ? { ...g, off: !t.checked } : g) });
		return;
	}
	if (!t.dataset.dmnum) return;
	const v = Number(t.value), top = Number(t.max);
	if (!Number.isInteger(v) || v < 1 || v > top) {
		t.classList.add('bad');
		document.getElementById('setErr').textContent = t.closest('.pvefield').querySelector('label').textContent + ' is 1 to ' + top + '.';
		return;
	}
	savePvE({ [t.dataset.dmnum]: v });
});
const dmOrderEl = document.getElementById('dmOrder');
let dmDrag = null;
dmOrderEl.addEventListener('dragstart', e => {
	const r = e.target.closest && e.target.closest('.zgrip') && e.target.closest('[data-arena]');
	if (!r) return;
	dmDrag = r;
	e.dataTransfer.effectAllowed = 'move';
	e.dataTransfer.setData('text/plain', r.dataset.arena);
	e.dataTransfer.setDragImage(r, 20, 20);
	r.classList.add('dragging');
});
dmOrderEl.addEventListener('dragover', e => {
	if (!dmDrag) return;
	e.preventDefault(); e.dataTransfer.dropEffect = 'move';
	const r = e.target.closest('[data-arena]');
	if (!r || r === dmDrag) return;
	const b = r.getBoundingClientRect();
	dmOrderEl.insertBefore(dmDrag, e.clientY > b.top + b.height / 2 ? r.nextSibling : r);
});
dmOrderEl.addEventListener('drop', e => { if (dmDrag) e.preventDefault(); });
dmOrderEl.addEventListener('dragend', () => {
	if (!dmDrag) return;
	dmDrag.classList.remove('dragging'); dmDrag = null;
	const set = zSet(), gs = set.groups, next = [...dmOrderEl.children].map(r => gs.find(g => g.id === +r.dataset.arena)).filter(Boolean);
	if (next.length === gs.length && next.some((g, i) => g !== gs[i])) savePvE({ [set.gk]: next });
	else showDM(); // dropped nowhere: back as it was
});

// ---- Loadouts (loadouts.go): deathmatch's loadouts.json. A loadout is
// copied from what an online player wears and carries; here it can be
// renamed, renumbered or deleted (each saves at once). Its items are listed
// by body slot as a player's inventory is; an item opens in their place,
// with what is on and in it, and Back goes up a level.
let lds = [], ldErr = '', ldSel = null, ldShown = null;
// Attachments and Contents fold (a little chevron before the heading); they keep their state from item to item.
const ldFold = { att: true, list: true, off: true };
// secHTML is a section: a heading (none when title is '') over its body. A key in ldFold makes the heading fold the body.
function secHTML(title, count, body, cls, key) {
	const fold = key && key in ldFold, open = fold && ldFold[key];
	const head = title ? '<h5 class="ldh ' + (cls || '') + (fold ? ' fold' : '') + '"' + (fold ? ' data-ldfold="' + key + '" role="button" tabindex="0" aria-expanded="' + open + '"' : '') + '>' +
		(fold ? '<span class="ch"></span>' : '') + title + (count ? ' <small>' + count + '</small>' : '') + '</h5>' : '';
	return '<div class="ldsec ' + (key || '') + '">' + head + '<div class="ldbody"' + (fold && !open ? ' hidden' : '') + '>' + body + '</div></div>';
}
function ldFoldToggle(h) {
	const k = h.dataset.ldfold;
	ldFold[k] = !ldFold[k];
	h.setAttribute('aria-expanded', ldFold[k]);
	h.nextElementSibling.hidden = !ldFold[k];
	// The page already shows it: tell the redraw, or its next pass sees new HTML, rebuilds the tree and jumps to the top.
	const tree = document.getElementById('ldTree'), l = ldCur();
	if (l) tree._html = ldView(l.items);
}
document.getElementById('ldTree').addEventListener('keydown', e => { if ((e.key === 'Enter' || e.key === ' ') && e.target.matches('[data-ldfold]')) { e.preventDefault(); ldFoldToggle(e.target); } });
let ldAddr = ''; // the item open: "" the slots, "2" item 2, "2/a0/c1" item 2's first attachment's second item in cargo
async function loadLoadouts() {
	try { const d = await api('GET', '/api/mod/loadouts'); lds = d.loadouts || []; ldErr = d.error || ''; }
	catch (e) { ldErr = e.message; }
	fetchCatalog().then(() => { if (setTab === 'loads') showLoads(); });
	showLoads();
}
function ldCur() { return lds.find(l => l.slot === ldSel) || null; }
function ldName(t) { return catalogBy && catalogBy[t] ? catName(catalogBy[t]) : item(t); }
function ldFree() { for (let n = 1; n <= 99; n++) if (!lds.some(l => l.slot === String(n))) return String(n); return ''; }
// patchRows makes box's children the rows ({k: key, h: inner HTML, c:
// class}) in order: a row is kept by its key and its HTML set only when it
// changed and nothing in it has focus, so typing and scroll survive.
function patchRows(box, rows) {
	const have = new Map([...box.children].map(el => [el.dataset.k, el]));
	rows.forEach((r, i) => {
		let el = have.get(r.k);
		if (!el) { el = document.createElement('div'); el.dataset.k = r.k; }
		have.delete(r.k);
		el.className = r.c;
		if (el._h !== r.h && !el.contains(document.activeElement)) { el.innerHTML = r.h; el._h = r.h; }
		if (box.children[i] !== el) box.insertBefore(el, box.children[i] || null);
	});
	for (const el of have.values()) el.remove();
}
function showLoads() {
	if (ldSel && !ldCur()) ldSel = null;
	if (!ldSel && lds.length) ldSel = lds[0].slot;
	patchRows(document.getElementById('ldList'), lds.map(l => ({ k: l.slot, c: 'ldrow' + (l.slot === ldSel ? ' sel' : ''),
		h: '<span class="znum">' + esc(l.slot) + '</span><span class="nm">' + (l.name ? esc(l.name) : '<i class="muted">No name</i>') + '</span><span class="muted">' + l.count + ' items</span>' })));
	document.getElementById('ldEmpty').hidden = lds.length > 0;
	const f = document.getElementById('ldFile');
	f.textContent = ldErr && !/^no loadouts\.json/.test(ldErr) ? ldErr : 'Saved in loadouts.json in the data folder.';
	f.classList.toggle('bad', !!ldErr && !/^no loadouts\.json/.test(ldErr));
	// Online players to copy from (patched by GUID).
	const sel = document.getElementById('ldPlayer'), want = [['', players.length ? 'Pick a player' : 'No one online']].concat(players.filter(p => p.alive).map(p => [p.guid, p.name]));
	if (sel._k !== JSON.stringify(want)) { const v = sel.value; sel.innerHTML = want.map(([g, n]) => '<option value="' + esc(g) + '">' + esc(n) + '</option>').join(''); sel.value = want.some(w => w[0] === v) ? v : ''; sel._k = JSON.stringify(want); }
	const l = ldCur();
	document.getElementById('ldCopyBtn').disabled = !sel.value || !l;
	document.getElementById('ldNone').hidden = !!l;
	document.getElementById('ldEdit').hidden = !l;
	ldDelShow(l && setTab === 'loads' && (!ldAddr || ldShown !== l.slot) ? l.slot : ''); // only on the slot list, not inside an item
	if (!l) return;
	if (ldShown !== l.slot) { ldShown = l.slot; ldAddr = ''; ldUndoSet(null); }
	const num = document.getElementById('ldSlot'), nm = document.getElementById('ldName');
	if (document.activeElement !== num) num.value = l.slot;
	if (document.activeElement !== nm) nm.value = l.name;
	document.getElementById('ldCount').textContent = l.count === 1 ? '1 item' : l.count + ' items';
	setHTML(document.getElementById('ldTree'), ldView(l.items));
	document.getElementById('setLoads').classList.toggle('deep', !!ldAddr); // an item open: it fills the dialog
}
// ldPath is the items from the top down to the one at addr, or null.
function ldPath(items, addr) {
	const parts = addr.split('/'), path = [];
	let list = items;
	for (const p of parts) {
		const it = /^\d+$/.test(p) ? list[+p] : p[0] === 'a' ? list[+p.slice(1)] : p[0] === 'c' ? list[+p.slice(1)] : null;
		if (!it) return null;
		path.push(it);
		list = null;
		const nx = parts[path.length];
		if (nx) list = nx[0] === 'a' ? it.attachments || [] : it.cargo || [];
	}
	return path;
}
function ldMag(it) { return it.slot === 'magazine' || /^mag_/i.test(it.type) || (catalogBy && catalogBy[it.type] && catalogBy[it.type].kind === 'magazine'); }
// ldExtra is a row's right side: how many items are on and in it, else its
// amount (a magazine is given full).
function ldExtra(it) {
	const n = countIn(it);
	if (n) return itemsText(n);
	if (ldMag(it)) return it.quantityMax ? it.quantityMax + ' / ' + it.quantityMax : 'Full';
	return it.quantityMax > 0 ? (it.quantity || 0) + ' / ' + it.quantityMax : '';
}
// Every item is given pristine, so every row has the Pristine dot.
function ldRow(it, addr, label) { return irow('data-la="' + addr + '"', label, ldName(it.type), ldExtra(it), CONDITION[0], false); }
function ldView(items) {
	const fit = fitReady();
	const path = ldAddr ? ldPath(items, ldAddr) : null;
	if (!path) ldAddr = '';
	if (!ldAddr) {
		const used = new Set();
		return SLOTS.map(([slot, label]) => {
			const i = items.findIndex((it, j) => !used.has(j) && it.slot === slot);
			if (i < 0) return '<div class="irow none"><span class="sl">' + label + '</span><span class="nm">Empty</span><span class="ex">' +
				(fit ? fitBtn('add', slot, '', '') : '') + '</span></div>';
			used.add(i);
			return ldRow(items[i], String(i), label);
		}).join('') + items.map((it, i) => used.has(i) ? '' : ldRow(it, String(i), it.slot ? slotLabel(it.slot) : 'Inventory')).join('') +
			(fit ? '' : '<div class="muted ldhint">' + (catalog ? 'To add items here, the server needs recon-mod 1.1.0 or later (it sends what fits where).' : 'Loading the item list…') + '</div>');
	}
	const it = path[path.length - 1], parts = ldAddr.split('/');
	const crumbs = path.map((x, i) => i < path.length - 1 ? '<a data-la="' + parts.slice(0, i + 1).join('/') + '">' + esc(ldName(x.type)) + '</a>' : '<span>' + esc(ldName(x.type)) + '</span>'); // Parent ‹ Nested ‹ this item
	const where = path.length === 1 ? (SLOT_LABEL[it.slot] || (it.slot ? slotLabel(it.slot) : 'Inventory')) : parts[parts.length - 1][0] === 'a' ? 'On ' + ldName(path[path.length - 2].type) : 'In ' + ldName(path[path.length - 2].type);
	const facts = [['Where', esc(where)], ['Condition', '<span style="color:' + CONDITION[0][1] + '">Pristine</span>']];
	const amt = ldMag(it) ? (it.quantityMax ? it.quantityMax + ' / ' + it.quantityMax + ' (full)' : 'Full') : it.quantityMax > 0 ? (it.quantity || 0) + ' / ' + it.quantityMax : '';
	if (amt) facts.push([ldMag(it) ? 'Rounds' : 'Quantity', esc(amt)]);
	const rounds = fit ? roundsFor(it.type) : [];
	if (rounds.length) {
		const cur = rounds.includes(it.ammo) ? it.ammo : rounds[0], nm = t => esc(ldName(t));
		facts.push([ldMag(it) ? 'Filled with' : 'Loaded with', rounds.length > 1 ? '<select data-ldammo aria-label="Rounds">' +
			rounds.map(t => '<option value="' + esc(t) + '"' + (t === cur ? ' selected' : '') + '>' + nm(t) + '</option>').join('') + '</select>' : nm(cur)]);
	}
	// An item that takes only a 9V: Filled with it (the default) or Nothing, like a magazine's rounds.
	const bat = fit ? batteryFor(it.type) : null;
	if (bat) {
		const has = (it.attachments || []).some(x => String(x.slot).toLowerCase() === 'batteryd');
		facts.push(['Filled with', '<select data-ldbat aria-label="Filled with"><option value="1"' + (has ? ' selected' : '') + '>' + esc(ldName(bat.type)) + '</option>' +
			'<option value=""' + (has ? '' : ' selected') + '>Nothing</option></select>']);
	}
	const att = it.attachments || [], cargo = it.cargo || [], parent = parts.slice(0, -1).join('/');
	let h = '<div class="ldnav"><button type="button" class="ldback" data-ldback title="Up one level">‹ Back</button><div class="crumbs">' + crumbs.join(' ‹ ') + '</div></div>' +
		'<div class="idet"><div class="idtop"><div><h3>' + esc(ldName(it.type)) + '</h3><div class="ty">' + esc(it.type) + '</div></div><div class="fitrow">' + (fit && it.slot ? fitBtn('swap', it.slot, parent, path.length > 1 ? path[path.length - 2].type : '') + ' ' : '') +
		'<button type="button" class="fitbtn danger" data-noicon data-ldrm="' + ldAddr + '">Remove</button></div></div>' + props(facts);
	if (!fit) {
		if (att.length) h += '<h5>Attachments · ' + att.length + '</h5><div class="sub-items">' + att.map((c, j) => ldRow(c, ldAddr + '/a' + j, c.slot ? slotLabel(c.slot) : 'Attached')).join('') + '</div>';
		if (cargo.length) h += '<h5>Contents · ' + cargo.length + '</h5><div class="sub-items">' + cargo.map((c, j) => ldRow(c, ldAddr + '/c' + j, 'Cargo')).join('') + '</div>';
		return h + '</div>';
	}
	// Every slot the item has, filled or empty (a weapon's magazine first).
	const c = catalogBy[it.type] || {}, slots = (c.att || []).slice(), used = new Set();
	if (c.mags && c.mags.length) slots.unshift('magazine');
	const slotRows = slots.map(sl => {
		const j = att.findIndex((a, k) => !used.has(k) && String(a.slot).toLowerCase() === sl.toLowerCase());
		if (j >= 0) used.add(j);
		return '<div class="fitslot">' + (j >= 0 ? ldRow(att[j], ldAddr + '/a' + j, slotName(sl)) : '<div class="irow none"><span class="sl">' + esc(slotName(sl)) + '</span><span class="nm">Empty</span><span class="ex"></span></div>') +
			fitBtn(j >= 0 ? 'swap' : 'add', sl, ldAddr, it.type) + '</div>';
	}).join('') + att.map((a, k) => used.has(k) ? '' : ldRow(a, ldAddr + '/a' + k, a.slot ? slotName(a.slot) : 'Attached')).join('');
	let attH = ''; // the Attachments fold: goes in the split's left column with Contents, so the grid sits beside all of it
	if (slotRows) {
		attH = secHTML('Attachments', att.length, '<div class="sub-items">' + slotRows + '</div>', '', 'att');
	}
	const g = cargoOf(it.type);
	if (g || cargo.length) {
		const placed = cargo.map((x, j) => [x, j]).filter(([x]) => g && x.row >= 0 && x.col >= 0), off = cargo.map((x, j) => [x, j]).filter(([x]) => !g || x.row < 0 || x.col < 0);
		// Each with Delete, to take it out without opening it. A loose-item row (drag) shows its size and drags into the grid.
		const del = (x, j, drag) => {
			const [w, hh] = sizeOf(x.type, false);
			return '<div class="fitslot"' + (drag ? ' data-cgsrc="' + ldAddr + '" data-gi="' + j + '" data-type="' + esc(x.type) + '" title="Drag into the grid to place it"' : '') + '>' +
				(drag ? irow('data-la="' + ldAddr + '/c' + j + '"', 'Cargo', ldName(x.type), w + ' × ' + hh, CONDITION[0], false, 'nofit') : ldRow(x, ldAddr + '/c' + j, 'Cargo')) +
				'<button type="button" class="fitbtn danger" data-noicon data-ldrm="' + ldAddr + '/c' + j + '">Delete</button></div>';
		};
		const shown = g ? placed : placed.concat(off);
		const left = secHTML('Contents · ' + cargo.length, g ? g[0] + '×' + g[1] : '',
			(shown.length ? '<div class="sub-items">' + shown.map(([x, j]) => del(x, j, false)).join('') + '</div>' : '') +
			(g ? '<div class="fitrow">' + fitBtn('inside', '', ldAddr, it.type) + '</div>' : ''), '', 'list'); // Add Item under the rows
		if (g) {
			const cells = placed.reduce((a, [x]) => { const [w, hh] = sizeOf(x.type, !!x.flip); return a + w * hh; }, 0), tot = g[0] * g[1];
			const offH = '<div class="ldoffbox">' + secHTML('Loose Items · ' + off.length, '', '<div class="fitrow"><button type="button" class="fitbtn" data-noicon data-ldpack="' + ldAddr + '" title="Place these in free squares, repacking the grid if that fits more">Fit Items</button></div>' +
				'<div class="sub-items">' + off.map(([x, j]) => del(x, j, true)).join('') + '</div>', 'ldoff', 'off') + '</div>';
			h += '<div class="ldsplit"><div class="ldlcol">' + attH + left + offH + '</div><div class="ldgcol" style="--gr:' + g[1] + ';--gc:' + g[0] + '">' + secHTML('', '',
				gridHTML(ldAddr, g[0], g[1], cargo.map((x, j) => ({ key: String(j), type: x.type, label: ldName(x.type), name: ldName(x.type), row: x.row, col: x.col, flip: !!x.flip })), true) +
				'<div class="ldmeter"><b style="width:' + Math.min(100, cells / tot * 100) + '%"></b></div><div class="muted">' + cells + ' of ' + tot + ' cells used</div>' +
				'<div class="fitrow"><button type="button" class="fitbtn" data-noicon data-ldrepack="' + ldAddr + '" title="Take everything out and pack it back in, as tight as it will go">Repack</button><button type="button" class="fitbtn" data-noicon data-ldunpack="' + ldAddr + '" title="Take everything out of the grid, to Loose Items">Unpack</button></div>') + '</div></div>';
		} else h += attH + left;
	} else h += attH;
	return h + '</div>';
}

// ldEdit changes a copy of the loadout open (change(items) edits it in
// place) and saves it once.
function ldEdit(change) {
	const l = ldCur();
	if (!l) return;
	const items = JSON.parse(JSON.stringify(l.items || []));
	ldUndoSet(null); // any other change ends the chance to undo; a removal sets it again below
	if (change(items) === false) return;
	ldSave({ ...l, items });
}

// ldFitAction opens the picker for a builder button (add, swap, inside):
// of is the address of the item it goes on or in ("" the loadout itself).
async function ldFitAction(b) {
	const what = b.dataset.fit, slot = b.dataset.fitSlot, of = b.dataset.fitOf, type = b.dataset.fitType, sel = ldSel;
	const items = what === 'inside' ? insideItems(type) : of === '' ? bodyItems(slot) : slotItems(type, slot);
	const where = what === 'inside' ? 'inside ' + ldName(type) : of === '' ? (SLOT_LABEL[slot] || slotName(slot)) : slotName(slot) + ' of ' + ldName(type);
	const r = await openFitPicker({ title: (what === 'swap' ? 'Swap ' : 'Add ') + where, items, rounds: true, count: what === 'inside' });
	if (!r || sel !== ldSel) return;
	ldEdit(all => {
		const parent = of === '' ? null : (ldPath(all, of) || []).pop();
		if (of !== '' && !parent) return false;
		if (what === 'inside') { addInside(parent, r.type, r.ammo, r.count, r.battery); return; }
		const list = parent ? (parent.attachments = parent.attachments || []) : all, it = newItem(r.type, slot, r.ammo, r.battery);
		const j = list.findIndex(x => String(x.slot).toLowerCase() === slot.toLowerCase());
		if (j >= 0) list[j] = it; else list.push(it); // a swap keeps its place, so addresses stay put
	});
}

// ldRemove takes the item at addr out of the loadout, and goes up to what held it.
// The last thing removed, put back by Undo (the button in the footer, or Ctrl+Z) for 15 seconds.
let ldUndo = null, ldUndoTimer = 0;
function ldUndoSet(u) {
	ldUndo = u;
	clearTimeout(ldUndoTimer);
	document.getElementById('ldUndo').hidden = !u;
	if (!u) return;
	document.getElementById('ldUndoTxt').textContent = 'Removed ' + u.label;
	ldUndoTimer = setTimeout(() => ldUndoSet(null), 15000);
}
function ldUndoRun() {
	const u = ldUndo;
	ldUndoSet(null);
	if (!u || !lds.some(x => x.slot === u.slot)) return;
	const l = lds.find(x => x.slot === u.slot);
	ldSel = u.slot;
	ldAddr = u.addr;
	ldSave({ slot: u.slot, name: l.name, items: u.items });
}
document.getElementById('ldUndoBtn').addEventListener('click', ldUndoRun);
document.addEventListener('keydown', e => {
	if ((e.ctrlKey || e.metaKey) && !e.shiftKey && e.key.toLowerCase() === 'z' && ldUndo && !e.target.closest('input, textarea, select')) { e.preventDefault(); ldUndoRun(); }
});
function ldRemove(addr) {
	forgetUnplaced(document.getElementById('ldTree')); // the items' numbers change
	const parts = addr.split('/'), last = parts.pop(), up = parts.join('/');
	ldEdit(all => {
		const p = up ? (ldPath(all, up) || []).pop() : null, list = !up ? all : p && (last[0] === 'a' ? p.attachments : p.cargo);
		const j = +(/^\d+$/.test(last) ? last : last.slice(1));
		if (!list || !list[j]) return false;
		const l0 = ldCur(), gone = list[j];
		ldUndoSet({ slot: l0.slot, items: JSON.parse(JSON.stringify(l0.items)), addr: ldAddr, label: ldName(gone.type) });
		list.splice(j, 1);
	});
	if (ldAddr === addr || ldAddr.startsWith(addr + '/')) ldAddr = up;
}

// ldPack fits the container at addr's ground items into its grid (packCargo),
// saving only if any moved in; else it says none fit.
// ldUnpack moves everything in the container at addr out of the grid, to Loose Items.
function ldUnpack(addr) {
	forgetUnplaced(document.getElementById('ldTree'));
	ldEdit(all => {
		const it = (ldPath(all, addr) || []).pop(), placed = it && (it.cargo || []).filter(x => x.row >= 0 && x.col >= 0);
		if (!placed || !placed.length) return false;
		placed.forEach(x => Object.assign(x, { row: -1, col: -1, flip: false }));
	});
}
// ldRepack packs everything in the container at addr again from scratch.
function ldRepack(addr) {
	forgetUnplaced(document.getElementById('ldTree')); // the items about to be moved are drawn again
	ldEdit(all => {
		const it = (ldPath(all, addr) || []).pop();
		if (!it || !(it.cargo || []).length) return false;
		if (packCargo(it, true) > 0) return;
		document.getElementById('setErr').textContent = 'Already as tight as it packs.';
		return false;
	});
}
function ldPack(addr) {
	ldEdit(all => {
		const it = (ldPath(all, addr) || []).pop();
		if (!it) return false;
		if (packCargo(it) > 0) return;
		document.getElementById('setErr').textContent = 'No room: none of these fit, even repacked.';
		return false;
	});
}

// ldGridDrop saves an item dragged (or turned) in a container's grid; grid
// keys are the containers' addresses.
function ldGridDrop(d) {
	ldEdit(all => {
		if (d.batch) { // several taken out of their grids at once (left with no room found)
			let any = false;
			for (const b of d.batch) {
				const c = (ldPath(all, b.from) || []).pop(), it = c && c.cargo && c.cargo[+b.gi];
				if (it) { Object.assign(it, { row: -1, col: -1, flip: false, slot: '' }); any = true; }
			}
			return any ? undefined : false;
		}
		const from = (ldPath(all, d.from) || []).pop(), to = d.grid === null ? from : (ldPath(all, d.grid) || []).pop();
		if (!from || !to || !from.cargo || !from.cargo[+d.gi]) return false;
		const it = from.cargo[+d.gi];
		Object.assign(it, { row: d.row, col: d.col, flip: d.flip, slot: '' });
		if (d.grid === null) return; // taken out of the grid: kept in the container, unplaced (Loose Items)
		if (from !== to) { from.cargo.splice(+d.gi, 1); (to.cargo = to.cargo || []).push(it); }
	});
}
async function ldSave(l, from) {
	const err = document.getElementById('setErr');
	err.textContent = '';
	try {
		const r = await api('PUT', '/api/mod/loadouts/' + encodeURIComponent(l.slot), { name: l.name, items: l.items, from: from || '' });
		lds = lds.filter(x => x.slot !== r.slot && x.slot !== from).concat([r]).sort((a, b) => a.slot - b.slot);
		ldSel = r.slot;
	} catch (e) { err.textContent = e.message; }
	showLoads();
}
// ldNew makes a blank loadout at the first free number, to copy a player into.
// ldTabIntoView scrolls the loadout tabs (narrow screens) to the one picked.
function ldTabIntoView() {
	const t = document.querySelector('#ldList .ldrow.sel');
	if (t && window.matchMedia('(max-width: 760px)').matches) t.scrollIntoView({ inline: 'nearest', block: 'nearest' });
}
function ldNew() {
	const slot = ldFree();
	if (!slot) { document.getElementById('setErr').textContent = '99 loadouts at most.'; return; }
	ldSave({ slot, name: '', items: [] }).then(() => { ldTabIntoView(); document.getElementById('ldName').focus(); });
}
// ldCopy puts what the player picked has now into the loadout picked (named
// after them if it has no name), replacing what it had.
async function ldCopy() {
	const g = document.getElementById('ldPlayer').value, p = byGuid[g], l = ldCur(), b = document.getElementById('ldCopyBtn'), err = document.getElementById('setErr');
	if (!g || !l) return;
	b.disabled = true; b.textContent = 'Copying…'; err.textContent = '';
	try {
		await poll(); // the player as they are now, before it is written
		if (!byGuid[g] || !byGuid[g].alive) throw new Error((p ? p.name : 'That player') + ' is no longer online and alive.');
		const r = await api('POST', '/api/mod/loadouts/' + encodeURIComponent(l.slot) + '/copy', { guid: g, name: l.name || (p ? p.name : '') });
		lds = lds.filter(x => x.slot !== r.slot).concat([r]).sort((a, c) => a.slot - c.slot); ldSel = r.slot; ldAddr = '';
	} catch (e) { err.textContent = e.message; }
	b.textContent = 'Copy';
	showLoads();
}
// ldDelShow shows Delete for loadout slot ("" hides it). A Cancel / Confirm
// still asking about another loadout (or with the tab left) is cancelled.
function ldDelShow(slot) {
	const b = document.getElementById('ldDelBtn');
	if (b.dataset.asking && b.dataset.slot !== slot) { const no = b.nextElementSibling && b.nextElementSibling.querySelector('button'); if (no) no.click(); }
	b.hidden = !slot || !!b.dataset.asking;
}
// ldDelete asks again in place (Cancel / Confirm), then deletes the loadout picked.
function ldDelete(btn) {
	const l = ldCur();
	if (!l) return;
	btn.dataset.slot = l.slot;
	inlineConfirm(btn, 'Confirm', async () => {
		try { await api('DELETE', '/api/mod/loadouts/' + encodeURIComponent(l.slot)); lds = lds.filter(x => x.slot !== l.slot); if (ldSel === l.slot) ldSel = null; }
		catch (e) { document.getElementById('setErr').textContent = e.message; }
		showLoads();
	});
}
document.getElementById('ldList').addEventListener('click', e => { const r = e.target.closest('[data-k]'); if (r) { flushUnplaced(document.getElementById('ldTree')); ldSel = r.dataset.k; showLoads(); ldTabIntoView(); } });
document.getElementById('ldPlayer').addEventListener('pointerdown', () => showLoads()); // the list of players is as of opening it, not redrawn every second
document.getElementById('ldPlayer').addEventListener('change', () => { document.getElementById('ldCopyBtn').disabled = !document.getElementById('ldPlayer').value || !ldCur(); });
document.getElementById('ldSlot').addEventListener('change', e => { const l = ldCur(), v = e.target.value.trim(); if (l && v !== l.slot) ldSave({ ...l, slot: v }, l.slot); });
document.getElementById('ldName').addEventListener('change', e => { const l = ldCur(); if (l) ldSave({ ...l, name: e.target.value.trim() }); });
enableGridDrag(document.getElementById('ldTree'), ldGridDrop);
document.getElementById('ldTree').addEventListener('change', e => {
	if (e.target.matches('[data-ldbat]')) {
		const addr = ldAddr, on = e.target.value === '1';
		ldEdit(all => {
			const it = (ldPath(all, addr) || []).pop(), b = it && batteryFor(it.type);
			if (!b) return false;
			it.attachments = (it.attachments || []).filter(x => String(x.slot).toLowerCase() !== b.slot.toLowerCase());
			if (on) it.attachments.push(newItem(b.type, b.slot));
		});
		return;
	}
	if (!e.target.matches('[data-ldammo]')) return;
	const addr = ldAddr, v = e.target.value;
	ldEdit(all => { const it = (ldPath(all, addr) || []).pop(); if (!it) return false; it.ammo = v; });
});
document.getElementById('ldTree').addEventListener('click', e => {
	const fb = e.target.closest('[data-fit]');
	if (fb) { ldFitAction(fb); return; }
	const rm = e.target.closest('[data-ldrm]');
	if (rm) { ldRemove(rm.dataset.ldrm); return; }
	const up = e.target.closest('[data-ldunpack]');
	if (up) { ldUnpack(up.dataset.ldunpack); return; }
	const rp = e.target.closest('[data-ldrepack]');
	if (rp) { ldRepack(rp.dataset.ldrepack); return; }
	const pk = e.target.closest('[data-ldpack]');
	if (pk) { ldPack(pk.dataset.ldpack); return; }
	const fh = e.target.closest('[data-ldfold]');
	if (fh) { ldFoldToggle(fh); return; }
	if (e.target.closest('.cgrid, select')) return;
	if (e.target.closest('[data-ldback], [data-la]')) flushUnplaced(document.getElementById('ldTree')); // leaving the item: what found no room goes to Loose Items
	if (e.target.closest('[data-ldback]')) ldAddr = ldAddr.includes('/') ? ldAddr.slice(0, ldAddr.lastIndexOf('/')) : '';
	else { const r = e.target.closest('[data-la]'); if (!r) return; ldAddr = r.dataset.la; }
	showLoads();
	document.getElementById('ldTree').scrollTop = 0;
	document.querySelector('#setModal .setbody').scrollTop = 0; // opening or leaving an item starts at the top
});

async function loadPvE() {
	try { pve = await api('GET', '/api/mod/pve'); pveLoaded = true; showPvE(); } catch (e) { }
}
// pveLoaded: nothing is saved before the settings have loaded, so a change
// made too soon can't save the page's empty defaults over the zones.
let pveLoaded = false;
async function savePvE(change) {
	const err = document.getElementById('setErr'), m = document.getElementById('pveBan');
	const next = { ...pve, punish: [...pve.punish], zones: [...pve.zones], mode: pveModeOf(), pvpRule: document.getElementById('pvpRule').value, always: document.getElementById('pveAlways').value, ...change, reason: document.getElementById('pveReason').value.trim() };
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
	if (t !== 'loads') ldUndoSet(null);
	document.querySelector('#setModal .setbody').scrollTop = 0; // a new tab starts at its top
	setTab = t;
	document.querySelectorAll('#setTabs [data-stab]').forEach(b => { const on = b.dataset.stab === t; b.classList.toggle('on', on); b.setAttribute('aria-selected', on); });
	document.getElementById('setRaid').hidden = t !== 'raid';
	document.getElementById('setPvE').hidden = t !== 'pve';
	document.getElementById('setZones').hidden = t !== 'zones';
	document.getElementById('setLoads').hidden = t !== 'loads';
	ldDelShow(t === 'loads' && ldCur() && !ldAddr ? ldCur().slot : '');
	if (t !== 'loads') flushUnplaced(document.getElementById('ldTree'));
	if (t === 'loads') loadLoadouts();
	document.getElementById('zoneFoot').hidden = t !== 'zones';
	document.getElementById('setGas').hidden = t !== 'gas';
	document.getElementById('gasFoot').hidden = t !== 'gas';
	if (t === 'gas') loadGas();
	document.getElementById('setNotices').hidden = t !== 'notices';
	document.getElementById('ntFoot').hidden = t !== 'notices';
	if (t === 'notices') loadNotices();
}
document.getElementById('setTabs').addEventListener('click', e => { const b = e.target.closest('[data-stab]'); if (b) showSetTab(b.dataset.stab); });

// pveModeOf is the mode the menus pick: PvE Mode is PvE Only or Hybrid, from
// the second menu.
function pveModeOf() {
	const m = document.getElementById('pveMode').value;
	return m === 'pve' ? document.getElementById('pveKind').value : m;
}
// openLiveSettings opens Game Modes on tab, if the mode has it: Base Raid
// with Default and PvE Mode, Zones with every mode but Default, Loadouts
// with the games.
function openLiveSettings(tab) {
	document.getElementById('setErr').textContent = '';
	showRaid(); loadRaid(); showPvE(); loadPvE();
	const has = { pve: true, raid: !gmOn(), zones: pve.mode !== 'off', loads: gmOn(), gas: true, notices: true };
	showSetTab(has[tab] ? tab : 'pve');
	if (gmOn()) loadDM();
	document.getElementById('setModal').style.display = 'flex';
}
function closeLiveSettings() { flushUnplaced(document.getElementById('ldTree')); ldUndoSet(null); document.getElementById('setModal').style.display = 'none'; }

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
const DIALOGS = [['fitModal', closeFit], ['cModal', closeCleanup], ['sModal', closeSpawnAt], ['vModal', closeVehicleInfo], ['rModal', closeRestore], ['gModal', closeGroupInfo], ['wModal', closeWorld], ['setModal', closeLiveSettings], ['pModal', closePlayer]];

function isOpen(id) { return document.getElementById(id).style.display === 'flex'; }

document.addEventListener('keydown', e => {
	if (e.key !== 'Escape') return;
	if (drag) { endDrag(false); return; }
	if (ctxAt) { closeCtx(); return; }
	if (pickSend) { endPick(); return; }
	const open = DIALOGS.find(([id]) => isOpen(id));
	if (open) open[1]();
	else if (zEditId || zEditAll) stopZoneEdit();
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
fetchIcons();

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
	if (gmOn()) loadDM();
	if (Date.now() - lastVeh >= 9950) { lastVeh = Date.now(); loadVehicles(); }
}, 1000);

// ---- Gas zones (Settings, Gas Zones tab) ----
// The gas zones ReCON places, in groups (each tied to an arena as one) or in
// No group: rows patched by tag and groups by id (fields save on change),
// refreshed every 2 s while the tab is open. Groups fold, and start folded
// each visit. A zone's dotted handle drags it into a group or out.
// + Place gas zone (or a group's + Gas) closes Settings to draw it on the map
// like a zone (view.js: click its center, then its edge); placeGas saves it
// there and opens the tab again with its name picked out.
let gasGroups = [], gasDrawGroup = 0;
const gasOpen = new Set();
async function loadGas() {
	let r;
	try { r = await api('GET', '/api/mod/gas'); gasList = r.zones || []; gasGroups = r.groups || []; } catch (e) { return; }
	const so = document.getElementById('gasStockOff');
	if (document.activeElement !== so) so.checked = !!r.stockOff;
	showGas();
	drawZones(); // the pencil and editing on the map
	drawEvents(); // placed zones not up, shown inactive
}
loadGas();
setInterval(() => { if (setTab === 'gas' && document.getElementById('setModal').style.display === 'flex') loadGas(); }, 2000);
function gasArenaSel(sel, el) {
	const gs = gmOn() ? zSet().groups : [];
	const opts = '<option value="0">Always</option>' + gs.map(g => '<option value="' + g.id + '">' + esc(g.name || 'Group ' + g.id) + '</option>').join('');
	if (document.activeElement === el) return;
	if (el.dataset.opts !== opts) { el.innerHTML = opts; el.dataset.opts = opts; }
	el.value = String(sel || 0);
}
// gasOffText shows an offset signed, +5 or -5 (0 bare): the sign always has room.
function gasOffText(v) { v = Math.round(v || 0); return v > 0 ? '+' + v : String(v); }
function gasRow(z) {
	let r = document.querySelector('#setGas [data-gas="' + z.tag + '"]');
	if (!r) {
		r = document.createElement('div');
		r.className = 'zstep'; r.dataset.gas = z.tag;
		r.innerHTML = '<span class="zgrip" draggable="true" title="Drag into a group" aria-hidden="true"></span><span class="znum"></span><div class="zsent"><span class="zpill zc-gas">Gas</span>' +
			'<input class="zname" data-gasf="name" maxlength="40" placeholder="Gas zone name" aria-label="Gas zone name">' +
			'<span class="w">offset</span><span class="unit gasoff"><input type="text" inputmode="numeric" data-gasf="offset" maxlength="4" title="Meters above (+) or below (-) the ground: -30 to +100" aria-label="Offset in meters, above or below the ground"></span>' +
			'<span class="w">radius</span><span class="unit"><input type="number" data-gasf="radius" min="10" max="2000" step="5" aria-label="Radius in meters"><span>m</span></span>' +
			'<span class="w gasar">arena</span><select data-gasf="arena" aria-label="Arena"></select><span class="w gasup"></span></div>' +
			'<div class="ztools"><button type="button" data-gact2="show" title="Show it on the map" aria-label="Show gas zone">⌖</button><button type="button" data-gact2="del" title="Remove it from the server" aria-label="Remove gas zone">✕</button></div>';
	}
	const n = r.querySelector('[data-gasf="name"]'), off = r.querySelector('[data-gasf="offset"]'), rad = r.querySelector('[data-gasf="radius"]'), ar = r.querySelector('[data-gasf="arena"]');
	if (document.activeElement !== n) n.value = z.name || '';
	if (document.activeElement !== off) { off.value = gasOffText(z.offset); off.classList.remove('bad'); }
	if (document.activeElement !== rad) rad.value = z.radius;
	gasArenaSel(z.arena, ar);
	ar.hidden = r.querySelector('.gasar').hidden = !gmOn() || !!z.group; // in a group: the group's arena
	// up or dn (down: its arena isn't played, or it's being placed): the same width, so nothing shifts.
	const up = r.querySelector('.gasup'), on = gasUp(z.tag);
	up.textContent = on ? 'up' : 'dn';
	up.style.color = on ? '#81c995' : '';
	up.title = on ? 'On the server now' : 'Not on the server now: its arena isn\'t being played, or it\'s being placed';
	return r;
}
function showGas() {
	const groups = document.getElementById('gasGroups'), loose = document.getElementById('gasList');
	document.getElementById('gasEmpty').hidden = gasList.length > 0 || gasGroups.length > 0;
	const wantG = new Set(gasGroups.map(g => String(g.id))), wantZ = new Set(gasList.map(z => z.tag));
	for (const el of [...groups.children]) if (!wantG.has(el.dataset.ggroup)) { el.querySelectorAll('[data-gas]').forEach(r => loose.appendChild(r)); el.remove(); }
	document.querySelectorAll('#setGas [data-gas]').forEach(r => { if (!wantZ.has(r.dataset.gas)) r.remove(); });
	let num = 0;
	gasGroups.forEach((g, gi) => {
		let el = groups.querySelector('[data-ggroup="' + g.id + '"]');
		if (!el) {
			el = document.createElement('section');
			el.className = 'zgroup'; el.dataset.ggroup = g.id;
			el.innerHTML = '<div class="zstep zghead"><button type="button" class="zfold" data-ggact="fold"></button><div class="zsent"><span class="zpill zc-gas">Group</span>' +
				'<input class="zname" data-ggf="name" maxlength="40" placeholder="Group name" aria-label="Group name"><span class="w zcount"></span>' +
				'<span class="w gasar">arena</span><select data-ggf="arena" aria-label="Arena"></select></div>' +
				'<div class="ztools"><button type="button" class="zadd zaddgas" data-ggact="draw" title="Click the center on the map, then the edge">+ Gas</button>' +
				'<button type="button" data-ggact="del" title="Remove the group (its gas zones move to No group)" aria-label="Remove group">✕</button></div></div>' +
				'<div class="zgbody"></div><div class="zgempty">No gas zones in this group yet: + Gas draws one.</div>' +
				'<div class="zstep zjoint"><span class="zgrip"></span><span class="znum"></span><div class="zsent"><span class="zpill zc-gas">End group</span></div></div>';
		}
		if (groups.children[gi] !== el) groups.insertBefore(el, groups.children[gi] || null);
		el.style.setProperty('--zc', GAS_PLACED);
		const n = el.querySelector('[data-ggf="name"]'), zs = gasList.filter(z => z.group === g.id), open = gasOpen.has(String(g.id)), fold = el.querySelector('.zfold');
		if (document.activeElement !== n) n.value = g.name;
		const ar = el.querySelector('[data-ggf="arena"]');
		gasArenaSel(g.arena, ar);
		ar.hidden = el.querySelector('.zghead .gasar').hidden = !gmOn();
		el.classList.toggle('closed', !open);
		fold.setAttribute('aria-expanded', open); fold.title = open ? 'Hide the gas zones inside' : 'Show the gas zones inside';
		fold.textContent = open ? '▾' : '▸';
		el.querySelector('.zcount').textContent = zs.length === 1 ? '1 zone' : zs.length + ' zones';
		el.querySelector('.zgempty').hidden = zs.length > 0;
		const body = el.querySelector('.zgbody');
		zs.forEach((z, i) => { const r = gasRow(z); if (body.children[i] !== r) body.insertBefore(r, body.children[i] || null); r.querySelector('.znum').textContent = ++num; });
	});
	gasList.filter(z => !z.group).forEach((z, i) => { const r = gasRow(z); if (loose.children[i] !== r) loose.insertBefore(r, loose.children[i] || null); r.querySelector('.znum').textContent = ++num; });
	loose.classList.toggle('titled', gasGroups.length > 0 && loose.children.length > 0);
}
const gasPanel = document.getElementById('setGas');
gasPanel.addEventListener('change', async e => {
	const t = e.target, row = t.closest('[data-gas]'), grp = t.closest('[data-ggroup]');
	if (t.id === 'gasStockOff') {
		// DayZ's static gas zones (cfgeffectarea.json): the mod removes them, or makes them again.
		try { await api('POST', '/api/mod/gas/settings', { stockOff: t.checked }); document.getElementById('setErr').textContent = ''; }
		catch (err) { document.getElementById('setErr').textContent = err.message; }
		loadGas();
		return;
	}
	let path, body;
	if (t.dataset.gasf === 'offset' && row) {
		// Whole meters, -30 to +100; anything else is marked and not sent.
		const v = t.value.trim() === '' ? 0 : Number(t.value.trim());
		const ok = Number.isInteger(v) && v >= -30 && v <= 100;
		t.classList.toggle('bad', !ok);
		if (!ok) { document.getElementById('setErr').textContent = 'The offset is whole meters, -30 to +100'; return; }
		t.value = gasOffText(v);
		path = '/api/mod/gas/' + row.dataset.gas; body = { offset: v };
	}
	else if (t.dataset.gasf && row) { const f = t.dataset.gasf; path = '/api/mod/gas/' + row.dataset.gas; body = { [f]: f === 'name' ? t.value : f === 'radius' ? snap5(Number(t.value)) : Number(t.value) }; }
	else if (t.dataset.ggf && grp) { const f = t.dataset.ggf; path = '/api/mod/gas/groups/' + grp.dataset.ggroup; body = { [f]: f === 'name' ? t.value : Number(t.value) }; }
	else return;
	try { await api('PATCH', path, body); document.getElementById('setErr').textContent = ''; }
	catch (err) { document.getElementById('setErr').textContent = err.message; }
	loadGas();
});
gasPanel.addEventListener('click', async e => {
	const gb = e.target.closest('[data-ggact]');
	if (gb) {
		const id = +gb.closest('[data-ggroup]').dataset.ggroup, act = gb.dataset.ggact;
		if (act === 'fold') { gasOpen.has(String(id)) ? gasOpen.delete(String(id)) : gasOpen.add(String(id)); showGas(); }
		else if (act === 'draw') startGas(id);
		else if (act === 'del') { try { await api('DELETE', '/api/mod/gas/groups/' + id); } catch (err) { document.getElementById('setErr').textContent = err.message; } loadGas(); }
		return;
	}
	const b = e.target.closest('[data-gact2]'), row = e.target.closest('[data-gas]');
	if (!b || !row) return;
	const z = gasList.find(x => x.tag === row.dataset.gas);
	if (!z) return;
	if (b.dataset.gact2 === 'show') {
		closeLiveSettings();
		if (!eventCatOn.gas) toggleEventCat('gas'); // gas zones are drawn by the Events layer
		if (!eventStateOn.active) toggleEventState('active');
		map.fitBounds([[z.z - z.radius * 1.4, z.x - z.radius * 1.4], [z.z + z.radius * 1.4, z.x + z.radius * 1.4]]);
		return;
	}
	try { await api('DELETE', '/api/mod/gas/' + z.tag); } catch (err) { document.getElementById('setErr').textContent = err.message; }
	loadGas();
});
// Dragging a gas zone by its dotted handle onto a group puts it in; onto
// No group takes it out.
let gasDragTag = '';
function gasDropTarget(e) {
	const g = e.target.closest('#gasGroups [data-ggroup]');
	if (g) return { el: g, group: +g.dataset.ggroup };
	const l = e.target.closest('#gasList');
	return l ? { el: l, group: 0 } : null;
}
function gasDropClear() { gasPanel.querySelectorAll('.zdrop').forEach(x => x.classList.remove('zdrop')); }
gasPanel.addEventListener('dragstart', e => {
	const grip = e.target.closest && e.target.closest('.zgrip'), row = grip && grip.closest('[data-gas]');
	if (!row) return;
	gasDragTag = row.dataset.gas;
	e.dataTransfer.effectAllowed = 'move';
	e.dataTransfer.setData('text/plain', gasDragTag);
	e.dataTransfer.setDragImage(row, 20, 20);
	row.classList.add('dragging'); gasPanel.classList.add('zdragging');
});
gasPanel.addEventListener('dragend', () => {
	gasDragTag = ''; gasDropClear(); gasPanel.classList.remove('zdragging');
	gasPanel.querySelectorAll('.dragging').forEach(x => x.classList.remove('dragging'));
});
gasPanel.addEventListener('dragover', e => {
	if (!gasDragTag) return;
	const t = gasDropTarget(e);
	if (!t) { gasDropClear(); return; }
	e.preventDefault(); e.dataTransfer.dropEffect = 'move';
	if (!t.el.classList.contains('zdrop')) { gasDropClear(); t.el.classList.add('zdrop'); }
});
gasPanel.addEventListener('drop', async e => {
	const t = gasDragTag && gasDropTarget(e), tag = gasDragTag;
	if (!t) return;
	e.preventDefault(); gasDropClear();
	const z = gasList.find(x => x.tag === tag);
	if (!z || (z.group || 0) === t.group) return;
	if (t.group) gasOpen.add(String(t.group));
	try { await api('PATCH', '/api/mod/gas/' + tag, { group: t.group }); } catch (err) { document.getElementById('setErr').textContent = err.message; }
	loadGas();
});
async function addGasGroup() {
	let g;
	try { g = (await api('POST', '/api/mod/gas/groups', { name: '' })).group; } catch (err) { document.getElementById('setErr').textContent = err.message; return; }
	await loadGas();
	const n = document.querySelector('#gasGroups [data-ggroup="' + g.id + '"] [data-ggf="name"]');
	if (n) { n.focus(); n.select(); }
}
function startGas(group) { gasDrawGroup = group || 0; closeLiveSettings(); stopZoneEdit(); setBoxMode(true, 'gas'); }
async function placeGas(at, radius) {
	setBoxMode(false);
	let tag = '';
	try { tag = (await api('POST', '/api/mod/gas', { x: at.lng, z: at.lat, radius, group: gasDrawGroup })).zone.tag; }
	catch (err) { openLiveSettings('gas'); document.getElementById('setErr').textContent = err.message; return; }
	if (gasDrawGroup) gasOpen.add(String(gasDrawGroup));
	openLiveSettings('gas');
	await loadGas();
	const n = document.querySelector('#gasList [data-gas="' + tag + '"] [data-gasf="name"], #gasGroups [data-gas="' + tag + '"] [data-gasf="name"]');
	if (n) { n.focus(); n.select(); }
}

// ---- Notices: each popup's header and body (empty: its default) ----

let ntDefs = null, ntTab = '';

async function loadNotices() {
	try { showNotices(await api('GET', '/api/mod/notices')); }
	catch (e) { document.getElementById('setErr').textContent = e.message; }
}

// showNotices draws the list once, then only fills in the values.
function showNotices(d) {
	const list = document.getElementById('ntList');
	if (!ntDefs) {
		ntDefs = d.defs;
		const groups = [...new Set(ntDefs.map(n => n.group))];
		ntTab = ntTab || groups[0];
		setHTML(document.getElementById('ntTabs'), groups.map(g => '<button type="button" role="tab" data-ntab="' + esc(g) + '">' + esc(g) + '</button>').join(''));
		setHTML(list, groups.map(g => '<section class="pvecard" data-ngroup="' + esc(g) + '">' + ntDefs.filter(n => n.group === g).map(n =>
			'<div class="ntrow" data-nt="' + esc(n.key) + '"><label>' + esc(n.label) + (n.vars ? ' <span class="sub">' + esc(n.vars) + '</span>' : '') + '</label>' +
			'<input data-ntf="title" maxlength="64" placeholder="' + esc(n.title) + '" aria-label="' + esc(g + ': ' + n.label + ' header') + '">' +
			'<input data-ntf="text" maxlength="256" placeholder="' + esc(n.text) + '" aria-label="' + esc(g + ': ' + n.label + ' message') + '"></div>').join('') + '</section>').join(''));
	}
	showNoticeTab(ntTab);
	list.querySelectorAll('[data-nt]').forEach(r => {
		const v = d.set[r.dataset.nt] || {};
		r.querySelectorAll('[data-ntf]').forEach(i => { if (i !== document.activeElement) i.value = v[i.dataset.ntf] || ''; });
	});
}

// toggleNoticeValues shows or hides what each {value} fills in.
function toggleNoticeValues() {
	const v = document.getElementById('ntVals'), b = document.getElementById('ntValsBtn');
	v.hidden = !v.hidden;
	b.classList.toggle('on', !v.hidden);
	b.setAttribute('aria-expanded', !v.hidden);
}

// showNoticeTab shows one group's notices.
function showNoticeTab(g) {
	ntTab = g;
	document.querySelectorAll('#ntTabs [data-ntab]').forEach(b => { const on = b.dataset.ntab === g; b.classList.toggle('on', on); b.setAttribute('aria-selected', on); });
	document.querySelectorAll('#ntList [data-ngroup]').forEach(c => { c.hidden = c.dataset.ngroup !== g; });
}
document.getElementById('ntTabs').addEventListener('click', e => { const b = e.target.closest('[data-ntab]'); if (b) showNoticeTab(b.dataset.ntab); });

document.getElementById('ntList').addEventListener('change', async e => {
	const r = e.target.closest('[data-nt]');
	if (!r) return;
	const err = document.getElementById('setErr');
	err.textContent = '';
	const v = {};
	r.querySelectorAll('[data-ntf]').forEach(i => { v[i.dataset.ntf] = i.value.trim(); });
	try { showNotices(await api('POST', '/api/mod/notices', { [r.dataset.nt]: v })); }
	catch (x) { err.textContent = x.message; }
});

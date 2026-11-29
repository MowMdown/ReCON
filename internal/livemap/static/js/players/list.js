// ---- The player list: online and offline ----

function pct(v) { return Math.round((v || 0) * 100) + '%'; }

function dayMonth(d, month) { return new Date(2000, d[1] - 1, d[2]).toLocaleDateString(undefined, { month: month || 'short', day: 'numeric' }); }

function render() {
	const line = document.getElementById('modLine'), dot = document.getElementById('modDot');
	const connected = mod && mod.connected;
	if (!connected) {
		dot.className = 'dot off';
		const last = mod && mod.lastSync && !mod.lastSync.startsWith('0001') ? new Date(mod.lastSync) : null;
		line.textContent = 'No Connection to DayZ Server';
		line.title = last ? 'recon-mod last sent at ' + last.toLocaleTimeString() : 'recon-mod hasn\'t connected';
		document.getElementById('wxBadge').hidden = document.getElementById('timeBadge').hidden = true;
		// The map and picture still show: the mod's last map, or the only picture.
		const w = ((mod && mod.world) || (dataMaps.length === 1 ? dataMaps[0] : '')).toLowerCase();
		if (w) setWorld(w, SIZES[w] || (w === world && size) || 15360);
	} else {
		dot.className = 'dot';
		const w = (mod.world || '').toLowerCase();
		line.textContent = 'Connected to Server';
		line.title = 'recon-mod ' + (mod.mod || '') + ' · ' + (NAMES[w] || mod.world) + ' · ' + players.length + ' online';
		let s = SIZES[w];
		if (!s) s = Math.max(size || 0, Math.ceil(Math.max(1, ...players.map(p => Math.max(p.x, p.z))) / 1024) * 1024);
		setWorld(w, s);
		const wx = mod.weather || {};
		const wb = document.getElementById('wxBadge');
		wb.hidden = false;
		wb.textContent = '☁ ' + pct(wx.overcast) + ' · rain ' + pct(wx.rain) + ' · fog ' + pct(wx.fog) + (wx.snow > 0.005 ? ' · snow ' + pct(wx.snow) : '') +
			' · wind ' + (wx.windSpeed || 0).toFixed(0) + ' m/s from ' + compass(wx.windDir || 0);
		const tb = document.getElementById('timeBadge');
		tb.hidden = false;
		tb.textContent = 'In-game ' + pad(mod.date[3]) + ':' + pad(mod.date[4]) + ' · ' + dayMonth(mod.date) + (wx.timeFrozen ? ' (frozen)' : '');
	}
	setStatusCount(connected ? players.length + ' player(s) on the map' : '');
	renderList();
	drawMarkers();
	if (vehOn && players.some(p => p.seat >= 0)) drawVehicles(); // drivers' colors
	if (selGuid) renderPlayer();
	if (isOpen('wModal')) renderWorld();
}

function flagsOf(p) {
	const f = [];
	if (!p.alive) f.push(['r', 'dead']);
	if (p.unconscious) f.push(['r', 'knocked out']);
	if (p.bleeding) f.push(['r', 'bleeding']);
	if (p.restrained) f.push(['a', 'restrained']);
	if (p.brokenLegs === 1) f.push(['a', 'broken legs']);
	(p.illnesses || []).forEach(i => f.push(['a', i]));
	return f;
}

// The sidebar lists the players online, or everyone else ReCON has seen.
let plistMode = layerPref('plist', 'online') === 'offline' ? 'offline' : 'online', offline = null, offlineBy = {};

async function loadOffline() {
	try {
		const d = await api('GET', '/api/players/all');
		const live = new Set(players.map(p => p.guid.toLowerCase()));
		offline = (d.players || []).filter(p => p.guid && !live.has(p.guid.toLowerCase()))
			.map(p => ({ guid: p.guid.toLowerCase(), name: p.name || p.guid, lastSeen: p.lastSeenUnix, played: p.totalPlaytimeSeconds || 0 }))
			.sort((a, b) => b.lastSeen - a.lastSeen || a.name.localeCompare(b.name));
		offlineBy = Object.fromEntries(offline.map(p => [p.guid, p]));
	} catch (e) { return; }
	renderList();
	if (selGuid && !byGuid[selGuid]) renderPlayer();
}

function setPlistMode(m) {
	plistMode = m; setLayerPref('plist', m);
	renderList();
	if (m === 'offline') loadOffline();
}

setInterval(() => { if (plistMode === 'offline' || offline === null) loadOffline(); }, 30000);

// shortSpan is seconds as "40s", "12m", "5h" or (from 2 days) "3d".
function shortSpan(s) { s = Math.max(0, s); return s < 60 ? Math.round(s) + 's' : s < 3600 ? Math.round(s / 60) + 'm' : s < 172800 ? Math.round(s / 3600) + 'h' : Math.round(s / 86400) + 'd'; }

// activeText is time played as "48h", or "25m" under an hour.
function activeText(s) { return s >= 3600 ? Math.round(s / 3600) + 'h' : Math.max(1, Math.round(s / 60)) + 'm'; }

function playedText(s) { const h = s / 3600; return h >= 10 ? Math.round(h) + ' h played' : h >= 1 ? h.toFixed(1) + ' h played' : Math.max(1, Math.round(s / 60)) + ' min played'; }

function renderList() {
	const q = document.getElementById('find').value.trim().toLowerCase();
	const list = document.getElementById('plist');
	document.getElementById('nOnline').textContent = mod && mod.connected ? players.length : 0;
	document.getElementById('nOffline').textContent = offline ? offline.length : '…';
	document.querySelectorAll('.ptoggle [data-plist]').forEach(b => { const on = b.dataset.plist === plistMode; b.classList.toggle('on', on); b.setAttribute('aria-selected', on); });
	if (plistMode === 'offline') {
		if (!offline) { setHTML(list, '<div class="empty">Loading…</div>'); return; }
		const shown = offline.filter(p => !q || p.name.toLowerCase().includes(q) || p.guid.includes(q));
		if (!shown.length) { setHTML(list, '<div class="empty">' + (offline.length ? 'Nobody matches.' : 'Nobody offline yet.') + '</div>'); return; }
		setHTML(list, shown.slice(0, 300).map(p => '<button type="button" class="prow off' + (p.guid === selGuid ? ' sel' : '') + '" data-guid="' + p.guid + '">' +
			'<span class="d"></span><span class="n"><b>' + esc(p.name) + '</b><small>' + (p.lastSeen ? 'seen ' + agoText(p.lastSeen * 1000) : 'never seen') + ' · ' + playedText(p.played) + '</small></span><span></span></button>').join('') +
			(shown.length > 300 ? '<div class="empty">' + (shown.length - 300) + ' more: search to find them.</div>' : ''));
		return;
	}
	if (!mod || !mod.connected) {
		setHTML(list, '<div class="empty">The Live Map shows the players recon-mod, the DayZ server mod, reports. Once it is installed and sending to this ReCON, they appear here every second.</div>');
		return;
	}
	const shown = players.filter(p => !q || p.name.toLowerCase().includes(q));
	if (!shown.length) {
		setHTML(list, '<div class="empty">' + (players.length ? 'Nobody matches.' : 'Nobody is online.') + '</div>');
		return;
	}
	setHTML(list, shown.map(p => {
		const [hc] = hud('health', p.health);
		const what = p.vehicle ? 'in ' + vehicleOf(p) : (p.hands ? handsOf(p) : 'unarmed');
		const f = flagsOf(p).map(([k, t]) => '<span class="' + k + '">' + esc(t) + '</span>').join('');
		return '<button type="button" class="prow' + (p.guid === selGuid ? ' sel' : '') + '" data-guid="' + p.guid + '">' +
			'<span class="d" style="background:' + colorOf(p.guid) + '"></span>' +
			'<span class="n"><b>' + esc(p.name) + '</b><small>' + grid(p.x, p.z) + ' · ' + esc(what) + '</small>' + (f ? '<span class="flags">' + f + '</span>' : '') + '</span>' +
			'<span class="hb"><i style="width:' + Math.max(0, Math.min(100, p.health)) + '%;background:' + hc + '"></i></span></button>';
	}).join(''));
}

// followPlayer follows an online player on the map at the 100 m step: a
// click on them in the list, and Follow in a player's or vehicle's popup.
function followPlayer(guid) {
	const p = byGuid[guid];
	if (!p) return;
	track = { kind: 'player', id: guid };
	renderTrack();
	renderPlayerPopup();
	renderVehicle();
	map.setView([p.z, p.x], Math.min(map.getMaxZoom(), zoomForBar(100)));
}

// A click on an online player follows them; an offline one (no position)
// opens their dialog.
document.getElementById('plist').addEventListener('click', e => {
	const b = e.target.closest('.prow');
	if (!b) return;
	const g = b.dataset.guid;
	if (!byGuid[g]) { openPlayer(g); return; }
	followPlayer(g);
	document.querySelector('.mapwrap').scrollIntoView({ block: 'nearest', behavior: 'smooth' });
});

document.getElementById('find').addEventListener('input', renderList);

document.querySelector('.ptoggle').addEventListener('click', e => { const b = e.target.closest('[data-plist]'); if (b) setPlistMode(b.dataset.plist); });

loadOffline();

// ---- A player's popup on the map ----

// Their gear is read every 2 s while it is open (which keeps ReCON asking
// the mod for it).

const plPopup = L.popup({ autoPan: false, offset: [0, -6] });

let plOpen = null, plInv = null;

function openPlayerPopup(guid) {
	map.closePopup(vehPopup);
	plOpen = guid; plInv = null;
	renderPlayerPopup();
	plPopup.openOn(map);
	loadPlayerPopup();
}

async function loadPlayerPopup() {
	const g = plOpen;
	if (!g) return;
	try {
		const d = await api('GET', '/api/mod/players/' + g);
		if (g === plOpen) { plInv = d.inventory || null; renderPlayerPopup(); }
	} catch (e) { }
}

setInterval(() => { if (plOpen) loadPlayerPopup(); }, 2000);

// Following a vehicle follows its driver, so the map stays on them when
// they get out. vehDriver is who drives v (none: no Follow).
function vehDriver(v) { return crewOf(v).find(p => p.driver) || null; }

function followingVeh(v) {
	const d = vehDriver(v);
	return !!track && (track.kind === 'vehicle' ? track.id === v.id : !!d && track.id === d.guid);
}

function vehicleFollow(id) {
	const v = vehicles.find(x => x.id === id), d = v && vehDriver(v);
	if (!v) return;
	if (followingVeh(v)) setTrack(null);
	else if (d) followPlayer(d.guid);
	renderVehicle();
}

// playerFollow leaves the popup open: a moving player is hard to long-press.
function playerFollow(guid) {
	const following = track && track.kind === 'player' && track.id === guid;
	if (following) setTrack(null); else followPlayer(guid);
	renderPlayerPopup();
}

// playerPopupAct is the popup's Teleport (pick a spot) and Spawn.
function playerPopupAct(guid, a) {
	map.closePopup(plPopup);
	if (a === 'send') startPick(guid);
	else { openPlayer(guid); showPTab('spawn'); }
}

function renderPlayerPopup() {
	const p = plOpen && byGuid[plOpen];
	if (!plOpen) return;
	if (!p) { map.closePopup(plPopup); return; }
	const row = (k, v) => '<div class="row"><span>' + k + '</span><span>' + v + '</span></div>';
	const pc = (v, max) => Math.round(Math.max(0, Math.min(100, 100 * v / max))) + '%';
	const state = !p.alive ? 'Dead' : p.unconscious ? 'Unconscious' : p.restrained ? 'Restrained' : '';
	let h = '<div class="vpop" data-noicon>' + backLink('ply', p.guid) + '<h4>' + esc(p.name) + '</h4><div class="ty"></div>' +
		(state ? row('State', state) : '') +
		'<div class="stats2">' + [[['Health', pc(p.health, 100)], ['Food', pc(p.energy, 5000)]], [['Blood', pc(p.blood, 5000)], ['Water', pc(p.water, 5000)]]]
			.map(([[k1, v1], [k2, v2]]) => '<span class="k">' + k1 + '</span><span class="v">' + v1 + '</span><span class="sep">|</span><span class="k">' + k2 + '</span><span class="v">' + v2 + '</span>').join('') + '</div>' +
		(p.bleeding ? row('Bleeding', p.bleeding + (p.bleeding === 1 ? ' cut' : ' cuts')) : '') +
		(p.vehicle ? row('In', esc(vehicleOf(p))) : '') +
		'<div class="gear">';
	const worn = plInv && (plInv.items || []).filter(it => it.slot).sort((a, b) => (SLOT_RANK[a.slot] ?? 99) - (SLOT_RANK[b.slot] ?? 99));
	if (worn) h += worn.length ? worn.map(it => row(slotLabel(it.slot), esc(itemName(it)))).join('') : '<div class="muted">Nothing worn or held</div>';
	else h += (p.hands ? row('Hands', esc(handsOf(p))) : '') + '<div class="muted">Loading…</div>';
	const g = '\'' + p.guid + '\'', following = track && track.kind === 'player' && track.id === p.guid;
	h += '</div><div class="acts pairs">' +
		'<button type="button" onclick="event.stopPropagation(); openPlayer(' + g + ')" title="Their stats, inventory, spawning and actions">Info</button>' +
		'<button type="button" onclick="event.stopPropagation(); playerPopupAct(' + g + ', \'send\')" title="Click a place on the map to move them there">Teleport</button>' +
		'<button type="button" onclick="event.stopPropagation(); playerPopupAct(' + g + ', \'spawn\')" title="Spawn an item for them">Spawn</button>' +
		(following ? '<button type="button" class="on" onclick="event.stopPropagation(); playerFollow(' + g + ')" title="Stop keeping the map on them">Stop</button>'
			: '<button type="button" onclick="event.stopPropagation(); playerFollow(' + g + ')" title="Keep the map on them as they move">Follow</button>') + '</div></div>';
	plPopup.setLatLng([p.z, p.x]);
	// The grid is patched in place, outside h, so moving never rebuilds it.
	const setGrid = () => { const t = plPopup.getElement() && plPopup.getElement().querySelector('.ty'), gr = grid(p.x, p.z); if (t && t.textContent !== gr) t.textContent = gr; };
	if (h === plPopup._html) { setGrid(); return; } // unchanged: not rebuilt, so it doesn't flash
	plPopup._html = h;
	const old = plPopup.getElement() && plPopup.getElement().querySelector('.gear'), top = old ? old.scrollTop : 0;
	plPopup.setContent(h);
	setGrid();
	const now = plPopup.getElement() && plPopup.getElement().querySelector('.gear');
	if (now) now.scrollTop = top;
}

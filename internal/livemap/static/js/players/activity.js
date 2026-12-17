// ---- A player's activity: stats, events, and their trail on the map ----

let actData = null, actFor = null, actKind = '', deathKind = '';
const actOpen = new Set(); // the grouped Activity rows opened (by their newest event's id)
const ACT_KINDS = [['', 'All'], ['kill', 'Kills'], ['death', 'Deaths'], ['flag', 'Flags'], ['raid', 'Raids'], ['session', 'Sessions'], ['admin', 'Admin']];
const ACT_GROUP = { kill: 'kill', death: 'death', join: 'session', leave: 'session', respawn: 'session', admin: 'admin', raid: 'raid', teleport: 'flag', speed: 'flag' };
// The second row: what a death was, picked only while Deaths is.
const DEATH_KINDS = [['', 'All'], ['player', 'By players'], ['infected', 'Infected'], ['animal', 'Animals'], ['env', 'Environment'], ['ailment', 'Ailments']];
// Other deaths (no known cause) show under All only.

function deathKindOf(e) { const c = CAUSES[(e.detail && e.detail.cause) || '']; return c ? c[0] : 'other'; }

// saveFor is death e's record when the mod saved what they had then (for
// Restore…): their death within 10 s of it, with a saveId.
function saveFor(e) {
	if (!detail || actFor !== selGuid) return null;
	const at = Date.parse(e.at);
	return (detail.recentKills || []).find(r => r.victimGuid === selGuid && r.saveId && Math.abs(Date.parse(r.at) - at) <= 10000) || null;
}
// Map marks: [symbol (text, or SVG: a death is the Deaths layer's red X), color].
const ACT_MARK = { hit: ['✚', '#fdd663'], hurt: ['✖', '#f28b82'], kill: ['⚔', '#f28b82'], death: [DEATH_SVG, '#f28b82'], join: ['▶', '#81c995'], respawn: ['↻', '#81c995'],
	leave: ['■', '#f28b82'], admin: ['★', '#c58af9'], raid: ['⚒', '#fcad70'], teleport: ['⚠', '#ff5c5c'], speed: ['⚠', '#ff5c5c'] };

async function loadActivity() {
	const g = selGuid;
	if (!g) return;
	const hours = document.getElementById('actHours').value;
	document.getElementById('actWhen').textContent = 'Loading…';
	try {
		const d = await api('GET', '/api/mod/players/' + g + '/activity?hours=' + hours);
		if (g !== selGuid) return;
		actData = d.activity; actFor = g;
		document.getElementById('actWhen').textContent = '';
		renderActivity();
	} catch (e) { document.getElementById('actWhen').textContent = e.message; }
}

function renderActivity() {
	const a = actData;
	if (!a) return;
	const s = a.stats, km = s.covered >= 1000 ? (s.covered / 1000).toFixed(1) + ' km' : s.covered + ' m';
	const hs = s.hitsDealt ? Math.round(100 * s.headshots / s.hitsDealt) + '%' : '–';
	const tile = (k, v, bad) => '<div class="tile' + (bad ? ' bad' : '') + '"><div class="k">' + k + '</div><div class="v">' + v + '</div></div>';
	document.getElementById('actStats').innerHTML =
		tile('Kills / deaths', s.kills + ' / ' + s.deaths) + tile('Hits dealt / taken', s.hitsDealt + ' / ' + s.hitsTaken) +
		tile('Headshots', s.headshots + ' · ' + hs) + tile('Longest kill', s.longestKill ? Math.round(s.longestKill) + ' m' : '–') +
		tile('Covered', km) + tile('Flags', s.flags, s.flags > 0);
	setHTML(document.getElementById('actKinds'), ACT_KINDS.map(([k, t]) =>
		'<button type="button" data-actkind="' + k + '"' + (k === actKind ? ' class="on"' : '') + '>' + t + '</button>').join(''));
	const deaths = a.events.filter(e => e.kind === 'death'), counts = {};
	deaths.forEach(e => { const k = deathKindOf(e); counts[k] = (counts[k] || 0) + 1; });
	setHTML(document.getElementById('actDeathKinds'), DEATH_KINDS.map(([k, t]) =>
		'<button type="button" data-deathkind="' + k + '"' + (actKind === 'death' && k === deathKind ? ' class="on"' : '') +
		(actKind !== 'death' || (k && !counts[k]) ? ' disabled' : '') + '>' + t + ' ' + (k ? counts[k] || 0 : deaths.length) + '</button>').join(''));
	// Damage from infected isn't listed (older logs have it): only a death by them.
	const shown = a.events.filter(e => !(e.kind === 'hurt' && actShort(e) === 'Hurt - Infected') &&
		(!actKind || (actKind === 'flag' ? e.flag : ACT_GROUP[e.kind] === actKind) &&
		(actKind !== 'death' || !deathKind || deathKindOf(e) === deathKind))).reverse();
	// Hits and hurts in a row from the same one (5 hits by a player, none
	// more than 10 s apart), and admin actions in a row (none more than 5 min
	// apart), are one row, the newest, "×5".
	const runs = [];
	for (const e of shown) {
		const r = runs[runs.length - 1], last = r && r[r.length - 1], gap = last && Date.parse(last.at) - Date.parse(e.at); // at: a date string
		if (last && (e.kind === 'hurt' || e.kind === 'hit') && e.kind === last.kind && actShort(e) === actShort(last) && gap <= 10000) r.push(e);
		else if (last && e.kind === 'admin' && last.kind === 'admin' && gap <= 300000) r.push(e);
		else runs.push([e]);
	}
	// A row for one event (sub: one inside an opened group).
	const evRow = (e, sub) => {
		const [sym, col] = ACT_MARK[e.kind] || ['•', 'var(--lm-muted)'];
		const save = e.kind === 'death' && saveFor(e);
		const rs = save ? '<button type="button" class="rs" data-kill="' + save.id + '" title="Give back chosen items from what they had (' + save.saveItems + ' items' +
			(save.restored ? ', ' + save.restored + ' given back already' : '') + ')">Restore…</button>' : '';
		return '<tr data-actid="' + e.id + '" class="' + (e.flag ? 'flagged' : '') + (sub ? ' sub' : '') + '"><td class="muted when">' + new Date(e.at).toLocaleDateString() + ' <span>' + new Date(e.at).toLocaleTimeString() + '</span></td>' +
			'<td><span style="color:' + col + '">' + sym + '</span> ' + esc(e.text) + '</td><td class="muted">' + grid(e.x, e.z) + '</td><td class="rcol">' + rs + '</td></tr>';
	};
	// A group's row opens or closes it (its events listed under it); hovering
	// it lists them too.
	const grpRow = run => {
		const e = run[0], [sym, col] = ACT_MARK[e.kind] || ['•', 'var(--lm-muted)'], open = actOpen.has(e.id);
		return '<tr data-actgrp="' + e.id + '" class="grp' + (open ? ' open' : '') + '" aria-expanded="' + open + '"><td class="muted when">' + new Date(e.at).toLocaleDateString() + ' <span>' + new Date(e.at).toLocaleTimeString() + '</span></td>' +
			'<td title="' + esc(run.map(x => x.text + ' · ' + new Date(x.at).toLocaleTimeString()).join('\n')) + '"><span style="color:' + col + '">' + sym + '</span> ' + esc((e.kind === 'admin' ? 'Admin' : actShort(e)) + ' ×' + run.length) +
			' <span class="ch"></span></td><td class="muted">' + grid(e.x, e.z) + '</td><td class="rcol"></td></tr>' +
			(open ? run.map(x => evRow(x, true)).join('') : '');
	};
	setHTML(document.getElementById('actList'), runs.length ? runs.map(run => run.length > 1 ? grpRow(run) : evRow(run[0])).join('') : '<tr><td class="muted">Nothing in this time.</td></tr>');
}

document.getElementById('actKinds').addEventListener('click', e => {
	const b = e.target.closest('[data-actkind]');
	if (b) { actKind = b.dataset.actkind; deathKind = ''; renderActivity(); }
});

document.getElementById('actDeathKinds').addEventListener('click', e => {
	const b = e.target.closest('[data-deathkind]');
	if (b && !b.disabled) { deathKind = b.dataset.deathkind; renderActivity(); }
});

// Clicking an event shows its spot on the big map, with the trail; Restore…
// opens what they had when they died.
document.getElementById('actList').addEventListener('click', e => {
	const rb = e.target.closest('[data-kill]');
	if (rb) { const k = (detail.recentKills || []).find(r => r.id === +rb.dataset.kill); if (k) openRestore(k); return; }
	const gr = e.target.closest('[data-actgrp]');
	if (gr) { const id = +gr.dataset.actgrp; if (!actOpen.delete(id)) actOpen.add(id); renderActivity(); return; }
	const r = e.target.closest('[data-actid]');
	if (!r || !actData) return;
	const ev = actData.events.find(o => o.id === +r.dataset.actid);
	if (ev) showTrail(ev);
});

// ---- The trail (a ghost of where they went) ----

let trailLayer = null, trailLive = null; // trailLive: {g, color, last: [at, x, z], line} while it keeps drawing
let trailEvents = [], trailMarkLayer = null; // the events shown, and their marks
const ACT_NEAR_M = 50; // events of one kind this close on the ground are one mark
const actPopup = L.popup({ autoPan: false, offset: [0, -6] });

// showTrail draws the loaded activity on the big map (closing the dialog):
// the path in their color, faded, broken at gaps and teleports, and a mark
// for each event. focus: an event to zoom to.
function showTrail(focus) {
	if (!actData || !actFor) return;
	const g = actFor, name = (byGuid[g] || offlineBy[g] || {}).name || 'Player';
	clearTrail();
	trailLayer = L.layerGroup().addTo(map);
	const color = colorOf(g);
	let seg = [], all = [];
	const flush = () => { if (seg.length > 1) L.polyline(seg, { color, weight: 3, opacity: 0.55, interactive: false }).addTo(trailLayer); seg = []; };
	let last = null;
	for (const [at, x, z] of actData.points) {
		if (last && (at - last[0] > 120000 || Math.hypot(x - last[1], z - last[2]) > 100)) flush();
		seg.push([z, x]); all.push([z, x]); last = [at, x, z];
	}
	flush();
	trailLive = { g, color, last, line: null };
	for (const e of actData.events) {
		const d = e.detail;
		if (e.kind === 'teleport' && d) L.polyline([[d.fromZ, d.fromX], [e.z, e.x]], { color: '#ff5c5c', weight: 2, dashArray: '4 6', interactive: false }).addTo(trailLayer);
		// A kill: gray dashes from where the killer stood to where it happened.
		if ((e.kind === 'kill' || e.kind === 'death') && d && d.fromX != null) L.polyline([[d.fromZ, d.fromX], [e.z, e.x]], { color: '#9aa0a6', weight: 2, dashArray: '5 6', interactive: false }).addTo(trailLayer);
		all.push([e.z, e.x]);
	}
	trailEvents = actData.events;
	trailMarkLayer = L.layerGroup().addTo(trailLayer);
	drawActMarks();
	const b = document.getElementById('trailBtn');
	b.hidden = false; b.textContent = 'Activity: ' + name + ' ✕';
	closePlayer();
	if (focus) map.setView([focus.z, focus.x], Math.max(map.getZoom(), map.getMaxZoom() - 2));
	else if (all.length) map.fitBounds(L.latLngBounds(all), { padding: [40, 40], maxZoom: map.getMaxZoom() - 2 });
}

// drawActMarks draws the trail's event marks: events of the same kind (same
// text, as in the Activity list) within ACT_NEAR_M of each other are one mark
// "×N" at their middle, at every zoom. Marks of different kinds can sit on one
// another: clicking any lists every event within ACT_NEAR_M of it, all kinds.
function drawActMarks() {
	if (!trailMarkLayer) return;
	trailMarkLayer.clearLayers();
	const groups = [];
	for (const evs of actKinds(trailEvents)) for (const e of evs) {
		const g = groups.find(g => g.k === evs && Math.hypot(e.x - g.x, e.z - g.z) < ACT_NEAR_M);
		if (g) { g.evs.push(e); g.x += (e.x - g.x) / g.evs.length; g.z += (e.z - g.z) / g.evs.length; }
		else groups.push({ k: evs, evs: [e], x: e.x, z: e.z });
	}
	for (const g of groups) {
		const spot = groups.filter(o => Math.hypot(o.x - g.x, o.z - g.z) < ACT_NEAR_M).flatMap(o => o.evs);
		actMark(g.evs, [g.z, g.x], spot);
	}
}

// actKinds splits events into those of the same kind and text ("Hurt -
// Infected"), each newest first, in the order first seen.
function actKinds(evs) {
	const out = [], by = {};
	for (const e of evs.slice().sort((a, b) => Date.parse(b.at) - Date.parse(a.at))) {
		const k = e.kind + '|' + actShort(e);
		if (by[k]) by[k].push(e); else out.push(by[k] = [e]);
	}
	return out;
}

// actMark is the mark for events evs (one kind, newest first; ×N when more
// than one) at at. A click lists spot: its events and those of the marks near it.
function actMark(evs, at, spot) {
	const e = evs[0], [sym, col] = ACT_MARK[e.kind] || ['•', '#ccc'];
	const n = evs.length > 1 ? '<span class="n">×' + evs.length + '</span>' : '';
	const tip = evs.length > 1 ? esc(actShort(e)) + ' ×' + evs.length + '<br><span class="muted">' + new Date(evs[evs.length - 1].at).toLocaleString() + ' to ' + new Date(e.at).toLocaleTimeString() + '</span>'
		: esc(e.text) + '<br><span class="muted">' + new Date(e.at).toLocaleString() + '</span>';
	const m = L.marker(at, { icon: L.divIcon({ className: 'actmark' + (n ? ' grp' : ''), iconSize: [0, 0],
		html: '<span class="sym" style="color:' + col + '">' + sym + '</span>' + n }) })
		.bindTooltip(tip + (spot.length > 1 ? '<br><span class="muted">Click to list this spot</span>' : '')).addTo(trailMarkLayer);
	if (spot.length > 1) m.on('click', () => openActList(m, spot));
}

// openActList lists a spot's events in a popup, newest first, the same ones
// (same text) as one row "×N"; a row's tooltip has each one's time.
function openActList(m, evs) {
	const html = actKinds(evs).map(evs => {
		const e = evs[0];
		const [sym, col] = ACT_MARK[e.kind] || ['•', '#ccc'];
		return '<div class="arow" title="' + esc(evs.map(x => x.text + ' · ' + new Date(x.at).toLocaleString()).join('\n')) + '">' +
			'<span style="color:' + col + '">' + sym + '</span><span class="nm">' + esc(evs.length > 1 ? actShort(e) + ' ×' + evs.length : e.text) + '</span></div>';
	}).join('');
	m.closeTooltip();
	actPopup.setLatLng(m.getLatLng()).setContent('<div class="vpop gpop spop" data-noicon><h4>' + evs.length + ' Events</h4><div class="ty">' + grid(m.getLatLng().lng, m.getLatLng().lat) + '</div>' +
		'<div class="glist">' + html + '</div></div>').openOn(map);
}

// extendTrail adds where they are now to the trail shown (each poll), the
// line broken at the same gaps and teleports as the loaded one.
function extendTrail() {
	const t = trailLive, p = t && trailLayer && byGuid[t.g];
	if (!p) return;
	const now = Date.now(), l = t.last, far = l ? Math.hypot(p.x - l[1], p.z - l[2]) : 0;
	if (l && far < 1) { t.last = [now, l[1], l[2]]; return; } // standing still
	if (!l || now - l[0] > 120000 || far > 100) t.line = null;
	if (!t.line) t.line = L.polyline(l && !(now - l[0] > 120000 || far > 100) ? [[l[2], l[1]]] : [], { color: t.color, weight: 3, opacity: 0.55, interactive: false }).addTo(trailLayer);
	t.line.addLatLng([p.z, p.x]);
	t.last = [now, p.x, p.z];
}

// actShort is an event's text for the spot list: a hit or hurt keeps who or
// what did it ("Hurt - Infected", "Hit By Name"), not damage, body part or range.
function actShort(e) {
	if (e.kind === 'hit') return 'Hit ' + (e.otherName || '');
	if (e.kind !== 'hurt') return e.text;
	if (e.otherName) return 'Hit By ' + e.otherName;
	const w = (e.detail && e.detail.weapon) || '';
	const by = /^Zmb/i.test(w) ? 'Infected' : /^Animal_/i.test(w) ? 'Animal' : w;
	return 'Hurt' + (by ? ' - ' + by : '');
}

function clearTrail() {
	trailLive = null;
	trailEvents = []; trailMarkLayer = null;
	map.closePopup(actPopup);
	if (trailLayer) { trailLayer.remove(); trailLayer = null; }
	document.getElementById('trailBtn').hidden = true;
}

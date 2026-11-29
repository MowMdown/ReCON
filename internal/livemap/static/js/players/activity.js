// ---- A player's activity: stats, events, and their trail on the map ----

let actData = null, actFor = null, actKind = '';
const ACT_KINDS = [['', 'All'], ['combat', 'Combat'], ['flag', 'Flags'], ['session', 'Joins & leaves'], ['admin', 'Admin'], ['raid', 'Raids']];
const ACT_GROUP = { hit: 'combat', hurt: 'combat', kill: 'combat', death: 'combat', join: 'session', leave: 'session', admin: 'admin', raid: 'raid', teleport: 'flag', speed: 'flag' };
// Map marks: [symbol (text, or SVG: a death is the Deaths layer's red X), color].
const ACT_MARK = { hit: ['✚', '#fdd663'], hurt: ['✖', '#f28b82'], kill: ['⚔', '#f28b82'], death: [DEATH_SVG, '#f28b82'], join: ['▶', '#81c995'],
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
		document.getElementById('actWhen').textContent = actData.events.length + ' events · ' + actData.points.length + ' points';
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
	document.getElementById('actKinds').innerHTML = ACT_KINDS.map(([k, t]) =>
		'<button type="button" data-actkind="' + k + '"' + (k === actKind ? ' class="on"' : '') + '>' + t + '</button>').join('');
	const shown = a.events.filter(e => !actKind || (actKind === 'flag' ? e.flag : ACT_GROUP[e.kind] === actKind)).reverse();
	document.getElementById('actList').innerHTML = shown.length ? shown.map(e => {
		const [sym, col] = ACT_MARK[e.kind] || ['•', 'var(--lm-muted)'];
		return '<tr data-actid="' + e.id + '" class="' + (e.flag ? 'flagged' : '') + '"><td class="muted">' + new Date(e.at).toLocaleString() + '</td>' +
			'<td><span style="color:' + col + '">' + sym + '</span> ' + esc(e.text) + '</td><td class="muted">' + grid(e.x, e.z) + '</td></tr>';
	}).join('') : '<tr><td class="muted">Nothing in this time.</td></tr>';
}

document.getElementById('actKinds').addEventListener('click', e => {
	const b = e.target.closest('[data-actkind]');
	if (b) { actKind = b.dataset.actkind; renderActivity(); }
});

// Clicking an event shows its spot on the big map, with the trail.
document.getElementById('actList').addEventListener('click', e => {
	const r = e.target.closest('[data-actid]');
	if (!r || !actData) return;
	const ev = actData.events.find(o => o.id === +r.dataset.actid);
	if (ev) showTrail(ev);
});

// ---- The trail (a ghost of where they went) ----

let trailLayer = null;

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
	for (const e of actData.events) {
		if (e.kind === 'teleport' && e.detail) L.polyline([[e.detail.fromZ, e.detail.fromX], [e.z, e.x]], { color: '#ff5c5c', weight: 2, dashArray: '4 6', interactive: false }).addTo(trailLayer);
		const [sym, col] = ACT_MARK[e.kind] || ['•', '#ccc'];
		L.marker([e.z, e.x], { icon: L.divIcon({ className: 'actmark', html: '<span style="color:' + col + '">' + sym + '</span>', iconSize: [18, 18] }) })
			.bindTooltip(esc(e.text) + '<br><span class="muted">' + new Date(e.at).toLocaleString() + '</span>').addTo(trailLayer);
		all.push([e.z, e.x]);
	}
	const b = document.getElementById('trailBtn');
	b.hidden = false; b.textContent = 'Trail: ' + name + ' ✕';
	closePlayer();
	if (focus) map.setView([focus.z, focus.x], Math.max(map.getZoom(), map.getMaxZoom() - 2));
	else if (all.length) map.fitBounds(L.latLngBounds(all), { padding: [40, 40], maxZoom: map.getMaxZoom() - 2 });
}

function clearTrail() {
	if (trailLayer) { trailLayer.remove(); trailLayer = null; }
	document.getElementById('trailBtn').hidden = true;
}

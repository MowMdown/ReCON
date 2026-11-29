// ---- A player's dialog: open, close, tabs ----

function openPlayer(guid) {
	map.closePopup(plPopup);
	resetMini();
	calMode = false; calNote = '';
	drag = null; pending = {}; staged = {};
	selGuid = guid;
	calUI();
	clearTeleport();
	detail = null;
	invSel = null;
	invAsked = Date.now();
	showPTab(pTab);
	document.getElementById('pErr').textContent = '';
	document.getElementById('pModal').style.display = 'flex';
	const p = byGuid[guid];
	if (p) map.panTo([p.z, p.x]);
	render();
	loadDetail();
}

function closePlayer() {
	calMode = false; calNote = '';
	document.getElementById('pModal').style.display = 'none';
	selGuid = null;
	render();
}

function stepPlayer(dir) {
	const list = !byGuid[selGuid] && offlineBy[selGuid] ? offline : players;
	if (!list || !list.length) return;
	const i = list.findIndex(p => p.guid === selGuid);
	openPlayer(list[(i < 0 ? 0 : i + dir + list.length) % list.length].guid);
}

function openInPlayers() { location.href = '/players#details=' + selGuid; }

async function loadDetail() {
	const g = selGuid;
	if (!g) return;
	try {
		const d = await api('GET', '/api/mod/players/' + g);
		if (g === selGuid) { detail = d; renderPlayer(); }
	} catch (e) { }
}

// Every 2 s while open, which keeps ReCON asking the mod for their inventory.
setInterval(() => { if (selGuid) loadDetail(); }, 2000);

let pTab = 'stats';

function showPTab(name) {
	pTab = name;
	document.querySelectorAll('#pTabs button').forEach(b => {
		const on = b.dataset.ptab === name;
		b.classList.toggle('on', on);
		b.setAttribute('aria-selected', on);
	});
	document.querySelectorAll('#pModal .ppane').forEach(p => p.hidden = p.dataset.ppane !== name);
	if (name === 'spawn') loadItems();
	if (name === 'activity') loadActivity();
}

document.getElementById('pTabs').addEventListener('click', e => {
	const b = e.target.closest('[data-ptab]');
	if (b) showPTab(b.dataset.ptab);
});

// ---- The stat bars, dragging them, and rendering the player ----

function bar(label, v, max, color, blink, text) {
	return '<div class="bar' + (blink ? ' blink' : '') + '"><span class="k">' + label + '</span><div class="track"><div class="fill" style="width:' +
		Math.max(0, Math.min(100, 100 * v / max)) + '%;background:' + color + '"></div></div><span class="v" style="color:' + color + '">' + text + '</span></div>';
}

function num(v) { return Math.round(v).toLocaleString(); }

// Draggable stat bars: a drag stages the new value (staged, by stat) and
// Save sends them all. pending is what was sent and not yet answered, by
// stat: { value, id } (the command).
let drag = null, pending = {}, staged = {};

const STAT_LABEL = { health: 'health', blood: 'blood', water: 'water', energy: 'food', heatBuffer: 'comfort' };

function statText(stat, v, max) { return stat === 'heatBuffer' ? Math.round(100 * v / max) + '%' : num(v); }

function dragBar(stat, label, v, max, color, blink, text, extra) {
	const now = Math.max(0, Math.min(100, 100 * v / max));
	const pend = pending[stat], st = pend ? undefined : staged[stat];
	const fmt = x => statText(stat, x, max);
	let shown = text, ghost = '', at = now;
	if (pend) shown = '<span class="pend">setting ' + fmt(pend.value) + '…</span>';
	else if (st !== undefined) {
		at = Math.max(0, Math.min(100, 100 * st / max));
		ghost = '<div class="ghost" style="left:' + Math.min(now, at) + '%;width:' + Math.abs(at - now) + '%"></div>';
		shown = esc(fmt(v)) + ' → <span class="to">' + esc(fmt(st)) + '</span>';
	}
	return '<div class="bar can' + (st !== undefined ? ' staged' : '') + (blink && !pend ? ' blink' : '') + '" data-stat="' + stat + '" data-max="' + max + '" data-v="' + v + '">' +
		'<span class="k">' + label + '</span><div class="track" title="Drag to set ' + STAT_LABEL[stat] + ', then Save">' +
		'<div class="fill" style="width:' + now + '%;background:' + color + '"></div>' + extra + ghost +
		'<div class="handle" style="left:' + at + '%"></div></div>' +
		'<span class="v" style="color:' + color + '">' + shown + '</span></div>';
}

// valueAt is the stat's value under the pointer, rounded to a sensible step.
function valueAt(row, clientX) {
	const r = row.querySelector('.track').getBoundingClientRect(), max = +row.dataset.max;
	const frac = Math.max(0, Math.min(1, (clientX - r.left) / r.width));
	const step = max >= 1000 ? 50 : max > 30 ? 1 : max / 100;
	return Math.round(frac * max / step) * step;
}

function dragText(row, v) { return statText(row.dataset.stat, v, +row.dataset.max); }

function showDrag(v) {
	const row = drag.row, max = +row.dataset.max, from = 100 * drag.from / max, to = 100 * v / max;
	const track = row.querySelector('.track');
	track.querySelectorAll('.ghost, .tip').forEach(e => e.remove());
	track.insertAdjacentHTML('beforeend', '<div class="ghost" style="left:' + Math.min(from, to) + '%;width:' + Math.abs(to - from) + '%"></div>' +
		'<div class="tip" style="left:' + to + '%">' + dragText(row, v) + '</div>');
	row.querySelector('.handle').style.left = to + '%';
	row.querySelector('.v').innerHTML = esc(dragText(row, drag.from)) + ' → <span class="to">' + esc(dragText(row, v)) + '</span>';
	drag.value = v;
}

// endDrag stages where the bar was let go (keep), or drops the drag (Esc).
function endDrag(keep) {
	if (!drag) return;
	const d = drag;
	drag = null;
	d.row.classList.remove('drag');
	if (keep) {
		const stat = d.row.dataset.stat;
		if (Math.abs(d.value - d.from) > 1e-6) staged[stat] = d.value;
		else delete staged[stat];
	}
	renderPlayer();
}

async function saveStats() {
	const err = document.getElementById('pErr');
	err.textContent = '';
	const ids = [];
	for (const stat of Object.keys(staged)) {
		const value = staged[stat];
		try {
			const r = await api('POST', '/api/mod/players/' + selGuid + '/set', { stat, value });
			pending[stat] = { value, id: r.command.id };
			ids.push(r.command.id);
			delete staged[stat];
		} catch (e) { err.textContent = 'Setting ' + STAT_LABEL[stat] + ': ' + e.message; break; }
	}
	if (ids.length) lastBatch = ids;
	poll();
	renderPlayer();
}

function resetStats() { staged = {}; renderPlayer(); }

document.getElementById('pBars').addEventListener('pointerdown', e => {
	const row = e.target.closest('.bar.can');
	if (!row || !e.target.closest('.track') || e.button !== 0 || pending[row.dataset.stat]) return;
	e.preventDefault();
	document.getElementById('pErr').textContent = '';
	const live = +row.dataset.v, st = staged[row.dataset.stat];
	drag = { row, from: live, value: st !== undefined ? st : live, pointer: e.pointerId };
	row.classList.add('drag');
	row.querySelector('.track').setPointerCapture(e.pointerId);
	showDrag(valueAt(row, e.clientX));
});

document.getElementById('pBars').addEventListener('pointermove', e => { if (drag && e.pointerId === drag.pointer) showDrag(valueAt(drag.row, e.clientX)); });

document.getElementById('pBars').addEventListener('pointerup', e => { if (drag && e.pointerId === drag.pointer) endDrag(true); });

document.getElementById('pBars').addEventListener('pointercancel', () => endDrag(false));

// clearPending drops what the mod has answered, showing any failure.
function clearPending() {
	for (const stat in pending) {
		const c = pending[stat].id && commands.find(x => x.id === pending[stat].id);
		if (!c || c.status === 'queued' || c.status === 'sent') continue;
		if (c.status !== 'done') document.getElementById('pErr').textContent = 'Setting ' + STAT_LABEL[stat] + ' ' + c.status + (c.error ? ': ' + c.error : '');
		delete pending[stat];
	}
}

function renderPlayer() {
	clearPending();
	const p = byGuid[selGuid], o = offlineBy[selGuid];
	document.getElementById('pName').textContent = p ? p.name : o ? o.name : 'Player';
	const badge = document.getElementById('pBadge');
	badge.textContent = p ? (p.alive ? 'Online' : 'Dead') : 'Offline';
	badge.className = 'badge ' + (p && p.alive ? 'online' : 'gone');
	document.getElementById('pGuid').textContent = selGuid;
	document.getElementById('pWhen').textContent = p && mod && mod.connected ? 'Online · Updated ' + shortSpan((Date.now() - new Date(mod.lastSync)) / 1000)
		: 'Offline' + (o && o.lastSeen ? ' · Last seen: ' + shortSpan((Date.now() - o.lastSeen * 1000) / 1000) + ' ago' : '') + (o ? ' · ' + activeText(o.played) + ' active' : '');
	// Offline: what ReCON keeps, without the actions that need them online.
	document.querySelector('#pModal .pbox').classList.toggle('offline', !p);
	const spawnBtn = document.querySelector('#fSpawn .setfoot button.go');
	spawnBtn.disabled = !p;
	spawnBtn.title = p ? '' : 'They aren\'t on the server now';
	document.getElementById('pPos').innerHTML = p ? 'Grid <b>' + grid(p.x, p.z) + '</b>' : '';
	if (p) {
		let h = '';
		for (const [k, label, max] of [['health', 'Health', 100], ['blood', 'Blood', 5000], ['water', 'Water', 5000], ['energy', 'Food', 5000]]) {
			const [c, b] = hud(k, p[k]);
			h += dragBar(k, label, p[k], max, c, b, num(p[k]) + ' / ' + num(max), '');
		}
		h += bar('Shock', p.shock, 100, 'var(--lm-muted)', false, num(p.shock) + ' / 100');
		// Stamina, with a mark at the cap their load sets.
		const sMax = p.staminaMax || 100, sCap = p.staminaCap > 0 ? Math.min(p.staminaCap, sMax) : sMax;
		h += '<div class="bar"><span class="k">Stamina</span><div class="track"><div class="fill" style="width:' + Math.max(0, Math.min(100, 100 * p.stamina / sMax)) + '%;background:var(--lm-muted)"></div>' +
			(sCap < sMax ? '<div class="cap" style="left:' + (100 * sCap / sMax) + '%" title="The most their load lets them have"></div>' : '') +
			'</div><span class="v" style="color:var(--lm-muted)">' + num(p.stamina) + ' / ' + num(sMax) + (sCap < sMax - 0.5 ? ' · cap ' + num(sCap) : '') + '</span></div>';
		const [tc, tb, tt] = temp(p.heat);
		h += '<div class="bar' + (tb ? ' blink' : '') + '"><span class="k">Temp</span><div class="track temp"><div class="mark" style="left:calc(' + (50 + 50 * Math.max(-1, Math.min(1, p.heat))) + '% - 1px);background:' + tc + '"></div></div><span class="v" style="color:' + tc + '">' + tt + '</span></div>';
		const hbFrac = Math.max(0, Math.min(1, p.heatBuffer / (p.heatBufferMax || 30)));
		const stage = ['none', '+', '++', '+++'][p.heatBufferStage] || 'none';
		h += dragBar('heatBuffer', 'Comfort', p.heatBuffer, p.heatBufferMax || 30, 'var(--hud-white)', false, stage + ' · ' + Math.round(100 * hbFrac) + '%',
			p.heatBufferCap > 0 ? '<div class="cap" style="left:' + (100 * p.heatBufferCap) + '%" title="The most their clothes allow"></div>' : '');
		const n = Object.keys(staged).length;
		// Always there; the buttons are grayed out until a bar is moved.
		const foot = '<div class="savebar' + (n ? '' : ' none') + '"><span>' + (n ? n + (n === 1 ? ' change' : ' changes') + ' not saved' : '') + '</span><span class="sp"></span>' +
			'<button type="button" class="go" onclick="saveStats()"' + (n ? '' : ' disabled') + '>Save</button><button type="button" onclick="resetStats()"' + (n ? '' : ' disabled') + '>Reset</button></div>';
		if (!drag) document.getElementById('pBars').innerHTML = h; // a redraw would drop the drag
		// Apart from the bars (redrawn every second), so a click on Save isn't lost.
		const save = document.getElementById('pSave');
		if (save.getAttribute('data-n') !== String(n)) { save.innerHTML = foot; save.setAttribute('data-n', n); }
		// [color, text, cure (clicking it takes that one away), the illness's bit]
		const chips = [];
		chips.push(p.bleeding ? ['red', 'Bleeding · ' + p.bleeding + (p.bleeding === 1 ? ' wound' : ' wounds'), 'bleeding'] : ['', 'Not bleeding']);
		const bits = [];
		for (let b = 0; b < 11; b++) if (p.agents & (1 << b)) bits.push(1 << b); // in the order illnesses names them
		(p.illnesses || []).forEach((i, n) => chips.push(['amber', i[0].toUpperCase() + i.slice(1), 'illness', bits[n]]));
		if (p.wet) chips.push(['blue', 'Wet', 'wet']);
		chips.push(p.brokenLegs === 1 ? ['red', 'Broken legs', 'legs'] : p.brokenLegs === 2 ? ['amber', 'Legs splinted', 'legs'] : ['', 'Legs fine']);
		chips.push(p.unconscious ? ['red', 'Knocked out', 'unconscious'] : ['', 'Conscious']);
		chips.push(p.restrained ? ['amber', 'Restrained', 'restrained'] : ['', 'Not restrained']);
		// ReCON's toggles, while on: clicking turns them off.
		if (p.god) chips.push(['blue', 'God mode', 'off:god']);
		if (p.aiIgnore) chips.push(['blue', 'AI ignore', 'off:aiIgnore']);
		if (p.frozen) chips.push(['blue', 'Frozen', 'off:freeze']);
		const chipHTML = chips.map(([c, t, cure, bit]) => cure
			? '<button type="button" class="chip cure ' + c + '" data-cure="' + cure + '" data-bit="' + (bit || 0) + '" title="' + (cure.startsWith('off:') ? 'Click to turn off' : 'Click to cure') + '">' + esc(t) + '</button>'
			: '<span class="chip ' + c + '">' + esc(t) + '</span>').join('');
		const chipBox = document.getElementById('pChips');
		if (chipBox.innerHTML !== chipHTML) chipBox.innerHTML = chipHTML; // unchanged: keep it, so a click isn't lost
		document.getElementById('tHands').textContent = p.hands ? handsOf(p) : 'Nothing';
		document.getElementById('tVehicle').textContent = p.vehicle ? vehicleOf(p) : 'On foot';
		document.getElementById('tKD').innerHTML = p.kills + ' / ' + p.deaths + ' <span class="s">this session</span>';
		setMiniOffline(false);
		drawMini(p);
	} else {
		document.getElementById('pBars').innerHTML = '<div class="empty">They aren\'t on the server now, so there is no live data.</div>';
		staged = {};
		const save = document.getElementById('pSave');
		save.innerHTML = ''; save.setAttribute('data-n', '');
		document.getElementById('pChips').innerHTML = '';
		setMiniOffline(true);
		['tHands', 'tVehicle', 'tKD'].forEach(id => document.getElementById(id).textContent = '—');
	}
	document.getElementById('tKDall').textContent = detail && detail.kills != null ? detail.kills + ' / ' + detail.deaths + ' all time' : '';
	const opts = '<option value="">—</option>' + players.filter(o => o.guid !== selGuid).map(o => '<option value="' + o.guid + '">' + esc(o.name) + '</option>').join('');
	for (const sel of [document.getElementById('tpTo'), document.getElementById('tpFrom')]) {
		const keep = sel.value;
		if (sel.getAttribute('data-opts') !== opts) { sel.innerHTML = opts; sel.setAttribute('data-opts', opts); sel.value = keep; }
	}
	document.querySelectorAll('#fTeleport .tpName').forEach(b => { b.textContent = p ? p.name : 'them'; });
	tpReady(); // a picked player may have left
	renderLast();
	const prev = detail && detail.previous, bb = document.getElementById('bBack');
	bb.disabled = !p || !prev;
	bb.textContent = prev ? 'Previous · ' + grid(prev.x, prev.z) : 'Previous';
	bb.title = prev ? 'Back to where they were before the teleport at ' + new Date(prev.at).toLocaleTimeString() : 'They haven\'t been teleported yet';
	renderKills();
	renderInv(p);
}

// ---- A player's inventory ----

let invSel = null, invAsked = 0;

// The player's slots, in DayZ's inventory order.
const SLOTS = [['Hands', 'Hands'], ['Headgear', 'Head'], ['Mask', 'Face'], ['Eyewear', 'Eyes'], ['Gloves', 'Gloves'], ['Armband', 'Armband'],
	['Body', 'Top'], ['Vest', 'Vest'], ['Back', 'Back'], ['Hips', 'Belt'], ['Legs', 'Pants'], ['Feet', 'Shoes'], ['Shoulder', 'L Shoulder'], ['Melee', 'R Shoulder']];

const SLOT_LABEL = Object.fromEntries(SLOTS);

const SLOT_RANK = Object.fromEntries(SLOTS.map(([k], i) => [k, i]));

const CONDITION = [['Pristine', '#81c995'], ['Worn', '#b5d07a'], ['Damaged', '#fdd663'], ['Badly damaged', '#f2a65a'], ['Ruined', '#f28b82']];

function slotLabel(s) {
	if (!s) return '';
	return SLOT_LABEL[s] || (s.charAt(0).toUpperCase() + s.slice(1)).replace(/([a-z])([A-Z])/g, '$1 $2').replace(/_/g, ' ');
}

function itemName(it) { return it.name || item(it.type); }

function condOf(it) { return CONDITION[Math.max(0, Math.min(4, it.healthLevel | 0))]; }

function countIn(it) { return (it.attachments || []).concat(it.cargo || []).reduce((n, c) => n + 1 + countIn(c), 0); }

function qty(it) {
	if (!it.quantityMax) return '';
	return num(it.quantity) + ' / ' + num(it.quantityMax) + (it.unit ? ' ' + it.unit : '');
}

// pathTo is the items from the top down to the one with that id, or null.
function pathTo(items, id) {
	for (const it of items || []) {
		if (it.id === id) return [it];
		const sub = pathTo((it.attachments || []).concat(it.cargo || []), id);
		if (sub) return [it].concat(sub);
	}
	return null;
}

function findItem(items, id) { const p = pathTo(items, id); return p ? p[p.length - 1] : null; }

function agoText(at) {
	const s = Math.max(0, Math.round((Date.now() - new Date(at)) / 1000));
	return s < 90 ? s + ' s ago' : s < 5400 ? Math.round(s / 60) + ' min ago' : s < 129600 ? Math.round(s / 3600) + ' h ago' : new Date(at).toLocaleString();
}

// setHTML sets an element's content only when it changed: the dialogs redraw
// every second, and rebuilding unchanged rows made them flicker. An
// inventory list holding its details panel (narrow screen) gives it back first.
function setHTML(el, h) {
	if (el._html === h) return;
	const detId = { iList: 'iDet', gList: 'gDet', vList: 'vDet' }[el.id];
	if (detId) { const det = document.getElementById(detId); if (det.parentElement === el) el.parentElement.appendChild(det); }
	el.innerHTML = h;
	el._html = h;
	el._parts = null;
}

// setParts sets el's content as parts, each in its own box set by setHTML,
// so a part that changes often (a moving vehicle's facts) is redrawn alone.
function setParts(el, parts) {
	if (!el._parts || el._parts.length !== parts.length) {
		setHTML(el, parts.map(() => '<div></div>').join(''));
		el._parts = Array.from(el.children);
	}
	parts.forEach((h, i) => setHTML(el._parts[i], h));
}

function invRows(items) {
	return containerRows(items, (it, label, extra) => itemRow(it, label, extra, it.id === invSel));
}

let invRoot = null; // the slot item whose details are open

function renderInv(p) {
	const list = document.getElementById('iList');
	renderInvBody(p);
	placeDetails(list, document.getElementById('iDet'), invRoot == null ? null : list.querySelector(':scope > .irow[data-item="' + invRoot + '"]'));
}

NARROW_INV.addEventListener('change', () => { if (selGuid) renderInv(byGuid[selGuid]); });

function renderInvBody(p) {
	invRoot = null;
	const list = document.getElementById('iList'), det = document.getElementById('iDet'), when = document.getElementById('invWhen');
	// Until the live inventory comes (or while they're offline): the last known one.
	const live = detail && detail.inventory, cached = !live && detail && detail.lastInventory;
	const inv = live || cached;
	if (!p && !cached) {
		when.textContent = '';
		setHTML(list, '<div class="empty">They aren\'t on the server now.</div>');
		setHTML(det, '');
		return;
	}
	// Every slot is always listed, so rows never pop in; any others follow.
	const items = inv ? (inv.items || []).slice().sort((a, b) => (SLOT_RANK[a.slot] ?? 99) - (SLOT_RANK[b.slot] ?? 99)) : [];
	const bySlot = {};
	for (const it of items) bySlot[it.slot] = it;
	const row = it => { const n = countIn(it); return itemRow(it, slotLabel(it.slot), n ? itemsText(n) : qty(it), it.id === invSel); };
	setHTML(list, SLOTS.map(([slot, label]) => bySlot[slot] ? row(bySlot[slot])
		: '<div class="irow none"><span class="sl">' + label + '</span><span class="nm">' + (inv ? 'Empty' : '…') + '</span><span class="ex"></span></div>').join('') +
		items.filter(it => SLOT_RANK[it.slot] == null).map(row).join(''));
	if (!inv) {
		when.textContent = Date.now() - invAsked > 10000
			? '· recon-mod hasn\'t sent their inventory'
			: '· loading…';
		setHTML(det, '');
		return;
	}
	when.textContent = cached ? '· as of ' + agoText(inv.at) + (p ? ' · loading…' : ' (last known)')
		: '· updated ' + Math.max(0, Math.round((Date.now() - new Date(inv.at)) / 1000)) + ' s ago';

	const path = invSel != null ? pathTo(items, invSel) : null;
	if (!path) {
		invSel = null;
		setHTML(det, '<div class="empty">' + (items.length ? 'Pick an item to see its condition, attachments and contents.' : '') + '</div>');
		return;
	}
	invRoot = path[0].id;
	setHTML(det, itemDetail(path, { rows: invRows, setCond: true }));
}

document.getElementById('pModal').addEventListener('click', e => {
	const c = e.target.closest('[data-cond]');
	if (c) { act('condition', { text: c.dataset.condItem, value: +c.dataset.cond }); return; }
	const p = picked(e, 'iList');
	if (p.item == null) return;
	invSel = p.inList && p.item === invRoot ? null : p.item;
	renderInv(byGuid[selGuid]);
});

// ---- Commands, kills and deaths log ----

const STAT_TEXT = { health: 'health', blood: 'blood', shock: 'shock', water: 'water', energy: 'food', stamina: 'stamina', heatBuffer: 'comfort', overcast: 'overcast', rain: 'rain', fog: 'fog', snow: 'snow', windSpeed: 'wind speed', windDir: 'wind direction' };

function cmdText(c) {
	switch (c.action) {
		case 'heal': return 'Heal';
		case 'dry': return 'Dry';
		case 'kill': return 'Kill';
		case 'teleport': return (c.back ? 'Teleport back to ' : 'Teleport to ') + grid(c.x, c.z);
		case 'teleportTo': { const t = players.find(o => o.steamId === c.target); return 'Teleport to ' + (t ? esc(t.name) : 'a player'); }
		case 'set': return 'Set ' + (STAT_TEXT[c.stat] || esc(c.stat)) + ' to ' + c.value;
		case 'message': return 'Message “' + esc(c.text) + '”';
		case 'condition': {
			const found = detail && detail.inventory && findItem(detail.inventory.items || [], +c.text);
			return 'Set ' + (found ? esc(itemName(found)) : 'an item') + ' to ' + (CONDITION[c.value] ? CONDITION[c.value][0].toLowerCase() : c.value);
		}
		case 'spawn': return 'Spawn ' + (c.value > 1 ? c.value + ' × ' : '') + esc(catalogBy[c.text] ? catName(catalogBy[c.text]) : c.text) + (c.stat === 'hands' ? ' in their hands' : c.stat === 'inventory' ? ' in their inventory' : '');
		case 'weather': return (STAT_TEXT[c.stat] || esc(c.stat))[0].toUpperCase() + (STAT_TEXT[c.stat] || esc(c.stat)).slice(1) + ' → ' +
			(c.stat === 'windSpeed' ? c.value + ' m/s' : c.stat === 'windDir' ? compass(c.value) + ' ' + c.value + '°' : Math.round(c.value * 100) + '%');
		case 'weatherMode': return 'Weather follows ' + ({ world: "the map's rules", forecast: "only what's set", static: 'nothing (frozen)' })[c.text];
		case 'storm': return 'Lightning ' + Math.round(c.value * 100) + '%';
		case 'rainThresholds': return 'Rain between ' + Math.round(c.min * 100) + '% and ' + Math.round(c.max * 100) + '% overcast';
		case 'date': return 'In-game time ' + c.year + '-' + pad(c.month) + '-' + pad(c.day) + ' ' + pad(c.hour) + ':' + pad(c.minute);
		case 'freezeTime': return c.value ? 'Freeze time' : 'Unfreeze time';
		case 'god': return c.value ? 'God mode on' : 'God mode off';
		case 'aiIgnore': return c.value ? 'AI ignore on' : 'AI ignore off';
		case 'freeze': return c.value ? 'Freeze' : 'Unfreeze';
		case 'cure': return 'Cure ' + (c.text === 'illness' ? 'an illness' : ({ bleeding: 'bleeding', legs: 'broken legs', unconscious: 'knocked out', restrained: 'restraints' })[c.text] || esc(c.text));
		case 'curse': return ({ bleed: 'Curse: bleed', legs: 'Curse: break legs', knockout: 'Curse: knock out' })[c.text] || 'Curse';
		case 'broadcast': return 'Message everyone “' + esc(c.text) + '”' + (c.status === 'done' ? ' · ' + c.count + ' got it' : '');
		case 'cleanup': return c.value ? 'Clean up' + (c.status === 'done' ? ': removed ' + c.count : '') : 'Search an area' + (c.status === 'done' ? ': ' + c.count + ' found' : '');
		case 'deleteVehicle': return 'Delete a vehicle';
		case 'restore': return 'Restore saved items';
		case 'removeEntity': return 'Remove ' + esc(c.stat ? item(c.stat) : 'an object');
		case 'spawnAt': return 'Spawn ' + (c.value > 1 ? c.value + ' × ' : '') + esc(catalogBy[c.text] ? catName(catalogBy[c.text]) : c.text) + ' at ' + Math.round(c.x) + ', ' + Math.round(c.z);
	}
	return esc(c.action);
}

function statusHTML(c) {
	const cls = c.status === 'done' ? 'ok' : (c.status === 'failed' || c.status === 'expired') ? 'fail' : 'wait';
	const text = c.status === 'queued' ? 'waiting for the mod' : (c.status === 'failed' || c.status === 'expired') && c.error ? c.status + ': ' + c.error : c.status;
	return '<span class="' + cls + '">' + esc(text) + '</span>';
}

// renderLast shows the newest command to this player, or every stat of the last Save.
let lastBatch = [];

function renderLast() {
	const el = document.getElementById('pLast');
	const mine = commands.filter(c => c.guid === selGuid);
	if (!mine.length) { el.innerHTML = ''; return; }
	let batch = lastBatch.includes(mine[0].id) ? mine.filter(c => lastBatch.includes(c.id)).reverse() : [mine[0]];
	let text = cmdText(batch[0]);
	if (batch.length > 1) text = 'Set ' + batch.map(c => (STAT_TEXT[c.stat] || esc(c.stat)) + ' to ' + c.value).join(', ');
	const bad = batch.find(c => c.status === 'failed' || c.status === 'expired');
	const open = batch.find(c => c.status === 'queued' || c.status === 'sent');
	el.innerHTML = 'Last action: ' + text + ' · ' + statusHTML(bad || open || batch[0]) +
		' <span class="muted">' + new Date(batch[0].queued).toLocaleTimeString() + '</span>';
}

// CAUSES is each death cause's kind and wording.
const CAUSES = {
	player: ['player'], infected: ['infected', 'Killed by an infected'], animal: ['animal', 'Killed by an animal'],
	vehicle: ['env', 'Hit by a vehicle'], explosion: ['env', 'Blown up'], trap: ['env', 'Caught in a trap'],
	fall: ['env', 'Fell to their death'], fire: ['env', 'Burned to death'], drowned: ['env', 'Drowned'], cold: ['env', 'Froze to death'],
	bleeding: ['ailment', 'Bled out'], dehydration: ['ailment', 'Died of thirst'], starvation: ['ailment', 'Starved to death'], illness: ['ailment', 'Died of illness'],
	suicide: ['other', 'Killed themselves'], admin: ['other', 'Killed by an admin (ReCON)'],
};

const KILL_KINDS = [['', 'All'], ['kill', 'Kills'], ['player', 'By players'], ['infected', 'Infected'], ['animal', 'Animals'],
	['env', 'Environment'], ['ailment', 'Ailments'], ['other', 'Other']];

const KIND_CHIP = { kill: ['red', 'Kill'], player: ['red', 'Player'], infected: ['amber', 'Infected'], animal: ['amber', 'Animal'],
	env: ['blue', 'Environment'], ailment: ['violet', 'Ailment'], other: ['', 'Other'] };

let killKind = '';

function killKindOf(k) {
	if (k.killerGuid === selGuid && k.victimGuid !== selGuid) return 'kill';
	const c = CAUSES[k.cause];
	return c ? c[0] : 'other';
}

function renderKills() {
	const tb = document.getElementById('pKills');
	const all = detail && detail.recentKills || [];
	const counts = {};
	all.forEach(k => { const n = killKindOf(k); counts[n] = (counts[n] || 0) + 1; });
	const kinds = document.getElementById('pKillKinds');
	const kh = KILL_KINDS.map(([v, t]) => '<button type="button" data-kind="' + v + '"' + (v === killKind ? ' class="on"' : '') +
		(v && !counts[v] ? ' disabled' : '') + '>' + t + (v ? ' ' + (counts[v] || 0) : '') + '</button>').join('');
	if (kinds.getAttribute('data-h') !== kh) { kinds.innerHTML = kh; kinds.setAttribute('data-h', kh); }
	const ks = killKind ? all.filter(k => killKindOf(k) === killKind) : all;
	const sum = document.getElementById('pKillSum');
	sum.textContent = detail && detail.kills != null
		? detail.kills + (detail.kills === 1 ? ' kill, ' : ' kills, ') + detail.deaths + (detail.deaths === 1 ? ' death' : ' deaths') + ' all time' + (ks.length >= 100 ? ' · the latest 100' : '')
		: '';
	if (!ks.length) { tb.innerHTML = '<tr><td class="muted">' + (all.length ? 'None of these.' : 'None recorded.') + '</td></tr>'; return; }
	const link = (g, n) => g ? '<a data-guid="' + g + '">' + esc(n) + '</a>' : esc(n);
	tb.innerHTML = ks.map(k => {
		const d = new Date(k.at), when = pad(d.getMonth() + 1) + '-' + pad(d.getDate()) + ' ' + pad(d.getHours()) + ':' + pad(d.getMinutes());
		const w = k.weapon ? item(k.weapon) : 'something', far = k.distance ? ' at ' + Math.round(k.distance) + ' m' : '';
		const cause = k.cause, kind = killKindOf(k), c = CAUSES[cause];
		const wpn = k.weapon ? ' (' + esc(w) + ')' : '';
		let t;
		if (kind === 'kill') t = 'Killed ' + link(k.victimGuid, k.victimName || 'someone') + ' with ' + esc(w) + far;
		else if (cause === 'player') t = 'Killed by ' + link(k.killerGuid, k.killerName || 'a player') + (k.weapon ? ' with ' + esc(w) : '') + far;
		else if (cause === 'vehicle' && k.killerGuid) t = 'Run over by ' + link(k.killerGuid, k.killerName) + wpn;
		else if (c) t = c[1] + (cause === 'illness' && k.illnesses && k.illnesses.length ? ': ' + esc(k.illnesses.join(', ')) : wpn);
		else t = 'Died' + wpn;
		if (cause !== 'illness' && kind !== 'kill' && k.illnesses && k.illnesses.length) t += ' <span class="muted">· had ' + esc(k.illnesses.join(', ')) + '</span>';
		const chip = KIND_CHIP[kind];
		const where = k.x || k.z ? grid(k.x, k.z) + ' <span class="muted">' + Math.round(k.x) + ', ' + Math.round(k.z) + '</span>' : '';
		const save = k.victimGuid === selGuid && (detail.saves || []).find(sv => sv.killId === k.id);
		const rs = save ? '<button type="button" class="rs" data-save="' + save.id + '" title="Give back chosen items from what they had (' + save.items + ' items' +
			(save.restored ? ', ' + save.restored + ' given back already' : '') + ')">Restore…</button>' : '';
		return '<tr><td class="t">' + when + '</td><td class="k"><span class="chip ' + chip[0] + '">' + chip[1] + '</span></td><td>' + t + '</td><td class="where">' + where + '</td><td class="rcol">' + rs + '</td></tr>';
	}).join('');
}

document.getElementById('pKillKinds').addEventListener('click', e => {
	const b = e.target.closest('[data-kind]');
	if (!b || b.disabled) return;
	killKind = b.dataset.kind;
	renderKills();
});

document.getElementById('pKills').addEventListener('click', e => {
	const rb = e.target.closest('[data-save]');
	if (rb) { openRestore(+rb.dataset.save); return; }
	const a = e.target.closest('a[data-guid]');
	if (!a) return;
	const g = a.getAttribute('data-guid');
	if (byGuid[g]) openPlayer(g); else location.href = '/players#details=' + g;
});

// ---- Give back items from an inventory saved at death ----

// Ticking an item ticks what is in and on it; Select all leaves out what was
// given back already.
let restoreSave = null;

async function openRestore(id) {
	const tree = document.getElementById('rTree');
	restoreSave = null;
	document.getElementById('rErr').textContent = '';
	tree.innerHTML = '<div class="muted">Loading…</div>';
	document.getElementById('rModal').style.display = 'flex';
	try { restoreSave = (await api('GET', '/api/mod/saves/' + id)).save; }
	catch (e) { tree.innerHTML = '<div class="empty">' + esc(e.message) + '</div>'; return; }
	const s = restoreSave, p = byGuid[s.guid];
	document.getElementById('rSub').textContent = (p ? p.name + ' · ' : '') + 'saved at death ' + new Date(s.at).toLocaleString();
	const done = new Set(s.restoredIds || []);
	const node = it => {
		const kids = (it.attachments || []).concat(it.cargo || []);
		const extra = qty(it);
		return '<div class="rnode"><label class="rn"><input type="checkbox" data-id="' + it.id + '"' + (done.has(it.id) ? ' data-done="1"' : '') + '>' +
			(it.slot ? '<span class="sl">' + esc(slotLabel(it.slot)) + '</span>' : '') + '<span>' + esc(itemName(it)) + '</span>' +
			(extra ? '<span class="ex">' + esc(extra) + '</span>' : '') + (done.has(it.id) ? '<span class="done">given back</span>' : '') + '</label>' +
			(kids.length ? '<div class="rkids">' + kids.map(node).join('') + '</div>' : '') + '</div>';
	};
	tree.innerHTML = (s.items || []).length ? s.items.map(node).join('') : '<div class="empty">Nothing was saved.</div>';
	restoreCount();
}

function closeRestore() { document.getElementById('rModal').style.display = 'none'; restoreSave = null; }

function restoreCount() {
	const all = document.querySelectorAll('#rTree input'), on = document.querySelectorAll('#rTree input:checked');
	document.getElementById('rCount').textContent = on.length + ' of ' + all.length + ' items selected';
	document.getElementById('rGo').disabled = !on.length;
}

document.getElementById('rTree').addEventListener('change', e => {
	const box = e.target.closest('input[data-id]');
	if (!box) return;
	box.closest('.rnode').querySelectorAll('.rkids input').forEach(c => { c.checked = box.checked; });
	restoreCount();
});

document.getElementById('rAll').addEventListener('click', () => { document.querySelectorAll('#rTree input').forEach(c => { c.checked = true; }); restoreCount(); }); // given back or not

document.getElementById('rNone').addEventListener('click', () => { document.querySelectorAll('#rTree input').forEach(c => { c.checked = false; }); restoreCount(); });

document.getElementById('rGo').addEventListener('click', async () => {
	const s = restoreSave;
	if (!s) return;
	const picked = [...document.querySelectorAll('#rTree input:checked')].map(c => +c.dataset.id);
	const err = document.getElementById('rErr');
	if (!picked.length) return;
	err.textContent = '';
	try { await api('POST', '/api/mod/saves/' + s.id + '/restore', { items: picked }); }
	catch (e) { err.textContent = e.message; return; }
	closeRestore();
	poll();
	loadDetail();
});

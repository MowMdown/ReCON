// ---- A player's item history: the last items put in each slot ----

// The mod keeps it (recon-mod 1.0.7 on, a file per player); opening the tab
// asks for it, and the answer comes back with a sync or two.
let histFor = null, histAsk = 0;

async function loadHistory() {
	const g = selGuid, ask = ++histAsk, msg = document.getElementById('histMsg');
	if (!g) return;
	histFor = g;
	msg.textContent = 'Asking the server…';
	let id;
	try { id = (await api('POST', '/api/mod/players/' + g + '/itemhistory')).command.id; }
	catch (e) { if (ask === histAsk) { msg.textContent = e.message; setHTML(document.getElementById('histList'), ''); } return; }
	for (let i = 0; i < 30 && ask === histAsk; i++) {
		await new Promise(r => setTimeout(r, 500));
		let d;
		try { d = await api('GET', '/api/mod/itemhistory/' + id); } catch (e) { continue; }
		if (ask !== histAsk || g !== selGuid) return;
		const st = d.command.status;
		if (st === 'done') { msg.textContent = ''; renderHistory(d.history || []); return; }
		if (st === 'failed' || st === 'expired') { msg.textContent = d.command.error || 'The server didn\'t answer.'; return; }
	}
	if (ask === histAsk) msg.textContent = 'The server didn\'t answer.';
}

function renderHistory(slots) {
	const by = Object.fromEntries(slots.map(s => [s.slot, s.items || []]));
	const row = (slot, label) => {
		const items = by[slot] || [];
		return '<tr><td class="sl">' + esc(label) + '</td><td>' + (items.length ? items.map(it =>
			'<span class="hi" title="' + esc(it.type) + ' · ' + new Date(it.at * 1000).toLocaleString() + '">' + esc(it.name || it.type) +
			' <small>' + shortSpan(Date.now() / 1000 - it.at) + '</small></span>').join('<span class="sep">‹</span>') : '<span class="muted">—</span>') + '</td></tr>';
	};
	const known = SLOTS.filter(([s]) => s !== 'Hands');
	const other = slots.map(s => s.slot).filter(s => s !== 'Hands' && SLOT_RANK[s] == null);
	setHTML(document.getElementById('histList'), known.map(([s, l]) => row(s, l)).join('') + other.map(s => row(s, slotLabel(s))).join(''));
}

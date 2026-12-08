// ---- A player's item history: the last items put in each slot ----

// The mod keeps it (recon-mod 1.0.7 on, a file per player); opening the tab
// asks for it, and the answer comes back with a sync or two.
let histFor = null, histAsk = 0;

async function loadHistory() {
	const g = selGuid, ask = ++histAsk, msg = document.getElementById('histMsg');
	if (!g) return;
	histFor = g;
	msg.textContent = 'Asking the server…';
	try {
		const d = await askMod(g, 'itemhistory');
		if (ask !== histAsk || g !== selGuid) return;
		msg.textContent = '';
		renderHistory(d.history || []);
	} catch (e) {
		if (ask === histAsk) { msg.textContent = e.message; setHTML(document.getElementById('histList'), ''); }
	}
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
	// The item in the right hand is the Hands slot (recon-mod 1.1.2 on); the left hand has its own slot from the mod.
	const right = row('Hands', 'Right Hand');
	setHTML(document.getElementById('histList'), known.map(([s, l]) => row(s, l)).join('') + other.map(s => row(s, slotLabel(s))).join('') + right);
}

// ---- Pick an item that fits (a slot, a player's slot, or inside) ----

// fp is the picker open: {items, allow, sel, resolve, rounds, findWas}.
let fp = null;

// openFitPicker asks for one of items (catalog items that fit): it
// resolves to {type, ammo, count}, or null when closed. rounds shows a
// round dropdown for magazines (and internal magazines) with more than one
// kind; count asks how many (1 to 20).
function openFitPicker(o) {
	return new Promise(resolve => {
		if (fp) fp.resolve(null);
		fp = { items: o.items, allow: new Set(o.items.map(i => i.type)), sel: null, resolve, rounds: !!o.rounds, findWas: '' };
		document.getElementById('fitTitle').textContent = o.title;
		document.getElementById('fitFind').value = '';
		document.getElementById('fitKind').value = '';
		document.getElementById('fitErr').textContent = '';
		document.getElementById('fitCountBox').hidden = !o.count;
		document.getElementById('fitCount').value = 1;
		document.getElementById('fitModal').style.display = 'flex';
		renderFit();
		document.getElementById('fitFind').focus();
	});
}

function closeFit(result) {
	document.getElementById('fitModal').style.display = 'none';
	if (fp) { const r = fp.resolve; fp = null; r(result || null); }
}

function renderFit() {
	if (!fp) return;
	const list = document.getElementById('fitList');
	const words = document.getElementById('fitFind').value.toLowerCase().split(/\s+/).filter(Boolean);
	const kind = document.getElementById('fitKind').value;
	const hits = fp.items.filter(it => (!kind || it.kind === kind) && words.every(w => it.find.includes(w)));
	const seen = {}, q = words.join(' '), searched = !!q && q !== fp.findWas;
	fp.findWas = q;
	list.innerHTML = hits.length ? itemRows(hits, fp.sel, seen, searched, fp.allow) : '<div class="empty">' + (fp.items.length ? 'No item matches.' : 'Nothing on this server fits here.') + '</div>';
	list.scrollTop = 0;
	fp.sel = followSel(list, fp.sel);
	document.getElementById('fitAZ').innerHTML = azBar(seen);
	renderFitPick();
}

function renderFitPick() {
	const it = fp && fp.sel && catalogBy[fp.sel];
	document.getElementById('fitPick').textContent = it ? fullName(it) : fp ? fp.items.length.toLocaleString() + ' fit' : '';
	const r = it && fp.rounds ? roundsFor(it.type) : [], sel = document.getElementById('fitAmmo');
	sel.hidden = r.length < 2;
	const h = r.map(t => '<option value="' + esc(t) + '">' + esc(catalogBy[t] ? fullName(catalogBy[t]) : t) + '</option>').join('');
	if (sel._h !== h) { sel.innerHTML = h; sel._h = h; }
	// A battery choice for items that take only a 9V: Equip is the default
	// (kept while the pick stays on the same item).
	const b = it && fp.rounds ? batteryFor(it.type) : null, bs = document.getElementById('fitBattery');
	bs.hidden = !b;
	if (b) {
		const bh = '<option value="1">Equip with ' + esc(catalogBy[b.type] ? fullName(catalogBy[b.type]) : b.type) + '</option><option value="">Leave Empty</option>';
		if (bs._h !== bh) { bs.innerHTML = bh; bs._h = bh; bs.value = '1'; }
	}
}

function pickFitRow(t) {
	fp.sel = t.getAttribute('data-type');
	document.querySelectorAll('#fitList .sprow.sel').forEach(r => r.classList.remove('sel'));
	t.classList.add('sel');
	renderFitPick();
}

function doFit() {
	if (!fp) return;
	if (!fp.sel) { document.getElementById('fitErr').textContent = 'Pick an item.'; return; }
	const ammo = document.getElementById('fitAmmo'), n = parseInt(document.getElementById('fitCount').value, 10);
	if (!document.getElementById('fitCountBox').hidden && !(n >= 1 && n <= 20)) { document.getElementById('fitErr').textContent = '1 to 20 at a time.'; return; }
	closeFit({ type: fp.sel, ammo: ammo.hidden ? '' : ammo.value, count: document.getElementById('fitCountBox').hidden ? 1 : n, battery: !document.getElementById('fitBattery').hidden && document.getElementById('fitBattery').value === '1' });
}

document.getElementById('fitFind').addEventListener('input', renderFit);
document.getElementById('fitKind').addEventListener('change', renderFit);
document.getElementById('fitList').addEventListener('click', e => {
	const t = e.target.closest('[data-type]');
	if (t && !e.target.closest('select')) pickFitRow(t);
});
document.getElementById('fitList').addEventListener('dblclick', e => { if (e.target.closest('[data-type]') && !e.target.closest('select')) doFit(); });
onVariant('fitList', pickFitRow);
document.getElementById('fitAZ').addEventListener('click', e => {
	const b = e.target.closest('[data-az]');
	if (!b || b.disabled) return;
	const list = document.getElementById('fitList'), row = list.querySelector('[data-first="' + b.dataset.az + '"]');
	if (row) list.scrollTop += row.getBoundingClientRect().top - list.getBoundingClientRect().top;
});

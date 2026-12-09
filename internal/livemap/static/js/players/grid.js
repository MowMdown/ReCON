// ---- Cargo grids: what is inside an item, drawn as the game's tiles ----

// itemIcons is each item class's (lowercase) icon, from the data folder's
// icons/ (pbotool icons writes them from the game's files; ReCON doesn't ship
// them): null until loaded, and while there are none.
let itemIcons = null, iconVer = '', iconsAsked = false;

// fetchIcons loads the icon list once, and adds icons to the grids already drawn.
function fetchIcons() {
	if (iconsAsked) return;
	iconsAsked = true;
	api('GET', '/api/mod/icons').then(d => {
		itemIcons = d.classes || {};
		iconVer = d.version || '';
		document.querySelectorAll('.cgitem:not(.hasicon)').forEach(el => {
			const icon = iconHTML(el.dataset.type);
			if (icon) { el.insertAdjacentHTML('afterbegin', icon); el.classList.add('hasicon'); }
		});
	}).catch(() => { });
}

// iconHTML is an item's icon, drawn upright over its unturned size (CSS turns
// it with the item), or '' when it has none.
function iconHTML(type) {
	const name = itemIcons && itemIcons[String(type).toLowerCase()];
	if (!name) return '';
	const [w, h] = sizeOf(type, false);
	return '<i class="cgicon" style="--i:url(/api/mod/icon/' + encodeURIComponent(name) + '.png?v=' + encodeURIComponent(iconVer) + ');--iw:' + w + ';--ih:' + h + '"></i>';
}

// gridHTML is a container's inside: cols × rows tiles, each item a gray
// block over the tiles it covers (turned: width and height swapped; past the
// edge: cut off), showing its icon when there is one (iconHTML), else its
// name and size. items: [{key, type, label, name (full, for hover), row, col,
// flip}]. edit lets items be dragged (enableGridDrag).
function gridHTML(key, cols, rows, items, edit) {
	let h = '<div class="cgridbox"><div class="cgrid" data-grid="' + esc(key) + '" data-cols="' + cols + '" data-rows="' + rows + '"' + (edit ? ' data-edit="1"' : '') +
		' style="grid-template-columns:repeat(' + cols + ', var(--cgt));grid-template-rows:repeat(' + rows + ', var(--cgt))">';
	for (const it of items) {
		if (it.row < 0 || it.col < 0 || it.row >= rows || it.col >= cols) continue;
		const [w, hh] = sizeOf(it.type, it.flip);
		const sw = Math.min(w, cols - it.col), sh = Math.min(hh, rows - it.row);
		const icon = iconHTML(it.type);
		h += '<div class="cgitem' + (icon ? ' hasicon' : '') + '" data-gi="' + esc(it.key) + '" data-type="' + esc(it.type) + '" data-r="' + it.row + '" data-c="' + it.col + '" data-f="' + (it.flip ? 1 : 0) + '"' +
			' style="grid-row:' + (it.row + 1) + ' / span ' + sh + ';grid-column:' + (it.col + 1) + ' / span ' + sw + '" title="' + esc(it.name || it.label) + '">' + icon +
			'<span>' + esc(it.label) + ' ' + w + '×' + hh + '</span></div>';
	}
	return h + '</div></div>';
}

// dropAt is where an item (type, turned or not) dragged to row, col of a
// cols × rows grid would land, and whether it fits there among placed
// (leaving out itself, key).
function dropAt(cols, rows, placed, key, type, flip, row, col) {
	const [w, h] = sizeOf(type, flip);
	return { row, col, flip, ok: canPlace(cols, rows, placed, w, h, row, col, key), w, h };
}

// gridPlaced is a drawn grid's items as canPlace takes them (an unplaced one, still
// looking for room, takes none).
function gridPlaced(grid) {
	return [...grid.querySelectorAll('.cgitem:not(.unplaced)')].map(el => {
		const [w, h] = sizeOf(el.dataset.type, el.dataset.f === '1');
		return { key: el.dataset.gi, row: +el.dataset.r, col: +el.dataset.c, w, h };
	});
}

// enableGridDrag lets the editable grids under root be rearranged: drag an
// item to move it, or drag in one from outside the grid ([data-cgsrc]: the
// key of the grid it belongs to, with data-gi and data-type) (green where it fits, red where it doesn't); Space while
// dragging turns it. On touch a tap turns it in place. An item let go (or turned)
// where it doesn't fit isn't sent back: it stays there, red and unplaced, and
// can be moved and turned again, like any other, until the others make room;
// then it drops into place by itself and is saved. flushUnplaced (leaving the
// item or the dialog) sends the ones still unplaced to Loose Items. An item let go
// off the grid goes to Loose Items (onDrop with grid null, row and col -1).
// onDrop({gi, from, grid, row, col, flip}) saves a move (grid and from are grid
// keys; {batch: [{gi, from}], grid: null…} several at once). Once per root.
function enableGridDrag(root, onDrop) {
	if (root._gridDrag) return;
	let d = null; // the drag: {el, grid, key, type, flip, startX, startY, moved, at, hint, id}
	root._gridDrag = true;
	root._gridDrop = onDrop;
	const pend = root._pend = new Map(); // the unplaced items: grid key + '\0' + gi -> {grid, gi, row, col, flip}; kept over redraws
	// hold shows el unplaced (red) at row, col, turned or not, and remembers it.
	const hold = (el, row, col, flip) => {
		const grid = el.closest('.cgrid'), cols = +grid.dataset.cols, rows = +grid.dataset.rows, [w, h] = sizeOf(el.dataset.type, flip);
		row = Math.max(0, Math.min(rows - 1, row)); col = Math.max(0, Math.min(cols - 1, col));
		el.dataset.r = row; el.dataset.c = col; el.dataset.f = flip ? 1 : 0;
		el.style.gridRow = (row + 1) + ' / span ' + Math.min(h, rows - row);
		el.style.gridColumn = (col + 1) + ' / span ' + Math.min(w, cols - col);
		el.classList.add('unplaced');
		pend.set(grid.dataset.grid + '\0' + el.dataset.gi, { grid: grid.dataset.grid, gi: el.dataset.gi, type: el.dataset.type, row, col, flip: !!flip });
	};
	// redBlock says whether a w × h item at row, col overlaps an unplaced item that came before key (any, if key isn't one): it waits for it.
	const redBlock = (grid, key, w, h, row, col) => {
		for (const p of pend.values()) {
			if (p.grid !== grid.dataset.grid) continue;
			if (p.gi === key) break;
			const [pw, ph] = sizeOf(p.type, p.flip);
			if (col < p.col + pw && p.col < col + w && row < p.row + ph && p.row < row + h) return true;
		}
		return false;
	};
	// settle takes el out of the unplaced ones and shows it at row, col, turned or not, now: the save takes a moment, and until the page is drawn again it would still sit where it was.
	const settle = (el, row, col, flip) => {
		const grid = el.closest('.cgrid'), [w, h] = sizeOf(el.dataset.type, flip);
		pend.delete(grid.dataset.grid + '\0' + el.dataset.gi);
		el.classList.remove('unplaced');
		if (row == null) return;
		el.dataset.r = row; el.dataset.c = col; el.dataset.f = flip ? 1 : 0;
		el.style.gridRow = (row + 1) + ' / span ' + Math.min(h, +grid.dataset.rows - row);
		el.style.gridColumn = (col + 1) + ' / span ' + Math.min(w, +grid.dataset.cols - col);
	};
	// After a redraw: show the unplaced items again, and let the first one that now has room drop in.
	const reapply = () => {
		let fired = false;
		for (const [k, p] of [...pend]) {
			const grid = [...root.querySelectorAll('.cgrid[data-edit]')].find(g => g.dataset.grid === p.grid);
			const el = grid && [...grid.querySelectorAll('.cgitem')].find(x => x.dataset.gi === p.gi);
			if (!el) { pend.delete(k); continue; }
			hold(el, p.row, p.col, p.flip);
			if (fired || (d && d.moved)) continue;
			const [w, h] = sizeOf(el.dataset.type, p.flip);
			if (!canPlace(+grid.dataset.cols, +grid.dataset.rows, gridPlaced(grid), w, h, p.row, p.col, null) || redBlock(grid, p.gi, w, h, p.row, p.col)) continue;
			fired = true;
			settle(el);
			onDrop({ gi: p.gi, from: p.grid, grid: p.grid, row: p.row, col: p.col, flip: p.flip });
		}
	};
	new MutationObserver(ms => {
		if (ms.every(m => [...m.addedNodes, ...m.removedNodes].every(n => n.classList && n.classList.contains('cghint')))) return;
		reapply();
	}).observe(root, { childList: true, subtree: true });

	const clearHint = () => { if (d && d.hint) { d.hint.remove(); d.hint = null; } };
	// An item taken from a grid and held off the grid will go to Loose Items when let go: the page shows where.
	const offMark = on => { root.classList.toggle('dragoff', on); };
	const show = (x, y) => {
		clearHint();
		const el = document.elementFromPoint(x, y), grid = el && el.closest('.cgrid[data-edit]');
		d.at = null;
		offMark(!d.outside && !(grid && root.contains(grid)));
		if (!grid || !root.contains(grid)) return;
		const [w, h] = sizeOf(d.type, d.flip), gr = grid.getBoundingClientRect(), t = gr.width / +grid.dataset.cols;
		// The item is centered on the pointer, whichever tile it was grabbed by: only its size and the squares it covers matter.
		const clamp = (v, size, max) => Math.max(0, Math.min(max - size, v)); // the pointer is over the grid, so the item stays inside it (the edge tiles would otherwise push it out)
		const row = clamp(Math.round((y - gr.top) / t - h / 2), h, +grid.dataset.rows), col = clamp(Math.round((x - gr.left) / t - w / 2), w, +grid.dataset.cols);
		const a = dropAt(+grid.dataset.cols, +grid.dataset.rows, gridPlaced(grid), d.key, d.type, d.flip, row, col);
		a.blocked = a.ok && redBlock(grid, d.key, w, h, row, col); // fits, but an unplaced item is there first: it waits, red
		d.at = Object.assign(a, { grid });
		const hint = document.createElement('div');
		hint.className = 'cghint ' + (a.ok && !a.blocked ? 'ok' : 'bad'); // green where it fits (no unplaced item ahead of it), else red
		hint.style.gridRow = (Math.max(0, row) + 1) + ' / span ' + h;
		hint.style.gridColumn = (Math.max(0, col) + 1) + ' / span ' + w;
		grid.appendChild(hint);
		d.hint = hint;
	};
	const onKey = e => {
		if (!d || !d.moved || e.code !== 'Space') return;
		e.preventDefault();
		d.flip = !d.flip;
		show(d.lastX, d.lastY);
	};
	const end = () => {
		clearHint();
		if (d) clearTimeout(d.hold);
		if (d) { d.el.classList.remove('dragging'); document.removeEventListener('keydown', onKey); }
		root.classList.remove('dragoff');
		d = null;
	};

	root.addEventListener('pointerdown', e => {
		if (e.button > 0) return;
		// An item outside the grid (a row in the loose-item list) dragged in.
		// On touch a long press picks it up; moving sooner scrolls the list.
		const src = e.target.closest('[data-cgsrc]');
		if (src && e.target.closest('.fitbtn')) return; // Delete is a click, not a drag
		if (src && root.contains(src)) {
			const touch = e.pointerType === 'touch';
			d = { el: src, grid: null, from: src.dataset.cgsrc, key: src.dataset.gi, type: src.dataset.type, flip: false, startX: e.clientX, startY: e.clientY,
				lastX: e.clientX, lastY: e.clientY, moved: false, touch, id: e.pointerId, outside: true, held: !touch };
			if (touch) {
				const mine = d;
				d.hold = setTimeout(() => {
					if (d !== mine) return;
					d.held = d.moved = true;
					src.classList.add('dragging');
					try { src.setPointerCapture(d.id); } catch (err) { /* lifted already */ }
					if (navigator.vibrate) navigator.vibrate(15);
					show(d.lastX, d.lastY);
				}, 450);
			} else src.setPointerCapture(e.pointerId);
			return;
		}
		const el = e.target.closest('.cgrid[data-edit] .cgitem');
		if (!el || !root.contains(el)) return;
		const grid = el.closest('.cgrid');
		d = { el, grid, key: el.dataset.gi, type: el.dataset.type, flip: el.dataset.f === '1', startX: e.clientX, startY: e.clientY,
			moved: false, touch: e.pointerType === 'touch', id: e.pointerId };
		el.setPointerCapture(e.pointerId);
		e.preventDefault();
	});
	root.addEventListener('pointermove', e => {
		if (!d || e.pointerId !== d.id) return;
		d.lastX = e.clientX; d.lastY = e.clientY;
		if (d.outside && !d.held) { if (Math.hypot(e.clientX - d.startX, e.clientY - d.startY) >= 8) end(); return; } // scrolling, not holding
		if (!d.moved && Math.hypot(e.clientX - d.startX, e.clientY - d.startY) < 6) return;
		if (!d.moved) { d.moved = true; d.el.classList.add('dragging'); document.addEventListener('keydown', onKey); }
		show(e.clientX, e.clientY);
	});
	root.addEventListener('pointerup', e => {
		if (!d || e.pointerId !== d.id) return;
		const el = d.el;
		if (d.moved) {
			const a = d.at;
			if (d.outside) root._gridDragged = true; // the click that follows doesn't open the row
			if (!d.outside && !a) { settle(el); onDrop({ gi: d.key, from: d.grid.dataset.grid, grid: null, row: -1, col: -1, flip: false }); } // let go off the grid: to Loose Items
			else if (a && a.ok && !a.blocked) { if (!d.outside) settle(el, a.grid === d.grid ? a.row : null, a.col, a.flip); onDrop({ gi: d.key, from: d.outside ? d.from : d.grid.dataset.grid, grid: a.grid.dataset.grid, row: a.row, col: a.col, flip: a.flip }); }
			else if (a && !d.outside) hold(el, a.row, a.col, a.flip); // no room there: it waits there, red
			end();
			return;
		}
		if (d.touch && !d.outside) {
			// A tap: turn it where it stands; saved if it fits, else it waits there, red.
			const g = d.grid, turned = !(el.dataset.f === '1'), row = +el.dataset.r, col = +el.dataset.c;
			const a = dropAt(+g.dataset.cols, +g.dataset.rows, gridPlaced(g), d.key, d.type, turned, row, col);
			if (a.ok && !redBlock(g, d.key, ...sizeOf(d.type, turned), row, col)) { settle(el, a.row, a.col, turned); onDrop({ gi: d.key, from: g.dataset.grid, grid: g.dataset.grid, row: a.row, col: a.col, flip: turned }); }
			else hold(el, row, col, turned);
		}
		end();
	});
	root.addEventListener('click', e => { if (root._gridDragged) { root._gridDragged = false; e.stopPropagation(); e.preventDefault(); } }, true);
	root.addEventListener('pointerdown', () => { root._gridDragged = false; }, true);
	// Once a row is held, the finger drags it instead of scrolling the list,
	// and the long press doesn't open the browser's menu.
	root.addEventListener('touchmove', e => { if (d && d.outside && d.touch && d.held) e.preventDefault(); }, { passive: false });
	root.addEventListener('contextmenu', e => { if (d && d.outside && d.touch) e.preventDefault(); });
	root.addEventListener('pointercancel', () => end());
}

// flushUnplaced sends the items under root still unplaced (no room found) to
// Loose Items, in one save: leaving the item or the dialog.
function flushUnplaced(root) {
	const p = root && root._pend;
	if (!p || !p.size) return;
	const batch = [...p.values()].map(x => ({ gi: x.gi, from: x.grid }));
	p.clear();
	root.querySelectorAll('.cgitem.unplaced').forEach(el => el.classList.remove('unplaced'));
	root._gridDrop({ batch, gi: '', from: '', grid: null, row: -1, col: -1, flip: false });
}

// forgetUnplaced drops the unplaced items without saving (the items' numbers changed).
function forgetUnplaced(root) { if (root && root._pend) root._pend.clear(); }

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

// gridPlaced is a drawn grid's items as canPlace takes them.
function gridPlaced(grid) {
	return [...grid.querySelectorAll('.cgitem')].map(el => {
		const [w, h] = sizeOf(el.dataset.type, el.dataset.f === '1');
		return { key: el.dataset.gi, row: +el.dataset.r, col: +el.dataset.c, w, h };
	});
}

// enableGridDrag lets the editable grids under root be rearranged: drag an
// item to move it, or drag in one from outside the grid ([data-cgsrc]: the
// key of the grid it belongs to, with data-gi and data-type) (green where it fits, red where it doesn't); Space while
// dragging turns it. On touch a tap turns it in place: if it fits it is
// saved, else it stays red and unplaced until dragged to a spot where it
// fits or tapped again to turn it back. An item let go off the grid goes to Won't
// fit (onDrop with grid null, row and col -1). onDrop({gi, from, grid, row, col,
// flip}) saves a move (grid and from are grid keys). Once per root.
function enableGridDrag(root, onDrop) {
	if (root._gridDrag) return;
	let d = null; // the drag: {el, grid, key, type, flip, startX, startY, grabR, grabC, moved, at, hint, id}
	root._gridDrag = true;

	const cellAt = (grid, x, y) => {
		const r = grid.getBoundingClientRect(), t = r.width / +grid.dataset.cols;
		return { row: Math.floor((y - r.top) / t), col: Math.floor((x - r.left) / t) };
	};
	const clearHint = () => { if (d && d.hint) { d.hint.remove(); d.hint = null; } };
	// An item taken from a grid and held off the grid will go to Won't fit when let go: the page shows where.
	const offMark = on => { root.classList.toggle('dragoff', on); };
	const show = (x, y) => {
		clearHint();
		const el = document.elementFromPoint(x, y), grid = el && el.closest('.cgrid[data-edit]');
		d.at = null;
		offMark(!d.outside && !(grid && root.contains(grid)));
		if (!grid || !root.contains(grid)) return;
		const c = cellAt(grid, x, y), [w, h] = sizeOf(d.type, d.flip);
		// Keep the tile grabbed under the pointer (turned: clamp it into the new shape).
		const row = c.row - Math.min(d.grabR, h - 1), col = c.col - Math.min(d.grabC, w - 1);
		const a = dropAt(+grid.dataset.cols, +grid.dataset.rows, gridPlaced(grid), d.key, d.type, d.flip, row, col);
		d.at = Object.assign(a, { grid });
		const hint = document.createElement('div');
		hint.className = 'cghint ' + (a.ok ? 'ok' : 'bad');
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
		root.classList.remove('dragfromgrid', 'dragoff');
		d = null;
	};

	root.addEventListener('pointerdown', e => {
		if (e.button > 0) return;
		// An item outside the grid (a row in the won't-fit list) dragged in.
		// On touch a long press picks it up; moving sooner scrolls the list.
		const src = e.target.closest('[data-cgsrc]');
		if (src && root.contains(src)) {
			const touch = e.pointerType === 'touch';
			d = { el: src, grid: null, from: src.dataset.cgsrc, key: src.dataset.gi, type: src.dataset.type, flip: false, startX: e.clientX, startY: e.clientY,
				lastX: e.clientX, lastY: e.clientY, grabR: 0, grabC: 0, moved: false, touch, id: e.pointerId, outside: true, held: !touch };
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
		const grid = el.closest('.cgrid'), c = cellAt(grid, e.clientX, e.clientY);
		d = { el, grid, key: el.dataset.gi, type: el.dataset.type, flip: el.dataset.f === '1', startX: e.clientX, startY: e.clientY,
			grabR: Math.max(0, c.row - +el.dataset.r), grabC: Math.max(0, c.col - +el.dataset.c), moved: false, touch: e.pointerType === 'touch', id: e.pointerId };
		if (el.classList.contains('unplaced')) d.flip = el.dataset.f !== '1'; // dragging it the way it was turned
		el.setPointerCapture(e.pointerId);
		e.preventDefault();
	});
	root.addEventListener('pointermove', e => {
		if (!d || e.pointerId !== d.id) return;
		d.lastX = e.clientX; d.lastY = e.clientY;
		if (d.outside && !d.held) { if (Math.hypot(e.clientX - d.startX, e.clientY - d.startY) >= 8) end(); return; } // scrolling, not holding
		if (!d.moved && Math.hypot(e.clientX - d.startX, e.clientY - d.startY) < 6) return;
		if (!d.moved) { d.moved = true; d.el.classList.add('dragging'); document.addEventListener('keydown', onKey); if (!d.outside) root.classList.add('dragfromgrid'); }
		show(e.clientX, e.clientY);
	});
	root.addEventListener('pointerup', e => {
		if (!d || e.pointerId !== d.id) return;
		const el = d.el;
		if (d.moved) {
			const a = d.at;
			if (d.outside) root._gridDragged = true; // the click that follows doesn't open the row
			if (!d.outside && !a) { el.classList.remove('unplaced'); onDrop({ gi: d.key, from: d.grid.dataset.grid, grid: null, row: -1, col: -1, flip: false }); } // let go off the grid: to Won't fit
			else if (a && a.ok) { el.classList.remove('unplaced'); onDrop({ gi: d.key, from: d.outside ? d.from : d.grid.dataset.grid, grid: a.grid.dataset.grid, row: a.row, col: a.col, flip: a.flip }); }
			else if (el.classList.contains('unplaced')) unplace(el, false); // dropped nowhere: back as it was
			end();
			return;
		}
		if (d.touch && !d.outside) {
			// A tap: turn it where it stands, or turn an unplaced one back.
			if (el.classList.contains('unplaced')) unplace(el, false);
			else {
				const g = d.grid, turned = !(el.dataset.f === '1');
				const a = dropAt(+g.dataset.cols, +g.dataset.rows, gridPlaced(g), d.key, d.type, turned, +el.dataset.r, +el.dataset.c);
				if (a.ok) onDrop({ gi: d.key, from: g.dataset.grid, grid: g.dataset.grid, row: a.row, col: a.col, flip: turned });
				else unplace(el, true);
			}
		}
		end();
	});
	root.addEventListener('click', e => { if (root._gridDragged) { root._gridDragged = false; e.stopPropagation(); e.preventDefault(); } }, true);
	root.addEventListener('pointerdown', () => { root._gridDragged = false; }, true);
	// Once a row is held, the finger drags it instead of scrolling the list,
	// and the long press doesn't open the browser's menu.
	root.addEventListener('touchmove', e => { if (d && d.outside && d.touch && d.held) e.preventDefault(); }, { passive: false });
	root.addEventListener('contextmenu', e => { if (d && d.outside && d.touch) e.preventDefault(); });
	root.addEventListener('pointercancel', () => { if (d && d.el.classList.contains('unplaced')) unplace(d.el, false); end(); });
}

// unplace shows a grid item turned and red (on), or puts it back as it was.
function unplace(el, on) {
	const turned = on ? el.dataset.f !== '1' : el.dataset.f === '1';
	const grid = el.closest('.cgrid'), [w, h] = sizeOf(el.dataset.type, turned);
	el.classList.toggle('unplaced', on);
	el.style.gridRow = (+el.dataset.r + 1) + ' / span ' + Math.min(h, +grid.dataset.rows - +el.dataset.r);
	el.style.gridColumn = (+el.dataset.c + 1) + ' / span ' + Math.min(w, +grid.dataset.cols - +el.dataset.c);
}

// cancelUnplaced puts back every item under root left turned and unplaced
// (opening another item or leaving: nothing unplaced is saved).
function cancelUnplaced(root) { if (root) root.querySelectorAll('.cgitem.unplaced').forEach(el => unplace(el, false)); }

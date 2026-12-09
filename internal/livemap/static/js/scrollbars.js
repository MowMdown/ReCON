// ---- Our own skinny scrollbars ----
// The browser's scrollbars are hidden everywhere (css/player.css). The item spawn
// and item picker lists get this one instead, in the padding beside the rows. Each is a thin bar drawn over
// its list's right edge; drag it, or click the track to page.
(function () {
	const SEL = ':is(#fSpawn, #sModal, #fitModal) .splist';
	const layer = document.createElement('div');
	layer.id = 'sbLayer';
	document.body.appendChild(layer);
	const bars = new Map(); // list -> {bar, thumb}
	let queued = false;
	const queue = () => { if (!queued) { queued = true; requestAnimationFrame(update); } };

	function make(el) {
		const bar = document.createElement('div'), thumb = document.createElement('i');
		bar.className = 'sbar';
		bar.appendChild(thumb);
		layer.appendChild(bar);
		thumb.addEventListener('pointerdown', e => {
			e.preventDefault();
			e.stopPropagation();
			thumb.setPointerCapture(e.pointerId);
			const y0 = e.clientY, s0 = el.scrollTop;
			const move = ev => { el.scrollTop = s0 + (ev.clientY - y0) * (el.scrollHeight - el.clientHeight) / Math.max(1, bar.clientHeight - thumb.offsetHeight); };
			const done = () => { thumb.removeEventListener('pointermove', move); thumb.removeEventListener('pointerup', done); thumb.removeEventListener('pointercancel', done); thumb.classList.remove('on'); };
			thumb.classList.add('on');
			thumb.addEventListener('pointermove', move);
			thumb.addEventListener('pointerup', done);
			thumb.addEventListener('pointercancel', done);
		});
		bar.addEventListener('pointerdown', e => {
			if (e.target === thumb) return;
			e.preventDefault();
			el.scrollTop += (e.clientY < thumb.getBoundingClientRect().top ? -1 : 1) * el.clientHeight * 0.9;
		});
		return { bar, thumb };
	}

	function update() {
		queued = false;
		document.querySelectorAll(SEL).forEach(el => { if (!bars.has(el)) bars.set(el, make(el)); });
		for (const [el, b] of bars) {
			if (!el.isConnected) { b.bar.remove(); bars.delete(el); continue; }
			const r = el.getBoundingClientRect(), cs = getComputedStyle(el), h = el.clientHeight;
			const show = r.width > 0 && h > 0 && el.scrollHeight > h + 1 && cs.visibility !== 'hidden' && cs.display !== 'none';
			const bt = parseFloat(cs.borderTopWidth) || 0, br = parseFloat(cs.borderRightWidth) || 0;
			// not while something else (another dialog on top, a scrolled-off parent) covers the list: look at what is on top of its middle
			const top = show && document.elementFromPoint(Math.min(innerWidth - 1, Math.max(0, r.right - br - 24)), Math.min(innerHeight - 1, Math.max(0, r.top + bt + Math.min(h, innerHeight - r.top) / 2)));
			b.bar.hidden = !show || !top || !el.contains(top);
			if (b.bar.hidden) continue;
			b.bar.style.cssText = 'left:' + (r.right - br - 12) + 'px;top:' + (r.top + bt) + 'px;height:' + h + 'px';
			const th = Math.max(28, h * h / el.scrollHeight);
			b.thumb.style.height = th + 'px';
			b.thumb.style.transform = 'translateY(' + ((h - th) * el.scrollTop / (el.scrollHeight - h)) + 'px)';
		}
	}

	document.addEventListener('scroll', queue, true);
	window.addEventListener('resize', queue);
	new MutationObserver(ms => { if (ms.some(m => !layer.contains(m.target))) queue(); })
		.observe(document.body, { childList: true, subtree: true, attributes: true, attributeFilter: ['class', 'style', 'hidden'] });
	queue();
})();

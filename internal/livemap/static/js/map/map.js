// ---- The map: creation, popups, scale bar, zoom, edges ----

let map, size = 0, world = '', gridLayer, labelLayer, imageLayer, markers = {};
// The grid's lines (1 km and 100 m) draw on their own SVG, sized a whole view past
// each edge (Leaflet's own: 0.1), and Leaflet only resizes an SVG once the map
// stops: so a drag and its glide uncover lines already drawn, not cut-off ones.
// A long drag or glide that nears the drawn area's edge redraws it on the way (gridAhead).
// Its pane, 'grid' (395), sits under the other shapes (zones, trails: overlayPane, 400).
const GRID_RENDER = L.svg({ padding: 1, pane: 'grid' }); // (1 + 2 × 1)² = 9x the view's area

// Opening a popup never moves the map (every popup has autoPan off). One that
// would go past the map's top edge opens below its marker instead (if it
// fits, or there is more room below), and one past the map's left or right
// edge slides its body back inside, its tip still on the marker.
const POPUP_TOP = 6, POPUP_GAP = 8, POPUP_SMALL_W = 560, POPUP_SMALL_H = 480;

(function () {
	// The close button goes inside the popup's body (Leaflet puts it beside
	// it), so it stays in the body's corner wherever the body is.
	const layout = L.Popup.prototype._initLayout;
	L.Popup.prototype._initLayout = function () {
		layout.call(this);
		if (this._closeButton) this._wrapper.appendChild(this._closeButton);
	};
	const place = L.Popup.prototype._updatePosition;
	L.Popup.prototype._updatePosition = function () {
		const el = this._container, m = this._map;
		if (!m || !el || !this._latlng) return place.call(this);
		const base = this._baseOffset || (this._baseOffset = L.point(this.options.offset));
		const y = m.latLngToContainerPoint(this._latlng).y, h = el.offsetHeight, H = m.getSize().y;
		const above = y + base.y - 20 - h, below = y + POPUP_GAP + 20 + h;
		const flip = above < POPUP_TOP && (below <= H - 6 || H - y > y - POPUP_TOP);
		this.options.offset = flip ? [base.x, POPUP_GAP + 20 + h] : [base.x, base.y];
		el.classList.toggle('flipped', flip);
		const r = place.call(this);
		const x = m.latLngToContainerPoint(this._latlng).x + base.x, w = el.offsetWidth, W = m.getSize().x;
		const left = x - w / 2, right = x + w / 2, room = Math.max(0, w / 2 - 24);
		const dx = Math.max(-room, Math.min(room, left < 6 ? 6 - left : right > W - 6 ? W - 6 - right : 0));
		if (this._wrapper) this._wrapper.style.transform = dx ? 'translateX(' + Math.round(dx) + 'px)' : '';
		return r;
	};
	// On a small map (a phone: narrower than POPUP_SMALL_W or lower than
	// POPUP_SMALL_H) the big map's popups open as a card in the middle of the
	// screen, in front of the map, not tied to the marker. A tap beside it
	// closes it. A popup made with { centered: true } always opens that way.
	const add = L.Popup.prototype.onAdd, rem = L.Popup.prototype.onRemove, pos = L.Popup.prototype._updatePosition, anim = L.Popup.prototype._animateZoom;
	L.Popup.prototype.onAdd = function (m) {
		add.call(this, m);
		const s = m.getSize();
		this._centered = m === map && (this.options.centered || s.x < POPUP_SMALL_W || s.y < POPUP_SMALL_H);
		this._container.classList.toggle('centered', this._centered);
		if (!this._centered) return;
		let wrap = document.getElementById('popWrap');
		if (!wrap) {
			wrap = document.createElement('div');
			wrap.id = 'popWrap';
			wrap.addEventListener('click', e => { if (e.target === wrap) map.closePopup(); });
			document.body.appendChild(wrap);
		}
		wrap.appendChild(this._container);
		wrap.hidden = false;
	};
	L.Popup.prototype.onRemove = function (m) {
		rem.call(this, m);
		if (!this._centered) return;
		this._centered = false;
		this._container.classList.remove('centered');
		const wrap = document.getElementById('popWrap');
		if (wrap && !wrap.querySelector('.leaflet-popup.centered')) wrap.hidden = true;
	};
	L.Popup.prototype._updatePosition = function () { if (!this._centered) return pos.call(this); };
	L.Popup.prototype._animateZoom = function (e) { if (!this._centered) return anim.call(this, e); };
})();

// viewSpan is the meters across the map's view.
function viewSpan() { return Math.round(map.getSize().x / Math.pow(2, map.getZoom())); }

// The scale bar is always SCALE_PX long. + and −, a double-click and the
// keyboard zoom in its SCALE_STEPS, out until the whole map is in view; the
// wheel zooms WHEEL_ZOOM a click, and a pinch stops wherever it lands.
const SCALE_PX = 100, SCALE_STEPS = [25, 50, 100, 200, 500, 1000, 2000, 5000, 10000], WHEEL_ZOOM = 1.2;

function zoomForBar(m) { return Math.log2(SCALE_PX / m); }

// barMeters is the scale bar's length in meters at zoom z (default: the
// zoom the map is at or animating to).
function barMeters(z) {
	if (z === undefined) z = map._animatingZoom ? map._animateToZoom : map.getZoom();
	return SCALE_PX / Math.pow(2, z);
}

// stepZoom zooms one step in (dir 1) or out (dir -1) about a container
// point (default: the center); while following, on who is followed.
function stepZoom(dir, around) {
	const cur = barMeters();
	const next = dir > 0 ? [...SCALE_STEPS].reverse().find(m => m < cur * 0.99) : SCALE_STEPS.find(m => m > cur * 1.01);
	// Out past the last step, or a step past the whole map: all the way out.
	const z = Math.max(map.getMinZoom(), Math.min(map.getMaxZoom(), next ? zoomForBar(next) : dir > 0 ? map.getMaxZoom() : map.getMinZoom()));
	if (Math.abs(z - map.getZoom()) < 1e-6) return;
	const at = trackLatLng();
	if (at) map.setView(at, z); else if (around) map.setZoomAround(around, z); else map.setZoom(z);
}

// smoothWheel zooms map m with the wheel the way a pinch does: gliding,
// about the cursor (or its center while center() says so, or centered on what
// pin() gives, if anything), WHEEL_ZOOM a mouse
// wheel click, continuously on a trackpad. Like Leaflet's pinch, it moves the
// map frame by frame (tiles and lines scaled) and redraws them sharp at the end.
function smoothWheel(m, el, center, pin) {
	let target = null, around = null, pinned = null, frame = 0, idle = 0;
	const perPx = Math.log2(WHEEL_ZOOM) / 100; // a mouse click is about 100 px of wheel
	const clamp = z => Math.max(m.getMinZoom(), Math.min(m.getMaxZoom(), z));
	const step = () => {
		frame = 0;
		const z = m.getZoom(), next = Math.abs(target - z) < 0.002 ? target : z + (target - z) * 0.35;
		let c = pinned || m.getCenter();
		if (around && !pinned) {
			// The point under the cursor stays under it (as setZoomAround).
			const half = m.getSize().divideBy(2), scale = m.getZoomScale(next, z);
			c = m.containerPointToLatLng(half.add(around.subtract(half).multiplyBy(1 - 1 / scale)));
		}
		m._move(m._limitCenter(c, next, m.options.maxBounds), next, { pinch: true, round: false });
		if (next !== target) frame = requestAnimationFrame(step);
		else { clearTimeout(idle); idle = setTimeout(end, 150); }
	};
	const end = () => {
		if (frame) return;
		target = null; m._wheeling = false;
		m._resetView(m.getCenter(), m.getZoom(), true); // tiles and lines redrawn for the new zoom
		m.fire('zoomend');
	};
	el.addEventListener('wheel', e => {
		e.preventDefault();
		const px = e.deltaMode === 1 ? e.deltaY * 33 : e.deltaMode === 2 ? e.deltaY * 100 : e.deltaY;
		if (target == null) { m._stop(); m._moveStart(true, false); target = m.getZoom(); m._wheeling = true; }
		// A trackpad pinch comes as small wheel steps with Ctrl held: zoom faster.
		target = clamp(target - px * perPx * (e.ctrlKey ? 4 : 1));
		pinned = pin ? pin() : null;
		around = center && center() ? null : m.mouseEventToContainerPoint(e);
		clearTimeout(idle);
		if (!frame) frame = requestAnimationFrame(step);
	}, { passive: false });
}

// stepWheel sets up the big map's zoom: the wheel, + and −, double-click and keys.
function stepWheel() {
	smoothWheel(map, map.getContainer(), null, trackLatLng);
	map.zoomIn = function () { stepZoom(1); return this; };
	map.zoomOut = function () { stepZoom(-1); return this; };
	map.on('dblclick', e => stepZoom(e.originalEvent.shiftKey ? -1 : 1, e.containerPoint));
	map.getContainer().addEventListener('keydown', e => {
		if (e.key === '+' || e.key === '=') stepZoom(1); else if (e.key === '-' || e.key === '_') stepZoom(-1);
	});
}

function drawScale() {
	const span = viewSpan(), km = m => m >= 1000 ? (m / 1000).toFixed(1).replace(/\.0$/, '') + ' km' : m + ' m';
	if (!(span > 0)) return;
	const m = barMeters(map.getZoom()), step = SCALE_STEPS.find(s => Math.abs(s - m) / s < 0.01);
	document.getElementById('scaleBar').style.width = SCALE_PX + 'px';
	document.getElementById('scaleLen').textContent = km(step || (m >= 1000 ? Math.round(m / 100) * 100 : m >= 100 ? Math.round(m / 10) * 10 : Math.round(m)));
	document.getElementById('scaleSpan').textContent = km(span) + ' across';
}

function initMap() {
	map = L.map('map', { crs: L.CRS.Simple, minZoom: -6, maxZoom: zoomForBar(SCALE_STEPS[0]), zoomSnap: 0, maxBoundsViscosity: 0.5, scrollWheelZoom: false, doubleClickZoom: false, keyboardZoomOffset: 0, attributionControl: false, zoomControl: false });
	// Springing back inside the edges waits 0.2 s, then takes 0.5 s (Leaflet:
	// at once, 0.25 s); grabbing or zooming the map again in the wait cancels it.
	map._panInsideMaxBounds = function () {
		clearTimeout(this._bounceTimer);
		if (this._enforcingBounds) return;
		this._bounceTimer = setTimeout(() => { if (this.options.maxBounds) this.panInsideBounds(this.options.maxBounds, { duration: 0.5 }); }, 200);
	};
	map.on('dragstart zoomstart', () => clearTimeout(map._bounceTimer));
	stepWheel();
	setTouchDrag();
	watchTouches(map.getContainer(), 'twoHint', () => !map.dragging.enabled() && !boxMode);
	L.control.zoom({ position: 'bottomright' }).addTo(map);
	new BoxControl().addTo(map); // added after +/−, so it sits above them
	initBoxZoom();
	initZoneDraw();
	// Stacking, top first: players, vehicles/predators/placed, towns,
	// events/deaths, grid numbers; then zones, trails (overlay pane, 400),
	// grid lines (395), tiers (390) and the picture. Popups (700) stay above all.
	for (const [name, z] of [['players', 640], ['vehicles', 630], ['towns', 620], ['events', 610], ['gridlabels', 450]]) map.createPane(name).style.zIndex = z;
	map.createPane('tiers').style.zIndex = 390; // under the grid lines
	map.getPane('tiers').style.pointerEvents = 'none';
	map.getPane('towns').style.pointerEvents = 'none';
	map.getPane('gridlabels').style.pointerEvents = 'none';
	map.createPane('grid').style.zIndex = 395; // grid lines: over the tiers, under zones and trails
	map.getPane('grid').style.pointerEvents = 'none';
	gridLayer = L.layerGroup().addTo(map);
	labelLayer = L.layerGroup().addTo(map);
	// The grid numbers follow the view as it moves (a drag, its glide, a zoom), drawn in the
	// same frame: a frame later, they'd ride off their edge with the map and snap back.
	map.on('move zoom moveend zoomend', drawLabels);
	map.on('moveend zoomend', () => drawFineGrid());
	// The cursor's position over the scale; a tap shows it too (touch has no hover).
	map.on('mousemove click', e => {
		const x = e.latlng.lng, z = e.latlng.lat, el = document.getElementById('scaleXY');
		el.textContent = x >= 0 && z >= 0 && (!size || (x <= size && z <= size)) ? 'X ' + Math.round(x) + ' · Y ' + Math.round(z) + ' · ' + grid(x, z) : '';
	});
	map.on('mouseout', () => { document.getElementById('scaleXY').textContent = ''; });
	map.on('zoomend', zoomBand);
	map.on('zoomend', () => drawActMarks()); // the trail's marks group or fan out by zoom
	map.on('contextmenu', showCtx);
	map.on('move', () => { if (map._popup) map._popup._updatePosition(); }); // keep an open popup inside
	map.on('dragstart zoomstart', closeCtx);
	map.on('dragstart', () => { if (track) setTrack(null); });
	map.on('click', pickClick);
	map.on('move zoom', edgeBar);
	map.on('move', gridAhead);
	map.setView([7680, 7680], -5);
}

// edgeBar hides what sits over the map's edges while zoomed in to
// EDGE_HIDE_M or closer, so marks along the edge can be clicked: the bar
// (<<, Layers … Full) while the map's top edge is less than EDGE_HIDE_PX
// above the view's top, the scale and the zoom buttons while its bottom edge
// is less than that below the view's bottom (the bar is about 40 px tall:
// the rest is margin). They come back once the edge is further off, or
// zoomed out. The bar stays while one of its menus is open; the zoom buttons
// while zooming to an area (marks can't be clicked then, and its button ends it).
const EDGE_HIDE_M = 501, EDGE_HIDE_PX = 100;

function edgeBar() {
	const bar = document.querySelector('.mapbar'), el = map.getContainer();
	if (!bar) return;
	const close = barMeters() <= EDGE_HIDE_M, b = mapBounds();
	const top = map.latLngToContainerPoint([b.getNorth(), 0]).y, bottom = map.latLngToContainerPoint([b.getSouth(), 0]).y - map.getSize().y;
	bar.classList.toggle('edgehide', close && top > -EDGE_HIDE_PX && !bar.classList.contains('menuopen'));
	const low = close && bottom < EDGE_HIDE_PX;
	document.querySelector('.mapscale').classList.toggle('edgehide', low);
	const zoom = el.querySelector('.leaflet-bottom.leaflet-right');
	if (zoom) zoom.classList.toggle('edgehide', low && !boxMode);
}

// gridAhead redraws the grid's lines in the middle of a drag or its glide once
// the view comes within GRID_AHEAD of a view of the drawn area's edge, so the
// lines never run out (Leaflet redraws only when the map stops). Not every
// frame: a redraw resizes and repaints the whole SVG. Pans only; a zoom is
// left to Leaflet (the SVG is scaled until it ends).
const GRID_AHEAD = 0.25;

function gridAhead() {
	const r = GRID_RENDER, rb = r._bounds;
	if (!gridOn || !r._map || !rb || map._animatingZoom || r._zoom !== map.getZoom()) return;
	const sz = map.getSize(), v = map.containerPointToLayerPoint([0, 0]), m = sz.multiplyBy(GRID_AHEAD);
	if (v.x - rb.min.x > m.x && v.y - rb.min.y > m.y && rb.max.x - (v.x + sz.x) > m.x && rb.max.y - (v.y + sz.y) > m.y) return;
	r._update();
	drawFineGrid();
}

// ---- World names, sizes and the maps with a picture ----

// Map sizes in meters; an unknown map is sized to fit its players.
const SIZES = { chernarusplus: 15360, enoch: 12800, namalsk: 12800, deerisle: 16384, sakhal: 15360, esseker: 12800, takistanplus: 12800, banov: 15360, chiemsee: 10240, pripyat: 20480, rostow: 14336, iztek: 8192, alteria: 8192, nasdara: 16384 };

const NAMES = { chernarusplus: 'Chernarus', enoch: 'Livonia', namalsk: 'Namalsk', deerisle: 'Deer Isle', sakhal: 'Sakhal', esseker: 'Esseker', takistanplus: 'Takistan', banov: 'Banov', chiemsee: 'Chiemsee', pripyat: 'Pripyat', rostow: 'Rostow', iztek: 'Iztek', alteria: 'Alteria', nasdara: 'Nasdara' };

// dataMaps are the maps with a picture in ReCON's data folder, so one can
// show before the mod has said which map it is.
let dataMaps = [];

api('GET', '/api/mod/maps').then(d => { dataMaps = d.maps || []; render(); }).catch(() => { });

// ---- The map picture: tiles, calibration points, placement ----

// The map's picture: satmap tiles (maps/<world>/<level>/<col>_<row>.jpg,
// level 0 the whole map, each level twice the detail), else one picture
// (maps/<world>.jpg). Either way only what is in view is drawn, at screen
// size: scaling a whole picture up made phones run out of memory.
let pic = null; // tiles: { levels, tile, px, url(level, col, row) }; one picture: { img }

// srcCache holds the loaded tiles by URL, most recently used last.
const srcCache = new Map();

// srcImage is the tile at url if it has loaded; otherwise it starts loading
// it, calls again() once it has, and returns null.
function srcImage(url, again) {
	let im = srcCache.get(url);
	if (im) srcCache.delete(url);
	else { im = new Image(); im.decoding = 'async'; im.src = url; }
	srcCache.set(url, im);
	while (srcCache.size > 160) srcCache.delete(srcCache.keys().next().value);
	if (im.complete && im.naturalWidth) return im;
	if (again) im.addEventListener('load', again, { once: true });
	return null;
}

// srcLoaded is the tile at url if it has loaded, without loading it.
function srcLoaded(url) {
	const im = srcCache.get(url);
	return im && im.complete && im.naturalWidth ? im : null;
}

// calPoints are the map's calibration points, oldest first: a player's
// reported x, z and where they really were on the picture (u from its west
// edge, v from its north edge, 0 to 1).
let calPoints = [];

const CAL_MIN = 1000; // meters two points must be apart to set the picture's size

// placement is where the picture lies: its north-west corner at (W, N), L
// meters across. One calibration point moves it; two CAL_MIN apart also size it.
function placement() {
	const S = size || 15360, p = calPoints;
	// A picture within 2% of the map's size is 1 px a meter (Deer Isle's is
	// 16512 px for 16384 m).
	const px = pic && (pic.px || (pic.img && pic.img.naturalWidth));
	const L0 = px && Math.abs(px - S) <= S * 0.02 ? px : S;
	if (!p.length) return { W: 0, N: S, L: L0 };
	let L = L0, use = [p[p.length - 1]];
	if (p.length >= 2) {
		const a = p[p.length - 2], b = p[p.length - 1];
		const dw = Math.hypot(b.x - a.x, b.z - a.z), dp = Math.hypot(b.u - a.u, b.v - a.v);
		if (dw >= CAL_MIN && dp > 0) { L = dw / dp; use = [a, b]; }
	}
	let W = 0, N = 0;
	for (const q of use) { W += q.x - q.u * L; N += q.z + q.v * L; }
	return { W: W / use.length, N: N / use.length, L };
}

// drawPicture draws the square of map from (x0, z0), span meters across,
// onto canvas cv; again() is called when a missing tile has loaded.
function drawPicture(cv, x0, z0, span, again) {
	const ctx = cv.getContext('2d');
	ctx.clearRect(0, 0, cv.width, cv.height);
	if (!pic || !span) return;
	const P = placement(), f = cv.width / span; // canvas px a meter
	ctx.imageSmoothingEnabled = true; ctx.imageSmoothingQuality = 'high';
	// put draws image im, which covers w × h meters west-north from (ix, iTop),
	// clipped to the canvas and to the box [cx0, cx1] × [cb, ct].
	const put = (im, ix, iTop, w, h, cx0 = -Infinity, cx1 = Infinity, cb = -Infinity, ct = Infinity) => {
		const vx0 = Math.max(x0, ix, cx0), vx1 = Math.min(x0 + span, ix + w, cx1);
		const vt = Math.min(z0 + span, iTop, ct), vb = Math.max(z0, iTop - h, cb);
		if (vx1 <= vx0 || vt <= vb) return;
		const kx = im.naturalWidth / w, ky = im.naturalHeight / h; // image px a meter
		ctx.drawImage(im, (vx0 - ix) * kx, (iTop - vt) * ky, (vx1 - vx0) * kx, (vt - vb) * ky,
			(vx0 - x0) * f, (z0 + span - vt) * f, (vx1 - vx0) * f + 0.5, (vt - vb) * f + 0.5);
	};
	if (pic.img) { put(pic.img, P.W, P.N, P.L, P.L); return; }
	// At level k a tile pixel is m(k) meters: use the first level as sharp as the canvas.
	const top = pic.levels - 1, m = k => Math.pow(2, top - k) * P.L / pic.px;
	let k = 0;
	while (k < top && m(k) > 1 / f) k++;
	// drawTile draws level k's tile (c, r) if loaded (starting the load if
	// load), clipped to box; true if it drew.
	const drawTile = (k, c, r, load, box = []) => {
		const url = pic.url(k, c, r), im = load ? srcImage(url, again) : srcLoaded(url);
		if (!im) return false;
		const T = pic.tile * m(k);
		put(im, P.W + c * T, P.N - r * T, im.naturalWidth * m(k), im.naturalHeight * m(k), ...box);
		return true;
	};
	const T = pic.tile * m(k), n = Math.ceil(pic.px / Math.pow(2, top - k) / pic.tile);
	const c0 = Math.max(0, Math.floor((x0 - P.W) / T)), c1 = Math.min(n - 1, Math.floor((x0 + span - P.W) / T));
	const r0 = Math.max(0, Math.floor((P.N - z0 - span) / T)), r1 = Math.min(n - 1, Math.floor((P.N - z0) / T));
	for (let r = r0; r <= r1; r++) {
		for (let c = c0; c <= c1; c++) {
			if (drawTile(k, c, r, true)) continue;
			// Not loaded yet: fill in from the nearest coarser level that is.
			const box = [P.W + c * T, P.W + (c + 1) * T, P.N - (r + 1) * T, P.N - r * T];
			for (let j = k - 1; j >= 0; j--) {
				const d = Math.pow(2, k - j);
				if (drawTile(j, Math.floor(c / d), Math.floor(r / d), j === 0, box)) break;
			}
		}
	}
}

// PictureLayer draws the picture as Leaflet canvas tiles, only around the view.
// A zoom without animation (the wheel, the mini-map) makes Leaflet drop every
// tile before drawing the new ones, so the map flashes black: it keeps them
// instead, as at the end of an animated zoom, until the new ones are drawn.
const PictureLayer = L.GridLayer.extend({
	options: { tileSize: 256, noWrap: true, updateWhenZooming: false, minZoom: -6, maxZoom: 3, className: 'piclayer' },
	getEvents() {
		const events = L.GridLayer.prototype.getEvents.call(this);
		delete events.viewprereset;
		return events;
	},
	createTile(c) {
		const t = document.createElement('canvas'), ts = this.getTileSize().x;
		const dpr = Math.min(window.devicePixelRatio || 1, 2);
		t.width = t.height = Math.round(ts * dpr);
		// In CRS.Simple a pixel at zoom z is 2^-z meters; tile y grows south.
		const m = ts / Math.pow(2, c.z), x0 = c.x * m, z0 = -(c.y + 1) * m;
		const again = () => { if (t.isConnected) drawPicture(t, x0, z0, m, again); };
		drawPicture(t, x0, z0, m, again);
		return t;
	},
});

// loadPicture loads the map's tiles, or its one picture if it has no tiles,
// and its calibration.
function loadPicture() {
	if (imageLayer) { imageLayer.remove(); imageLayer = null; }
	pic = null; srcCache.clear(); calPoints = [];
	const w = world;
	const show = p => {
		if (w !== world) return;
		pic = p;
		placePicture();
	};
	api('GET', '/api/mod/map/' + encodeURIComponent(w) + '/calibration').then(d => {
		if (w !== world) return;
		calPoints = d.points || [];
		placePicture();
	}).catch(() => { });
	api('GET', '/api/mod/map/' + encodeURIComponent(w) + '/tiles').then(t => {
		const base = '/api/mod/map/' + encodeURIComponent(w) + '/tile/';
		const url = (k, c, r) => base + k + '/' + c + '_' + r + '.' + t.ext + '?v=' + t.version;
		const p = { levels: t.levels, tile: t.tile, px: t.px, url };
		const first = new Image(); // level 0 first: it stands in for every tile still loading
		first.onload = first.onerror = () => show(p);
		first.decoding = 'async';
		first.src = url(0, 0, 0);
		srcCache.set(url(0, 0, 0), first);
	}).catch(() => {
		if (w !== world) return;
		const img = new Image();
		img.onload = () => show({ img });
		img.src = '/api/mod/map/' + encodeURIComponent(w);
	});
}

function placePicture() {
	if (imageLayer) { imageLayer.remove(); imageLayer = null; }
	if (pic) {
		const P = placement();
		imageLayer = new PictureLayer({ bounds: [[P.N - P.L, P.W], [P.N, P.W + P.L]] }).addTo(map);
		imageLayer.bringToBack();
	}
	setMiniPicture();
	redrawMini();
	calUI();
	mapChanged(false); // the picture's edges may have moved
}

// ---- Setting the world; the 1 km grid and its labels ----

// setWorld sizes the map, draws its 1 km grid and loads its picture.
function setWorld(w, s) {
	if (w === world && s === size) return;
	const newWorld = w !== world;
	world = w; size = s;
	gridLayer.clearLayers();
	loadPicture();
	const line = { className: 'gridline', weight: 1, interactive: false, renderer: GRID_RENDER };
	for (const g of gridXs(0, size, 1000)) L.polyline([[0, g], [size, g]], line).addTo(gridLayer);
	for (const g of gridZs(0, size, 1000)) L.polyline([[g, 0], [g, size]], line).addTo(gridLayer);
	L.polyline([[0, 0], [0, size], [size, size], [size, 0], [0, 0]], { className: 'gridedge', weight: 1, interactive: false, renderer: GRID_RENDER }).addTo(gridLayer);
	if (newWorld) map.invalidateSize({ pan: false });
	mapChanged(newWorld); // Fit on the first map and a new one, never otherwise
	drawLabels();
}

// drawLabels writes the grid's numbers along all four edges of the view (just
// outside the map's edge instead, where there's room between it and the view's):
// two digits on the 1 km lines ("01"), and once the 100 m lines show (drawFineGrid),
// three digits on every line, big or small ("010", "011").
const labelPool = []; // the number markers, reused from draw to draw (drawLabels runs every frame of a move)

function drawLabels() {
	if (!labelLayer || !size) return;
	let used = 0;
	const b = map.getBounds(), fine = barMeters(map.getZoom()) <= 200 * 1.01, step = fine ? 100 : 1000;
	const num = m => fine ? pad(m / 100, 3) : pad(m / 1000, 2);
	// label moves the next marker in the pool to at; only a new number, anchor or class builds a new icon.
	const label = (at, text, anchor, cls) => {
		const k = text + '|' + anchor + '|' + cls;
		let m = labelPool[used++];
		if (!m) m = labelPool[used - 1] = L.marker(at, { interactive: false, keyboard: false, pane: 'gridlabels', icon: L.divIcon() }).addTo(labelLayer);
		else m.setLatLng(at);
		if (m._k !== k) { m._k = k; m.setIcon(L.divIcon({ className: 'gridlbl' + (cls ? ' ' + cls : ''), html: '<span>' + text + '</span>', iconSize: null, iconAnchor: anchor })); }
	};
	const west = Math.max(0, b.getWest()), east = Math.min(size, b.getEast());
	const south = Math.max(0, b.getSouth()), north = Math.min(size, b.getNorth());
	const left = gridX0() > 0; // counting leftward from the right edge: each number sits just left of its line
	// Room (px) between the view's edge and the map's on each side: 30 fits a label outside the map.
	const sz = map.getSize(), lo = map.latLngToContainerPoint([0, 0]), hi = map.latLngToContainerPoint([size, size]);
	const out = { w: lo.x >= 30, e: sz.x - hi.x >= 30, s: sz.y - lo.y >= 30, n: hi.y >= 30 };
	// A top or bottom number that would run past the map's side into that side's numbers (outside it) is left out.
	const px = g => map.latLngToContainerPoint([0, g]).x;
	for (const g of gridXs(west, east, step)) {
		if (left ? out.w && px(g) - lo.x < 26 : out.e && hi.x - px(g) < 26) continue;
		const t = num(Math.abs(g - gridX0())), x = left ? 0 : -3, cls = left ? 'lft' : '';
		label([out.s ? 0 : b.getSouth(), g], t, [x, out.s ? -4 : 24], cls);
		label([out.n ? size : b.getNorth(), g], t, [x, out.n ? 20 : -4], cls);
	}
	for (const g of gridZs(south, north, step)) { // counting up from 00 at the bottom: each number sits just over its line (down from the top: just under it)
		const t = num(Math.abs(g - gridZ0())), y = gridZ0() === 0 ? 20 : -3;
		label([g, out.w ? 0 : b.getWest()], t, out.w ? [4, y] : [-4, y], out.w ? 'rgt' : ''); // rgt: its right end at x
		label([g, out.e ? size : b.getEast()], t, out.e ? [-4, y] : [4, y], out.e ? '' : 'rgt');
	}
	for (const m of labelPool.splice(used)) labelLayer.removeLayer(m);
}

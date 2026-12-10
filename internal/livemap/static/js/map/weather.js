// ---- Weather behind the map ----

// The empty space around the map shows the server's weather as it is now:
// clouds by overcast, rain and snow slanted by the wind, fog as a haze, and
// the sky darker at night (the in-game hour). A canvas under the map's panes,
// painted outside the map's edges only; it eases to each new reading.

let wxOn = layerPref('weather', matchMedia('(prefers-reduced-motion: reduce)').matches ? '0' : '1') === '1';
let wxCanvas = null, wxCtx = null, wxRaf = 0, wxLast = 0, wxW = 0, wxH = 0;
const wxCur = { overcast: 0, rain: 0, fog: 0, snow: 0, wx: 0, wy: 0, wind: 0, night: 0, dusk: 0 };
let wxGoal = Object.assign({}, wxCur);
const WX_DROPS = 500, WX_FLAKES = 350, WX_CLOUDS = 9; // the most there are of each
let wxDrops = [], wxFlakes = [], wxClouds = [];

// Lightning, as DayZ makes it: only while overcast is over the storm's
// threshold, at least timeout seconds apart, more often the denser the storm.
// The server can't tell when it strikes (players' games draw it), so these
// strikes are random, when one is to be expected. The storm is the last one
// set from ReCON, else the map's cfgweather.xml <storm> (density, threshold,
// timeout).
const WX_STORM = { chernarusplus: [1, 0.9, 45], enoch: [1, 0.7, 20], sakhal: [1, 0.98, 45], nasdara: [1, 0.7, 20], deerisle: [1, 0.7, 25], namalsk: [0, 1, 60] };
let wxStorm = [1, 0.9, 45], wxOver = 0, wxNext = 0, wxFlashAt = -1e9, wxBolt = null;

function toggleWeatherFx() {
	wxOn = !wxOn;
	setLayerPref('weather', wxOn ? '1' : '0');
	wxButton();
	if (wxCanvas) wxCanvas.hidden = !wxOn;
	wxKick();
}

// wxButton shows the setting on its two buttons: Layers' Weather and the Time & Weather dialog's.
function wxButton() {
	layerButton('wxBtn', wxOn, 'Weather');
	const b = document.getElementById('wxFxBtn'); // a plain button: its text says what a click does
	b.textContent = wxOn ? 'Turn off' : 'Turn on'; b.title = wxOn ? 'Hide the weather around the map' : 'Show the weather around the map';
}

// weatherFx takes the weather from the latest poll (made the first time,
// once the map is there).
function weatherFx() {
	if (!map) return;
	if (!wxCanvas) wxInit();
	const wx = (mod && mod.connected && mod.weather) || null;
	if (!wx) { wxGoal = Object.assign({}, wxGoal, { overcast: 0, rain: 0, fog: 0, snow: 0 }); wxOver = 0; wxKick(); return; }
	const st = (commands || []).find(c => !c.guid && c.action === 'storm');
	wxStorm = st ? [st.value || 0, st.min || 0, Math.max(st.hold || 1, 1)] : WX_STORM[(mod.world || '').toLowerCase()] || [1, 0.9, 45];
	wxOver = wx.overcast || 0;
	const a = (wx.windDir || 0) * Math.PI / 180, sp = Math.min(wx.windSpeed || 0, 30);
	const h = mod.date ? mod.date[3] + mod.date[4] / 60 : 12;
	wxGoal = {
		overcast: wx.overcast || 0, rain: wx.rain || 0, fog: wx.fog || 0, snow: wx.snow || 0,
		wx: Math.sin(a) * sp, wy: -Math.cos(a) * sp, wind: sp, night: wxNight(h, wx.sunrise, wx.sunset), dusk: wxDusk(h, wx.sunrise, wx.sunset),
	};
	wxKick();
}

// wxNight is 0 by day to 1 at night, over the hour around sunrise and sunset.
function wxNight(h, rise, set) {
	rise = rise || 6; set = set || 20;
	if (h >= rise + 0.5 && h <= set - 0.5) return 0;
	if (h > set + 0.5 || h < rise - 0.5) return 1;
	return h < 12 ? (rise + 0.5 - h) : (h - set + 0.5);
}

// wxDusk is 1 at sunrise or sunset, 0 an hour or more from them.
function wxDusk(h, rise, set) {
	const d = Math.min(Math.abs(h - (rise || 6)), Math.abs(h - (set || 20)));
	return Math.max(0, 1 - d);
}

function wxInit() {
	const el = map.getContainer();
	wxCanvas = document.createElement('canvas');
	wxCanvas.className = 'wxfx';
	wxCanvas.setAttribute('aria-hidden', 'true');
	wxCanvas.hidden = !wxOn;
	el.insertBefore(wxCanvas, el.firstChild);
	wxCtx = wxCanvas.getContext('2d');
	new ResizeObserver(wxSize).observe(el);
	wxSize();
	for (let i = 0; i < WX_DROPS; i++) wxDrops.push({ x: Math.random(), y: Math.random(), l: 10 + Math.random() * 12, s: 0.8 + Math.random() * 0.4 });
	for (let i = 0; i < WX_FLAKES; i++) wxFlakes.push({ x: Math.random(), y: Math.random(), r: 0.8 + Math.random() * 1.8, s: 0.5 + Math.random(), p: Math.random() * 6.3 });
	for (let i = 0; i < WX_CLOUDS; i++) wxClouds.push({ x: Math.random(), y: Math.random(), r: 0.18 + Math.random() * 0.22, s: 0.6 + Math.random() * 0.8 });
	document.addEventListener('visibilitychange', wxKick);
	map.on('move zoom resize', wxKick);
	wxButton();
}

function wxSize() {
	const el = map.getContainer(), dpr = Math.min(window.devicePixelRatio || 1, 1.5);
	wxW = el.clientWidth; wxH = el.clientHeight;
	wxCanvas.width = Math.round(wxW * dpr); wxCanvas.height = Math.round(wxH * dpr);
	wxCtx.setTransform(dpr, 0, 0, dpr, 0, 0);
	wxKick();
}

// wxKick starts the drawing again (it stops when hidden, or nothing moves).
function wxKick() {
	if (wxRaf || !wxCanvas) return;
	wxLast = 0;
	wxRaf = requestAnimationFrame(wxFrame);
}

// wxHole is the map's picture on screen; null when it covers the whole view.
function wxHole() {
	const b = mapBounds(), a = map.latLngToContainerPoint(b.getNorthWest()), c = map.latLngToContainerPoint(b.getSouthEast());
	if (a.x <= 0 && a.y <= 0 && c.x >= wxW && c.y >= wxH) return null;
	return [a.x, a.y, c.x - a.x, c.y - a.y];
}

function wxFrame(t) {
	wxRaf = 0;
	if (!wxOn || document.hidden || !wxCanvas) return;
	const dt = wxLast ? Math.min(t - wxLast, 100) : 16;
	wxLast = t;
	let moving = false;
	const k = Math.min(1, dt / 3000);
	for (const key in wxGoal) {
		const d = wxGoal[key] - wxCur[key];
		if (Math.abs(d) > 0.002) { wxCur[key] += d * k; moving = true; } else wxCur[key] = wxGoal[key];
	}
	const c = wxCtx, W = wxW, H = wxH, hole = wxHole();
	c.clearRect(0, 0, W, H);
	if (!hole) return; // the map covers the view: nothing shows
	c.save();
	c.beginPath();
	c.rect(0, 0, W, H);
	c.rect(hole[0], hole[1], hole[2], hole[3]);
	c.clip('evenodd');
	const live = wxDraw(c, W, H, dt) | wxLightning(c, W, H, hole, t);
	c.restore();
	if (moving || live) wxRaf = requestAnimationFrame(wxFrame);
}

// wxDraw paints one frame; whether anything in it moves.
function wxDraw(c, W, H, dt) {
	const s = dt / 1000, w = wxCur, night = w.night;
	let live = false;
	// The sky: darker at night, warm near sunrise and sunset.
	if (night > 0.01) { c.fillStyle = 'rgba(4,8,22,' + (0.5 * night).toFixed(3) + ')'; c.fillRect(0, 0, W, H); }
	if (w.dusk > 0.01) { c.fillStyle = 'rgba(255,130,60,' + (0.1 * w.dusk).toFixed(3) + ')'; c.fillRect(0, 0, W, H); }
	// Clouds drift with the wind.
	if (w.overcast > 0.02) {
		live = true;
		const n = Math.ceil(WX_CLOUDS * Math.min(1, w.overcast * 1.4)), g = Math.round(150 - 90 * w.overcast - 60 * night), m = Math.max(W, H);
		for (let i = 0; i < n; i++) {
			const cl = wxClouds[i];
			cl.x = wxWrap(cl.x + w.wx * cl.s * s * 0.004, cl.r);
			cl.y = wxWrap(cl.y + w.wy * cl.s * s * 0.004, cl.r);
			const x = cl.x * W, y = cl.y * H, r = cl.r * m;
			const gr = c.createRadialGradient(x, y, 0, x, y, r);
			gr.addColorStop(0, 'rgba(' + g + ',' + g + ',' + (g + 8) + ',' + (0.35 * w.overcast).toFixed(3) + ')');
			gr.addColorStop(1, 'rgba(' + g + ',' + g + ',' + (g + 8) + ',0)');
			c.fillStyle = gr;
			c.fillRect(x - r, y - r, r * 2, r * 2);
		}
	}
	// Rain falls fast, slanted by the wind.
	if (w.rain > 0.02) {
		live = true;
		const n = Math.ceil(WX_DROPS * w.rain), vx = w.wx * 25, vy = 900;
		const len = Math.hypot(vx, vy), ux = vx / len, uy = vy / len;
		c.strokeStyle = 'rgba(175,195,225,' + (0.25 + 0.25 * w.rain).toFixed(3) + ')';
		c.lineWidth = 1;
		c.beginPath();
		for (let i = 0; i < n; i++) {
			const d = wxDrops[i];
			d.x = wxWrap(d.x + vx * d.s * s / W, 0); d.y = wxWrap(d.y + vy * d.s * s / H, 0);
			const x = d.x * W, y = d.y * H;
			c.moveTo(x, y); c.lineTo(x - ux * d.l, y - uy * d.l);
		}
		c.stroke();
	}
	// Snow drifts down, swaying, blown by the wind.
	if (w.snow > 0.02) {
		live = true;
		const n = Math.ceil(WX_FLAKES * w.snow);
		c.fillStyle = 'rgba(240,244,250,0.8)';
		c.beginPath();
		for (let i = 0; i < n; i++) {
			const f = wxFlakes[i];
			f.p += s * 1.5;
			f.x = wxWrap(f.x + (w.wx * 8 * f.s + Math.sin(f.p) * 12) * s / W, 0);
			f.y = wxWrap(f.y + 45 * f.s * s / H, 0);
			const x = f.x * W, y = f.y * H;
			c.moveTo(x + f.r, y); c.arc(x, y, f.r, 0, 6.283);
		}
		c.fill();
	}
	// Fog: a pale haze over it all.
	if (w.fog > 0.02) { c.fillStyle = 'rgba(205,210,215,' + (0.4 * w.fog).toFixed(3) + ')'; c.fillRect(0, 0, W, H); }
	return live;
}

// wxLightning flashes the sky now and then while a storm is on, with a bolt
// down the empty space beside the map; whether a storm is on.
function wxLightning(c, W, H, hole, t) {
	const [density, threshold, timeout] = wxStorm;
	if (density <= 0 || wxOver <= threshold) { wxNext = 0; return t - wxFlashAt < 800; }
	if (!wxNext) wxNext = t + 2000 + Math.random() * timeout * 1000;
	if (t >= wxNext) {
		wxFlashAt = t;
		wxNext = t + timeout * 1000 * (1 + Math.random() * 2) / Math.max(density, 0.1);
		wxBolt = wxBoltPath(W, H, hole);
	}
	const a = t - wxFlashAt;
	if (a < 800) {
		// Two quick flickers, then a fade.
		const f = a < 80 ? 1 : a < 160 ? 0.3 : a < 240 ? 0.8 : Math.max(0, 1 - (a - 240) / 560) * 0.6;
		c.fillStyle = 'rgba(215,222,255,' + (0.3 * f).toFixed(3) + ')';
		c.fillRect(0, 0, W, H);
		if (wxBolt && a < 300) {
			c.strokeStyle = 'rgba(240,244,255,' + (0.9 * f).toFixed(3) + ')';
			c.lineWidth = 1.6;
			c.beginPath();
			wxBolt.forEach(([x, y], i) => i ? c.lineTo(x, y) : c.moveTo(x, y));
			c.stroke();
		}
	}
	return true;
}

// wxBoltPath is a jagged line from the top down, beside the map (null when
// the map is as wide as the view: a flash only).
function wxBoltPath(W, H, hole) {
	const left = hole[0], right = W - hole[0] - hole[2];
	if (left < 30 && right < 30) return null;
	let x = left >= right || (left >= 30 && Math.random() < 0.5) ? 10 + Math.random() * (left - 20) : hole[0] + hole[2] + 10 + Math.random() * (right - 20);
	const lo = x < hole[0] ? 4 : hole[0] + hole[2] + 4, hi = x < hole[0] ? hole[0] - 4 : W - 4;
	const pts = [[x, 0]], end = H * (0.4 + Math.random() * 0.5);
	for (let y = 0; y < end;) {
		y += 12 + Math.random() * 22;
		x = Math.min(hi, Math.max(lo, x + (Math.random() - 0.5) * 36));
		pts.push([x, y]);
	}
	return pts;
}

// wxWrap keeps v in 0-1, with margin m past each side before it wraps.
function wxWrap(v, m) {
	if (v > 1 + m) return v - 1 - 2 * m;
	if (v < -m) return v + 1 + 2 * m;
	return v;
}

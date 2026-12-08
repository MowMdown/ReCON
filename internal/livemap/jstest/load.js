// load runs Live Map static scripts (paths under static/js) in one fresh
// context, the way the page joins them, with just enough of a browser
// stubbed for code that only runs on demand. It returns the context, whose
// top-level functions and vars are its properties.
const fs = require('fs');
const path = require('path');
const vm = require('vm');

module.exports = function load(files, globals) {
	const el = () => ({ addEventListener() { }, appendChild() { }, querySelector() { return null; }, querySelectorAll() { return []; }, classList: { add() { }, remove() { }, toggle() { } }, style: {}, dataset: {} });
	const ctx = vm.createContext(Object.assign({
		console, document: { getElementById: el, querySelector: () => null, querySelectorAll: () => [], addEventListener() { }, createElement: el },
		window: {}, esc: s => String(s).replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c])),
		item: t => t, slotLabel: s => s,
	}, globals || {}));
	for (const f of files) {
		// Top-level let/const stay in the script scope: hoist them onto the context for tests.
		const src = fs.readFileSync(path.join(__dirname, '..', 'static', 'js', f), 'utf8');
		vm.runInContext(src + '\n;' + (src.match(/^(?:let|const)\s+([A-Za-z_$][\w$]*)/gm) || []).map(m => { const n = m.split(/\s+/)[1]; return 'globalThis.' + n + ' = ' + n + ';'; }).join(''), ctx, { filename: f });
	}
	return ctx;
};

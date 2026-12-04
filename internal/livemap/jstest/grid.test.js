const test = require('node:test');
const assert = require('node:assert');
const load = require('./load');

const CAT = [
	{ type: 'ImprovisedSuppressor', name: 'Plastic Bottle Suppressor', kind: 'item', size: [3, 1] },
	{ type: 'Battery9V', name: '9V Battery', kind: 'item', size: [1, 1] },
];

function ctx() { return load(['players/fit.js', 'players/grid.js'], { catalog: CAT, catalogBy: Object.fromEntries(CAT.map(i => [i.type, i])) }); }

// spans reads each item's grid placement from gridHTML's markup.
function spans(html) {
	const out = {};
	for (const m of html.matchAll(/data-gi="([^"]+)"[^>]*style="grid-row:(\d+) \/ span (\d+);grid-column:(\d+) \/ span (\d+)"[^>]*>([^<]*<[^>]*>)?([^<]*)/g))
		out[m[1]] = { row: +m[2] - 1, h: +m[3], col: +m[4] - 1, w: +m[5] };
	return out;
}

test('gridHTML draws turned and clips overflow', () => {
	const c = ctx();
	const html = c.gridHTML('pants', 5, 4, [
		{ key: 'up', type: 'ImprovisedSuppressor', label: 'Plastic Bottle Suppressor', row: 0, col: 0, flip: false },
		{ key: 'turned', type: 'ImprovisedSuppressor', label: 'Plastic Bottle Suppressor', row: 0, col: 3, flip: true },
		{ key: 'over', type: 'ImprovisedSuppressor', label: 'Plastic Bottle Suppressor', row: 3, col: 4, flip: false },
	]);
	const s = spans(html);
	assert.deepStrictEqual(s.up, { row: 0, h: 1, col: 0, w: 3 });
	assert.deepStrictEqual(s.turned, { row: 0, h: 3, col: 3, w: 1 });
	assert.deepStrictEqual(s.over, { row: 3, h: 1, col: 4, w: 1 });
	assert.ok(html.includes('data-grid="pants"'));
	assert.ok(html.includes('Plastic Bottle Suppressor 3×1'));
	assert.ok(html.includes('Plastic Bottle Suppressor 1×3'));
	assert.ok(html.includes('repeat(5,') && html.includes('repeat(4,'));
});

test('gridHTML escapes labels', () => {
	const c = ctx();
	const html = c.gridHTML('g', 2, 2, [{ key: 'x', type: 'Battery9V', label: '<b>9V</b>', row: 0, col: 0, flip: false }]);
	assert.ok(html.includes('&lt;b&gt;9V&lt;/b&gt; 1×1'));
});

test('dropAt says where a drag would land and whether it fits', () => {
	const c = ctx();
	const placed = [{ key: 'bat', row: 0, col: 4, w: 1, h: 1 }];
	assert.deepStrictEqual({ ...c.dropAt(5, 4, placed, 'sup', 'ImprovisedSuppressor', false, 0, 1) }, { row: 0, col: 1, flip: false, ok: true, w: 3, h: 1 });
	assert.strictEqual(c.dropAt(5, 4, placed, 'sup', 'ImprovisedSuppressor', false, 0, 2).ok, false); // would cover the battery
	assert.deepStrictEqual({ ...c.dropAt(5, 4, placed, 'sup', 'ImprovisedSuppressor', true, 1, 4) }, { row: 1, col: 4, flip: true, ok: true, w: 1, h: 3 });
});

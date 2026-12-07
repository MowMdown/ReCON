const test = require('node:test');
const assert = require('node:assert');
const load = require('./load');

// A few items with their fit rules, as /api/mod/items gives them.
const CAT = [
	{ type: 'M4A1', name: 'M4-A1', kind: 'weapon', slots: ['Shoulder', 'Melee'], att: ['weaponOptics', 'weaponFlashlight'], size: [8, 3], mags: ['Mag_STANAG_30Rnd'], chamber: ['Ammo_556x45'], cap: 1 },
	{ type: 'Mosin9130', name: 'Mosin 91/30', kind: 'weapon', slots: ['Shoulder'], size: [10, 3], chamber: ['Ammo_762x54', 'Ammo_762x54Tracer', 'Mag_CLIP762x54_5Rnd'], cap: 5 },
	{ type: 'Mag_STANAG_30Rnd', name: '30rd Standardized Mag', kind: 'magazine', size: [1, 2], cap: 30, ammo: ['Ammo_556x45', 'Ammo_556x45Tracer'] },
	{ type: 'Mag_CMAG_10Rnd', name: '10rd Mag-C Mag', kind: 'magazine', size: [1, 2], cap: 10, ammo: ['Ammo_556x45'] },
	{ type: 'Ammo_762x54', name: '7.62x54mmR Rounds', kind: 'ammo', size: [1, 1], cap: 20 },
	{ type: 'Ammo_762x54Tracer', name: '7.62x54mmR Tracer Rounds', kind: 'ammo', size: [1, 1], cap: 20 },
	{ type: 'Mag_CLIP762x54_5Rnd', name: 'Stripper Clip', kind: 'magazine', size: [1, 1], cap: 5, ammo: ['Ammo_762x54'] },
	{ type: 'ACOGOptic', name: 'ACOG 4x32', kind: 'item', slots: ['WeaponOptics'], size: [2, 1] },
	{ type: 'PlateCarrierPouches', name: 'Plate Carrier Pouches', kind: 'clothing', slots: ['VestPouch'], cargo: [5, 3], size: [5, 3] },
	{ type: 'AliceBag_Green', name: 'Field Backpack', kind: 'clothing', slots: ['Back'], cargo: [8, 8], size: [6, 7] },
	{ type: 'TShirt_Black', name: 'T-Shirt', kind: 'clothing', slots: ['Body'], cargo: [3, 3], size: [3, 2] },
	{ type: 'WeaponCleaningKit', name: 'Weapon Cleaning Kit', kind: 'item', size: [2, 3] },
	{ type: 'ImprovisedSuppressor', name: 'Plastic Bottle Suppressor', kind: 'item', slots: ['suppressorImpro'], size: [3, 1] },
	{ type: 'CargoPants_Black', name: 'Cargo Pants', kind: 'clothing', slots: ['Legs'], cargo: [5, 4], size: [4, 3] },
	{ type: 'Battery9V', name: '9V Battery', kind: 'item', slots: ['BatteryD'], size: [1, 1] },
	{ type: 'NVGoggles', name: 'NV Goggles', kind: 'clothing', slots: ['Eyewear'], att: ['BatteryD'], size: [2, 2] },
	{ type: 'OffroadHatchback', name: 'Ada 4x4', kind: 'vehicle' },
];

function ctx() {
	const c = load(['players/fit.js'], { catalog: CAT, catalogBy: Object.fromEntries(CAT.map(i => [i.type, i])) });
	c.slotNames = { vestholster: 'Holster' };
	return c;
}

test('fitsSlot is case-insensitive', () => {
	const c = ctx();
	assert.strictEqual(c.fitsSlot('ACOGOptic', 'weaponOptics'), true);
	assert.strictEqual(c.fitsSlot('ACOGOptic', 'Back'), false);
});

test('slotItems magazine slot', () => {
	const c = ctx();
	assert.deepStrictEqual(c.slotItems('M4A1', 'magazine').map(t => t.type), ['Mag_STANAG_30Rnd']);
	assert.deepStrictEqual(c.slotItems('M4A1', 'weaponOptics').map(t => t.type), ['ACOGOptic']);
	assert.deepStrictEqual(c.bodyItems('Legs').map(t => t.type), ['CargoPants_Black']);
});

test('bodyItems Hands is anything carryable', () => {
	const cat = CAT.concat([{ type: 'Animal_CanisLupus_Grey', kind: 'animal' }, { type: 'ZmbM_Soldier', kind: 'infected' }]);
	const c = load(['players/fit.js'], { catalog: cat, catalogBy: Object.fromEntries(cat.map(i => [i.type, i])) });
	const carry = CAT.filter(t => t.kind !== 'vehicle').map(t => t.type);
	assert.ok(carry.length < CAT.length); // CAT has a vehicle, left out
	assert.deepStrictEqual(c.bodyItems('Hands').map(t => t.type), carry);
	assert.strictEqual(c.bodyItems('hands').length, carry.length);
});

test('firstFit turns when needed', () => {
	const c = ctx();
	const placed = [
		{ key: 'a', row: 0, col: 0, w: 3, h: 1 }, { key: 'b', row: 1, col: 0, w: 3, h: 1 },
		{ key: 'c', row: 0, col: 4, w: 1, h: 1 }, { key: 'd', row: 1, col: 4, w: 1, h: 1 },
	];
	assert.deepStrictEqual({ ...c.firstFit(5, 4, placed, 'ImprovisedSuppressor') }, { row: 2, col: 0, flip: false });
	assert.deepStrictEqual({ ...c.firstFit(1, 3, [], 'ImprovisedSuppressor') }, { row: 0, col: 0, flip: true });
	assert.strictEqual(c.firstFit(2, 2, [], 'ImprovisedSuppressor'), null);
});

test('canPlace ignores the item being moved', () => {
	const c = ctx();
	const placed = [{ key: 'kit', row: 0, col: 0, w: 2, h: 3 }];
	assert.strictEqual(c.canPlace(5, 4, placed, 2, 3, 0, 1, 'kit'), true);
	assert.strictEqual(c.canPlace(5, 4, placed, 2, 3, 0, 1, null), false);
	assert.strictEqual(c.canPlace(5, 4, placed, 2, 3, 2, 0, 'kit'), false); // past the bottom
});

test('insideItems leaves out what cannot fit either way', () => {
	const c = ctx();
	const types = c.insideItems('TShirt_Black').map(t => t.type);
	assert.ok(types.includes('WeaponCleaningKit'));
	assert.ok(types.includes('ImprovisedSuppressor'));
	assert.ok(!types.includes('AliceBag_Green'));
	assert.ok(!types.includes('OffroadHatchback'));
});

test('roundsFor magazines and internal magazines', () => {
	const c = ctx();
	assert.deepStrictEqual([...c.roundsFor('Mag_STANAG_30Rnd')], ['Ammo_556x45', 'Ammo_556x45Tracer']);
	assert.deepStrictEqual([...c.roundsFor('Mosin9130')], ['Ammo_762x54', 'Ammo_762x54Tracer']);
	assert.deepStrictEqual([...c.roundsFor('M4A1')], []);
});

test('sizes, cargo and slot names', () => {
	const c = ctx();
	assert.deepStrictEqual([...c.sizeOf('ImprovisedSuppressor', true)], [1, 3]);
	assert.deepStrictEqual([...c.sizeOf('OffroadHatchback', false)], [1, 1]);
	assert.deepStrictEqual([...c.cargoOf('CargoPants_Black')], [5, 4]);
	assert.strictEqual(c.cargoOf('ACOGOptic'), null);
	assert.strictEqual(c.slotName('VestHolster'), 'Holster');
	assert.strictEqual(c.slotName('BatteryD'), 'BatteryD'); // the stubbed slotLabel
});

test('fitReady needs a catalog with rules', () => {
	const c = ctx();
	assert.strictEqual(c.fitReady(), true);
	const old = load(['players/fit.js'], { catalog: [{ type: 'AKM', name: 'KA-M', kind: 'weapon' }], catalogBy: {} });
	assert.strictEqual(old.fitReady(), false);
	const none = load(['players/fit.js'], { catalog: null, catalogBy: {} });
	assert.strictEqual(none.fitReady(), false);
});

test('newItem defaults rounds to the first kind', () => {
	const c = ctx();
	const m = c.newItem('Mag_STANAG_30Rnd', 'magazine', '');
	assert.strictEqual(m.ammo, 'Ammo_556x45');
	assert.strictEqual(m.row, -1);
	assert.strictEqual(m.slot, 'magazine');
	assert.strictEqual(c.newItem('Mag_STANAG_30Rnd', 'magazine', 'Ammo_556x45Tracer').ammo, 'Ammo_556x45Tracer');
	assert.strictEqual(c.newItem('ACOGOptic', 'weaponOptics', '').ammo, undefined);
});

test('addInside places each copy where the game would, leftovers unplaced', () => {
	const c = ctx();
	const box = c.newItem('PlateCarrierPouches', 'VestPouch', '');
	assert.strictEqual(c.addInside(box, 'WeaponCleaningKit', '', 3), 1); // 5x3: two 2x3 kits fit, the third doesn't
	assert.deepStrictEqual(JSON.parse(JSON.stringify(box.cargo.map(x => [x.row, x.col, x.flip]))), [[0, 0, false], [0, 2, false], [-1, -1, false]]);
	assert.strictEqual(c.addInside(box, 'ImprovisedSuppressor', '', 1), 0); // turned into the last column
	assert.deepStrictEqual([box.cargo[3].row, box.cargo[3].col, box.cargo[3].flip], [0, 4, true]);
	assert.strictEqual(box.cargo[3].slot, '');
});

test('newItem equips the only battery a slot takes, when asked', () => {
	const c = ctx();
	const on = c.newItem('NVGoggles', 'Eyewear', '', true);
	assert.strictEqual(on.attachments.map(a => a.type + '/' + a.slot).join(), 'Battery9V/BatteryD');
	assert.strictEqual(c.newItem('NVGoggles', 'Eyewear', '', false).attachments.length, 0);
	assert.strictEqual(c.newItem('M4A1', 'Shoulder', '', true).attachments.length, 0); // no battery slot
	assert.strictEqual(c.batteryFor('TShirt_Black'), null);
});

// mobile.js testlari: node --test (scripts/ide-test.sh — konteynerda).
'use strict';
const test = require('node:test');
const assert = require('node:assert');
const pkg = require('../package.json');
const { MOBILE_MAX_WIDTH, DESKTOP, MOBILE, withModeDefaults } = require('../mobile');

test('rejim kenglikdan: tor — telefon, keng — kompyuter; code-server konfiguratsiyasi saqlanadi', () => {
  const settings = JSON.stringify({ folderUri: { path: '/workspace' }, configurationDefaults: { 'files.autoSave': 'off' } });
  const phone = JSON.parse(withModeDefaults(settings, 390));
  assert.strictEqual(phone.configurationDefaults['lens.mobile'], true);
  assert.strictEqual(phone.configurationDefaults['editor.wordWrap'], 'on');
  assert.strictEqual(phone.configurationDefaults['files.autoSave'], 'off');
  assert.deepStrictEqual(phone.folderUri, { path: '/workspace' });
  const desktop = JSON.parse(withModeDefaults(settings, MOBILE_MAX_WIDTH));
  assert.strictEqual(desktop.configurationDefaults['lens.mobile'], false);
  assert.strictEqual(desktop.configurationDefaults['editor.wordWrap'], undefined);
});

test('rejim sozlamalari kengaytma standartlari bilan kesişmaydi', () => {
  // Kengaytma standarti keyin yoziladi: kesişadigan kalit bölsa, mobile.js dagisi yutqazardi.
  const own = pkg.contributes.configurationDefaults;
  for (const key of [...Object.keys(DESKTOP), ...Object.keys(MOBILE)]) {
    assert.ok(!(key in own), `${key} package.json configurationDefaults da`);
  }
  assert.ok('lens.mobile' in pkg.contributes.configuration.properties);
});

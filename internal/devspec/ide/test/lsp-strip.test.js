// lsp-strip.js testlari: node --test (scripts/ide-test.sh — konteynerda).
'use strict';
const test = require('node:test');
const assert = require('node:assert');
const { strip } = require('../lsp-strip');

test('til serveri kengaytmasi ranglarga tegmaydi: grammatika, semantik turlar va begona tillar olib tashlanadi', () => {
  const pkg = {
    contributes: {
      languages: [
        { id: 'java', extensions: ['.java'] },
        { id: 'java-properties', extensions: ['.properties'] },
        { id: 'gradle-kotlin-dsl', extensions: ['.gradle.kts'] },
      ],
      grammars: [{ language: 'java', scopeName: 'source.java', path: './java.tmLanguage.json' }],
      semanticTokenTypes: [{ id: 'annotation' }],
      semanticTokenModifiers: [{ id: 'generic' }],
      semanticTokenScopes: [{ language: 'java', scopes: {} }],
      commands: [{ command: 'java.x' }],
    },
  };
  const removed = strip(pkg);
  assert.deepStrictEqual(pkg.contributes.languages.map((l) => l.id), ['java']);
  for (const key of ['grammars', 'semanticTokenTypes', 'semanticTokenModifiers', 'semanticTokenScopes']) {
    assert.ok(!(key in pkg.contributes), key);
  }
  assert.deepStrictEqual(pkg.contributes.commands, [{ command: 'java.x' }]);
  assert.ok(removed.includes('languages:java-properties,gradle-kotlin-dsl'));
});

test("rangsiz kengaytma o'zgarmaydi", () => {
  const pkg = { contributes: { languages: [{ id: 'python' }], commands: [] } };
  assert.deepStrictEqual(strip(pkg), []);
  assert.deepStrictEqual(pkg.contributes.languages, [{ id: 'python' }]);
});

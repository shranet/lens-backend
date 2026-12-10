// test-paths.js testlari: node --test (scripts/ide-test.sh — konteynerda).
'use strict';
const test = require('node:test');
const assert = require('node:assert');
const { isTestPath } = require('../test-paths');

test('test fayllar tillar bo\'yicha aniqlanadi', () => {
  for (const p of [
    'internal/board/service_test.go',
    'internal/proto/testdata/model.json',
    'src/features/board/BoardPage.test.tsx',
    'src/api/client.spec.ts',
    'src/__tests__/app.js',
    'src/__snapshots__/x.snap',
    'e2e/login.ts',
    'app/src/test/java/uz/ruvex/MainTest.java',
    'app/src/androidTest/java/uz/ruvex/Ui.kt',
    'core/src/main/java/uz/ruvex/RepoTest.kt',
    'tests/Feature/OrderTest.php',
    'app/tests/test_orders.py',
    'pkg/orders_test.py',
    'conftest.py',
    'test/widget_test.dart',
    'integration_test/app.dart',
    'test/lsp-strip.test.js',
  ]) {
    assert.ok(isTestPath(p), p);
  }
});

test('oddiy kod test emas', () => {
  for (const p of [
    'internal/board/service.go',
    'internal/platform/devspec/ide/test-paths.js',
    'src/features/testing/Page.tsx',
    'src/latest.ts',
    'app/src/main/java/uz/ruvex/Contest.kt',
    'app/src/main/java/uz/ruvex/Test.kt',
    'scripts/test.sh',
    'attestation.py',
    'README.md',
  ]) {
    assert.ok(!isTestPath(p), p);
  }
});

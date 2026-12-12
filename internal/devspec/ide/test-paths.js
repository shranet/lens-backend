// Commit oynasidagi "Testlarni yaşiriş" uçun: fayl test fayli ekanini yölidan aniqlaydi (dasturlaş tili böyiça).
// Yöl repo ildiziga nisbatan, "/" bilan (Windows emas — konteyner Linux).
'use strict';

// TEST_DIRS — içidagi hamma fayl test hisoblanadi (Go testdata, JS snapshot, Android src/test va src/androidTest,
// Flutter integration_test).
const TEST_DIRS = new Set(['test', 'tests', '__tests__', '__snapshots__', '__mocks__', 'testdata', 'e2e', 'integration_test',
  'androidTest', 'testFixtures', 'spec']);

// TEST_NAMES — fayl nomi böyiça: Go va Dart (_test), JS/TS (.test., .spec.), Python (test_*.py, *_test.py,
// conftest.py), Kotlin/Java/PHP/Swift/C# (FooTest, FooTests, FooSpec).
const TEST_NAMES = [
  /_test\.(go|dart|py)$/,
  /\.(test|spec)\.[cm]?[jt]sx?$/,
  /^test_.+\.py$/,
  /^conftest\.py$/,
  /[a-z0-9](Test|Tests|Spec|IT)\.(kt|kts|java|php|swift|cs|scala)$/,
];

function isTestPath(rel) {
  const parts = rel.split('/');
  const name = parts.pop();
  return parts.some((dir) => TEST_DIRS.has(dir)) || TEST_NAMES.some((re) => re.test(name));
}

module.exports = { isTestPath };

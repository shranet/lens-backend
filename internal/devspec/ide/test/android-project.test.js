// android-project.js testlari: node --test (scripts/ide-test.sh — konteynerda).
'use strict';
const test = require('node:test');
const assert = require('node:assert');
const ap = require('../android-project');

const KTS = `
plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.android)
}
android {
    namespace = "com.example.demo" // izoh { qavs
    flavorDimensions += "env"
    productFlavors {
        create("dev") { dimension = "env"; applicationIdSuffix = ".dev" }
        register("prod") {
            dimension = "env"
        }
    }
    buildTypes {
        release { isMinifyEnabled = true }
        create("staging") { initWith(getByName("debug")) }
    }
    sourceSets {
        getByName("main") {
            java.srcDirs("src/main/extra", "src/shared/java")
            res.srcDirs("src/main/res2")
        }
    }
}
`;

const GROOVY = `
apply plugin: 'com.android.library'
/* buildTypes { fake { } } */
android {
    productFlavors {
        free { dimension 'tier' }
        paid {
            dimension 'tier'
        }
    }
    buildTypes {
        debug { }
        beta { }
    }
    sourceSets {
        main {
            assets.srcDirs = ['src/main/assets', 'shared-assets']
            manifest.srcFile 'src/main/AndroidManifest.xml'
        }
        test.java.srcDirs += 'src/sharedTest/java'
    }
}
`;

test('parseGradle: KTS — plagin, flavor, build type, sourceSets', () => {
  const g = ap.parseGradle(KTS);
  assert.strictEqual(g.android, true);
  assert.deepStrictEqual(g.flavors, ['dev', 'prod']);
  assert.deepStrictEqual(g.buildTypes, ['debug', 'release', 'staging']);
  assert.deepStrictEqual(g.sourceSets.main.java, ['src/main/extra', 'src/shared/java']);
  assert.deepStrictEqual(g.sourceSets.main.res, ['src/main/res2']);
});

test('parseGradle: Groovy — izohdagi blok hisobga olinmaydi, flat sourceSets', () => {
  const g = ap.parseGradle(GROOVY);
  assert.strictEqual(g.android, true);
  assert.deepStrictEqual(g.flavors, ['free', 'paid']);
  assert.deepStrictEqual(g.buildTypes, ['debug', 'release', 'beta']);
  assert.deepStrictEqual(g.sourceSets.main.assets, ['src/main/assets', 'shared-assets']);
  assert.deepStrictEqual(g.sourceSets.test.java, ['src/sharedTest/java']);
});

test('parseGradle: Android emas (oddiy JVM modul)', () => {
  assert.strictEqual(ap.parseGradle("plugins { id 'java-library' }\n").android, false);
  assert.strictEqual(ap.parseGradle('plugins { `kotlin-dsl` }').android, false);
  assert.strictEqual(ap.parseGradle("plugins { id(\"com.android.library\") }").android, true);
});

test('splitSourceSet: flavor + build type kombinatsiyalari', () => {
  const known = ['dev', 'prod', 'free', 'debug', 'release'];
  assert.deepStrictEqual(ap.splitSourceSet('devDebug', known), { prefix: '', parts: ['dev', 'debug'] });
  assert.deepStrictEqual(ap.splitSourceSet('androidTestDev', known), { prefix: 'androidTest', parts: ['dev'] });
  assert.deepStrictEqual(ap.splitSourceSet('test', known), { prefix: 'test', parts: [] });
  assert.deepStrictEqual(ap.splitSourceSet('devFreeRelease', known), { prefix: '', parts: ['dev', 'free', 'release'] });
  assert.strictEqual(ap.splitSourceSet('generated', known), null);
});

const FILES = [
  'settings.gradle.kts', 'build.gradle.kts', 'gradle.properties', 'local.properties', 'gradle/libs.versions.toml',
  'gradle/wrapper/gradle-wrapper.properties',
  'app/build.gradle.kts', 'app/proguard-rules.pro',
  'app/src/main/AndroidManifest.xml', 'app/src/debug/AndroidManifest.xml',
  'app/src/main/java/com/example/demo/MainActivity.kt', 'app/src/main/java/com/example/demo/ui/Home.kt',
  'app/src/main/java/com/example/demo/Util.java',
  'app/src/debug/java/com/example/demo/DebugTools.kt', 'app/src/dev/java/com/example/demo/Env.kt',
  'app/src/test/java/com/example/demo/UtilTest.kt', 'app/src/androidTest/java/com/example/demo/MainTest.kt',
  'app/src/main/res/layout/activity_main.xml', 'app/src/main/res/values/strings.xml', 'app/src/main/res/values-uz/strings.xml',
  'app/src/main/res/values-ru/strings.xml', 'app/src/main/res/values/colors.xml', 'app/src/debug/res/values/strings.xml',
  'app/src/main/res/mipmap-hdpi/ic_launcher.webp', 'app/src/main/res/mipmap-xhdpi/ic_launcher.webp',
  'app/src/main/res/mipmap-anydpi-v26/ic_launcher.xml', 'app/src/main/res/drawable/bg.xml',
  'app/src/main/assets/fonts/a.ttf', 'app/src/main/assets/data.json',
  'app/src/generated/java/Gen.kt', // set emas — ko'rinmaydi
  'app/build/generated/R.java', // build — tashlanadi
  'core/build.gradle', 'core/src/main/java/com/example/core/Repo.java', 'core/consumer-rules.pro',
  'lib-jvm/build.gradle.kts', 'lib-jvm/src/main/kotlin/Jvm.kt',
];
const TEXTS = {
  'app/build.gradle.kts': KTS,
  'core/build.gradle': "plugins { id 'com.android.library' }\nandroid { namespace 'com.example.core' }\n",
  'lib-jvm/build.gradle.kts': 'plugins { kotlin("jvm") }\n',
  'build.gradle.kts': 'plugins { alias(libs.plugins.android.application) apply false }\n',
};

const find = (nodes, label) => nodes.find((n) => n.label === label);
const labels = (nodes) => nodes.map((n) => n.label + (n.description ? ' ' + n.description : ''));

test('buildTree: modullar va Gradle Scripts', () => {
  const tree = ap.buildTree(FILES, TEXTS, 'Demo');
  // ildizdagi build.gradle.kts — "apply false" (Android plagin nomi bor, lekin src/main/AndroidManifest yo'q) — modul emas
  assert.deepStrictEqual(tree.map((n) => n.label), ['app', 'core', 'Gradle Scripts']);
  const scripts = find(tree, 'Gradle Scripts').children;
  assert.deepStrictEqual(labels(scripts), [
    'build.gradle.kts (Project: Demo)',
    'build.gradle.kts (Module :app)',
    'build.gradle (Module :core)',
    'build.gradle.kts (Module :lib-jvm)',
    'proguard-rules.pro (ProGuard Rules for ":app")',
    'consumer-rules.pro (Consumer ProGuard Rules for ":core")',
    'gradle.properties (Project Properties)',
    'gradle-wrapper.properties (Gradle Version)',
    'libs.versions.toml (Version Catalog)',
    'local.properties (SDK Location)',
    'settings.gradle.kts (Project Settings)',
  ]);
});

test('buildTree: manifests, kotlin+java paketlari, testlar alohida', () => {
  const app = ap.buildTree(FILES, TEXTS)[0];
  assert.deepStrictEqual(app.children.map((n) => n.label), ['manifests', 'kotlin+java', 'res', 'assets']);
  assert.deepStrictEqual(labels(find(app.children, 'manifests').children), ['AndroidManifest.xml', 'AndroidManifest.xml (debug)']);
  const code = find(app.children, 'kotlin+java').children;
  assert.deepStrictEqual(labels(code), ['com.example.demo', 'com.example.demo (androidTest)', 'com.example.demo (test)']);
  assert.deepStrictEqual(labels(code[0].children), ['ui', 'DebugTools.kt (debug)', 'Env.kt (dev)', 'MainActivity.kt', 'Util.java']);
  assert.deepStrictEqual(labels(code[0].children[0].children), ['Home.kt']);
  assert.strictEqual(code[0].children[0].kind, 'package');
  assert.strictEqual(code[2].children[0].path, 'app/src/test/java/com/example/demo/UtilTest.kt');
});

test('buildTree: res tur bo\'yicha, kvalifikatorlar bitta guruhda', () => {
  const res = find(ap.buildTree(FILES, TEXTS)[0].children, 'res').children;
  assert.deepStrictEqual(res.map((n) => n.label), ['drawable', 'layout', 'mipmap', 'values']);
  const values = find(res, 'values').children;
  assert.deepStrictEqual(labels(values), ['colors.xml', 'strings.xml (4)']);
  assert.deepStrictEqual(labels(find(values, 'strings.xml').children),
    ['strings.xml', 'strings.xml (ru)', 'strings.xml (uz)', 'strings.xml (debug)']);
  const mipmap = find(res, 'mipmap').children;
  assert.deepStrictEqual(labels(mipmap), ['ic_launcher (3)']);
  assert.deepStrictEqual(labels(mipmap[0].children), ['ic_launcher.xml (anydpi-v26)', 'ic_launcher.webp (hdpi)', 'ic_launcher.webp (xhdpi)']);
});

test('buildTree: assets papkalari saqlanadi', () => {
  const assets = find(ap.buildTree(FILES, TEXTS)[0].children, 'assets').children;
  assert.deepStrictEqual(labels(assets), ['fonts', 'data.json']);
  assert.strictEqual(assets[0].children[0].path, 'app/src/main/assets/fonts/a.ttf');
});

test('buildTree: Gradle skriptini o\'qib bo\'lmasa — src/ dagi hamma papkalar', () => {
  const files = ['m/src/main/AndroidManifest.xml', 'm/src/main/java/a/B.java', 'm/src/qa/java/a/C.java'];
  const m = ap.buildTree(files, {})[0];
  assert.strictEqual(m.label, 'm');
  assert.deepStrictEqual(labels(find(m.children, 'java').children[0].children), ['B.java', 'C.java (qa)']);
});

test('buildTree: Android moduli yo\'q — bo\'sh', () => {
  assert.deepStrictEqual(ap.buildTree(['build.gradle.kts', 'src/main/kotlin/A.kt'], { 'build.gradle.kts': 'plugins { kotlin("jvm") }' }), []);
});

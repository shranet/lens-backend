// android-semantic.js testlari: Android Studio skrinshotlari bilan solishtirilgan holatlar (lens-docs/38 23-qaror).
'use strict';
const test = require('node:test');
const assert = require('node:assert');
const sem = require('../android-semantic');

// tokens — "matn:tur[.modifikator...]" ro'yxati (tartib bo'yicha).
function tokens(text, lang, file) {
  const lines = text.split('\n');
  return sem.semanticTokens(text, lang, file).map((t) => {
    const mods = sem.legend.modifiers.filter((m, i) => t.modifiers & (1 << i));
    return lines[t.line].substr(t.col, t.length) + ':' + [sem.legend.types[t.type], ...mods].join('.');
  });
}

const JAVA = `package com.example.demo;

import android.util.Log;

/**
 * Ro'yxat.
 * @param <T> element turi
 * @see Activity
 */
public class Repo<T extends CharSequence> extends Activity {
    private static final String TAG = "Repo";
    private final List<T> items = new ArrayList<>();
    private String name;

    public int add(T item, int limit) {
        if (items.size() >= limit) return -1;
        this.name = item.toString();
        setContentView(R.layout.activity_main);
        Log.d(TAG, String.format("%s", Kind.ADMIN));
        String name = "local";
        return name.length();
    }

    static String describe(Kind kind) {
        return describe(kind) + System.out;
    }
}
`;

test('Java: maydonlar, statik, R.layout, tip parametri, javadoc', () => {
  const t = tokens(JAVA, 'java');
  for (const want of ['T:typeParameter', 'TAG:property.static.readonly', 'items:property.readonly', 'name:property',
    'activity_main:property.static.readonly', 'd:method.static', 'format:method.static', 'ADMIN:property.static.readonly',
    'describe:method.static.declaration', 'describe:method.static', 'out:property.static.readonly',
    'T:commentReference', 'Activity:commentReference']) {
    assert.ok(t.includes(want), `${want} yo'q: ${t.join(' ')}`);
  }
  // package/import qatorlari, chaqiruvlar, parametrlar — semantik token yo'q
  assert.ok(!t.some((x) => /^(com|example|util|Log|size|toString|item|limit|setContentView|layout):/.test(x)), t.join(' '));
  // mahalliy `name` maydon rangida chiqmaydi (e'lon qilingandan keyin ham, metodda yopilgan)
  assert.strictEqual(t.filter((x) => x === 'name:property').length, 2, t.join(' '));
});

const KOTLIN = `package com.example.demo

const val MAX_ITEMS = 10
private val TAG = "Main"

/** @property title sarlavha */
data class Item(val id: Int, var title: String)

interface Loader<T> {
    fun load(id: Int): T?
}

class Main : Activity(), Loader<Item> {
    private val items = mutableListOf<Item>()
    var count: Int = 0

    override fun onCreate(state: Bundle?) {
        val name = state?.getString("name") ?: "none"
        Log.d(TAG, "created $name, \${items.size} items")
        items.add(Item(id = 1, title = name))
        count++
        loop@ for (i in 0 until MAX_ITEMS) {
            if (i > 3) break@loop
        }
    }

    override fun load(id: Int): Item? = items.firstOrNull { it.id == id }
}

fun String.shout(): String = uppercase() + "!"
`;

test('Kotlin: xossalar, nomli argument, label, kengaytma, shablon', () => {
  const t = tokens(KOTLIN, 'kotlin', '/w/Main.kt');
  for (const want of ['MAX_ITEMS:property.static', 'TAG:property.static', 'id:property', 'title:property.mutable', 'T:typeParameter',
    'items:property', 'mutableListOf:function.static', 'count:property.mutable', 'name:variable', 'size:property',
    'id:namedArgument', 'title:namedArgument', 'loop@:label', '@loop:label', 'until:function.extension',
    'firstOrNull:function.extension', 'title:commentReference']) {
    assert.ok(t.includes(want), `${want} yo'q: ${t.join(' ')}`);
  }
  // Log.d — Kotlin da oddiy chaqiruv; `fun load(id: Int)` dagi parametr — xossa emas; e'lon `shout` — kengaytma chaqiruvi emas
  assert.ok(!t.some((x) => /^(d|Log|getString|shout|state):/.test(x)), t.join(' '));
  assert.strictEqual(t.filter((x) => x === 'id:property').length, 2, t.join(' ')); // e'lon va it.id
});

test('Gradle .kts — semantik token yo\'q (Android Studio sync siz ham leksik)', () => {
  assert.deepStrictEqual(tokens('android {\n    namespace = "x"\n}\n', 'kotlin', '/w/app/build.gradle.kts'), []);
});

test('XML: xmlns prefiksi', () => {
  const t = tokens('<manifest xmlns:android="http://schemas.android.com/apk/res/android"\n    xmlns:tools="x">', 'xml');
  assert.deepStrictEqual(t, ['xmlns:variable', 'android:namespace', 'xmlns:variable', 'tools:namespace']);
});

test('.properties: qiymat satr rangida, izoh va boshqa fayllar — yo\'q', () => {
  const text = '# izoh\norg.gradle.jvmargs=-Xmx2048m -Dfile.encoding=UTF-8\nandroid.useAndroidX = true\n';
  assert.deepStrictEqual(tokens(text, 'properties', '/w/gradle.properties'), ['-Xmx2048m -Dfile.encoding=UTF-8:string', 'true:string']);
  assert.deepStrictEqual(tokens(text, 'properties', '/w/.editorconfig'), []);
});

const py = require('../python-semantic');
const pyTokens = (text) => {
  const lines = text.split('\n');
  return py.semanticTokens(text).map((t) => lines[t.line].substr(t.col, t.length) + ':' +
    [py.legend.types[t.type], ...py.legend.modifiers.filter((m, i) => t.modifiers & (1 << i))].join('.'));
};

test('Python: ichki nom tip sifatida, e\'lon qilingan nom — matn, dekorator va nomli argument — TextMate', () => {
  const t = pyTokens(`@dataclass\nclass Order:\n    id: int\n    tags: list[str] = field(default_factory=list)\n\n    @property\n    def size(self) -> int:\n        return len(self.tags)  # list emas\n\nprint(Order(id=1), "len")\n`);
  assert.deepStrictEqual(t, ['id:variable', 'int:function.defaultLibrary', 'list:function.defaultLibrary', 'str:function.defaultLibrary', 'list:function.defaultLibrary',
    'int:function.defaultLibrary', 'len:function.defaultLibrary', 'print:function.defaultLibrary']);
});

// Android loyihasi tuzilmasi — Android Studio dagi "Android" ko'rinishi uchun (android-view.js). vscode siz: faqat fayl
// yo'llari ro'yxati va Gradle skriptlari matni bilan ishlaydi (node --test bilan sinaladi).
//
// Gradle skriptlari matn bo'yicha o'qiladi (Groovy va Kotlin DSL — ikkalasi ham): android plagini, productFlavors,
// buildTypes, sourceSets. Gradle ishga tushirilmaydi (konteynerda JDK/SDK shart emas); o'qib bo'lmasa — src/ dagi
// hamma papkalar source set deb olinadi.
'use strict';

const ANDROID_PLUGIN = /com\.android\.(?:application|library|test|dynamic-feature|kotlin\.multiplatform\.library)|plugins\.android\.(?:application|library|test|dynamic\.feature)|\bandroid\s*\{/;
const BUILD_SCRIPT = /^build\.gradle(?:\.kts)?$/;
const TEST_PREFIXES = ['androidTest', 'testFixtures', 'test'];
const DEFAULT_BUILD_TYPES = ['debug', 'release'];
// Source set ichidagi papkalar (AGP standarti).
const CODE_DIRS = ['java', 'kotlin'];
const RES_DIR = 'res';
const ASSETS_DIR = 'assets';
const MANIFEST = 'AndroidManifest.xml';

// stripComments — // va /* */ izohlarini bo'sh joy bilan almashtiradi (satrlar ichidagilar qoladi), uzunlik o'zgarmaydi.
function stripComments(text) {
  let out = '';
  let i = 0;
  while (i < text.length) {
    const c = text[i];
    if (c === '/' && text[i + 1] === '/') {
      while (i < text.length && text[i] !== '\n') { out += ' '; i++; }
    } else if (c === '/' && text[i + 1] === '*') {
      const end = text.indexOf('*/', i + 2);
      const stop = end < 0 ? text.length : end + 2;
      for (; i < stop; i++) out += text[i] === '\n' ? '\n' : ' ';
    } else if (c === '"' || c === "'") {
      const triple = text.startsWith(c.repeat(3), i);
      const q = triple ? c.repeat(3) : c;
      let j = i + q.length;
      while (j < text.length && !text.startsWith(q, j) && (triple || text[j] !== '\n')) j += text[j] === '\\' ? 2 : 1;
      j = Math.min(text.length, j + q.length);
      out += text.slice(i, j);
      i = j;
    } else { out += c; i++; }
  }
  return out;
}

// blockEnd — `{` (open indeksi) ga juft `}` indeksi; satrlar ichidagi qavslar hisobga olinmaydi.
function blockEnd(text, open) {
  let depth = 0;
  for (let i = open; i < text.length; i++) {
    const c = text[i];
    if (c === '"' || c === "'") {
      let j = i + 1;
      while (j < text.length && text[j] !== c && text[j] !== '\n') j += text[j] === '\\' ? 2 : 1;
      i = j;
    } else if (c === '{') depth++;
    else if (c === '}') {
      depth--;
      if (depth === 0) return i;
    }
  }
  return -1;
}

// blocks — `name {` yoki `name(...) {` ko'rinishidagi bloklar mazmuni (birinchi daraja: ichma-ich nomlar ham topiladi).
function blocks(text, name) {
  const out = [];
  const re = new RegExp('(?:^|[^\\w.])' + name + '\\s*(?:\\([^)]*\\)\\s*)?\\{', 'g');
  for (const m of text.matchAll(re)) {
    const open = m.index + m[0].length - 1;
    const end = blockEnd(text, open);
    if (end > open) out.push(text.slice(open + 1, end));
  }
  return out;
}

// topLevelEntries — blok ichidagi birinchi darajali elementlar: Groovy `dev { ... }`, KTS `create("dev") { ... }`,
// `register("dev")`, `getByName("release")`, `maybeCreate("x")`, `named("x")`, Groovy `dev` (qavssiz bitta so'z) emas.
function topLevelEntries(body) {
  const names = [];
  let depth = 0;
  let i = 0;
  const top = [];
  // Faqat 0-darajadagi matnni yig'amiz (ichki bloklar o'rniga bo'sh joy).
  while (i < body.length) {
    const c = body[i];
    if (c === '"' || c === "'") {
      let j = i + 1;
      while (j < body.length && body[j] !== c && body[j] !== '\n') j += body[j] === '\\' ? 2 : 1;
      if (depth === 0) top.push(body.slice(i, j + 1));
      i = j + 1;
      continue;
    }
    if (c === '{') { if (depth === 0) top.push('{'); depth++; } else if (c === '}') depth--;
    else if (depth === 0) top.push(c);
    i++;
  }
  const flat = top.join('');
  for (const m of flat.matchAll(/(?:create|register|getByName|maybeCreate|named)\s*\(\s*["']([\w-]+)["']/g)) names.push(m[1]);
  for (const m of flat.matchAll(/(?:^|[\s;])([A-Za-z_]\w*)\s*(?:\([^)]*\)\s*)?\{/g)) {
    if (!['create', 'register', 'getByName', 'maybeCreate', 'named', 'all', 'configureEach', 'each', 'forEach', 'if', 'else', 'when', 'apply', 'with', 'also', 'run', 'let'].includes(m[1])) names.push(m[1]);
  }
  for (const m of flat.matchAll(/\[\s*["']([\w-]+)["']\s*\]/g)) names.push(m[1]);
  return [...new Set(names)];
}

// quoted — matndagi satr literallari ('x', "x").
function quoted(text) {
  return [...text.matchAll(/(["'])((?:(?!\1)[^\\\n]|\\.)*)\1/g)].map((m) => m[2]);
}

// sourceSetDirs — sourceSets { main { java.srcDirs(...) } } va sourceSets["main"].java.srcDir(...) dagi qo'shimcha papkalar:
// { setName: { java: [...], res: [...], assets: [...], manifest: [...] } } (modul papkasiga nisbatan).
function sourceSetDirs(text) {
  const out = {};
  const add = (set, kind, dirs) => {
    if (kind === 'kotlin') kind = 'java';
    if (kind === 'resources') return;
    const k = out[set] || (out[set] = {});
    (k[kind] || (k[kind] = [])).push(...dirs.filter((d) => d && !d.includes('$')));
  };
  const KIND = /\b(java|kotlin|res|assets|manifest|resources)\s*\.\s*(?:srcDirs?|setSrcDirs|srcFile)\b\s*(?:\+?=\s*)?(?:\(|\[|files\s*\(|listOf\s*\(|)([^\n]*)/g;
  for (const body of blocks(text, 'sourceSets')) {
    // main { ... } / getByName("main") { ... } / named("main") { ... }
    const re = /(?:^|[\s;])(?:(?:getByName|named|maybeCreate|create|register)\s*\(\s*["']([\w-]+)["']\s*\)|([A-Za-z_]\w*))\s*\{/g;
    for (const m of body.matchAll(re)) {
      const set = m[1] || m[2];
      if (['java', 'kotlin', 'res', 'assets', 'manifest', 'resources', 'all', 'configureEach'].includes(set)) continue;
      const open = m.index + m[0].length - 1;
      const end = blockEnd(body, open);
      if (end < 0) continue;
      const inner = body.slice(open + 1, end);
      for (const k of inner.matchAll(KIND)) add(set, k[1], quoted(k[2]));
    }
    // test.java.srcDirs += '...' (blok ichida, nuqta bilan)
    const dotted = /(?:^|[\s;])([A-Za-z_]\w*)\s*\.\s*(java|kotlin|res|assets|manifest)\s*\.\s*(?:srcDirs?|setSrcDirs|srcFile)\b([^\n]*)/g;
    for (const m of body.matchAll(dotted)) add(m[1], m[2], quoted(m[3]));
  }
  // sourceSets["main"].java.srcDirs("x") / sourceSets.main.java.srcDirs += 'x' / sourceSets.getByName("main").res...
  const flat = /sourceSets\s*(?:\[\s*["']([\w-]+)["']\s*\]|\.\s*getByName\s*\(\s*["']([\w-]+)["']\s*\)|\.\s*(\w+))\s*\.\s*(java|kotlin|res|assets|manifest)\s*\.\s*(?:srcDirs?|setSrcDirs|srcFile)\b([^\n]*)/g;
  for (const m of text.matchAll(flat)) add(m[1] || m[2] || m[3], m[4], quoted(m[5]));
  return out;
}

// parseGradle — modul build skripti: android plagini, flavor lar, build type lar, qo'shimcha papkalar.
function parseGradle(text) {
  const src = stripComments(text || '');
  // `alias(libs.plugins.android.application) apply false` — ildiz skriptidagi e'lon, modul emas.
  const android = ANDROID_PLUGIN.test(src.replace(/[^\n]*\bapply\s*\(?\s*false[^\n]*/g, ''));
  const flavors = [];
  for (const body of blocks(src, 'productFlavors')) flavors.push(...topLevelEntries(body));
  const buildTypes = [...DEFAULT_BUILD_TYPES];
  for (const body of blocks(src, 'buildTypes')) {
    for (const n of topLevelEntries(body)) if (!buildTypes.includes(n)) buildTypes.push(n);
  }
  return { android, flavors: [...new Set(flavors)], buildTypes, sourceSets: sourceSetDirs(src) };
}

const cap = (s) => s.charAt(0).toUpperCase() + s.slice(1);

// splitSourceSet — source set nomini qismlarga ajratadi: "androidTestDevDebug" → { prefix: 'androidTest', parts: ['dev', 'debug'] }.
// Nom ma'lum qismlardan (flavor, build type) tuzilmagan bo'lsa — null.
function splitSourceSet(name, known) {
  let prefix = '';
  let rest = name;
  for (const p of TEST_PREFIXES) {
    if (name === p) return { prefix: p, parts: [] };
    if (name.startsWith(p) && /[A-Z]/.test(name[p.length] || '')) { prefix = p; rest = name.slice(p.length); break; }
  }
  if (name === 'main') return { prefix: '', parts: [] };
  const parts = [];
  let s = prefix ? rest.charAt(0).toLowerCase() + rest.slice(1) : rest;
  while (s) {
    const hit = known.filter((k) => s.startsWith(k) && (s.length === k.length || /[A-Z]/.test(s[k.length])))
      .sort((a, b) => b.length - a.length)[0];
    if (!hit) return null;
    parts.push(hit);
    s = s.slice(hit.length);
    s = s.charAt(0).toLowerCase() + s.slice(1);
  }
  return { prefix, parts };
}

// sourceSets — modul uchun source set lar: [{ name, label, test, dirs: { java: [..], res: [..], assets: [..], manifest: [..] } }].
// srcNames — modul src/ papkasidagi mavjud papkalar nomi. gradle — parseGradle natijasi (null — o'qib bo'lmadi).
function sourceSets(srcNames, gradle) {
  const known = gradle ? [...gradle.flavors, ...gradle.buildTypes] : [];
  const sets = new Map();
  const ensure = (name, test) => {
    if (!sets.has(name)) sets.set(name, { name, label: name === 'main' ? '' : name, test, dirs: { java: [], res: [], assets: [], manifest: [] } });
    return sets.get(name);
  };
  for (const n of srcNames) {
    if (!/^[A-Za-z_][\w-]*$/.test(n)) continue;
    const parts = gradle ? splitSourceSet(n, known) : { prefix: TEST_PREFIXES.find((p) => n === p || n.startsWith(p) && /[A-Z]/.test(n[p.length] || '')) || '', parts: [] };
    if (!parts) continue;
    const set = ensure(n, parts.prefix !== '');
    set.dirs.java.push(`src/${n}/java`, `src/${n}/kotlin`);
    set.dirs.res.push(`src/${n}/res`);
    set.dirs.assets.push(`src/${n}/assets`);
    set.dirs.manifest.push(`src/${n}/${MANIFEST}`);
  }
  if (gradle) {
    for (const [name, kinds] of Object.entries(gradle.sourceSets)) {
      const parts = splitSourceSet(name, known);
      const set = ensure(name, !!(parts && parts.prefix));
      for (const [kind, dirs] of Object.entries(kinds)) if (set.dirs[kind]) set.dirs[kind].push(...dirs.map(normalize));
    }
  }
  // main birinchi, keyin ishlab chiqarish set lari, keyin testlar (nom bo'yicha).
  return [...sets.values()].sort((a, b) => (a.name === 'main' ? -1 : b.name === 'main' ? 1 : 0) || (a.test - b.test) || a.name.localeCompare(b.name));
}

function normalize(p) {
  return p.replace(/\\/g, '/').replace(/^\.\//, '').replace(/\/+$/, '');
}

// findModules — Gradle modullari (fayl ro'yxatidan): build skripti bor papka; Android — plagin yoki src/main/AndroidManifest.xml.
// files — ishchi papkaga nisbatan yo'llar; texts — { yo'l: build skripti matni }.
function findModules(files, texts) {
  const dirs = new Map();
  for (const f of files) {
    const slash = f.lastIndexOf('/');
    const dir = slash < 0 ? '' : f.slice(0, slash);
    const base = f.slice(slash + 1);
    if (BUILD_SCRIPT.test(base)) {
      const d = dirs.get(dir) || { dir, script: null, manifest: false };
      d.script = f;
      dirs.set(dir, d);
    }
    const m = /^(?:(.*)\/)?src\/main\/AndroidManifest\.xml$/.exec(f);
    if (m) {
      const md = m[1] || '';
      const d = dirs.get(md) || { dir: md, script: null, manifest: false };
      d.manifest = true;
      dirs.set(md, d);
    }
  }
  const modules = [];
  for (const d of dirs.values()) {
    let gradle = null;
    if (d.script != null) {
      try { gradle = parseGradle(texts[d.script] || ''); } catch (e) { gradle = null; }
    }
    if (!(gradle && gradle.android) && !d.manifest) continue;
    modules.push({ dir: d.dir, script: d.script, gradle: gradle && gradle.android ? gradle : null });
  }
  modules.sort((a, b) => a.dir.localeCompare(b.dir));
  const names = modules.map((m) => m.dir.split('/').pop() || 'root');
  return modules.map((m, i) => ({ ...m, name: names.filter((n) => n === names[i]).length > 1 ? m.dir.replace(/\//g, ':') || 'root' : names[i] }));
}

// splitRes — res papkasi nomidan tur va kvalifikator: "values-uz-rRU" → ['values', 'uz-rRU'].
function splitRes(dir) {
  const i = dir.indexOf('-');
  return i < 0 ? [dir, ''] : [dir.slice(0, i), dir.slice(i + 1)];
}

const byName = (a, b) => a.label.localeCompare(b.label, 'en', { sensitivity: 'base' }) || a.label.localeCompare(b.label);

// fileNode — fayl tugmasi (izoh — source set va/yoki kvalifikator, Android Studio dagidek qavsda).
function fileNode(path, label, notes) {
  const n = notes.filter(Boolean);
  return { kind: 'file', label, description: n.length ? `(${n.join(', ')})` : '', path };
}

// packageTree — java/kotlin fayllari paketlar bo'yicha: bitta bolali paketlar birlashtiriladi (com.example.demo).
function packageTree(entries, suffix) {
  const root = { children: new Map(), files: [] };
  for (const e of entries) {
    const parts = e.rel.split('/');
    const file = parts.pop();
    let node = root;
    for (const p of parts) {
      if (!node.children.has(p)) node.children.set(p, { children: new Map(), files: [], dir: null });
      node = node.children.get(p);
      if (!node.dir) node.dir = e.root + '/' + parts.slice(0, parts.indexOf(p) + 1).join('/');
    }
    node.files.push(fileNode(e.path, file, [e.set]));
  }
  const build = (name, node) => {
    let label = name;
    let cur = node;
    while (cur.files.length === 0 && cur.children.size === 1) {
      const [k, v] = [...cur.children.entries()][0];
      label = label ? label + '.' + k : k;
      cur = v;
    }
    const kids = [...cur.children.entries()].map(([k, v]) => build(k, v)).sort(byName);
    return { kind: 'package', label, description: suffix, path: cur.dir, children: [...kids, ...cur.files.sort(byName)] };
  };
  // Ildizdagi (paketsiz) fayllar va paketlar.
  const top = [...root.children.entries()].map(([k, v]) => build(k, v)).sort(byName);
  return [...top, ...root.files.sort(byName)];
}

// moduleTree — bitta modul: manifests, java/kotlin, res, assets.
function moduleTree(module, files) {
  const base = module.dir ? module.dir + '/' : '';
  const inModule = files.filter((f) => f.startsWith(base)).map((f) => f.slice(base.length));
  const srcNames = [...new Set(inModule.filter((f) => f.startsWith('src/')).map((f) => f.split('/')[1]).filter((n) => n && inModule.some((g) => g.startsWith(`src/${n}/`))))];
  const sets = sourceSets(srcNames, module.gradle);
  const fileSet = new Set(inModule);
  const under = (dir) => inModule.filter((f) => f.startsWith(dir + '/'));
  const children = [];

  // manifests
  const manifests = [];
  for (const s of sets) {
    for (const m of s.dirs.manifest) if (fileSet.has(m)) manifests.push(fileNode(base + m, MANIFEST, [s.label]));
  }
  if (manifests.length) children.push({ kind: 'group', id: 'manifests', label: 'manifests', path: base + 'src/main', children: manifests });

  // java / kotlin — ishlab chiqarish set lari bitta daraxtda, testlar — alohida "(test)" / "(androidTest)" ildizlar.
  const code = { prod: [], tests: new Map() };
  let hasJava = false;
  let hasKotlin = false;
  for (const s of sets) {
    for (const d of s.dirs.java) {
      for (const f of under(d)) {
        if (/\.kts?$/.test(f)) hasKotlin = true; else hasJava = true;
        const entry = { path: base + f, rel: f.slice(d.length + 1), root: base + d, set: s.test ? (s.name === s.label && TEST_PREFIXES.includes(s.name) ? '' : s.label) : s.label };
        if (s.test) {
          const key = TEST_PREFIXES.find((p) => s.name === p || s.name.startsWith(p)) || s.name;
          if (!code.tests.has(key)) code.tests.set(key, []);
          code.tests.get(key).push(entry);
        } else code.prod.push(entry);
      }
    }
  }
  if (code.prod.length || code.tests.size) {
    const kids = packageTree(code.prod, '');
    for (const key of [...code.tests.keys()].sort((a, b) => TEST_PREFIXES.indexOf(a) - TEST_PREFIXES.indexOf(b))) {
      for (const n of packageTree(code.tests.get(key), `(${key})`)) {
        if (n.kind === 'package') kids.push(n); else kids.push({ ...n, description: n.description || `(${key})` });
      }
    }
    const label = hasJava && hasKotlin ? 'kotlin+java' : hasKotlin ? 'kotlin' : 'java';
    children.push({ kind: 'group', id: 'java', label, path: base + 'src/main/java', children: kids });
  }

  // res — tur bo'yicha (layout, values, drawable…), bir nomli fayllar kvalifikatorlari bilan bitta guruhda.
  const types = new Map();
  for (const s of sets) {
    for (const d of s.dirs.res) {
      for (const f of under(d)) {
        const rest = f.slice(d.length + 1).split('/');
        if (rest.length !== 2) continue;
        const [type, qualifier] = splitRes(rest[0]);
        const name = rest[1];
        const key = /^(drawable|mipmap)$/.test(type) ? name.replace(/\.[^.]+(\.png)?$/, '').replace(/\.9$/, '') : name;
        if (!types.has(type)) types.set(type, { dir: base + d + '/' + type, items: new Map() });
        const t = types.get(type);
        if (!t.items.has(key)) t.items.set(key, []);
        t.items.get(key).push({ path: base + f, name, qualifier, set: s.label });
      }
    }
  }
  if (types.size) {
    const kids = [];
    for (const [type, t] of [...types.entries()].sort((a, b) => a[0].localeCompare(b[0]))) {
      const items = [];
      for (const [key, variants] of t.items) {
        variants.sort((a, b) => (a.set === '' ? -1 : 0) - (b.set === '' ? -1 : 0) || a.qualifier.localeCompare(b.qualifier) || a.set.localeCompare(b.set));
        if (variants.length === 1) {
          const v = variants[0];
          items.push(fileNode(v.path, v.name, [v.qualifier, v.set]));
        } else {
          const same = variants.every((v) => v.name === variants[0].name);
          items.push({ kind: 'resource', label: same ? variants[0].name : key, description: `(${variants.length})`, path: variants[0].path,
            children: variants.map((v) => fileNode(v.path, v.name, [v.qualifier, v.set])) });
        }
      }
      kids.push({ kind: 'group', id: 'res:' + type, label: type, path: t.dir, children: items.sort(byName) });
    }
    children.push({ kind: 'group', id: 'res', label: 'res', path: base + 'src/main/res', children: kids });
  }

  // assets — papka tuzilmasi saqlanadi, set lar birlashtiriladi.
  const assets = [];
  for (const s of sets) {
    for (const d of s.dirs.assets) for (const f of under(d)) assets.push({ path: base + f, rel: f.slice(d.length + 1), set: s.label, root: base + d });
  }
  if (assets.length) children.push({ kind: 'group', id: 'assets', label: 'assets', path: base + 'src/main/assets', children: folderTree(assets) });

  return { kind: 'module', label: module.name, description: '', path: module.dir || '.', id: module.dir || '.', children };
}

// folderTree — assets uchun oddiy papka daraxti.
function folderTree(entries) {
  const root = { dirs: new Map(), files: [] };
  for (const e of entries) {
    const parts = e.rel.split('/');
    const file = parts.pop();
    let node = root;
    let dir = e.root;
    for (const p of parts) {
      dir += '/' + p;
      if (!node.dirs.has(p)) node.dirs.set(p, { dirs: new Map(), files: [], path: dir });
      node = node.dirs.get(p);
    }
    node.files.push(fileNode(e.path, file, [e.set]));
  }
  const build = (node) => [
    ...[...node.dirs.entries()].map(([k, v]) => ({ kind: 'folder', label: k, description: '', path: v.path, children: build(v) })).sort(byName),
    ...node.files.sort(byName),
  ];
  return build(root);
}

const stem = (name) => name.replace(/\..*$/, '');

// gradleScripts — Android Studio dagi "Gradle Scripts" guruhi: fayl va qavsdagi izoh. Tartib — Android Studio dagidek:
// loyiha build skripti, modullar skriptlari, ProGuard qoidalari, qolganlari fayl nomi bo'yicha.
function gradleScripts(files, modules, rootName) {
  const moduleDirs = new Set(modules.map((m) => m.dir));
  const out = [];
  for (const f of files) {
    const slash = f.lastIndexOf('/');
    const dir = slash < 0 ? '' : f.slice(0, slash);
    const base = f.slice(slash + 1);
    const gradlePath = ':' + dir.replace(/\//g, ':');
    let note = null;
    let rank = 3;
    if (BUILD_SCRIPT.test(base)) {
      note = dir === '' ? `Project: ${rootName || 'root'}` : `Module ${gradlePath}`;
      rank = dir === '' ? 0 : 1;
    } else if (/^(?:proguard-rules|consumer-rules)\.pro$/.test(base) && (dir === '' || moduleDirs.has(dir))) {
      note = `${base.startsWith('consumer') ? 'Consumer ProGuard Rules' : 'ProGuard Rules'} for "${dir === '' ? ':' : gradlePath}"`;
      rank = 2;
    } else if (dir === '' && /^settings\.gradle(?:\.kts)?$/.test(base)) note = 'Project Settings';
    else if (dir === '' && base === 'gradle.properties') note = 'Project Properties';
    else if (moduleDirs.has(dir) && base === 'gradle.properties') note = `Module Properties ${gradlePath}`;
    else if (dir === '' && base === 'local.properties') note = 'SDK Location';
    else if (dir === 'gradle/wrapper' && base === 'gradle-wrapper.properties') note = 'Gradle Version';
    else if (dir === 'gradle' && /\.versions\.toml$/.test(base)) note = 'Version Catalog';
    if (note) out.push({ ...fileNode(f, base, []), description: `(${note})`, rank });
  }
  out.sort((a, b) => a.rank - b.rank || (a.rank === 3 ? stem(a.label).localeCompare(stem(b.label)) : a.path.localeCompare(b.path)));
  return out.map(({ rank, ...n }) => n);
}

// buildTree — butun ko'rinish: modullar (har biri manifests/java/res/assets) va oxirida "Gradle Scripts".
// Android moduli yo'q bo'lsa — bo'sh ro'yxat (ko'rinish yashiriladi).
function buildTree(files, texts, rootName) {
  const clean = files.map(normalize).filter((f) => !/(^|\/)(build|\.gradle|\.git|\.idea|node_modules|\.cxx)\//.test(f));
  const modules = findModules(clean, texts || {});
  if (!modules.length) return [];
  const nodes = modules.map((m) => moduleTree(m, clean));
  const scripts = gradleScripts(clean, modules, rootName);
  if (scripts.length) nodes.push({ kind: 'group', id: 'gradle', label: 'Gradle Scripts', description: '', path: '', children: scripts });
  return nodes;
}

module.exports = { parseGradle, sourceSets, splitSourceSet, findModules, buildTree, stripComments };

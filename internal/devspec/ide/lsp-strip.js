// Build vaqtida (image ning lens-ide bosqiçida, code-server ning node i bilan): til serveri kengaytmalari faqat
// navigatsiya va xatolar uçun (lens-docs/38 24-qaror) — ranglarga tegmasin. Har kengaytma package.json idan olib
// taşlanadi: grammatikalar (masalan redhat.java ning öz Java grammatikasi VS Code nikini almaştirardi, golang.Go —
// go.mod), semantik token tur/modifikator/scope lari va boşqa tillarning fayllarini öziga oladigan tillar
// (redhat.java: `.properties` → java-properties, `.gradle.kts` → gradle-kotlin-dsl). Ranglar — lens mavzusi, lens
// grammatikalari va lens semantik tokenlari, til serverisiz bölgandagidek.
//
//   node lsp-strip.js <kengaytmalar papkasi> <publisher.name-versiya>...
// code-server papkani "<id>-<versiya>" (kiçik harf; platformaga xosida davomi bor) deb nomlaydi — prefiks böyiça
// aynan bitta papka topilmasa — xato (build yiqiladi, jim ötib ketmaydi).
'use strict';
const fs = require('fs');
const path = require('path');

// FOREIGN_LANGUAGES — til serveri kengaytmasi e'lon qilsa olib taşlanadigan tillar (fayllari lens/VS Code tilida qoladi).
const FOREIGN_LANGUAGES = new Set(['java-properties', 'gradle-kotlin-dsl']);
const COLOR_KEYS = ['grammars', 'semanticTokenTypes', 'semanticTokenModifiers', 'semanticTokenScopes'];

function strip(pkg) {
  const c = pkg.contributes || {};
  const removed = [];
  for (const key of COLOR_KEYS) {
    if (key in c) {
      delete c[key];
      removed.push(key);
    }
  }
  if (Array.isArray(c.languages)) {
    const keep = c.languages.filter((l) => !FOREIGN_LANGUAGES.has(l.id));
    if (keep.length !== c.languages.length) {
      removed.push('languages:' + c.languages.filter((l) => FOREIGN_LANGUAGES.has(l.id)).map((l) => l.id).join(','));
      c.languages = keep;
    }
  }
  return removed;
}

function main(root, prefixes) {
  if (!root || prefixes.length === 0) {
    throw new Error('kengaytma papkasi berilmadi');
  }
  const names = fs.readdirSync(root);
  for (const prefix of prefixes) {
    const found = names.filter((n) => n === prefix || n.startsWith(prefix + '-'));
    if (found.length !== 1) {
      throw new Error(`${prefix}: papka ${found.length} ta (${names.join(', ')})`);
    }
    const dir = path.join(root, found[0]);
    const file = path.join(dir, 'package.json');
    const pkg = JSON.parse(fs.readFileSync(file, 'utf8'));
    const removed = strip(pkg);
    fs.writeFileSync(file, JSON.stringify(pkg, null, 2) + '\n');
    console.log(`lsp-strip: ${path.basename(dir)}: ${removed.join(' ') || '-'}`);
  }
}

if (require.main === module) {
  try {
    main(process.argv[2], process.argv.slice(3));
  } catch (e) {
    console.error('lsp-strip:', e.message);
    process.exit(1);
  }
}

module.exports = { strip };

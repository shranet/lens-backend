// Go: GoLand (Islands Dark) dagi semantik ranglarning matndan topiladigan qismi — til serveri (gopls) semantik tokenlari
// o'chiq (ui.semanticTokens: false va semantic-exclusive.js, lens-docs/38 24-qaror),
// TextMate grammatikasi esa bularni ajrata olmaydi:
//   - import qilingan paket nomlari (`health.Postgres`, `time.Duration`) — "namespace" (GO_PACKAGE, #AFBF7E);
//   - fayldagi konstantalarga murojaat (`defaultTimeout`) — "variable.readonly" (GO_*_CONSTANT, kursiv binafsha);
//   - metod qabul qiluvchisi (`func (s *Server)` va tanadagi `s`) — "parameter.receiver" (GO_METHOD_RECEIVER);
//   - izohdagi shu fayl e'lonlari nomi (`// Server - ...`) — "commentReference" (GO_COMMENT_REFERENCE).
// Hammasi matn bo'yicha — diff ning HEAD tomoni (git: sxemasi) ham bir xil ranglanadi. Cheklov: nom bir xil bo'lgan
// mahalliy o'zgaruvchi ham paket/konstanta rangida chiqadi (kam uchraydi); boshqa fayldagi konstantalar ko'rinmaydi.
'use strict';
const vscode = require('vscode');
const { registerExclusive } = require('./semantic-exclusive');

const legend = new vscode.SemanticTokensLegend(['namespace', 'variable', 'parameter', 'commentReference'], ['readonly', 'receiver']);
const T_NAMESPACE = 0;
const T_VARIABLE = 1;
const T_PARAMETER = 2;
const T_COMMENT_REF = 3;
const M_READONLY = 1;
const M_RECEIVER = 2;

const IMPORT_BLOCK = /^import\s*\(([\s\S]*?)^\)/gm;
const IMPORT_LINE = /^import\s+((?:[\w.]+\s+)?"[^"]+")/gm;
const IMPORT_SPEC = /(?:^|\s)([\w.]+\s+)?"([^"]+)"/g;
const MAJOR_VERSION = /^v\d+$/;
const CONST_LINE = /^\s*const\s+(\w+)/gm;
const DECL_BLOCK = /^(const|var|type)\s*\(([\s\S]*?)^\)/gm;
const TOP_DECL = /^(?:func\s+(?:\([^)]*\)\s*)?|type\s+|var\s+|const\s+)(\w+)/gm;
const RECEIVER = /^func\s*\(\s*(\w+)\s+[^)]*\)\s*\w+/gm;

// packageName — import yo'lidan paketning odatiy nomi: github.com/jackc/pgx/v5 → pgx, gopkg.in/yaml.v3 → yaml,
// github.com/go-chi/chi → chi.
function packageName(importPath) {
  const parts = importPath.split('/');
  let name = parts[parts.length - 1];
  if (MAJOR_VERSION.test(name) && parts.length > 1) name = parts[parts.length - 2];
  name = name.replace(/\.v\d+$/, '').replace(/^go-/, '').replace(/-go$/, '');
  return name.replace(/[^\w]/g, '_');
}

function importedPackages(text) {
  const names = new Set();
  const addSpecs = (specs) => {
    for (const m of specs.matchAll(IMPORT_SPEC)) {
      const alias = m[1] && m[1].trim();
      if (alias === '_' || alias === '.') continue;
      names.add(alias || packageName(m[2]));
    }
  };
  for (const m of text.matchAll(IMPORT_BLOCK)) addSpecs(m[1]);
  for (const m of text.matchAll(IMPORT_LINE)) addSpecs(m[1]);
  return names;
}

// blockNames — `const (...)`/`var (...)`/`type (...)` bloki qatorlaridagi e'lon nomlari (`A, B = 1, 2` ham).
function blockNames(body) {
  const out = [];
  for (const line of body.split('\n')) {
    const m = /^\s*(\w+(?:\s*,\s*\w+)*)/.exec(line);
    if (!m || /^\s*\/\//.test(line)) continue;
    for (const n of m[1].split(',')) out.push(n.trim());
  }
  return out;
}

// declarations — fayl konstantalari va yuqori darajadagi e'lonlar (izohdagi murojaatlar uchun).
function declarations(text) {
  const constants = new Set();
  const top = new Set();
  for (const m of text.matchAll(CONST_LINE)) constants.add(m[1]);
  for (const m of text.matchAll(DECL_BLOCK)) {
    for (const n of blockNames(m[2])) {
      if (m[1] === 'const') constants.add(n);
      top.add(n);
    }
  }
  for (const m of text.matchAll(TOP_DECL)) top.add(m[1]);
  constants.delete('_');
  top.delete('_');
  return { constants, top };
}

const isIdentStart = (c) => /[A-Za-z_]/.test(c);
const isIdent = (c) => /\w/.test(c);

// scan — kod identifikatorlari (oldidan nuqta bor-yo'qligi bilan), `//` izohlaridagi so'zlar va kod qavslari ({ }).
// Satr, rune va blok izoh ichidagilar o'tkazib yuboriladi.
function scan(text) {
  const idents = [];
  const comments = [];
  const braces = [];
  let line = 0;
  let col = 0;
  let i = 0;
  const advance = (n) => {
    for (let k = 0; k < n && i < text.length; k++, i++) {
      if (text[i] === '\n') { line++; col = 0; } else col++;
    }
  };
  while (i < text.length) {
    const c = text[i];
    if (c === '/' && text[i + 1] === '/') {
      while (i < text.length && text[i] !== '\n') {
        if (isIdentStart(text[i]) && !isIdent(text[i - 1] || '')) {
          const start = i;
          const startLine = line;
          const startCol = col;
          while (i < text.length && isIdent(text[i])) advance(1);
          comments.push({ word: text.slice(start, i), line: startLine, col: startCol });
        } else advance(1);
      }
    } else if (c === '/' && text[i + 1] === '*') {
      const end = text.indexOf('*/', i + 2);
      advance((end < 0 ? text.length : end + 2) - i);
    } else if (c === '"' || c === "'") {
      advance(1);
      while (i < text.length && text[i] !== c && text[i] !== '\n') advance(text[i] === '\\' ? 2 : 1);
      advance(1);
    } else if (c === '`') {
      const end = text.indexOf('`', i + 1);
      advance((end < 0 ? text.length : end + 1) - i);
    } else if (isIdentStart(c)) {
      const start = i;
      const startLine = line;
      const startCol = col;
      while (i < text.length && isIdent(text[i])) advance(1);
      idents.push({ word: text.slice(start, i), offset: start, line: startLine, col: startCol,
        afterDot: text[start - 1] === '.', beforeDot: text[i] === '.' && isIdentStart(text[i + 1] || '') });
    } else {
      if (c === '{' || c === '}') braces.push({ c, offset: i });
      advance(1);
    }
  }
  return { idents, comments, braces };
}

// receiverScopes — har metod uchun qabul qiluvchi nomi va [imzo boshi, tana oxiri] oralig'i (qavslar juftlab).
function receiverScopes(text, braces) {
  const scopes = [];
  for (const m of text.matchAll(RECEIVER)) {
    // tana — imzodan keyingi, qator oxiridagi `{` (imzodagi `interface{}` hisobga olinmaydi)
    const rest = text.slice(m.index + m[0].length);
    const open = /\{[ \t]*(?:\/\/[^\n]*)?\n/.exec(rest);
    if (!open) continue;
    const bodyStart = m.index + m[0].length + open.index;
    let depth = 0;
    let end = text.length;
    for (const b of braces) {
      if (b.offset < bodyStart) continue;
      depth += b.c === '{' ? 1 : -1;
      if (depth === 0) { end = b.offset; break; }
    }
    scopes.push({ name: m[1], from: m.index, to: end });
  }
  return scopes;
}

// semanticTokens — [{line, col, length, type, modifiers}] (satr va ustun bo'yicha tartiblangan).
function semanticTokens(text) {
  const packages = importedPackages(text);
  const { constants, top } = declarations(text);
  const { idents, comments, braces } = scan(text);
  const scopes = receiverScopes(text, braces);
  const out = [];
  for (const id of idents) {
    if (id.afterDot) continue;
    const scope = scopes.find((s) => s.name === id.word && id.offset >= s.from && id.offset <= s.to);
    if (scope) out.push({ line: id.line, col: id.col, length: id.word.length, type: T_PARAMETER, modifiers: M_RECEIVER });
    else if (id.beforeDot && packages.has(id.word)) out.push({ line: id.line, col: id.col, length: id.word.length, type: T_NAMESPACE, modifiers: 0 });
    else if (constants.has(id.word)) out.push({ line: id.line, col: id.col, length: id.word.length, type: T_VARIABLE, modifiers: M_READONLY });
  }
  for (const w of comments) {
    if (w.word.length > 1 && top.has(w.word)) out.push({ line: w.line, col: w.col, length: w.word.length, type: T_COMMENT_REF, modifiers: 0 });
  }
  out.sort((a, b) => a.line - b.line || a.col - b.col);
  return out;
}

// packageRefs — `paket.` ko'rinishidagi murojaatlar (eski API — testlar uchun).
function* packageRefs(text, names) {
  for (const id of scan(text).idents) {
    if (!id.afterDot && id.beforeDot && names.has(id.word)) yield { line: id.line, col: id.col, length: id.word.length };
  }
}

const provider = {
  provideDocumentSemanticTokens(document) {
    const builder = new vscode.SemanticTokensBuilder(legend);
    for (const t of semanticTokens(document.getText())) builder.push(t.line, t.col, t.length, t.type, t.modifiers);
    return builder.build();
  },
};

function register() {
  return registerExclusive(vscode, ['go'], provider, legend);
}

module.exports = { register, importedPackages, packageName, packageRefs, declarations, semanticTokens };

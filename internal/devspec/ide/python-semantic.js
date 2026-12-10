// Python: PyCharm (Islands Dark) dagi ichki nomlar rangining matndan topiladigan qismi (lens-docs/38 23-qaror) —
// til serveri (basedpyright, 24-qaror) semantik tokenlari ishlatilmaydi (semantic-exclusive.js), MagicPython grammatikasi ichki nomni faqat chaqiruvda (`len(x)`) ajratadi:
//   - ichki nom tip sifatida (`list[str]`, `-> dict[str, int]`) — "function.defaultLibrary" (PY.BUILTIN_NAME, #8888C6);
//   - faylda e'lon qilingan bir xil nomli maydon/o'zgaruvchi (`id: int` klass ichida, `def f(id)`) — ichki nom emas,
//     matn rangi (PyCharm uni e'longa bog'laydi).
// Cheklov: nom boshqa modulda e'lon qilingan bo'lsa (import qilinmagan) — ichki nom deb chiqadi.
'use strict';

const TYPES = ['function', 'variable'];
const MODIFIERS = ['defaultLibrary'];

const BUILTINS = new Set(('abs aiter all anext any ascii bin bool breakpoint bytearray bytes callable chr classmethod compile complex ' +
  'delattr dict dir divmod enumerate eval exec filter float format frozenset getattr globals hasattr hash help hex id input int ' +
  'isinstance issubclass iter len list locals map max memoryview min next object oct open ord pow print property range repr ' +
  'reversed round set setattr slice sorted staticmethod str sum super tuple type vars zip BaseException Exception ArithmeticError ' +
  'AssertionError AttributeError EOFError ImportError ModuleNotFoundError IndexError KeyError KeyboardInterrupt LookupError ' +
  'MemoryError NameError NotImplementedError OSError OverflowError RuntimeError StopIteration SyntaxError SystemExit TypeError ' +
  'ValueError ZeroDivisionError FileNotFoundError PermissionError TimeoutError ConnectionError UnicodeDecodeError ' +
  'UnicodeEncodeError DeprecationWarning UserWarning Warning NotImplemented Ellipsis').split(' '));

// scan — identifikatorlar (oldidan nuqta bor-yo'qligi, keyingi belgi), satr va izohlar o'tkazib yuboriladi.
function scan(text) {
  const out = [];
  let line = 0;
  let col = 0;
  let i = 0;
  const step = () => { if (text[i] === '\n') { line++; col = 0; } else col++; i++; };
  const skipTo = (end) => { while (i < end && i < text.length) step(); };
  let lineStart = true;
  while (i < text.length) {
    const c = text[i];
    if (c === '#') { while (i < text.length && text[i] !== '\n') step(); continue; }
    const pre = /^[rRbBuUfF]{0,2}(?=["'])/.exec(text.slice(i, i + 3));
    if ((c === '"' || c === "'" || (pre && pre[0])) && !(pre && pre[0] && /\w/.test(text[i - 1] || ''))) {
      const q0 = i + (pre ? pre[0].length : 0);
      const q = text[q0];
      const triple = text.startsWith(q.repeat(3), q0);
      const quote = triple ? q.repeat(3) : q;
      skipTo(q0 + quote.length);
      while (i < text.length && !text.startsWith(quote, i)) {
        if (!triple && text[i] === '\n') break;
        skipTo(i + (text[i] === '\\' ? 2 : 1));
      }
      skipTo(i + quote.length);
      lineStart = false;
      continue;
    }
    if (/[A-Za-z_]/.test(c)) {
      const start = i;
      const l = line;
      const cc = col;
      while (i < text.length && /\w/.test(text[i])) step();
      let j = i;
      while (text[j] === ' ' || text[j] === '\t') j++;
      let p = start - 1;
      while (p >= 0 && (text[p] === ' ' || text[p] === '\t')) p--;
      out.push({ word: text.slice(start, i), line: l, col: cc, afterDot: text[p] === '.', next: text[j] || '', next2: text[j + 1] || '',
        prev: text[p] || '', lineStart, indent: cc });
      lineStart = false;
      continue;
    }
    if (c === '\n') lineStart = true; else if (!/\s/.test(c)) lineStart = false;
    step();
  }
  return out;
}

function semanticTokens(text) {
  const ids = scan(text);
  // e'lonlar: def/class nomi, parametrlar, `x = ` / `x: T` (qator boshida), for/as/import nomlari
  const declared = new Set();
  for (let k = 0; k < ids.length; k++) {
    const t = ids[k];
    const prevWord = k > 0 ? ids[k - 1].word : '';
    if (['def', 'class', 'as', 'import', 'for', 'global', 'nonlocal', 'lambda'].includes(prevWord) && ids[k - 1].line === t.line) declared.add(t.word);
    else if (t.lineStart && (t.next === ':' || (t.next === '=' && t.next2 !== '='))) declared.add(t.word);
  }
  for (const m of text.matchAll(/\bdef\s+\w+\s*\(([^)]*)\)/g)) {
    for (const part of m[1].split(',')) {
      const n = /^\s*\*{0,2}([A-Za-z_]\w*)/.exec(part);
      if (n) declared.add(n[1]);
    }
  }
  const out = [];
  for (const t of ids) {
    if (!BUILTINS.has(t.word) || t.afterDot || t.prev === '@') continue; // `@property` — dekorator rangi (TextMate)
    // nomli argument `f(id=1)` — TextMate (PY.KEYWORD_ARGUMENT)
    if (t.next === '=' && t.next2 !== '=' && !t.lineStart) continue;
    if (declared.has(t.word)) out.push({ line: t.line, col: t.col, length: t.word.length, type: 1, modifiers: 0 });
    else out.push({ line: t.line, col: t.col, length: t.word.length, type: 0, modifiers: 1 });
  }
  return out;
}

const legend = { types: TYPES, modifiers: MODIFIERS };

function register() {
  const vscode = require('vscode');
  const lg = new vscode.SemanticTokensLegend(TYPES, MODIFIERS);
  return require('./semantic-exclusive').registerExclusive(vscode, ['python'], {
    provideDocumentSemanticTokens(document) {
      const builder = new vscode.SemanticTokensBuilder(lg);
      for (const t of semanticTokens(document.getText())) builder.push(t.line, t.col, t.length, t.type, t.modifiers);
      return builder.build();
    },
  }, lg);
}

module.exports = { register, semanticTokens, legend };

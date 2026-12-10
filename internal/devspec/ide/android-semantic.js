// Java va Kotlin hamda Android XML: Android Studio dagi semantik ranglarning matndan topiladigan qismi —
// til serveri (jdtls, kotlin-language-server — 24-qaror) semantik tokenlari ishlatilmaydi (semantic-exclusive.js), TextMate grammatikasi esa bularni ajrata olmaydi:
//   - maydon / xossa (`items`, `this.name`, `it.id`, `items.size`) — "property" (#C77DBB), statik/top-level — kursiv;
//     Kotlin `var` — tagiga chiziq (KOTLIN_MUTABLE_VARIABLE);
//   - statik metod chaqiruvi (`Log.d(`, `String.format(`) — "method.static" (kursiv, matn rangi);
//   - `R.layout.activity_main` va `Kind.ADMIN` — statik konstanta (kursiv binafsha);
//   - tip parametri (`T`) — "typeParameter" (#16BAAC);
//   - Kotlin: nomli argument (`Item(id = 1)`) — #56C1D6, label (`loop@`, `break@loop`) — #32B8AF, stdlib kengaytma
//     funksiyalari (`firstOrNull`, `until`) — kursiv ko'k, top-level funksiyalar (`mutableListOf`) — kursiv, satr
//     shablonidagi `$name` va `${...}` ichidagi kod;
//   - Javadoc/KDoc teg qiymati (`@param item`, `@see Activity`) — "commentReference";
//   - XML: `xmlns:android` dagi prefiks — "namespace" (#C77DBB), `xmlns` — matn rangi;
//   - .properties: qiymat — satr rangi (ini grammatikasi `a=b=c` ni noto'g'ri ajratadi).
// Hammasi matn bo'yicha, fayl ichida — diff ning HEAD tomoni ham bir xil ranglanadi. Cheklovlar: boshqa fayldagi
// e'lonlar (meros qilingan maydon, boshqa klassning statik metodi) ko'rinmaydi; bir xil nomli mahalliy o'zgaruvchi
// e'lon qilinmagan joyda maydon rangida chiqishi mumkin.
'use strict';

const TYPES = ['property', 'method', 'function', 'typeParameter', 'namedArgument', 'label', 'variable', 'namespace', 'commentReference', 'string'];
const MODIFIERS = ['static', 'readonly', 'mutable', 'extension', 'declaration'];
const T = Object.fromEntries(TYPES.map((t, i) => [t, i]));
const M = Object.fromEntries(MODIFIERS.map((m, i) => [m, 1 << i]));

const JAVA_KEYWORDS = new Set(('abstract assert break case catch class const continue default do else enum extends final finally for goto if ' +
  'implements import instanceof interface native new package private protected public return static strictfp super switch synchronized ' +
  'this throw throws transient try volatile while var yield record sealed permits non-sealed true false null').split(' '));
const KOTLIN_KEYWORDS = new Set(('as break class continue do else false for fun if in interface is null object package return super this throw ' +
  'true try typealias typeof val var when while by catch constructor delegate dynamic field file finally get import init param property ' +
  'receiver set setparam where actual abstract annotation companion const crossinline data enum expect external final infix inline inner ' +
  'internal lateinit noinline open operator out override private protected public reified sealed suspend tailrec vararg it').split(' '));
// Kotlin standart kutubxonasining kengaytma funksiyalari (Android Studio da KOTLIN_EXTENSION_FUNCTION_CALL — kursiv ko'k).
const KOTLIN_EXTENSIONS = new Set(('let also apply run takeIf takeUnless use repeat until downTo step to map mapNotNull mapIndexed flatMap ' +
  'filter filterNot filterIsInstance filterNotNull forEach forEachIndexed onEach first firstOrNull last lastOrNull single singleOrNull find ' +
  'findLast any all none count sum sumOf maxOf minOf maxOrNull minOrNull maxByOrNull minByOrNull sorted sortedBy sortedByDescending ' +
  'sortedDescending sortedWith reversed distinct distinctBy groupBy associate associateBy associateWith partition zip chunked windowed ' +
  'take takeLast drop dropLast plus minus contains indexOf joinToString toList toMutableList toSet toMutableSet toMap toMutableMap ' +
  'toTypedArray toIntOrNull toInt toLong toDouble toFloat toString toRegex orEmpty isNullOrEmpty isNullOrBlank isNotEmpty isEmpty ' +
  'isNotBlank isBlank trim trimIndent trimMargin lowercase uppercase capitalize replaceFirstChar split substringBefore substringAfter ' +
  'startsWith endsWith removePrefix removeSuffix padStart padEnd ifEmpty ifBlank getOrNull getOrElse getOrPut getOrDefault ' +
  'withIndex asSequence asFlow collect launch async emit stateIn shareIn flowOn collectLatest observe').split(' '));
// Kotlin infix kengaytma funksiyalari (`0 until n`, `a to b`).
const KOTLIN_INFIX = new Set('until downTo step to and or xor shl shr ushr zip'.split(' '));
// Kotlin top-level funksiyalari (KOTLIN_PACKAGE_FUNCTION_CALL — kursiv).
const KOTLIN_TOPLEVEL = new Set(('listOf mutableListOf arrayListOf setOf mutableSetOf hashSetOf mapOf mutableMapOf hashMapOf emptyList ' +
  'emptyMap emptySet arrayOf intArrayOf listOfNotNull println print require requireNotNull check checkNotNull error TODO lazy ' +
  'maxOf minOf buildList buildMap buildString sequenceOf generateSequence runBlocking coroutineScope withContext flowOf flow ' +
  'mutableStateOf remember derivedStateOf').split(' '));

const isStart = (c) => /[A-Za-z_]/.test(c);
const isIdent = (c) => /\w/.test(c);
const isUpper = (s) => /^[A-Z]/.test(s);
const isConstName = (s) => /^[A-Z][A-Z0-9_]*$/.test(s) && (s.length > 1 || s === 'R');

// scan — kod tokenlari (identifikator, belgi), satr va izohlar o'tkazib yuboriladi. Kotlin satr shablonlari (`$x`,
// `${...}`) ichidagi kod ham tokenlarga qo'shiladi (template: true). Javadoc teglari qiymati — docRefs.
function scan(text, kotlin) {
  const toks = [];
  const docRefs = [];
  let line = 0;
  let col = 0;
  let i = 0;
  const step = () => {
    if (text[i] === '\n') { line++; col = 0; } else col++;
    i++;
  };
  const skipTo = (end) => { while (i < end && i < text.length) step(); };
  const ident = (template) => {
    const start = i;
    const l = line;
    const c = col;
    while (i < text.length && isIdent(text[i])) step();
    toks.push({ kind: 'id', word: text.slice(start, i), offset: start, line: l, col: c, template });
  };
  // stringBody — satr ichida; Kotlin da `$x` va `${ ... }` kod sifatida.
  const stringBody = (quote) => {
    while (i < text.length) {
      if (text.startsWith(quote, i)) { skipTo(i + quote.length); return; }
      const c = text[i];
      if (quote.length === 1 && c === '\n') return;
      if (c === '\\' && quote.length === 1) { skipTo(i + 2); continue; }
      if (kotlin && c === '$' && isStart(text[i + 1] || '')) { step(); ident(true); continue; }
      if (kotlin && c === '$' && text[i + 1] === '{') {
        skipTo(i + 2);
        let depth = 1;
        while (i < text.length && depth > 0) {
          const d = text[i];
          if (d === '{') depth++;
          if (d === '}') { depth--; if (depth === 0) { step(); break; } }
          if (isStart(d) && !isIdent(text[i - 1] || '')) { ident(true); continue; }
          if (d === '"') { step(); stringBody('"'); continue; }
          toks.push({ kind: 'sym', c: d, offset: i, line, col, template: true });
          step();
        }
        continue;
      }
      step();
    }
  };
  while (i < text.length) {
    const c = text[i];
    if (c === '/' && text[i + 1] === '/') {
      while (i < text.length && text[i] !== '\n') step();
    } else if (c === '/' && text[i + 1] === '*') {
      const end = text.indexOf('*/', i + 2);
      const stop = end < 0 ? text.length : end + 2;
      if (text[i + 2] === '*') {
        // Javadoc/KDoc: @param x, @property x, @see X, @throws X — teg qiymati
        const body = text.slice(i, stop);
        for (const m of body.matchAll(/@(?:param|property|see|throws|exception|link|linkplain|sample|receiver|constructor)\s+<?([A-Za-z_][\w.#]*)/g)) {
          docRefs.push({ offset: i + m.index + m[0].length - m[1].length, length: m[1].length });
        }
      }
      skipTo(stop);
    } else if (c === '"' || c === "'" || (kotlin && c === '`')) {
      if (c === '`') { const end = text.indexOf('`', i + 1); skipTo(end < 0 ? text.length : end + 1); continue; }
      const triple = c === '"' && text.startsWith('"""', i);
      skipTo(i + (triple ? 3 : 1));
      if (c === "'") {
        while (i < text.length && text[i] !== "'" && text[i] !== '\n') skipTo(i + (text[i] === '\\' ? 2 : 1));
        step();
      } else stringBody(triple ? '"""' : '"');
    } else if (isStart(c)) {
      ident(false);
    } else {
      if (!/\s/.test(c)) toks.push({ kind: 'sym', c, offset: i, line, col });
      step();
    }
  }
  // offset → (line, col) docRefs uchun
  return { toks, docRefs };
}

function posOf(text, offset) {
  let line = 0;
  let last = -1;
  for (let k = text.indexOf('\n'); k >= 0 && k < offset; k = text.indexOf('\n', k + 1)) { line++; last = k; }
  return { line, col: offset - last - 1 };
}

// annotate — tokenlarga qo'shni belgilar va qavs konteksti (blok turi: class | block | paren) qo'shadi.
function annotate(toks, kotlin) {
  const stack = [{ type: 'top', start: 0 }];
  let stmtStart = 0;
  for (let k = 0; k < toks.length; k++) {
    const t = toks[k];
    t.prev = toks[k - 1];
    t.next = toks[k + 1];
    t.depthType = stack[stack.length - 1].type;
    t.scope = stack[stack.length - 1];
    // Kotlin: yangi qator — yangi ifoda (oldingi qator operator bilan tugamagan va bu qator `.` bilan boshlanmagan bo'lsa)
    if (kotlin && k > 0 && t.line !== toks[k - 1].line && !t.template && !(toks[k - 1].kind === 'sym' && /[.,(=+\-*\/&|?:]/.test(toks[k - 1].c)) &&
      !(t.kind === 'sym' && /[.?:]/.test(t.c))) stmtStart = k;
    t.stmtStart = stmtStart;
    if (t.kind !== 'sym' || t.template) continue;
    if (t.c === '{') {
      // Sarlavha: oxirgi ; { } dan keyingi tokenlar
      const head = toks.slice(stmtStart, k).filter((x) => x.kind === 'id').map((x) => x.word);
      const isClass = head.some((w) => w === 'class' || w === 'interface' || w === 'enum' || w === 'record' || w === 'object') &&
        !(kotlin && head.includes('fun'));
      const isFun = kotlin ? head.includes('fun') : !isClass && toks.slice(stmtStart, k).some((x) => x.kind === 'sym' && x.c === '(') &&
        stack[stack.length - 1].type === 'class';
      const objectLike = head.includes('object');
      stack.push({ type: isClass ? 'class' : 'block', fun: isFun, object: objectLike, start: k, locals: new Set(), parent: stack[stack.length - 1] });
      stmtStart = k + 1;
    } else if (t.c === '}') {
      if (stack.length > 1) stack.pop();
      stmtStart = k + 1;
    } else if (t.c === '(' || t.c === '[') {
      stack.push({ type: 'paren', start: k, locals: new Set(), parent: stack[stack.length - 1], classHeader: false });
    } else if (t.c === ')' || t.c === ']') {
      if (stack.length > 1 && stack[stack.length - 1].type === 'paren') stack.pop();
    } else if (t.c === ';') stmtStart = k + 1;
  }
  return toks;
}

// funScope — eng yaqin funksiya tanasi (mahalliy nomlar shu yerda saqlanadi).
function funScope(scope) {
  for (let s = scope; s; s = s.parent) if (s.type === 'block' && s.fun) return s;
  for (let s = scope; s; s = s.parent) if (s.type === 'block') return s;
  return null;
}

function shadowed(t, name) {
  for (let s = t.scope; s; s = s.parent) if (s.locals && s.locals.has(name)) return true;
  return false;
}

// genericCall — `f<Item>(` : `<` dan juft `>` gacha faqat tip tokenlari va undan keyin `(`.
function genericCall(toks, k) {
  let depth = 0;
  for (let j = k; j < toks.length && j < k + 40; j++) {
    const x = toks[j];
    if (x.kind === 'sym') {
      if (x.c === '<') depth++;
      else if (x.c === '>') { depth--; if (depth === 0) return !!(toks[j + 1] && toks[j + 1].kind === 'sym' && toks[j + 1].c === '('); }
      else if (!/[,.?*\[\]]/.test(x.c)) return false;
    }
  }
  return false;
}

// typeParams — `class X<T, R : Any>`, `fun <T> f`, Java `<T extends X>` dagi tip parametrlari nomi.
function typeParams(text) {
  const names = new Set();
  const add = (body) => {
    let depth = 0;
    let part = '';
    for (const ch of body + ',') {
      if (ch === '<') depth++;
      if (ch === '>') depth--;
      if (ch === ',' && depth === 0) {
        const m = /^\s*(?:(?:in|out|reified)\s+)?([A-Za-z_]\w*)/.exec(part);
        if (m) names.add(m[1]);
        part = '';
      } else part += ch;
    }
  };
  for (const m of text.matchAll(/\b(?:class|interface|record|typealias)\s+\w+\s*<([^>{}()=]*(?:<[^>]*>[^>{}()=]*)*)>/g)) add(m[1]);
  for (const m of text.matchAll(/\bfun\s*<([^>]*(?:<[^>]*>[^>]*)*)>/g)) add(m[1]);
  for (const m of text.matchAll(/(?:^|[\s;{}])(?:public|private|protected|static|final|abstract|synchronized|default)\s+(?:(?:static|final|abstract|synchronized)\s+)*<([^<>()]*(?:<[^>]*>[^<>()]*)*)>\s*[\w.<>\[\]?, ]+\s+\w+\s*\(/g)) add(m[1]);
  return names;
}

function semanticTokens(text, lang, fileName) {
  if (lang === 'xml') return xmlTokens(text);
  if (lang === 'properties') return /\.properties$/.test(fileName || '') ? propertiesTokens(text) : [];
  const kotlin = lang === 'kotlin';
  // Gradle .kts: Android Studio Kotlin semantikasini faqat Gradle sync dan keyin beradi (sync siz — leksik ranglar);
  // DSL xossalarini (namespace, isMinifyEnabled) matndan ishonchli ajratib bo'lmaydi — semantik tokenlar berilmaydi.
  if (kotlin && /\.kts$/.test(fileName || '')) return [];
  const { toks, docRefs } = scan(text, kotlin);
  annotate(toks, kotlin);
  const KW = kotlin ? KOTLIN_KEYWORDS : JAVA_KEYWORDS;
  const tparams = typeParams(text);
  const out = [];
  const push = (t, type, mods, length) => out.push({ line: t.line, col: t.col, length: length || t.word.length, type: T[type], modifiers: mods || 0 });
  const ids = toks.filter((t) => t.kind === 'id');
  const nextSig = (t) => t.next;
  const isSym = (t, c) => t && t.kind === 'sym' && t.c === c;
  // import va package qatorlari
  const skipLine = new Set();
  for (const m of text.matchAll(/^[ \t]*(?:import|package)\b[^\n]*/gm)) skipLine.add(posOf(text, m.index).line);

  // 1) e'lonlar: maydonlar/xossalar, statik metodlar, fayl funksiyalari, mahalliy nomlar
  const props = new Map(); // nom → { static, mutable }
  const staticMethods = new Set();
  const fileExtensions = new Set();
  const fileTopFunctions = new Set();
  for (const t of ids) {
    if (skipLine.has(t.line) || t.template) continue;
    const head = toks.slice(t.stmtStart, toks.indexOf(t)).filter((x) => x.kind === 'id').map((x) => x.word);
    if (kotlin) {
      if (t.word === 'fun') {
        // fun [<T>] [Receiver.]name(
        let k = toks.indexOf(t) + 1;
        if (isSym(toks[k], '<')) { let d = 0; for (; k < toks.length; k++) { if (isSym(toks[k], '<')) d++; if (isSym(toks[k], '>')) { d--; if (d === 0) { k++; break; } } } }
        let receiver = false;
        let name = null;
        for (; k < toks.length && !isSym(toks[k], '('); k++) {
          if (toks[k].kind === 'id') name = toks[k].word;
          if (isSym(toks[k], '.')) receiver = true;
        }
        if (name && receiver) fileExtensions.add(name);
        else if (name && t.depthType === 'top') fileTopFunctions.add(name);
        continue;
      }
      if (t.prev && t.prev.kind === 'id' && (t.prev.word === 'val' || t.prev.word === 'var')) {
        const mutable = t.prev.word === 'var';
        const scope = t.scope;
        const inCtor = scope.type === 'paren' && scope.parent && (scope.parent.type === 'top' || scope.parent.type === 'class') &&
          toks.slice(toks[scope.start].stmtStart, scope.start).some((x) => x.kind === 'id' && x.word === 'class');
        if (scope.type === 'top' || scope.type === 'class' || inCtor) {
          const isStatic = scope.type === 'top' || (scope.type === 'class' && scope.object) || head.includes('const');
          props.set(t.word, { static: isStatic, mutable });
          t.decl = 'property';
        } else {
          const f = funScope(scope) || scope;
          f.locals.add(t.word);
          if (mutable) (f.mutableLocals || (f.mutableLocals = new Set())).add(t.word);
          t.decl = 'local';
        }
        continue;
      }
      // parametrlar: `(name: Type` funksiya sarlavhasida, lambda `{ a, b ->`
      if (isSym(t.next, ':') && t.scope.type === 'paren' && (isSym(t.prev, '(') || isSym(t.prev, ','))) {
        const owner = toks.slice(t.stmtStart, toks.indexOf(t)).some((x) => x.kind === 'id' && x.word === 'fun');
        if (owner) {
          // funksiya tanasi keyin ochiladi — parametr nomini keyingi blokka yozamiz
          t.param = true;
        }
      }
    } else {
      // Java: `Type name` (= ; , : ) — e'lon
      const prev = t.prev;
      const prevIsType = prev && ((prev.kind === 'id' && !KW.has(prev.word)) || (prev.kind === 'id' && /^(int|long|short|byte|char|float|double|boolean|var)$/.test(prev.word)) ||
        isSym(prev, '>') || isSym(prev, ']'));
      const after = t.next;
      if (prevIsType && after && after.kind === 'sym' && /[=;,:)]/.test(after.c) && !(after.c === '=' && isSym(after.next, '='))) {
        if (prev.kind === 'id' && prev.word === 'return') continue;
        if (t.depthType === 'class') {
          props.set(t.word, { static: head.includes('static'), readonly: head.includes('final') });
          t.decl = 'property';
        } else if (t.scope.type === 'paren' && t.scope.parent && t.scope.parent.type === 'class') {
          t.param = true; // metod parametri
        } else {
          const f = funScope(t.scope) || t.scope;
          f.locals.add(t.word);
          t.decl = 'local';
        }
      }
      if (t.depthType === 'class' && isSym(t.next, '(') && head.includes('static')) staticMethods.add(t.word);
    }
  }
  // Parametrlar: sarlavhadagi nomlar shu funksiya tanasining mahalliy nomlari.
  for (const t of ids) {
    if (!t.param) continue;
    // sarlavha qavsidan keyingi birinchi '{' — tana
    let k = toks.indexOf(t);
    let depth = 0;
    for (; k < toks.length; k++) {
      if (isSym(toks[k], '(')) depth++;
      if (isSym(toks[k], ')')) { depth--; if (depth < 0) break; }
    }
    for (; k < toks.length; k++) {
      if (isSym(toks[k], '{')) { const body = toks[k + 1] && toks[k + 1].scope; if (body) body.locals.add(t.word); break; }
      if (isSym(toks[k], ';') || (kotlin && isSym(toks[k], '='))) {
        // ifoda tanali funksiya: `= ...` — keyingi tokenlar shu sarlavha scope ida (top/class), mahalliy deb belgilaymiz
        t.exprParam = true;
        break;
      }
    }
  }
  const exprParams = ids.filter((t) => t.exprParam).map((t) => ({ name: t.word, from: toks.indexOf(t) }));
  // lambda parametrlari `{ a, b ->` va `for (x in ...)`
  for (let k = 0; k < toks.length; k++) {
    const t = toks[k];
    if (kotlin && isSym(t, '{')) {
      const names = [];
      let j = k + 1;
      while (toks[j] && toks[j].kind === 'id' && (isSym(toks[j + 1], ',') || (isSym(toks[j + 1], '-') && isSym(toks[j + 2], '>')))) {
        names.push(toks[j].word);
        if (isSym(toks[j + 1], ',')) j += 2; else break;
      }
      if (names.length && toks[j + 1] && isSym(toks[j + 1], '-')) for (const n of names) toks[k + 1].scope.locals.add(n);
    }
    if (t.kind === 'id' && t.word === 'for' && isSym(t.next, '(') && t.next.next && t.next.next.kind === 'id') {
      const v = t.next.next;
      const f = funScope(t.scope) || t.scope;
      if (kotlin ? v.next && v.next.kind === 'id' && v.next.word === 'in' : true) f.locals.add(v.word);
    }
  }

  // 2) murojaatlar
  for (let k = 0; k < toks.length; k++) {
    const t = toks[k];
    if (t.kind !== 'id' || skipLine.has(t.line)) continue;
    const w = t.word;
    const prev = t.prev;
    const next = t.next;
    const afterDot = isSym(prev, '.') || (kotlin && isSym(prev, '.') ) || (prev && prev.kind === 'sym' && prev.c === '.' );
    const safeDot = kotlin && isSym(prev, '.') && isSym(prev.prev, '?');
    const qualifier = afterDot ? (safeDot ? prev.prev.prev : prev.prev) : null;
    const call = isSym(next, '(') || (kotlin && isSym(next, '{') && !t.decl) || (isSym(next, '<') && /^[a-z]/.test(w) && genericCall(toks, k + 1));

    // Kotlin label: `loop@ for`, `break@loop`, `return@forEach`
    if (kotlin && isSym(next, '@') && next.offset === t.offset + w.length && !(next.next && next.next.kind === 'id' && next.next.offset === next.offset + 1)) {
      push(t, 'label', 0, w.length + 1);
      continue;
    }
    if (kotlin && isSym(prev, '@') && prev.offset === t.offset - 1 && prev.prev && prev.prev.kind === 'id' &&
      /^(break|continue|return|this|super)$/.test(prev.prev.word) && prev.prev.offset + prev.prev.word.length === prev.offset) {
      out.push({ line: prev.line, col: prev.col, length: w.length + 1, type: T.label, modifiers: 0 });
      continue;
    }
    if (KW.has(w) && !(kotlin && w === 'it')) continue;
    if (prev && isSym(prev, '@') && prev.offset === t.offset - 1) continue; // annotatsiya

    if (tparams.has(w) && !afterDot && !call) { push(t, 'typeParameter'); continue; }

    // Kotlin nomli argument: `f(name = x)`
    if (kotlin && t.scope.type === 'paren' && (isSym(prev, '(') || isSym(prev, ',')) && isSym(next, '=') && !isSym(next.next, '=')) {
      push(t, 'namedArgument');
      continue;
    }
    // Kotlin parametr e'loni: `fun load(id: Int)` — oddiy rang
    if (kotlin && !t.decl && t.scope.type === 'paren' && (isSym(prev, '(') || isSym(prev, ',')) && isSym(next, ':')) continue;

    if (call) {
      if (!afterDot && t.decl) continue;
      // Java metod e'loni (`static String describe(`) — TextMate rangi (ko'k)
      if (!kotlin && !afterDot && prev && (prev.kind === 'id' && !KW.has(prev.word) || isSym(prev, '>') || isSym(prev, ']') ||
        (prev.kind === 'id' && /^(void|int|long|short|byte|char|float|double|boolean)$/.test(prev.word)))) {
        if (staticMethods.has(w)) push(t, 'method', M.static | M.declaration);
        continue;
      }
      if (kotlin) {
        const prevWord = prev && prev.kind === 'id' ? prev.word : '';
        if (prevWord === 'fun') continue;
        // `fun String.shout()` — e'lon (qabul qiluvchi tipi bilan)
        if (afterDot && qualifier && qualifier.prev && qualifier.prev.kind === 'id' && qualifier.prev.word === 'fun') continue;
        if ((afterDot && (KOTLIN_EXTENSIONS.has(w) || fileExtensions.has(w))) || (!afterDot && fileExtensions.has(w) && isSym(next, '('))) {
          push(t, 'function', M.extension);
        } else if (!afterDot && (KOTLIN_TOPLEVEL.has(w) || fileTopFunctions.has(w)) && !props.has(w)) {
          push(t, 'function', M.static);
        }
      } else if (afterDot && qualifier && qualifier.kind === 'id' && isUpper(qualifier.word) && !isConstName(qualifier.word)) {
        push(t, 'method', M.static);
      } else if (!afterDot && staticMethods.has(w)) {
        push(t, 'method', M.static);
      }
      continue;
    }
    // Kotlin infix: `0 until n`, `a to b`
    if (kotlin && !afterDot && KOTLIN_INFIX.has(w) && prev && (prev.kind === 'id' || /[\w)\]"]/.test(prev.c || '')) && next && (next.kind === 'id' || /[\w("'-]/.test(next.c || ''))) {
      if (!(prev.kind === 'id' && KW.has(prev.word))) { push(t, 'function', M.extension); continue; }
    }

    if (afterDot) {
      if (!qualifier) continue;
      const q = qualifier.kind === 'id' ? qualifier.word : '';
      // R.layout.activity_main — tur (layout) oddiy, nom statik konstanta
      if (q === 'R') continue;
      const qq = qualifier.prev && isSym(qualifier.prev, '.') && qualifier.prev.prev && qualifier.prev.prev.kind === 'id' ? qualifier.prev.prev.word : '';
      if (qq === 'R') { push(t, 'property', M.static | M.readonly); continue; }
      if (q === 'this' || q === 'it' || /^[a-z_]/.test(q) || isSym(qualifier, ')') || isSym(qualifier, ']') || q === '') {
        if (/^[a-z_]/.test(w) || props.has(w)) {
          const p = props.get(w);
          push(t, 'property', p && p.mutable ? M.mutable : 0);
        } else if (isConstName(w)) push(t, 'property', M.static | M.readonly);
        continue;
      }
      if (isUpper(q)) {
        // Type.FIELD, Kind.ADMIN, System.out
        if (isConstName(w) || /^[a-z]/.test(w)) push(t, 'property', M.static | M.readonly);
        continue;
      }
      continue;
    }
    // oddiy nom: maydon/xossa (mahalliy nom bilan yopilmagan bo'lsa)
    const p = props.get(w);
    const local = shadowed(t, w) || exprParams.some((e) => e.name === w && k > e.from && k < e.from + 200);
    if (p && (t.decl === 'property' || !local)) {
      let mods = p.static ? M.static : 0;
      if (p.readonly) mods |= M.readonly;
      if (kotlin && p.mutable) mods |= M.mutable;
      push(t, 'property', mods);
      continue;
    }
    if (kotlin) {
      const f = (function find(s) { for (; s; s = s.parent) if (s.mutableLocals && s.mutableLocals.has(w)) return true; return false; })(t.scope);
      if (f) { push(t, 'variable', M.mutable); continue; }
      if (t.template) { push(t, 'variable'); continue; }
    }
  }
  for (const r of docRefs) {
    const p = posOf(text, r.offset);
    out.push({ line: p.line, col: p.col, length: r.length, type: T.commentReference, modifiers: 0 });
  }
  out.sort((a, b) => a.line - b.line || a.col - b.col);
  // bir joyda ikki token bo'lmasin
  return out.filter((t, i) => i === 0 || !(out[i - 1].line === t.line && out[i - 1].col + out[i - 1].length > t.col));
}

// xmlTokens — `xmlns:android` dagi `xmlns` (matn rangi) va prefiks (namespace).
function xmlTokens(text) {
  const out = [];
  for (const m of text.matchAll(/\bxmlns:([A-Za-z_][\w.-]*)\s*=/g)) {
    const p = posOf(text, m.index);
    out.push({ line: p.line, col: p.col, length: 5, type: T.variable, modifiers: 0 });
    out.push({ line: p.line, col: p.col + 6, length: m[1].length, type: T.namespace, modifiers: 0 });
  }
  return out;
}

// propertiesTokens — gradle.properties, local.properties: qiymat satr rangida (Android Studio PROPERTIES), kalit —
// TextMate (ini) grammatikasidan. ini grammatikasi qiymatdagi `=` dan keyingisini ham kalit deb oladi — qiymat butunligicha.
function propertiesTokens(text) {
  const out = [];
  text.split('\n').forEach((ln, line) => {
    if (/^\s*[#!]/.test(ln)) return;
    const m = /^(\s*(?:\\.|[^=:\s\\])+\s*[=:]\s*)(.*?)\s*$/.exec(ln);
    if (m && m[2]) out.push({ line, col: m[1].length, length: m[2].length, type: T.string, modifiers: 0 });
  });
  return out;
}

const legend = { types: TYPES, modifiers: MODIFIERS };

function register() {
  const vscode = require('vscode');
  const lg = new vscode.SemanticTokensLegend(TYPES, MODIFIERS);
  const provider = {
    provideDocumentSemanticTokens(document) {
      const builder = new vscode.SemanticTokensBuilder(lg);
      for (const t of semanticTokens(document.getText(), document.languageId, document.uri.path)) builder.push(t.line, t.col, t.length, t.type, t.modifiers);
      return builder.build();
    },
  };
  return require('./semantic-exclusive').registerExclusive(vscode, ['java', 'kotlin', 'xml', 'properties'], provider, lg);
}

module.exports = { register, semanticTokens, legend };

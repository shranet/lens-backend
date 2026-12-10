// Diff ranglari GoLand dagidek (Islands Dark: DIFF_MODIFIED / DIFF_INSERTED / DIFF_DELETED). VS Code diff i faqat
// "o'chirilgan" va "qo'shilgan" qatorni biladi, GoLand esa o'zgargan qatorni (eski va yangi juft) ko'k rangda, ichidagi
// o'zgargan so'zlarni to'qroq ko'kda ko'rsatadi; sof qo'shilgan qator yashil, sof o'chirilgan — kulrang. Shuning uchun
// ochiq diff ning ikki tomoni (asl va o'zgargan matn) shu yerda solishtiriladi: o'zgargan juftlarga ko'k qator va so'z
// fonlari, sof qo'shilgan qatorlarga yashil fon qo'yiladi. Sof o'chirilgan qatorlar — mavzudagi VS Code rangi
// (`diffEditor.removedLineBackground`, mobil inline diff dagi o'chirilgan qatorlar ham shu rangda). Cheklov: VS Code o'z
// qator fonini kengaytma bezagi ustidan chizadi (bezaklar klass nomi bo'yicha tartiblanadi), shuning uchun chap
// tomondagi o'zgargan qator foni kulrang qoladi — o'zgargan so'zlar ikki tomonda ham ko'k.
'use strict';
const vscode = require('vscode');

// GoLand: DIFF_MODIFIED #385570 — qator foni uning 40% i (#191A1C ustida), o'zgargan so'zlar — to'liq rang.
const MODIFIED_LINE = '#25323E';
const MODIFIED_WORD = '#385570';
// GoLand: DIFF_INSERTED (sof qo'shilgan qator).
const INSERTED_LINE = '#294436';
// Juft deb hisoblash chegarasi (so'zlar o'xshashligi 0..1) va DP hajmi chegarasi.
const PAIR_SIMILARITY = 0.3;
const MAX_PAIR_CELLS = 40000;
const MAX_LINES = 20000;

const TOKEN = /\w+|\s+|[^\w\s]/g;

// diffLines — Myers (O(ND)) qator diff i: [{op: '=', a, b}] / [{op: '-', a}] / [{op: '+', b}] ketma-ketligi.
function diffLines(a, b) {
  const n = a.length;
  const m = b.length;
  const max = n + m;
  const v = new Int32Array(2 * max + 2);
  const trace = [];
  let found = false;
  for (let d = 0; d <= max && !found; d++) {
    trace.push(v.slice());
    for (let k = -d; k <= d; k += 2) {
      let x;
      if (k === -d || (k !== d && v[max + k - 1] < v[max + k + 1])) x = v[max + k + 1];
      else x = v[max + k - 1] + 1;
      let y = x - k;
      while (x < n && y < m && a[x] === b[y]) { x++; y++; }
      v[max + k] = x;
      if (x >= n && y >= m) { found = true; break; }
    }
  }
  const ops = [];
  let x = n;
  let y = m;
  for (let d = trace.length - 1; d >= 0; d--) {
    const vv = trace[d];
    const k = x - y;
    let prevK;
    if (k === -d || (k !== d && vv[max + k - 1] < vv[max + k + 1])) prevK = k + 1;
    else prevK = k - 1;
    const prevX = vv[max + prevK];
    const prevY = prevX - prevK;
    while (x > prevX && y > prevY) { x--; y--; ops.push({ op: '=', a: x, b: y }); }
    if (d > 0) {
      if (x === prevX) { y--; ops.push({ op: '+', b: y }); } else { x--; ops.push({ op: '-', a: x }); }
    }
  }
  return ops.reverse();
}

// tokenLcs — ikki token ro'yxatining umumiy qismi: har tomonda mos kelgan tokenlar belgisi.
function tokenLcs(ta, tb) {
  const n = ta.length;
  const m = tb.length;
  const dp = Array.from({ length: n + 1 }, () => new Uint16Array(m + 1));
  for (let i = n - 1; i >= 0; i--) {
    for (let j = m - 1; j >= 0; j--) dp[i][j] = ta[i] === tb[j] ? dp[i + 1][j + 1] + 1 : Math.max(dp[i + 1][j], dp[i][j + 1]);
  }
  const ka = new Uint8Array(n);
  const kb = new Uint8Array(m);
  let i = 0;
  let j = 0;
  while (i < n && j < m) {
    if (ta[i] === tb[j]) { ka[i] = 1; kb[j] = 1; i++; j++; } else if (dp[i + 1][j] >= dp[i][j + 1]) i++; else j++;
  }
  return { ka, kb, common: dp[0][0] };
}

const tokens = (s) => s.match(TOKEN) || [];

function similarity(a, b) {
  const ta = tokens(a.trim());
  const tb = tokens(b.trim());
  if (!ta.length && !tb.length) return 1;
  if (ta.length * tb.length > 250000) return a.trim() === b.trim() ? 1 : 0;
  return (2 * tokenLcs(ta, tb).common) / (ta.length + tb.length);
}

// pairHunk — o'chirilgan va qo'shilgan qatorlarni tartibni saqlab juftlash (o'xshashlik yig'indisi eng katta).
function pairHunk(dels, ins, a, b) {
  if (!dels.length || !ins.length) return [];
  if (dels.length * ins.length > MAX_PAIR_CELLS) {
    const out = [];
    for (let k = 0; k < Math.min(dels.length, ins.length); k++) out.push([dels[k], ins[k]]);
    return out;
  }
  const n = dels.length;
  const m = ins.length;
  const sim = dels.map((d) => ins.map((i) => similarity(a[d], b[i])));
  const dp = Array.from({ length: n + 1 }, () => new Float64Array(m + 1));
  for (let i = n - 1; i >= 0; i--) {
    for (let j = m - 1; j >= 0; j--) {
      const s = sim[i][j] >= PAIR_SIMILARITY ? dp[i + 1][j + 1] + sim[i][j] : -1;
      dp[i][j] = Math.max(s, dp[i + 1][j], dp[i][j + 1]);
    }
  }
  const out = [];
  let i = 0;
  let j = 0;
  while (i < n && j < m) {
    if (sim[i][j] >= PAIR_SIMILARITY && dp[i][j] === dp[i + 1][j + 1] + sim[i][j]) { out.push([dels[i], ins[j]]); i++; j++; } else if (dp[i + 1][j] >= dp[i][j + 1]) i++; else j++;
  }
  return out;
}

// wordRanges — juft qatorlarda o'zgargan so'zlar oralig'i [boshi, oxiri] (har tomon uchun; bo'shliqlar chetlardan olinadi).
function wordRanges(la, lb) {
  const ta = tokens(la);
  const tb = tokens(lb);
  if (ta.length * tb.length > 250000) return { a: [[0, la.length]], b: [[0, lb.length]] };
  const { ka, kb } = tokenLcs(ta, tb);
  // bo'shliq bilan ajralgan ketma-ket o'zgargan tokenlar bitta oraliq
  const ranges = (toks, keep) => {
    const out = [];
    let pos = 0;
    let open = null;
    toks.forEach((t, k) => {
      const end = pos + t.length;
      if (/\S/.test(t)) {
        if (keep[k]) open = null;
        else if (open) open[1] = end;
        else { open = [pos, end]; out.push(open); }
      }
      pos = end;
    });
    return out;
  };
  return { a: ranges(ta, ka), b: ranges(tb, kb) };
}

// diffColors — asl (a) va o'zgargan (b) qatorlar uchun ko'k qator va so'z oraliqlari.
function diffColors(a, b) {
  const res = { a: { lines: [], words: [] }, b: { lines: [], words: [], inserted: [] } };
  if (a.length > MAX_LINES || b.length > MAX_LINES) return res;
  const ops = diffLines(a, b);
  let dels = [];
  let ins = [];
  const flush = () => {
    const pairs = pairHunk(dels, ins, a, b);
    const paired = new Set(pairs.map((p) => p[1]));
    for (const y of ins) if (!paired.has(y)) res.b.inserted.push(y);
    for (const [x, y] of pairs) {
      res.a.lines.push(x);
      res.b.lines.push(y);
      const w = wordRanges(a[x], b[y]);
      for (const [s, e] of w.a) res.a.words.push([x, s, e]);
      for (const [s, e] of w.b) res.b.words.push([y, s, e]);
    }
    dels = [];
    ins = [];
  };
  for (const o of ops) {
    if (o.op === '=') flush();
    else if (o.op === '-') dels.push(o.a);
    else ins.push(o.b);
  }
  flush();
  return res;
}

function register() {
  const line = vscode.window.createTextEditorDecorationType({ isWholeLine: true, backgroundColor: MODIFIED_LINE });
  const word = vscode.window.createTextEditorDecorationType({ backgroundColor: MODIFIED_WORD });
  const inserted = vscode.window.createTextEditorDecorationType({ isWholeLine: true, backgroundColor: INSERTED_LINE });
  let timer;
  const apply = async () => {
    const editors = vscode.window.visibleTextEditors;
    const byUri = new Map(editors.map((e) => [e.document.uri.toString(), e]));
    const done = new Set();
    for (const group of vscode.window.tabGroups.all) {
      for (const tab of group.tabs) {
        if (!(tab.input instanceof vscode.TabInputTextDiff)) continue;
        const ea = byUri.get(tab.input.original.toString());
        const eb = byUri.get(tab.input.modified.toString());
        if (!eb) continue;
        // inline (mobil) diff da asl tomon muharriri yo'q — hujjat o'zi ochiladi
        let docA = ea && ea.document;
        if (!docA) {
          try { docA = await vscode.workspace.openTextDocument(tab.input.original); } catch (e) { continue; }
        }
        const a = docA.getText().split(/\r?\n/);
        const c = diffColors(a, eb.document.getText().split(/\r?\n/));
        const set = (ed, side) => {
          ed.setDecorations(line, side.lines.map((l) => new vscode.Range(l, 0, l, 0)));
          ed.setDecorations(inserted, (side.inserted || []).map((l) => new vscode.Range(l, 0, l, 0)));
          ed.setDecorations(word, side.words.map(([l, s, e]) => new vscode.Range(l, s, l, e)));
          done.add(ed);
        };
        if (ea) set(ea, c.a);
        set(eb, c.b);
      }
    }
    for (const ed of editors) {
      if (!done.has(ed)) for (const d of [line, word, inserted]) ed.setDecorations(d, []);
    }
  };
  const schedule = () => { clearTimeout(timer); timer = setTimeout(() => apply().catch(() => {}), 250); };
  schedule();
  return vscode.Disposable.from(line, word, inserted,
    vscode.window.onDidChangeVisibleTextEditors(schedule),
    vscode.window.tabGroups.onDidChangeTabs(schedule),
    vscode.workspace.onDidChangeTextDocument((e) => { if (vscode.window.visibleTextEditors.some((ed) => ed.document === e.document)) schedule(); }),
    { dispose: () => clearTimeout(timer) });
}

module.exports = { register, diffLines, diffColors, wordRanges, pairHunk };

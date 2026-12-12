// lens dev konteyneri brauzer IDE si (lens-docs/38-devcontainer.md, 19-qaror).
// 1) "Commit" oynasi — JetBrains dagi Commit tool window kabi: faqat özgarişi bor repolar (toza repo körinmaydi),
//    repo → fayllar; fayl bosilsa HEAD ↔ işçi nusxa diff; belgilangan fayllar commit qilinadi (index ga qaralmaydi).
//    Status bar dagi "Özgarişlar (N)" tugmasi oynani oçadi/yopadi; diff da — oldingi/keyingi özgargan fayl.
//    Sarlavhadagi köz tugmasi test fayllarni yaşiradi (test-paths.js): yaşirilgan, lekin belgilangan test ham
//    commit ga kiradi — commit oynasi sarlavhasida soni körinadi.
// 2) "Mobil rejim" — telefon ekraniga mos sozlamalar (status bar tugmasi); qayta bosilsa oldingi qiymatlar qaytadi.
// 3) Go semantik ranglari GoLand dagidek: paket, konstanta, qabul qiluvçi, izohdagi nom (go-packages.js).
// 4) Diff ranglari GoLand dagidek: özgargan qator va sözlar kök (diff-colors.js).
// 5) Explorer dagi "Android" körinişi (Android Studio dagidek) va Java/Kotlin semantik ranglari (android-view.js,
//    android-semantic.js); Python içki nomlari PyCharm dagidek (python-semantic.js).
// 6) Taşqaridan qilingan özgarişlar (bindfs — inotify yöq): fokusda git holati va Explorer yangilanadi (external-sync.js).
'use strict';
const vscode = require('vscode');
const path = require('path');
const goPackages = require('./go-packages');
const diffColors = require('./diff-colors');
const externalSync = require('./external-sync');
const androidView = require('./android-view');
const androidSemantic = require('./android-semantic');
const pythonSemantic = require('./python-semantic');
const { isTestPath } = require('./test-paths');

// git API Status (vscode.git extensions/git/src/api/git.d.ts).
const Status = {
  INDEX_MODIFIED: 0, INDEX_ADDED: 1, INDEX_DELETED: 2, INDEX_RENAMED: 3, INDEX_COPIED: 4,
  MODIFIED: 5, DELETED: 6, UNTRACKED: 7, IGNORED: 8, INTENT_TO_ADD: 9, INTENT_TO_RENAME: 10, TYPE_CHANGED: 11,
};
// Rollback faqat şu holatlarda: fayl HEAD dagi holatiga qaytadi. Yangi, nomi özgargan va ziddiyatli fayllar —
// yöq (rollback ularni öçirib yuborişi mumkin edi).
const ROLLBACK = new Set([Status.INDEX_MODIFIED, Status.INDEX_DELETED, Status.MODIFIED, Status.DELETED, Status.TYPE_CHANGED]);
const ADDED = new Set([Status.INDEX_ADDED, Status.UNTRACKED, Status.INTENT_TO_ADD, Status.INDEX_COPIED]);
const DELETED = new Set([Status.INDEX_DELETED, Status.DELETED]);
const REFRESH_DELAY_MS = 200;
// HIDE_TESTS_KEY — "testlarni yaşiriş" holati globalState da (brauzerda): telefon va kompyuterda alohida.
const HIDE_TESTS_KEY = 'lens.changes.hideTests';

// MOBILE — telefon uçun sozlamalar. Sozlamalar konteyner user ida (telefon va kompyuter uçun bitta), extension
// globalState esa brauzerda — şuning uçun holat sozlamalarning özidan aniqlanadi, oldingi qiymatlar — konteynerdagi
// faylda (globalStorageUri, server tomonda).
// Activity bar çapda qoladi: tepada (yon panel içida) bölsa, panel yopilganda ikonkalar ham yöqolardi.
// Diff da qator öralmaydi va şrift kiçik — ekranga köproq kod siğadi.
const MOBILE = {
  'workbench.activityBar.location': 'default',
  'workbench.editor.showTabs': 'single',
  'workbench.layoutControl.enabled': false,
  'window.menuBarVisibility': 'compact',
  'breadcrumbs.enabled': false,
  'editor.wordWrap': 'on',
  'editor.folding': false,
  'editor.glyphMargin': false,
  'editor.stickyScroll.enabled': false,
  'editor.fontSize': 12,
  'editor.hover.delay': 1500,
  'diffEditor.wordWrap': 'off',
  'diffEditor.renderSideBySide': false,
  'diffEditor.renderMarginRevertIcon': false,
  'scm.defaultViewMode': 'list',
};
// LEGACY_MOBILE — mobil rejimning oldingi versiyasi qiymatlari: "oldingi qiymat" sifatida saqlanmaydi (öçirilganda
// standartga qaytadi).
const LEGACY_MOBILE = { 'workbench.activityBar.location': 'top', 'editor.fontSize': 14, 'diffEditor.wordWrap': 'on' };
const MOBILE_PREVIOUS_FILE = 'mobile-previous.json';

async function activate(context) {
  const changes = new ChangesProvider(context.globalState);
  const view = vscode.window.createTreeView('lens.changes', { treeDataProvider: changes, manageCheckboxStateManually: true });
  changes.view = view;
  const mobile = new MobileMode(context);
  context.subscriptions.push(
    view,
    view.onDidChangeCheckboxState((e) => changes.setChecked(e.items)),
    vscode.commands.registerCommand('lens.changes.refresh', () => changes.refresh()),
    vscode.commands.registerCommand('lens.changes.open', (f) => openDiff(changes, f, mobile.on)),
    vscode.commands.registerCommand('lens.changes.next', () => openSibling(changes, 1, mobile.on)),
    vscode.commands.registerCommand('lens.changes.previous', () => openSibling(changes, -1, mobile.on)),
    vscode.commands.registerCommand('lens.changes.toggleView', () => toggleView(view)),
    vscode.commands.registerCommand('lens.changes.hideTests', () => changes.setHideTests(true)),
    vscode.commands.registerCommand('lens.changes.showTests', () => changes.setHideTests(false)),
    vscode.commands.registerCommand('lens.changes.openFile', (f) => vscode.commands.executeCommand('vscode.open', f.uri)),
    vscode.commands.registerCommand('lens.changes.diffAll', (r) => diffAll(changes.api, r)),
    vscode.commands.registerCommand('lens.changes.rollback', (f) => rollback(f)),
    vscode.commands.registerCommand('lens.changes.commit', (r) => commit(changes, r)),
    // Git Log — VS Code ning öz grafigi (daraxt; webview siz — http da ham işlaydi).
    vscode.commands.registerCommand('lens.changes.log', () => vscode.commands.executeCommand('workbench.scm.history.focus')),
    // Kutilmaydi: tugma darhol javob beradi, sozlamalar fonda yoziladi.
    vscode.commands.registerCommand('lens.mobile.toggle', () => {
      mobile.toggle();
    }),
    mobile,
    changes.statusItem,
    goPackages.register(),
    diffColors.register(),
    externalSync.register(),
    androidView.register(),
    androidSemantic.register(),
    pythonSemantic.register(),
  );
  if (mobile.on) {
    vscode.commands.executeCommand('workbench.view.extension.lens-commit'); // telefonda birinçi ekran — özgarişlar
  }
  // Restricted Mode da git öçiq: papkaga işonilgaç git kengaytmasi biroz keyin yoqiladi (extensions.onDidChange) —
  // şunda ulanadi (oyna qayta yuklanmaydi).
  const connect = () => changes.connect(context).catch(() => undefined);
  context.subscriptions.push(vscode.workspace.onDidGrantWorkspaceTrust(connect), vscode.extensions.onDidChange(connect));
  await connect();
}

// --- Commit oynasi --------------------------------------------------------------------------------------------------

class ChangesProvider {
  constructor(state) {
    this.state = state;
    this.hideTests = state.get(HIDE_TESTS_KEY, false);
    this.api = undefined; // git API (vscode.git, getAPI(1))
    this.emitter = new vscode.EventEmitter();
    this.onDidChangeTreeData = this.emitter.event;
    this.watched = new Map(); // repo → state obunasi
    // checked — user özgartirgan belgilar (fayl yöli → bool); qolganlari standart: kuzatilgan fayl — belgilangan,
    // yangi (untracked) — yöq (JetBrains dagi "Unversioned Files" kabi).
    this.checked = new Map();
    this.timer = undefined;
    this.current = undefined; // diff da oçilgan fayl yöli (oldingi/keyingi fayl uçun)
    // statusItem — "Özgarişlar (N)": oynani oçadi/yopadi (telefonda yon panel yopiq bölganda ham körinadi).
    this.statusItem = vscode.window.createStatusBarItem(vscode.StatusBarAlignment.Left, 1001);
    this.statusItem.command = 'lens.changes.toggleView';
    this.updateBadge();
  }

  // allFiles — oynada körinadigan özgargan fayllar, oynadagi tartibda.
  allFiles() {
    return this.repos().flatMap((r) => r.files);
  }

  async connect(context) {
    const gitExt = vscode.extensions.getExtension('vscode.git');
    if (!gitExt || this.api || this.connecting || !vscode.workspace.isTrusted) {
      return;
    }
    this.connecting = true;
    try {
      this.api = (await gitExt.activate()).getAPI(1);
    } finally {
      this.connecting = false;
    }
    const add = (repo) => {
      if (!this.watched.has(repo)) {
        this.watched.set(repo, repo.state.onDidChange(() => this.refresh()));
      }
      this.refresh();
    };
    this.api.repositories.forEach(add);
    context.subscriptions.push(
      this.api.onDidOpenRepository(add),
      this.api.onDidCloseRepository((repo) => {
        const sub = this.watched.get(repo);
        if (sub) {
          sub.dispose();
          this.watched.delete(repo);
        }
        this.refresh();
      }),
      { dispose: () => this.watched.forEach((sub) => sub.dispose()) },
    );
  }

  refresh() {
    clearTimeout(this.timer);
    this.timer = setTimeout(() => {
      this.emitter.fire();
      this.updateBadge();
    }, REFRESH_DELAY_MS);
  }

  // repos — faqat özgarişi bor repolar, nomi böyiça. all — hamma özgargan fayllar (commit şundan oladi),
  // files — oynada körinadiganlari (testlar yaşirilgan bölsa — ularsiz).
  repos() {
    if (!this.api) {
      return [];
    }
    return this.api.repositories
      .map((repo) => {
        const all = filesOf(repo);
        return { repo, all, files: this.hideTests ? all.filter((f) => !f.test) : all };
      })
      .filter((r) => r.all.length > 0)
      .sort((a, b) => repoName(a.repo).localeCompare(repoName(b.repo)));
  }

  setHideTests(on) {
    this.hideTests = on;
    this.state.update(HIDE_TESTS_KEY, on);
    this.emitter.fire();
    this.updateBadge();
  }

  updateBadge() {
    const repos = this.repos();
    const shown = repos.reduce((n, r) => n + r.files.length, 0);
    const hidden = repos.reduce((n, r) => n + r.all.length, 0) - shown;
    const extra = hidden > 0 ? ` (+${hidden} test)` : '';
    this.statusItem.text = `$(git-commit) ${shown}${extra}`;
    this.statusItem.tooltip = `Özgarişlar: ${shown} ta fayl${extra} — Commit oynasini oçiş/yopiş`;
    this.statusItem.show();
    vscode.commands.executeCommand('setContext', 'lens.changes.count', shown);
    vscode.commands.executeCommand('setContext', HIDE_TESTS_KEY, this.hideTests);
    if (this.view) {
      this.view.badge = shown > 0 ? { value: shown, tooltip: `${shown} ta özgargan fayl${extra}` } : undefined;
      this.view.description = hidden > 0 ? `+${hidden} test yaşirilgan` : undefined;
    }
  }

  isChecked(file) {
    const v = this.checked.get(file.uri.fsPath);
    return v === undefined ? !file.untracked : v;
  }

  setChecked(items) {
    for (const [item, state] of items) {
      const on = state === vscode.TreeItemCheckboxState.Checked;
      const files = item.kind === 'repo' ? boxFiles(item) : [item];
      files.forEach((f) => this.checked.set(f.uri.fsPath, on));
    }
    this.emitter.fire();
  }

  getChildren(el) {
    if (!el) {
      return this.repos().map((r) => ({ kind: 'repo', repo: r.repo, files: r.files, all: r.all }));
    }
    return el.kind === 'repo' ? el.files : [];
  }

  getTreeItem(el) {
    const box = (on) => (on ? vscode.TreeItemCheckboxState.Checked : vscode.TreeItemCheckboxState.Unchecked);
    if (el.kind === 'repo') {
      const state = el.files.length > 0 ? vscode.TreeItemCollapsibleState.Expanded : vscode.TreeItemCollapsibleState.None;
      const item = new vscode.TreeItem(repoName(el.repo), state);
      const branch = el.repo.state.HEAD && el.repo.state.HEAD.name;
      const hidden = el.all.length - el.files.length;
      item.description = `${branch || 'detached'} · ${el.files.length}` + (hidden > 0 ? ` (+${hidden} test)` : '');
      item.iconPath = new vscode.ThemeIcon('repo');
      item.contextValue = 'repo';
      item.checkboxState = box(boxFiles(el).every((f) => this.isChecked(f)));
      item.id = 'repo:' + el.repo.rootUri.fsPath;
      return item;
    }
    const item = new vscode.TreeItem(el.uri, vscode.TreeItemCollapsibleState.None);
    item.label = path.basename(el.uri.fsPath);
    const dir = path.dirname(path.relative(el.repo.rootUri.fsPath, el.uri.fsPath));
    item.description = dir === '.' ? '' : dir;
    item.tooltip = path.relative(el.repo.rootUri.fsPath, el.uri.fsPath);
    item.contextValue = el.rollback ? 'file-tracked' : 'file';
    item.checkboxState = box(this.isChecked(el));
    item.command = { command: 'lens.changes.open', title: 'Diff', arguments: [el] };
    item.id = 'file:' + el.uri.fsPath;
    return item;
  }
}

// boxFiles — repo belgisi ta'sir qiladigan fayllar: körinadiganlari; hammasi yaşirilgan test bölsa — öşalar
// (aks holda repo belgisi heç narsani özgartirmasdi).
function boxFiles(r) {
  return r.files.length > 0 ? r.files : r.all;
}

// filesOf — repo dagi özgargan fayllar (index + işçi nusxa + yangi + ziddiyat), bitta fayl bir marta.
function filesOf(repo) {
  const byPath = new Map();
  const s = repo.state;
  const all = [].concat(s.mergeChanges || [], s.indexChanges || [], s.workingTreeChanges || [], s.untrackedChanges || []);
  for (const ch of all) {
    const key = ch.uri.fsPath;
    const prev = byPath.get(key);
    const f = prev || { kind: 'file', repo, uri: ch.uri, originalUri: ch.originalUri, statuses: [] };
    f.statuses.push(ch.status);
    byPath.set(key, f);
  }
  const files = [...byPath.values()];
  for (const f of files) {
    f.untracked = f.statuses.every((st) => st === Status.UNTRACKED);
    f.added = f.statuses.some((st) => ADDED.has(st));
    f.deleted = f.statuses.some((st) => DELETED.has(st)) && !f.added;
    f.rollback = f.statuses.every((st) => ROLLBACK.has(st));
    f.test = isTestPath(path.relative(repo.rootUri.fsPath, f.uri.fsPath).split(path.sep).join('/'));
  }
  return files.sort((a, b) => a.uri.fsPath.localeCompare(b.uri.fsPath));
}

function repoName(repo) {
  const folder = vscode.workspace.getWorkspaceFolder(repo.rootUri);
  const rel = folder ? path.relative(folder.uri.fsPath, repo.rootUri.fsPath) : '';
  return rel || path.basename(repo.rootUri.fsPath);
}

// openDiff — JetBrains kabi: çapda HEAD, öngda işçi nusxa (index alohida körsatilmaydi). Mobil rejimda yon panel
// yopiladi — diff butun ekranda; röyxatga qaytiş — Commit ikonkasi.
async function openDiff(changes, f, mobile) {
  const api = changes.api;
  changes.current = f.uri.fsPath;
  const name = path.basename(f.uri.fsPath);
  const head = api.toGitUri(f.originalUri || f.uri, 'HEAD');
  if (f.added) {
    await vscode.commands.executeCommand('vscode.open', f.uri);
  } else if (f.deleted) {
    await vscode.commands.executeCommand('vscode.open', head);
  } else {
    await vscode.commands.executeCommand('vscode.diff', head, f.uri, `${name} (HEAD ↔ işçi nusxa)`);
  }
  if (mobile) {
    await vscode.commands.executeCommand('workbench.action.closeSidebar');
  }
}

// openSibling — JetBrains diff dagi "keyingi/oldingi fayl" (oxiridan boşiga aylanadi).
function openSibling(changes, step, mobile) {
  const files = changes.allFiles();
  if (files.length === 0) {
    return;
  }
  const i = files.findIndex((f) => f.uri.fsPath === changes.current);
  const next = i < 0 ? (step > 0 ? 0 : files.length - 1) : (i + step + files.length) % files.length;
  return openDiff(changes, files[next], mobile);
}

// toggleView — Commit oynasi körinib turgan bölsa yon panel yopiladi, aks holda oyna oçiladi.
function toggleView(view) {
  return vscode.commands.executeCommand(view.visible ? 'workbench.action.closeSidebar' : 'workbench.view.extension.lens-commit');
}

function diffAll(api, r) {
  const files = r.files.filter((f) => !f.added && !f.deleted);
  if (files.length === 0) {
    return;
  }
  const resources = files.map((f) => [f.uri, api.toGitUri(f.originalUri || f.uri, 'HEAD'), f.uri]);
  return vscode.commands.executeCommand('vscode.changes', `${repoName(r.repo)}: özgarişlar`, resources);
}

async function rollback(f) {
  const rel = path.relative(f.repo.rootUri.fsPath, f.uri.fsPath);
  const ok = await vscode.window.showWarningMessage(`${rel} HEAD dagi holatiga qaytarilsinmi? Özgarişlar yöqoladi.`,
    { modal: true }, 'Rollback');
  if (ok !== 'Rollback') {
    return;
  }
  try {
    await f.repo.revert([f.uri.fsPath]); // index dan
    await f.repo.clean([f.uri.fsPath]); // işçi nusxadan
  } catch (err) {
    vscode.window.showErrorMessage(`Rollback bölmadi: ${gitReason(err)}`);
  }
}

// commit — belgilangan fayllar commit qilinadi: belgilanmaganlari index dan çiqariladi (mazmuni özgarmaydi),
// belgilanganlari qöşiladi. Push — alohida (status bar dagi sinxronlaş yoki Git Graph).
async function commit(changes, r) {
  const target = r || changes.repos()[0];
  if (!target) {
    return;
  }
  // Yaşirilgan testlar ham olinadi (belgisi saqlanadi) — sarlavhada soni aytiladi, körmasdan commit bölmasin.
  const picked = target.all.filter((f) => changes.isChecked(f));
  if (picked.length === 0) {
    vscode.window.showInformationMessage('Commit uçun fayl belgilanmagan.');
    return;
  }
  const hiddenPicked = picked.filter((f) => !target.files.includes(f)).length;
  const message = await vscode.window.showInputBox({
    title: `${repoName(target.repo)}: ${picked.length} ta fayl` +
      (hiddenPicked > 0 ? `, şundan ${hiddenPicked} tasi yaşirilgan test` : ''),
    prompt: 'Commit xabari',
    validateInput: (v) => (v.trim() ? undefined : "Xabar böş bölmasin"),
  });
  if (!message) {
    return;
  }
  const repo = target.repo;
  const pickedPaths = new Set(picked.map((f) => f.uri.fsPath));
  const staged = (repo.state.indexChanges || []).map((ch) => ch.uri.fsPath).filter((p) => !pickedPaths.has(p));
  try {
    if (staged.length > 0) {
      await repo.revert(staged);
    }
    await repo.add([...pickedPaths]);
    await repo.commit(message.trim());
    picked.forEach((f) => changes.checked.delete(f.uri.fsPath));
    vscode.window.showInformationMessage(`${repoName(repo)}: commit qilindi (${picked.length} ta fayl).`);
  } catch (err) {
    vscode.window.showErrorMessage(`Commit bölmadi: ${gitReason(err)}`);
  }
}

// gitReason — tuşunarli sabab: git API xatosi umumiy matn ("Failed to execute git") beradi, aniq sababi — gitErrorCode.
function gitReason(err) {
  const code = err && err.gitErrorCode;
  if (code === 'NoUserNameConfigured' || code === 'NoUserEmailConfigured') {
    return 'git da ism yoki email sozlanmagan. Terminalda: git config --global user.name "Ism" && ' +
      'git config --global user.email "email@misol.uz"';
  }
  const stderr = err && typeof err.stderr === 'string' ? err.stderr.trim() : '';
  const text = stderr || (err && err.message) || String(err);
  return code ? `${text} (${code})` : text;
}

// --- Mobil rejim ----------------------------------------------------------------------------------------------------

// MobileMode — holat sozlamalarning özidan (hamma mobil sozlama user darajasida mobil qiymatda); tugma darhol
// javob beradi (aylanuvçi belgi), sozlamalar fonda parallel yoziladi, yozilayotganda qayta bosiş e'tiborga olinmaydi.
class MobileMode {
  constructor(context) {
    this.context = context;
    this.busy = false;
    this.item = vscode.window.createStatusBarItem(vscode.StatusBarAlignment.Left, 1000);
    this.item.command = 'lens.mobile.toggle';
    this.on = this.read();
    this.show();
    this.sub = vscode.workspace.onDidChangeConfiguration((e) => {
      if (!this.busy && Object.keys(MOBILE).some((key) => e.affectsConfiguration(key))) {
        this.on = this.read(); // boşqa qurilmada almaştirilgan bölsa ham
        this.show();
      }
    });
  }

  read() {
    const conf = vscode.workspace.getConfiguration();
    return Object.keys(MOBILE).every((key) => {
      const v = conf.inspect(key);
      return v !== undefined && v.globalValue === MOBILE[key];
    });
  }

  show() {
    vscode.commands.executeCommand('setContext', 'lens.mobile', this.on);
    if (this.busy) {
      this.item.text = this.on ? '$(sync~spin) Mobil' : '$(sync~spin)';
      this.item.tooltip = 'Mobil rejim almaştirilmoqda…';
    } else {
      this.item.text = this.on ? '$(device-mobile) Mobil' : '$(device-desktop)';
      this.item.tooltip = this.on ? "Mobil rejim yoqilgan — bosing: öçiriş" : 'Mobil rejim (telefon ekrani uçun)';
    }
    this.item.show();
  }

  async toggle() {
    if (this.busy) {
      return;
    }
    this.busy = true;
    this.on = !this.on;
    this.show();
    if (this.on) {
      vscode.commands.executeCommand('workbench.view.extension.lens-commit');
    }
    try {
      await (this.on ? this.enable() : this.disable());
    } catch (err) {
      this.on = this.read();
      vscode.window.showErrorMessage(`Mobil rejim almaşmadi: ${err.message || err}`);
    } finally {
      this.busy = false;
      this.show();
    }
  }

  async enable() {
    const conf = vscode.workspace.getConfiguration();
    const saved = {};
    for (const key of Object.keys(MOBILE)) {
      const v = conf.inspect(key);
      const value = v ? v.globalValue : undefined;
      saved[key] = value === MOBILE[key] || value === LEGACY_MOBILE[key] ? undefined : value;
    }
    await vscode.workspace.fs.createDirectory(this.context.globalStorageUri);
    await vscode.workspace.fs.writeFile(this.file(), Buffer.from(JSON.stringify(saved)));
    await this.write(MOBILE);
  }

  async disable() {
    // Oldingi qiymatlar fayli yöq bölsa (boşqa versiyada yoqilgan) — mobil qiymatlar olib taşlanadi (standartga).
    const previous = await vscode.workspace.fs.readFile(this.file()).then((raw) => JSON.parse(Buffer.from(raw).toString()), () => ({}));
    await this.write(previous);
    await vscode.workspace.fs.delete(this.file()).then(undefined, () => undefined);
  }

  write(values) {
    const conf = vscode.workspace.getConfiguration();
    return Promise.all(Object.keys(MOBILE).map((key) => conf.update(key, values[key], vscode.ConfigurationTarget.Global)));
  }

  file() {
    return vscode.Uri.joinPath(this.context.globalStorageUri, MOBILE_PREVIOUS_FILE);
  }

  dispose() {
    this.sub.dispose();
    this.item.dispose();
  }
}

function deactivate() {}

module.exports = { activate, deactivate };

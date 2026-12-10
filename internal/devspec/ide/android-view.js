// Explorer dagi "Android" ko'rinishi — Android Studio dagi Project → Android kabi (lens-docs/38, 23-qaror): modullar
// bo'yicha manifests, kotlin+java (source set lar birlashgan, fayl yonida "(debug)"), res (tur bo'yicha, kvalifikatorlar
// bitta guruhda), assets va "Gradle Scripts". TreeView (webview emas — IDE http da). Tuzilma android-project.js da.
// Ko'rinish faqat Android moduli bo'lsa chiqadi (`lens.android` konteksti); fayllar o'zgarsa — qayta quriladi.
'use strict';
const vscode = require('vscode');
const project = require('./android-project');

const VIEW_ID = 'lens.android';
const REFRESH_DELAY_MS = 700;
const MAX_FILES = 50000;
const EXCLUDE = '**/{node_modules,build,.gradle,.git,.idea,.cxx,.kotlin,intermediates}/**';
// Ko'rinishga ta'sir qiladigan fayllar: src/ ichidagilar, Gradle skriptlari va sozlamalari.
const WATCH = '**/{src/**,*.gradle,*.gradle.kts,*.properties,*.toml,*.pro}';
const SCRIPT_TEXT_LIMIT = 512 * 1024;

class AndroidProvider {
  constructor() {
    this.roots = [];
    this.emitter = new vscode.EventEmitter();
    this.onDidChangeTreeData = this.emitter.event;
    this.timer = null;
    this.running = null;
  }

  getTreeItem(node) {
    const leaf = node.kind === 'file';
    const item = new vscode.TreeItem(node.label, leaf ? vscode.TreeItemCollapsibleState.None
      : node.kind === 'module' || node.expanded ? vscode.TreeItemCollapsibleState.Expanded : vscode.TreeItemCollapsibleState.Collapsed);
    item.id = node.treeId;
    item.description = node.description || undefined;
    const uri = node.uri;
    if (leaf) {
      item.resourceUri = uri;
      item.command = { command: 'vscode.open', title: 'Ochish', arguments: [uri] };
      item.tooltip = vscode.workspace.asRelativePath(uri);
      item.contextValue = 'file';
    } else if (node.kind === 'module') {
      item.iconPath = new vscode.ThemeIcon('folder-library');
      item.tooltip = node.path;
      item.contextValue = 'module';
    } else if (node.kind === 'package') {
      item.iconPath = new vscode.ThemeIcon('package');
      item.contextValue = 'folder';
    } else if (node.kind === 'resource') {
      // Bir nomli resurs (strings.xml (3)): ikonka — fayl turi bo'yicha (mavzudagi xml/png ikonkasi).
      item.resourceUri = uri;
      item.contextValue = 'resource';
    } else if (node.id === 'gradle') {
      item.iconPath = new vscode.ThemeIcon('tools');
    } else {
      // manifests, java, res, res turlari, assets papkalari — ikonka mavzusidagi papka (nomi bo'yicha).
      item.resourceUri = uri;
      item.iconPath = vscode.ThemeIcon.Folder;
      item.contextValue = 'folder';
    }
    return item;
  }

  getChildren(node) {
    return node ? node.children || [] : this.roots;
  }

  getParent(node) {
    return node.parent;
  }

  schedule() {
    clearTimeout(this.timer);
    this.timer = setTimeout(() => this.refresh(), REFRESH_DELAY_MS);
  }

  async refresh() {
    if (this.running) {
      this.again = true;
      return this.running;
    }
    this.running = this.build().catch((err) => console.error('lens android view:', err)).finally(() => {
      this.running = null;
      if (this.again) { this.again = false; this.schedule(); }
    });
    return this.running;
  }

  async build() {
    const folders = vscode.workspace.workspaceFolders || [];
    const roots = [];
    for (const folder of folders) {
      const uris = await vscode.workspace.findFiles(new vscode.RelativePattern(folder, '**/*'), EXCLUDE, MAX_FILES);
      const files = uris.map((u) => relative(folder.uri, u)).filter((f) => f != null);
      const texts = {};
      for (const f of files) {
        if (!/(^|\/)build\.gradle(\.kts)?$/.test(f)) continue;
        texts[f] = await readText(vscode.Uri.joinPath(folder.uri, f));
      }
      const tree = project.buildTree(files, texts, folder.name);
      const prefix = folders.length > 1 ? folder.name + '/' : '';
      for (const n of tree) {
        if (folders.length > 1 && n.kind === 'module') n.label = folder.name + ' › ' + n.label;
        roots.push(link(n, null, folder.uri, prefix));
      }
    }
    this.roots = roots;
    await vscode.commands.executeCommand('setContext', 'lens.android', roots.length > 0);
    this.emitter.fire();
  }
}

// link — tugmalarga ota, URI va barqaror id qo'shadi (yangilanganda ochiq tugmalar ochiqligicha qoladi).
function link(node, parent, root, prefix) {
  node.parent = parent;
  node.uri = node.path ? vscode.Uri.joinPath(root, node.path) : root;
  const key = node.kind === 'file' ? node.path : (node.id || node.label + ':' + (node.description || ''));
  node.treeId = (parent ? parent.treeId + '/' : 'android:' + prefix) + key;
  for (const c of node.children || []) link(c, node, root, prefix);
  return node;
}

function relative(base, uri) {
  const b = base.path.endsWith('/') ? base.path : base.path + '/';
  return uri.path.startsWith(b) ? uri.path.slice(b.length) : null;
}

async function readText(uri) {
  try {
    const stat = await vscode.workspace.fs.stat(uri);
    if (stat.size > SCRIPT_TEXT_LIMIT) return '';
    return Buffer.from(await vscode.workspace.fs.readFile(uri)).toString('utf8');
  } catch (e) {
    return '';
  }
}

function register() {
  const provider = new AndroidProvider();
  const view = vscode.window.createTreeView(VIEW_ID, { treeDataProvider: provider, showCollapseAll: true });
  const watcher = vscode.workspace.createFileSystemWatcher(WATCH);
  const schedule = () => provider.schedule();
  provider.refresh();
  return vscode.Disposable.from(
    view,
    watcher,
    watcher.onDidCreate(schedule),
    watcher.onDidDelete(schedule),
    // Mazmun o'zgarishi faqat Gradle skriptlari uchun muhim (flavor, sourceSets).
    watcher.onDidChange((uri) => { if (/\.gradle(\.kts)?$/.test(uri.path)) schedule(); }),
    vscode.workspace.onDidChangeWorkspaceFolders(schedule),
    vscode.commands.registerCommand('lens.android.refresh', () => provider.refresh()),
    vscode.commands.registerCommand('lens.android.reveal', (node) => {
      if (node && node.uri) vscode.commands.executeCommand('revealInExplorer', node.uri);
    }),
  );
}

module.exports = { register };

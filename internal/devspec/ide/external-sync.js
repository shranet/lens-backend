// /workspace — bindfs (FUSE) orqali ulangan proyekt papkasi: konteynerdan taşqarida (host, Claude sessiyasi, boşqa
// konteyner) qilingan özgarişlarga inotify hodisasi kelmaydi, şuning uçun VS Code ning git holati (Source Control,
// "Özgarişlar" oynasi) va Explorer öz-özidan yangilanmaydi. Oyna fokusga qaytganda darhol (git + Explorer), fokusda
// turganda har POLL_MS da (faqat git status) yangilanadi. Bir vaqtda bitta aylanma; oyna fokusda bölmasa — heç narsa.
'use strict';
const vscode = require('vscode');

const POLL_MS = 10000;

function register() {
  let busy = false;
  const sync = async (explorer) => {
    if (busy || !vscode.window.state.focused) {
      return;
    }
    busy = true;
    try {
      const git = vscode.extensions.getExtension('vscode.git');
      if (git && git.isActive) {
        for (const repo of git.exports.getAPI(1).repositories) {
          await repo.status().catch(() => undefined);
        }
      }
      if (explorer) {
        await vscode.commands.executeCommand('workbench.files.action.refreshFilesExplorer').then(undefined, () => undefined);
      }
    } finally {
      busy = false;
    }
  };
  const timer = setInterval(() => sync(false), POLL_MS);
  const sub = vscode.window.onDidChangeWindowState((s) => {
    if (s.focused) {
      sync(true);
    }
  });
  return {
    dispose() {
      clearInterval(timer);
      sub.dispose();
    },
  };
}

module.exports = { register };

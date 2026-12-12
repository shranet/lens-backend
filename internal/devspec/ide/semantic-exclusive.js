// lens semantik tokenlari — til serverlaridan ustun (lens-docs/38 24-qaror). Dev konteynerda stekka qarab til serveri
// ham böladi (gopls, basedpyright, jdtls, kotlin-language-server); ular ham semantik token beradi, lekin faqat diskdagi
// faylga (file: sxemasi) — diff ning HEAD tomoni (git: sxemasi) lens nikida qolardi va ikki tomon har xil ranglanardi.
// VS Code bitta hujjatga bir neçta provayderdan faqat bittasini oladi: `exclusive` selektor (proposed API
// documentFiltersExclusive — package.json enabledApiProposals; lens kengaytmasi builtin) şu tildagi boşqa semantik
// provayderlarni öçiradi — muharrir ham, diff ning ikki tomoni ham til serverisiz bölgandagidek ranglanadi. Proposed API
// işlamasa (code-server yangilanib nomi özgarsa) — oddiy selektor: ranglar baribir keladi, faqat til serveri bor
// fayllarda serverniki ustun bölişi mumkin.
'use strict';

function registerExclusive(vscode, languages, provider, legend) {
  try {
    return vscode.languages.registerDocumentSemanticTokensProvider(
      languages.map((language) => ({ language, exclusive: true })), provider, legend);
  } catch (e) {
    console.warn('lens-ide: exclusive semantik provayder ro\'yxatdan o\'tmadi —', e && e.message);
    return vscode.languages.registerDocumentSemanticTokensProvider(languages.map((language) => ({ language })), provider, legend);
  }
}

module.exports = { registerExclusive };

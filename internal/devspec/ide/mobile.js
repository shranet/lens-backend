// lens: telefon yoki kompyuter rejimi sahifa kengligidan (owner 2026-12-24: "body width dan kelib çiqib mobile/desktop
// ni özi tanlasin, zoom siz"). workbench.js dan oldin (oddiy skript, sahifa boşida) işlaydi: code-server bergan web
// konfiguratsiyasiga rejim sozlamalarini standart qiymat (configurationDefaults) sifatida qöşadi. Standart qiymat faqat
// şu brauzerda amal qiladi — konteynerdagi umumiy settings.json ga yozilmaydi, user özi qöygan qiymat ustun turadi.
// Rejim sahifa oçilganda tanlanadi (telefon aylantirilsa — sahifani yangilaş kerak).
(function (root) {
  'use strict';
  // MOBILE_MAX_WIDTH — bundan tor sahifa (CSS px) — telefon; planşet va landşaftdagi telefon kompyuter rejimida.
  var MOBILE_MAX_WIDTH = 800;
  // Kengaytmaning (package.json configurationDefaults) qiymatlari bilan kesişadigan sozlamalar faqat şu yerda: kengaytma
  // standarti keyin yoziladi va bunisini bosib ketardi.
  var DESKTOP = {
    'lens.mobile': false,
    'editor.fontSize': 13,
    'diffEditor.renderSideBySide': true,
    'scm.defaultViewMode': 'tree',
  };
  // Telefon: kenglik tejaladi (bitta tab, yiğiş va glyph ustunisiz), diff bitta ustunda, qatorlar öraladi — gorizontal
  // aylantiriş yöq (editor sarlavhasidagi tugmalar bilan almaştiriladi).
  var MOBILE = {
    'lens.mobile': true,
    'editor.fontSize': 12,
    'diffEditor.renderSideBySide': false,
    'scm.defaultViewMode': 'list',
    'workbench.editor.showTabs': 'single',
    'workbench.layoutControl.enabled': false,
    'window.menuBarVisibility': 'compact',
    'breadcrumbs.enabled': false,
    'editor.wordWrap': 'on',
    'diffEditor.wordWrap': 'on',
    'editor.folding': false,
    'editor.glyphMargin': false,
    'editor.stickyScroll.enabled': false,
    'editor.hover.delay': 1500,
    'diffEditor.renderMarginRevertIcon': false,
  };

  function modeDefaults(width) {
    return width < MOBILE_MAX_WIDTH ? MOBILE : DESKTOP;
  }

  // withModeDefaults — code-server ning web konfiguratsiyasi (JSON matni) rejim sozlamalari bilan.
  function withModeDefaults(settings, width) {
    var conf = JSON.parse(settings);
    var defaults = {};
    var key;
    var own = conf.configurationDefaults || {};
    for (key in own) {
      defaults[key] = own[key];
    }
    var mode = modeDefaults(width);
    for (key in mode) {
      defaults[key] = mode[key];
    }
    conf.configurationDefaults = defaults;
    return JSON.stringify(conf);
  }

  if (typeof module !== 'undefined') {
    module.exports = { MOBILE_MAX_WIDTH: MOBILE_MAX_WIDTH, DESKTOP: DESKTOP, MOBILE: MOBILE, withModeDefaults: withModeDefaults };
    return;
  }
  var el = root.document.getElementById('vscode-workbench-web-configuration');
  if (!el) {
    return;
  }
  try {
    el.setAttribute('data-settings', withModeDefaults(el.getAttribute('data-settings'), root.document.documentElement.clientWidth));
  } catch (err) {
    // Konfiguratsiya özgarmaydi — IDE kompyuter standartlari bilan oçiladi.
    root.console.error('lens mobile.js:', err);
  }
})(this);

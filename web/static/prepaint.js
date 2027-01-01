/* Pre-paint FOUC prevention script: defaults Closet to Warm Parchment theme cleanly. */
(function () {
  try {
    var scheme = localStorage.getItem('color-scheme');
    var meta = document.querySelector('meta[name="color-scheme"]');
    if (meta) {
      meta.content = scheme === 'dark' ? 'dark' : scheme === 'light' ? 'light' : 'light';
    }
    var theme = localStorage.getItem('closet-theme') || 'warm-parchment';
    if (scheme === 'dark') {
      document.documentElement.dataset.theme = 'dark';
    } else {
      document.documentElement.dataset.theme = theme;
    }
    var accent = localStorage.getItem('mwap-accent');
    if (accent && /^(teal|blue|violet|emerald|amber|rose)$/.test(accent)) {
      document.documentElement.dataset.accent = accent;
    }
    var rawMix = Number(localStorage.getItem('mwap-canvas-mix') || '0');
    if (Number.isFinite(rawMix) && rawMix >= 0 && rawMix <= 18) {
      document.documentElement.style.setProperty('--canvas-mix', rawMix + '%');
    }
  } catch (_) {
    document.documentElement.dataset.theme = 'warm-parchment';
  }
})();

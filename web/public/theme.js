// Runs before the first paint, so the page never flashes in the wrong colours.
(function () {
  var stored = null;
  try {
    stored = localStorage.getItem('parcelyard_theme');
  } catch (e) {}
  var theme = stored === 'light' || stored === 'dark' ? stored : matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
  document.documentElement.setAttribute('data-theme', theme);
  document.querySelector('meta[name="theme-color"]').content = theme === 'light' ? '#f2eee5' : '#101113';
})();

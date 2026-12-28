// Runs before the first picture, so nothing flashes in the wrong colour.
try {
  const t = localStorage.getItem('color-scheme');
  if (t === 'light' || t === 'dark') document.querySelector('meta[name="color-scheme"]').content = t;
} catch {}

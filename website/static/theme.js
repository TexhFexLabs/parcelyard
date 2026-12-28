// Läuft vor dem ersten Bild, damit nichts in der falschen Farbe aufblitzt.
try {
  const t = localStorage.getItem('color-scheme');
  if (t === 'light' || t === 'dark') document.querySelector('meta[name="color-scheme"]').content = t;
} catch {}

/**
 * Tells the styles how much of the window the keyboard of a phone covers, as --keyboard. Safari lays it over the page and
 * leaves the window as large as it was, so the buttons at the bottom of a dialog would be hidden behind it.
 */
export function watchKeyboard(view = window.visualViewport): void {
  if (!view) return;
  let covered = 0;
  const measure = () => {
    // Somebody who zooms in sees less of the page too, and bars that come and go are no keyboard.
    const now = Math.round(innerHeight - view.height - view.offsetTop);
    const next = view.scale > 1.05 || now < 100 ? 0 : now;
    if (next === covered) return;
    covered = next;
    document.documentElement.style.setProperty('--keyboard', next + 'px');
    const field = document.activeElement;
    if (next && field?.closest('dialog')) requestAnimationFrame(() => field.scrollIntoView({ block: 'nearest' }));
  };
  view.addEventListener('resize', measure);
  view.addEventListener('scroll', measure);
}

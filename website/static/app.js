const $ = (s, r = document) => r.querySelector(s);
const $$ = (s, r = document) => [...r.querySelectorAll(s)];

// Light and dark: only what differs from the system is stored.
{
  const meta = $('meta[name="color-scheme"]'), system = matchMedia('(prefers-color-scheme: dark)'), button = $('.theme');
  const now = () => (['light', 'dark'].includes(meta.content) ? meta.content : system.matches ? 'dark' : 'light');
  button.hidden = false;
  button.onclick = () => {
    const want = now() === 'dark' ? 'light' : 'dark', same = want === (system.matches ? 'dark' : 'light');
    meta.content = same ? 'light dark' : want;
    try { same ? localStorage.removeItem('color-scheme') : localStorage.setItem('color-scheme', want); } catch {}
  };
  addEventListener('storage', (e) => { if (e.key === 'color-scheme') meta.content = e.newValue ?? 'light dark'; });
}

// A file travels in 24 parts. If somebody cuts the connection, what has arrived stays there.
if ($('.demo')) {
  const demo = $('.demo'), stage = $('.stage', demo), state = $('.state', demo), say = $('[role=status]', demo), plug = $('.plug', demo);
  const from = $$('.from i', demo), to = $$('.to i', demo), calm = matchMedia('(prefers-reduced-motion: reduce)');
  const N = from.length, text = (k) => demo.dataset[k].replace('{n}', sent);
  let sent = 0, mode = 'idle', flight = null, timer = 0, seen = false;
  const target = () => to[N - 1 - sent]; // the lowest first, as in a yard
  const show = () => {
    demo.dataset.mode = mode;
    if (mode !== 'idle') state.textContent = text(mode);
    plug.textContent = demo.dataset[{ off: 'join', done: 'again' }[mode] ?? 'cut'];
  };
  const land = () => {
    target().classList.add('full');
    sent++;
    if (sent === N) { mode = 'done'; show(); say.textContent = state.textContent; return; }
    show();
    next();
  };
  function next() {
    if (mode !== 'run' || flight || !seen || document.hidden) return;
    const a = from[sent], b = target();
    if (calm.matches) { clearTimeout(timer); timer = setTimeout(() => { if (mode === 'run') { a.classList.remove('full'); land(); } }, 350); return; }
    const s = stage.getBoundingClientRect(), p = a.getBoundingClientRect(), q = b.getBoundingClientRect(), box = document.createElement('b');
    const x = q.left - p.left, y = q.top - p.top, up = Math.min(p.top, q.top) - s.top + 6;
    box.style.width = box.style.height = p.width + 'px';
    box.style.left = p.left - s.left + 'px';
    box.style.top = p.top - s.top + 'px';
    stage.append(box);
    a.classList.remove('full');
    flight = box.animate(
      [{ transform: 'none', easing: 'cubic-bezier(.2,.7,.4,1)' }, { transform: `translate(${x / 2}px, ${-Math.max(up, 24)}px) rotate(45deg)`, easing: 'cubic-bezier(.6,0,.8,.3)' }, { transform: `translate(${x}px, ${y}px) rotate(90deg)` }],
      { duration: Math.max(260, 620 - sent * 18) },
    );
    flight.onfinish = () => {
      box.remove();
      const back = flight.playbackRate < 0;
      flight = null;
      if (back) { a.classList.add('full'); next(); } else land();
    };
  }
  plug.hidden = false;
  plug.onclick = () => {
    if (mode === 'done') { sent = 0; from.forEach((c) => c.classList.add('full')); to.forEach((c) => c.classList.remove('full')); mode = 'run'; show(); return next(); }
    mode = mode === 'off' ? 'run' : 'off';
    show();
    say.textContent = state.textContent;
    if (flight && (mode === 'off') === (flight.playbackRate > 0)) flight.reverse();
    next();
  };
  document.addEventListener('visibilitychange', next);
  addEventListener('resize', () => { if (flight) flight.finish(); });
  new IntersectionObserver(([e]) => { seen = e.isIntersecting; if (seen && mode === 'idle') { mode = 'run'; show(); } next(); }, { threshold: 0.35 }).observe(stage);
}

// Copying, and the own system first.
{
  const live = $('#copied');
  for (const b of $$('.copy')) {
    const label = b.textContent;
    b.onclick = async () => {
      let ok = true;
      try { await navigator.clipboard.writeText(b.dataset.copy); } catch { ok = false; }
      b.textContent = live.textContent = live.dataset[ok ? 'ok' : 'fail'];
      setTimeout(() => { b.textContent = label; live.textContent = ''; }, 2000);
    };
  }
  const ua = navigator.userAgent, id = /iPhone|iPad|Android/.test(ua) ? '' : /Mac/.test(ua) ? 'macos' : /Win/.test(ua) ? 'windows' : /Linux/.test(ua) ? 'linux' : '';
  const mine = id && $(`[data-system="${id}"]`);
  if (mine) { mine.parentNode.prepend(mine); $('em', mine).hidden = false; }
}

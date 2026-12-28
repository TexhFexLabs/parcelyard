// Builds the website into dist/, without dependencies: node build.mjs
// The texts are in content.mjs, the guide comes from docs/guide. Look at it: python3 -m http.server -d dist
import { cpSync, existsSync, mkdirSync, rmSync, writeFileSync } from 'node:fs';
import { INSTALL, REPO, RELEASE as release, SYSTEMS, T } from './content.mjs';
import { GUIDE, chapter, esc, markdown } from './pages.mjs';

const here = (p) => new URL(p, import.meta.url);
const out = here('dist/');
const SITE = 'https://parcelyard.dev';
const legal = existsSync(here('legal.mjs')) ? (await import('./legal.mjs')).LEGAL : null;
const mark = `<svg viewBox="0 0 32 32" width="28" height="28" aria-hidden="true"><path class="yard-path" d="M3 11h4v14h18V11h4v18H3z"/><path class="parcel-path" d="M11 5h10v10H11z"/></svg>`;
const sun = `<svg viewBox="0 0 24 24" width="20" height="20" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><circle cx="12" cy="12" r="4"/><path d="M12 2.5v2M12 19.5v2M2.5 12h2M19.5 12h2M5.3 5.3l1.4 1.4M17.3 17.3l1.4 1.4M18.7 5.3l-1.4 1.4M6.7 17.3l-1.4 1.4"/></svg>`;
const moon = `<svg viewBox="0 0 24 24" width="20" height="20" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"><path d="M20 14.5A8.5 8.5 0 0 1 9.5 4a8.5 8.5 0 1 0 10.5 10.5Z"/></svg>`;
const cells = (full) => Array.from({ length: 24 }, () => `<i${full ? ' class="full"' : ''}></i>`).join('');
const root = (lang) => (lang === 'de' ? '/de/' : '/');
const at = (lang, h) => root(lang) + h; // 'guide/', '#laden'

const command = (t, code) => `<div class="cmd"><pre tabindex="0"><code>${esc(code)}</code></pre><button type="button" class="copy" data-copy="${esc(code)}">${t.get.copy}</button></div>`;
/** One picture for light and one for dark, the browser only loads the one that is shown. */
const picture = (name, lang, w, h, alt) => ['light', 'dark'].map((k) => `<img class="on-${k}" src="/img/${name}-${lang}-${k}.webp" width="${w}" height="${h}" loading="lazy" alt="${esc(alt)}">`).join('');
const questions = (items) => items.map(([q, a]) => `<details name="faq"><summary>${q}</summary><p>${a}</p></details>`).join('');

/** The frame around every page. path is without the language, for example 'guide/install/'. */
function frame(lang, path, { title, description, main, home = false, index = true, both = true }) {
  const t = T[lang], other = lang === 'de' ? 'en' : 'de', self = root(lang) + path;
  const foot = [['https://texhfexlabs.de', t.foot.made], [REPO, 'GitHub'], [`${REPO}/blob/main/LICENSE`, t.foot.license], ...(legal ? [[at(lang, 'imprint/'), t.legal.imprint], [at(lang, 'privacy/'), t.legal.privacy]] : [])];
  return `<!doctype html>
<html lang="${lang}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light dark">
<script src="/theme.js"></script>
<title>${esc(title)}</title>
<meta name="description" content="${esc(description)}">
${index ? `<link rel="canonical" href="${SITE}${self}">
<link rel="alternate" hreflang="en" href="${SITE}/${path}"><link rel="alternate" hreflang="de" href="${SITE}/de/${path}"><link rel="alternate" hreflang="x-default" href="${SITE}/${path}">
<meta property="og:title" content="${esc(title)}"><meta property="og:description" content="${esc(description)}"><meta property="og:url" content="${SITE}${self}"><meta property="og:type" content="website"><meta property="og:site_name" content="Parcelyard">
<meta property="og:image" content="${SITE}/img/card-${lang}.png"><meta property="og:image:width" content="1200"><meta property="og:image:height" content="630"><meta name="twitter:card" content="summary_large_image">` : '<meta name="robots" content="noindex">'}
<link rel="icon" href="/icon.svg" type="image/svg+xml">
<link rel="preload" href="/fonts/jetbrains-mono-latin-wght-normal.woff2" as="font" type="font/woff2" crossorigin>
<link rel="stylesheet" href="/style.css">
<script src="/app.js" defer></script>
</head>
<body>
<a class="skip" href="#content">${t.skip}</a>
<header class="top"><div class="wrap">
<a class="brand" href="${root(lang)}">${mark}<span>Parcelyard</span></a>
<nav aria-label="${t.menu}">${t.nav.map(([h, n]) => `<a href="${at(lang, h)}"${!h.startsWith('#') && path.startsWith(h) ? ' aria-current="true"' : ''}>${n}</a>`).join('')}</nav>
<a class="lang" href="${root(other)}${both ? path : ''}" hreflang="${other}" lang="${other}">${t.foot.other}</a>
<button type="button" class="theme" hidden><span class="to-dark">${moon}<span class="sr">${t.dark}</span></span><span class="to-light">${sun}<span class="sr">${t.light}</span></span></button>
</div></header>
<main id="content"${home ? ' class="home"' : ''}>
${main}
</main>
<footer class="wrap"><a class="brand" href="${root(lang)}">${mark}<span>Parcelyard</span></a>
<ul>${foot.map(([h, n]) => `<li><a href="${h}">${n}</a></li>`).join('')}</ul></footer>
<p class="sr" id="copied" role="status" data-ok="${t.get.copied}" data-fail="${t.get.copyFail}"></p>
</body>
</html>
`;
}

function download(lang) {
  const t = T[lang], g = t.get, base = `${REPO}/releases/download/v${release.version}/`;
  const row = (s) => `<li data-system="${s.id}"><span class="sys">${s.name}<em hidden>${g.yours}</em></span><span class="files">${s.arch.map(([a, n]) => `<a class="btn" href="${base}${s.file(release.version, a)}">${n}</a>`).join('')}</span></li>`;
  return `<div class="get">
<section aria-labelledby="h-server"><h3 id="h-server">${g.server}</h3><p>${g.serverText}</p>
<ol class="steps">${g.steps.map(([a, b]) => `<li><p class="step">${a}</p>${b === INSTALL ? command(t, b) : `<p>${b}</p>`}</li>`).join('')}</ol>
<p class="rel"><a href="${at(lang, 'guide/install/')}">${g.hand}</a> <a href="${REPO}/blob/main/install.sh">${g.read}</a></p></section>
<section aria-labelledby="h-cli"><h3 id="h-cli">${g.cli}</h3><p>${g.cliText}</p>
<ul class="systems">${SYSTEMS.map(row).join('')}</ul>
<p class="rel">${g.version} ${release.version}, <time datetime="${release.date}">${new Intl.DateTimeFormat(lang === 'de' ? 'de' : 'en', { dateStyle: 'long', timeZone: 'UTC' }).format(new Date(release.date))}</time><br><a href="${base}SHA256SUMS">${g.sums}</a> <a href="${REPO}/releases/tag/v${release.version}">${g.notes}</a></p></section></div>`;
}

function start(lang) {
  const t = T[lang], d = t.demo, r = t.reach;
  return `<section class="hero wrap">
<h1>${t.h1.map((x) => `<span>${x}</span>`).join(' ')}</h1>
<p class="lead">${t.lead}</p>
${command(t, INSTALL)}
<p class="note">${t.note}</p>
<p class="actions"><a class="text" href="${at(lang, 'guide/')}">${t.cta}</a><a class="text" href="${REPO}">${t.cta2}</a></p>
</section>
<section class="demo wrap" aria-label="${d.label}" data-run="${esc(d.run)}" data-off="${esc(d.off)}" data-done="${esc(d.done)}" data-cut="${d.cut}" data-join="${d.join}" data-again="${d.again}">
<div class="stage" aria-hidden="true">
<div class="yard from"><div class="bay">${cells(true)}</div><p>${d.from}</p></div>
<div class="line"><span class="wire"></span><span class="name">${d.file}</span></div>
<div class="yard to"><div class="bay">${cells(false)}</div><p>${d.to}</p></div>
</div>
<div class="desk"><p class="state">${d.idle}</p><p class="hint">${d.text}</p><button type="button" class="btn plug" hidden>${d.cut}</button><p class="sr" role="status"></p></div>
</section>
<section class="show wrap">
<div class="words"><h2>${t.page.h}</h2><p>${t.page.text}</p></div>
<figure>${picture('page', lang, 1600, 1006, t.page.alt)}<figcaption>${t.page.cap}</figcaption></figure>
</section>
<section class="ask wrap">
<div class="words"><h2>${t.ask.h}</h2><p>${t.ask.text}</p></div>
${picture('request', lang, 780, 1520, t.ask.alt)}
</section>
<section class="list wrap"><h2>${t.list.h}</h2><dl>${t.list.items.map(([a, b]) => `<div><dt>${a}</dt><dd>${b}</dd></div>`).join('')}</dl></section>
<section class="reach"><div class="wrap">
<h2>${r.h}</h2><p class="intro">${r.text}</p>
<fieldset class="ways"><legend class="sr">${r.tabs}</legend>${r.ways.map(([id, n], i) => `<label><input type="radio" name="way" value="${id}"${i ? '' : ' checked'}><span>${n}</span></label>`).join('')}</fieldset>
${r.ways.map(([id, n, path, facts]) => `<div class="way" data-way="${id}"><h3 class="sr">${n}</h3><ol class="path">${path.map((p) => `<li>${p}</li>`).join('')}</ol><dl>${r.rows.map((k, i) => `<div><dt>${k}</dt><dd>${facts[i]}</dd></div>`).join('')}</dl></div>`).join('\n')}
<figure>${picture('assistant', lang, 1600, 1083, r.alt)}</figure>
</div></section>
<section class="safe wrap"><h2>${t.safe.h}</h2>
<table><thead><tr>${t.safe.cols.map((c) => (c ? `<th scope="col">${c}</th>` : '<td></td>')).join('')}</tr></thead><tbody>${t.safe.rows.map(([a, ...b]) => `<tr><th scope="row">${a}</th>${b.map((x, i) => `<td data-col="${t.safe.cols[i + 1]}" class="${/^(nein|no)$/.test(x) ? 'no' : 'yes'}">${x}</td>`).join('')}</tr>`).join('')}</tbody></table>
<p class="intro">${t.safe.text}</p></section>
<section class="fetch wrap" id="laden"><h2>${t.get.h}</h2>${download(lang)}</section>
<section class="faq wrap"><h2>${t.faq.h}</h2><div>${questions(t.faq.items.filter((x) => x[2]))}<p class="more"><a href="${at(lang, 'questions/')}">${t.faq.all}</a></p></div></section>`;
}

const guides = Object.fromEntries(['en', 'de'].map((l) => [l, GUIDE.map((n, i) => ({ ...chapter(l, n), description: T[l].guide.about[i] }))]));

function guide(lang, i) {
  const t = T[lang], g = guides[lang], c = g[i], before = g[i - 1], after = g[i + 1];
  const list = `<ul>${g.map((x) => `<li><a href="${at(lang, `guide/${x.name}/`)}"${x === c ? ' aria-current="page"' : ''}>${x.title}</a></li>`).join('')}</ul>`;
  const link = (to) => (/^[a-z-]+\.md/.test(to) ? at(lang, 'guide/' + to.replace('.md', '/')) : to.startsWith('#') ? to : esc(to));
  return `<div class="guide wrap">
<nav class="pages" aria-label="${t.guide.nav}">${list}</nav>
<details class="pages-small"><summary>${t.guide.nav}</summary><nav aria-label="${t.guide.nav}">${list}</nav></details>
<article class="prose">
${markdown(c.text, { copy: (x) => command(t, x), link })}
<p class="edit"><a href="${REPO}/edit/main/docs/guide/${lang}/${c.name}.md">${t.guide.edit}</a></p>
<nav class="turn" aria-label="${t.guide.title}">${before ? `<a href="${at(lang, `guide/${before.name}/`)}"><span>${t.guide.prev}</span>${before.title}</a>` : '<span></span>'}${after ? `<a class="on" href="${at(lang, `guide/${after.name}/`)}"><span>${t.guide.next}</span>${after.title}</a>` : ''}</nav>
</article></div>`;
}

rmSync(out, { recursive: true, force: true });
mkdirSync(out, { recursive: true });
cpSync(here('static/'), out, { recursive: true });
const map = [];
function write(lang, path, page) {
  const dir = new URL((lang === 'de' ? 'de/' : '') + path, out);
  mkdirSync(dir, { recursive: true });
  writeFileSync(new URL('index.html', dir), frame(lang, path, page));
  if (page.index !== false) map.push(SITE + root(lang) + path);
}
for (const lang of ['en', 'de']) {
  const t = T[lang], name = (x) => `${x} | Parcelyard`;
  write(lang, '', { title: t.title, description: t.description, main: start(lang), home: true });
  write(lang, 'guide/', { title: name(t.guide.title), description: t.guide.description, main: `<div class="wrap plainpage"><h1>${t.guide.h}</h1><p class="lead">${t.guide.lead}</p><ol class="chapters">${guides[lang].map((c) => `<li><a href="${at(lang, `guide/${c.name}/`)}">${c.title}</a><p>${esc(c.description)}</p></li>`).join('')}</ol></div>` });
  guides[lang].forEach((c, i) => write(lang, `guide/${c.name}/`, { title: name(c.title), description: c.description, main: guide(lang, i) }));
  write(lang, 'questions/', { title: name(t.faq.h.replace('.', '')), description: t.faq.description, main: `<div class="wrap plainpage"><h1>${t.faq.h}</h1><div class="all">${questions(t.faq.items)}</div></div>` });
  if (legal) for (const k of ['imprint', 'privacy']) write(lang, k + '/', { title: name(t.legal[k]), description: t.legal[k], index: false, main: `<article class="wrap prose legal">${legal[lang][k]}</article>` });
  const lost = frame(lang, '404', { title: name(t.lost.h.replace('.', '')), description: t.lost.text, index: false, both: false, main: `<div class="wrap plainpage"><h1>${t.lost.h}</h1><p class="lead">${t.lost.text}</p><p class="actions"><a class="btn primary" href="${root(lang)}">${t.lost.back}</a></p></div>` });
  writeFileSync(new URL((lang === 'de' ? 'de/' : '') + '404.html', out), lost);
}
// What the install command and the guide fetch from here.
cpSync(here('../install.sh'), new URL('install.sh', out));
cpSync(here('../compose.yaml'), new URL('compose.yaml', out));
writeFileSync(new URL('robots.txt', out), `User-agent: *\nAllow: /\nSitemap: ${SITE}/sitemap.xml\n`);
writeFileSync(new URL('sitemap.xml', out), `<?xml version="1.0" encoding="UTF-8"?>\n<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">\n${map.map((u) => `<url><loc>${u}</loc></url>`).join('\n')}\n</urlset>\n`);
writeFileSync(new URL('_headers', out), `/*
  Content-Security-Policy: default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; font-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'
  X-Content-Type-Options: nosniff
  Referrer-Policy: no-referrer
  Permissions-Policy: camera=(), microphone=(), geolocation=()
  Strict-Transport-Security: max-age=31536000
/install.sh
  Content-Type: text/plain; charset=utf-8
/compose.yaml
  Content-Type: text/plain; charset=utf-8
/fonts/*
  Cache-Control: public, max-age=31536000, immutable
`);
console.log(`${map.length} pages in ${out.pathname}${legal ? '' : ', without imprint and privacy (no legal.mjs)'}`);

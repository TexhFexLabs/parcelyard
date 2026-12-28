// Baut die Website nach dist/. Ohne Abhängigkeiten: node build.mjs [--beispiel]
// --beispiel zeigt den Download-Bereich so, wie er nach der ersten Veröffentlichung aussieht.
import { cpSync, mkdirSync, rmSync, writeFileSync } from 'node:fs';
import { REPO, RELEASE, SYSTEMS, T } from './content.mjs';

const sample = process.argv.includes('--beispiel');
const release = sample ? { version: '0.1.0', date: '2027-03-01' } : RELEASE;
const out = new URL(sample ? 'dist-beispiel/' : 'dist/', import.meta.url);
const SITE = 'https://parcelyard.dev';
const esc = (s) => String(s).replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c]);
const mark = `<svg viewBox="0 0 32 32" width="28" height="28" aria-hidden="true"><path class="yard-path" d="M3 11h4v14h18V11h4v18H3z"/><path class="parcel-path" d="M11 5h10v10H11z"/></svg>`;
const sun = `<svg viewBox="0 0 24 24" width="20" height="20" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><circle cx="12" cy="12" r="4"/><path d="M12 2.5v2M12 19.5v2M2.5 12h2M19.5 12h2M5.3 5.3l1.4 1.4M17.3 17.3l1.4 1.4M18.7 5.3l-1.4 1.4M6.7 17.3l-1.4 1.4"/></svg>`;
const moon = `<svg viewBox="0 0 24 24" width="20" height="20" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"><path d="M20 14.5A8.5 8.5 0 0 1 9.5 4a8.5 8.5 0 1 0 10.5 10.5Z"/></svg>`;
const cells = (full) => Array.from({ length: 24 }, () => `<i${full ? ' class="full"' : ''}></i>`).join('');

function command(t, code) {
  return `<div class="cmd"><pre tabindex="0"><code>${esc(code)}</code></pre><button type="button" class="copy" data-copy="${esc(code)}">${t.get.copy}</button></div>`;
}

function download(t) {
  const g = t.get;
  if (!release)
    return `<div class="wait"><p class="wait-h">${g.waitH}</p><p>${g.wait}</p><p class="planned"><span>${g.systems}</span> ${['Docker', ...SYSTEMS.map((s) => s.name)].join(', ')}</p></div>`;
  const base = `${REPO}/releases/download/v${release.version}/`;
  const row = (s) => `<li data-system="${s.id}"><span class="sys">${s.name}<em hidden>${g.yours}</em></span><span class="files">${s.arch.map(([a, n]) => `<a class="btn" href="${base}${s.file(release.version, a)}">${n}</a>`).join('')}</span></li>`;
  return `<div class="get">
<section aria-labelledby="h-server"><h3 id="h-server">${g.server}</h3><p>${g.serverText}</p>
<ol class="steps">${g.steps.map(([a, b], i) => `<li><p class="step">${a}</p>${i < 2 ? command(t, b) : `<p>${b}</p>`}</li>`).join('')}</ol></section>
<section aria-labelledby="h-cli"><h3 id="h-cli">${g.cli}</h3><p>${g.cliText}</p>
<ul class="systems">${SYSTEMS.map(row).join('')}</ul>
<p class="rel">${g.version} ${release.version}, <time datetime="${release.date}">${new Intl.DateTimeFormat(t === T.de ? 'de' : 'en', { dateStyle: 'long', timeZone: 'UTC' }).format(new Date(release.date))}</time><br><a href="${base}SHA256SUMS">${g.sums}</a> <a href="${REPO}/releases/tag/v${release.version}">${g.notes}</a></p></section></div>`;
}

function page(lang) {
  const t = T[lang], up = lang === 'de' ? '../' : './', other = lang === 'de' ? '../' : 'de/', self = lang === 'de' ? '/de/' : '/';
  const d = t.demo, r = t.reach;
  return `<!doctype html>
<html lang="${lang}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light dark">
<script src="${up}theme.js"></script>
<title>${esc(t.title)}</title>
<meta name="description" content="${esc(t.description)}">
${sample ? '<meta name="robots" content="noindex">\n' : ''}<link rel="canonical" href="${SITE}${self}">
<link rel="alternate" hreflang="en" href="${SITE}/"><link rel="alternate" hreflang="de" href="${SITE}/de/"><link rel="alternate" hreflang="x-default" href="${SITE}/">
<meta property="og:title" content="${esc(t.title)}"><meta property="og:description" content="${esc(t.description)}"><meta property="og:url" content="${SITE}${self}"><meta property="og:type" content="website">
<link rel="icon" href="${up}icon.svg" type="image/svg+xml">
<link rel="preload" href="${up}fonts/jetbrains-mono-latin-wght-normal.woff2" as="font" type="font/woff2" crossorigin>
<link rel="stylesheet" href="${up}style.css">
<script src="${up}app.js" defer></script>
</head>
<body>
<a class="skip" href="#inhalt">${t.skip}</a>
${sample ? `<p class="sample">${t.sample}</p>` : ''}
<header class="top"><div class="wrap">
<a class="brand" href="./">${mark}<span>Parcelyard</span></a>
<nav aria-label="${t.menu}">${t.nav.map(([h, n]) => `<a href="${h}">${n}</a>`).join('')}</nav>
<a class="lang" href="${other}" hreflang="${lang === 'de' ? 'en' : 'de'}" lang="${lang === 'de' ? 'en' : 'de'}">${t.foot.other}</a>
<button type="button" class="theme" hidden><span class="to-dark">${moon}<span class="sr">${t.dark}</span></span><span class="to-light">${sun}<span class="sr">${t.light}</span></span></button>
</div></header>
<main id="inhalt">
<section class="hero wrap">
<h1>${t.h1.map((x) => `<span>${x}</span>`).join(' ')}</h1>
<p class="lead">${t.lead}</p>
<p class="actions"><a class="btn primary" href="#laden">${t.cta}</a><a class="text" href="${REPO}">${t.cta2}</a></p>
<p class="note">${t.note}</p>
</section>
<section class="demo wrap" aria-label="${d.label}" data-run="${esc(d.run)}" data-off="${esc(d.off)}" data-done="${esc(d.done)}" data-cut="${d.cut}" data-join="${d.join}" data-again="${d.again}">
<div class="stage" aria-hidden="true">
<div class="yard from"><div class="bay">${cells(true)}</div><p>${d.from}</p></div>
<div class="line"><span class="wire"></span><span class="name">${d.file}</span></div>
<div class="yard to"><div class="bay">${cells(false)}</div><p>${d.to}</p></div>
</div>
<div class="desk"><p class="state">${d.idle}</p><p class="hint">${d.text}</p><button type="button" class="btn plug" hidden>${d.cut}</button><p class="sr" role="status"></p></div>
</section>
<section class="show wrap" id="empfaenger">
<div class="words"><h2>${t.page.h}</h2><p>${t.page.text}</p></div>
<figure><img src="${up}img/seite.webp" width="1600" height="965" loading="lazy" alt="${esc(t.page.alt)}"><figcaption>${t.page.cap}</figcaption></figure>
</section>
<section class="ask wrap">
<div class="words"><h2>${t.ask.h}</h2><p>${t.ask.text}</p></div>
<img src="${up}img/anfrage.webp" width="780" height="1400" loading="lazy" alt="${esc(t.ask.alt)}">
</section>
<section class="list wrap"><h2>${t.list.h}</h2><dl>${t.list.items.map(([a, b]) => `<div><dt>${a}</dt><dd>${b}</dd></div>`).join('')}</dl></section>
<section class="reach" id="erreichbar"><div class="wrap">
<h2>${r.h}</h2><p class="intro">${r.text}</p>
<fieldset class="ways"><legend class="sr">${r.tabs}</legend>${r.ways.map(([id, n], i) => `<label><input type="radio" name="way" value="${id}"${i ? '' : ' checked'}><span>${n}</span></label>`).join('')}</fieldset>
${r.ways.map(([id, n, path, facts]) => `<div class="way" data-way="${id}"><h3 class="sr">${n}</h3><ol class="path">${path.map((p) => `<li>${p}</li>`).join('')}</ol><dl>${r.rows.map((k, i) => `<div><dt>${k}</dt><dd>${facts[i]}</dd></div>`).join('')}</dl></div>`).join('\n')}
</div></section>
<section class="safe wrap"><h2>${t.safe.h}</h2>
<table><thead><tr>${t.safe.cols.map((c) => (c ? `<th scope="col">${c}</th>` : '<td></td>')).join('')}</tr></thead><tbody>${t.safe.rows.map(([a, ...b]) => `<tr><th scope="row">${a}</th>${b.map((x, i) => `<td data-col="${t.safe.cols[i + 1]}" class="${/^(nein|no)$/.test(x) ? 'no' : 'yes'}">${x}</td>`).join('')}</tr>`).join('')}</tbody></table>
<p class="intro">${t.safe.text}</p></section>
<section class="fetch wrap" id="laden"><h2>${t.get.h}</h2>${download(t)}</section>
<section class="faq wrap" id="fragen"><h2>${t.faq.h}</h2><div>${t.faq.items.map(([q, a]) => `<details name="faq"><summary>${q}</summary><p>${a}</p></details>`).join('')}</div></section>
</main>
<footer class="wrap"><a class="brand" href="./">${mark}<span>Parcelyard</span></a>
<ul><li><a href="https://texhfexlabs.de">${t.foot.made}</a></li><li><a href="${REPO}">GitHub</a></li><li><a href="${REPO}/blob/main/LICENSE">${t.foot.license}</a></li><li><a href="https://texhfexlabs.de/impressum">${t.foot.imprint}</a></li><li><a href="https://texhfexlabs.de/datenschutz">${t.foot.privacy}</a></li></ul></footer>
<p class="sr" id="copied" role="status" data-ok="${t.get.copied}" data-fail="${t.get.copyFail}"></p>
</body>
</html>
`;
}

rmSync(out, { recursive: true, force: true });
mkdirSync(new URL('de/', out), { recursive: true });
cpSync(new URL('static/', import.meta.url), out, { recursive: true });
writeFileSync(new URL('index.html', out), page('en'));
writeFileSync(new URL('de/index.html', out), page('de'));
writeFileSync(new URL('_headers', out), `/*
  Content-Security-Policy: default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; font-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'
  X-Content-Type-Options: nosniff
  Referrer-Policy: no-referrer
  Permissions-Policy: camera=(), microphone=(), geolocation=()
  Strict-Transport-Security: max-age=31536000
`);
console.log('fertig:', out.pathname);

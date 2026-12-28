// Everything besides the start page: the guide from docs/guide, the questions, imprint and privacy.
import { readFileSync } from 'node:fs';

export const esc = (s) => String(s).replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c]);
const slug = (s) => s.toLowerCase().replace(/[^\p{L}\p{N}]+/gu, '-').replace(/^-|-$/g, '');

// The order in the guide. The names of the files are the addresses.
export const GUIDE = ['install', 'reach', 'devices', 'share', 'accounts', 'command-line', 'storage', 'updates', 'backup', 'remove', 'help'];

/** As much Markdown as the guide needs. */
export function markdown(text, { copy, link }) {
  const inline = (s) =>
    s.split(/(`[^`]+`)/).map((p) => p.startsWith('`') && p.length > 1 ? `<code>${esc(p.slice(1, -1))}</code>`
      : esc(p).replace(/\*\*(.+?)\*\*/g, '<strong>$1</strong>')).join('')
      .replace(/\[((?:<code>.*?<\/code>|[^\]])+)\]\(([^)]+)\)/g, (_, a, to) => `<a href="${link(to)}">${a}</a>`);
  const out = [], lines = text.trim().split('\n');
  for (let i = 0; i < lines.length; ) {
    const l = lines[i], h = /^(#+) (.*)/.exec(l);
    if (!l.trim()) i++;
    else if (h) { out.push(h[1].length === 1 ? `<h1>${inline(h[2])}</h1>` : `<h${h[1].length} id="${slug(h[2])}">${inline(h[2])}</h${h[1].length}>`); i++; }
    else if (l.startsWith('```')) {
      const kind = l.slice(3), code = [];
      for (i++; !lines[i].startsWith('```'); i++) code.push(lines[i]);
      i++;
      out.push(kind === 'bash' ? copy(code.join('\n')) : `<div class="cmd"><pre tabindex="0"><code>${esc(code.join('\n'))}</code></pre></div>`);
    } else if (l.startsWith('|')) {
      const rows = [];
      for (; lines[i]?.startsWith('|'); i++) rows.push(lines[i].slice(1, -1).split('|').map((c) => inline(c.trim())));
      const [head, , ...body] = rows;
      out.push(`<table class="plain"><thead><tr>${head.map((c) => (c ? `<th scope="col">${c}</th>` : '<td></td>')).join('')}</tr></thead><tbody>${body.map((r) => `<tr>${r.map((c, n) => (n ? `<td data-col="${head[n].replace(/<[^>]+>/g, '')}"><span>${c}</span></td>` : `<th scope="row">${c}</th>`)).join('')}</tr>`).join('')}</tbody></table>`);
    } else if (/^(- |\d+\. )/.test(l)) {
      const tag = l.startsWith('-') ? 'ul' : 'ol', items = [];
      for (; /^(- |\d+\. )/.test(lines[i] ?? ''); i++) items.push(`<li>${inline(lines[i].replace(/^(- |\d+\. )/, ''))}</li>`);
      out.push(`<${tag}>${items.join('')}</${tag}>`);
    } else {
      const p = [];
      for (; lines[i]?.trim() && !/^(#|\||```|- |\d+\. )/.test(lines[i]); i++) p.push(lines[i]);
      out.push(`<p>${inline(p.join(' '))}</p>`);
    }
  }
  return out.join('\n');
}

export const chapter = (lang, name) => {
  const text = readFileSync(new URL(`../docs/guide/${lang}/${name}.md`, import.meta.url), 'utf8');
  return { name, text, title: /^# (.*)/.exec(text)[1] };
};

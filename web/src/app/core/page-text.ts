/**
 * A small part of Markdown for the text on a share page: headings, lists, quotes, code, bold, italics and links.
 * The result is a tree that Angular draws element by element. There is no way from here to raw HTML.
 */
export type Inline = { kind: 'text' | 'code'; text: string } | { kind: 'break' } | { kind: 'strong' | 'em'; children: Inline[] } | { kind: 'link'; href: string; children: Inline[] };
export type Block =
  | { kind: 'heading'; level: 2 | 3; children: Inline[] }
  | { kind: 'text'; children: Inline[] }
  | { kind: 'list'; ordered: boolean; start: number; items: Inline[][] }
  | { kind: 'quote'; blocks: Block[] }
  | { kind: 'code'; text: string }
  | { kind: 'line' };

const DEEPEST = 6;

/** Only addresses that open a page or a mail. Everything else, such as javascript:, stays plain text. */
export function safeHref(raw: string): string | null {
  if (!/^(https?:\/\/|mailto:)[^\s<>"\\]+$/i.test(raw)) return null;
  try {
    const url = new URL(raw);
    return ['http:', 'https:', 'mailto:'].includes(url.protocol) ? url.href : null;
  } catch {
    return null;
  }
}

const TOKEN = /\\([\\`*_[\]()#+\-.!>~])|(`+)([\s\S]*?[^`])\2(?!`)|\[([^\][]{1,500})\]\(([^()\s]*(?:\([^()\s]*\)[^()\s]*)*)\)|\*\*(?=\S)([\s\S]*?\S)\*\*(?!\*)|(?<![\p{L}\p{N}*])([*_])(?=[^\s*_])([\s\S]*?[^\s*_])\7(?![\p{L}\p{N}*])|(https?:\/\/[^\s<>"]*[^\s<>".,:;!?)\]'*_])|( {2,}|\\)\n/u;

export function parseInline(text: string, depth = 0): Inline[] {
  const out: Inline[] = [];
  const say = (s: string) => {
    if (!s) return;
    const last = out.at(-1);
    if (last?.kind === 'text') last.text += s;
    else out.push({ kind: 'text', text: s });
  };
  while (text) {
    const m = depth < DEEPEST ? TOKEN.exec(text) : null;
    if (!m) {
      say(text);
      break;
    }
    say(text.slice(0, m.index));
    text = text.slice(m.index + m[0].length);
    const href = safeHref(m[5] ?? m[9] ?? '');
    if (m[1]) say(m[1]);
    else if (m[2]) out.push({ kind: 'code', text: m[3].replace(/\n/g, ' ').trim() });
    else if (m[4]) {
      if (href) out.push({ kind: 'link', href, children: parseInline(m[4], DEEPEST) });
      else say(m[0]);
    } else if (m[6]) out.push({ kind: 'strong', children: parseInline(m[6], depth + 1) });
    else if (m[8]) out.push({ kind: 'em', children: parseInline(m[8], depth + 1) });
    else if (m[9]) {
      if (href) out.push({ kind: 'link', href, children: [{ kind: 'text', text: m[9] }] });
      else say(m[0]);
    } else out.push({ kind: 'break' });
  }
  return out;
}

const ITEM = /^ {0,3}(?:([-*+])|(\d{1,9})[.)])\s+(.*)$/;
const HEADING = /^ {0,3}(#{1,6})\s+(.*?)\s*#*$/;
const FENCE = /^ {0,3}(```+|~~~+)/;
const RULE = /^ {0,3}([-*_])(?:\s*\1){2,}\s*$/;

export function parseText(text: string, depth = 0): Block[] {
  const lines = text.replace(/\r\n?/g, '\n').split('\n');
  const out: Block[] = [];
  let i = 0;
  const starts = (l: string) => !l.trim() || HEADING.test(l) || FENCE.test(l) || RULE.test(l) || ITEM.test(l) || /^ {0,3}>/.test(l);
  while (i < lines.length) {
    const line = lines[i];
    if (!line.trim()) {
      i++;
      continue;
    }
    const fence = FENCE.exec(line);
    if (fence) {
      const code: string[] = [];
      for (i++; i < lines.length && !lines[i].trim().startsWith(fence[1]); i++) code.push(lines[i]);
      i++;
      out.push({ kind: 'code', text: code.join('\n') });
      continue;
    }
    const heading = HEADING.exec(line);
    if (heading) {
      // The name of the share is the only first heading on the page.
      out.push({ kind: 'heading', level: heading[1].length <= 2 ? 2 : 3, children: parseInline(heading[2]) });
      i++;
      continue;
    }
    if (RULE.test(line)) {
      out.push({ kind: 'line' });
      i++;
      continue;
    }
    if (/^ {0,3}>/.test(line) && depth < DEEPEST) {
      const inside: string[] = [];
      for (; i < lines.length && /^ {0,3}>/.test(lines[i]); i++) inside.push(lines[i].replace(/^ {0,3}> ?/, ''));
      out.push({ kind: 'quote', blocks: parseText(inside.join('\n'), depth + 1) });
      continue;
    }
    const first = ITEM.exec(line);
    if (first) {
      const items: string[] = [];
      for (; i < lines.length; i++) {
        const next = ITEM.exec(lines[i]);
        if (next && !next[1] === !first[1]) items.push(next[3]);
        else if (/^\s+\S/.test(lines[i]) && !next) items[items.length - 1] += '\n' + lines[i].trim();
        else break;
      }
      out.push({ kind: 'list', ordered: !first[1], start: Number(first[2] ?? 1), items: items.map((x) => parseInline(x)) });
      continue;
    }
    const words = [line];
    for (i++; i < lines.length && !starts(lines[i]); i++) words.push(lines[i]);
    out.push({ kind: 'text', children: parseInline(words.join('\n').trim()) });
  }
  return out;
}

export type Inline =
  | { t: 'text' | 'code'; v: string }
  | { t: 'b' | 'i' | 's'; c: Inline[] }
  | { t: 'a'; href: string; c: Inline[] }
  | { t: 'br' };
export interface Item {
  b: Block[];
  /** Set for items with a box to tick. */
  done?: boolean;
}
export type Block =
  | { t: 'h'; n: number; c: Inline[] }
  | { t: 'p'; c: Inline[] }
  | { t: 'pre'; v: string; lang: string }
  | { t: 'q'; b: Block[] }
  | { t: 'list'; ordered: boolean; start: number; items: Item[] }
  | { t: 'hr' }
  | { t: 'table'; head: Inline[][]; rows: Inline[][][] };

/** Only complete addresses of these kinds become links. Everything else stays text. */
export function safeLink(raw: string): string | null {
  const s = raw.trim();
  if (!/^(https?:\/\/|mailto:)[^\s<>"\\\u0000-\u001f]+$/i.test(s)) return null;
  try {
    const u = new URL(s);
    return ['http:', 'https:', 'mailto:'].includes(u.protocol) ? u.href : null;
  } catch {
    return null;
  }
}

const DEEPEST = 6;
/** How far the end of a piece may be away from its start. Keeps files full of opening brackets fast. */
const REACH = 2000;

function find(s: string, what: string, from: number): number {
  const i = s.slice(from, from + REACH).indexOf(what);
  return i < 0 ? -1 : from + i;
}

/** The bracket that ends an address, which may have brackets of its own. */
function closing(s: string, from: number): number {
  for (let i = from, open = 0; i < Math.min(s.length, from + REACH); i++) {
    if (s[i] === '(') open++;
    else if (s[i] === ')' && open-- === 0) return i;
  }
  return -1;
}

export function inline(s: string, depth = 0): Inline[] {
  const out: Inline[] = [];
  let plain = '';
  const flush = () => {
    if (plain) out.push({ t: 'text', v: plain });
    plain = '';
  };
  const push = (x: Inline, to: number) => {
    flush();
    out.push(x);
    i = to;
  };
  let i = 0;
  while (i < s.length) {
    const c = s[i];
    if (c === '\\' && /[!-/:-@[-`{-~]/.test(s[i + 1] ?? '')) {
      plain += s[i + 1];
      i += 2;
      continue;
    }
    if (c === '\n') {
      const hard = plain.endsWith('  ');
      plain = plain.trimEnd();
      if (hard) push({ t: 'br' }, i + 1);
      else {
        plain += ' ';
        i++;
      }
      continue;
    }
    if (c === '`') {
      let n = 1;
      while (s[i + n] === '`') n++;
      const fence = '`'.repeat(n);
      const end = find(s, fence, i + n);
      if (end > 0) {
        push({ t: 'code', v: s.slice(i + n, end).replace(/\n/g, ' ').replace(/^ (.+) $/, '$1') }, end + n);
      } else {
        plain += fence;
        i += n;
      }
      continue;
    }
    if (depth < DEEPEST) {
      const before = s[i - 1] ?? ' ';
      const strong = s.startsWith('**', i) || (s.startsWith('__', i) && /\W/.test(before));
      if (strong || s.startsWith('~~', i)) {
        const mark = s.slice(i, i + 2);
        const end = find(s, mark, i + 2);
        if (end > i + 2 && !/\s/.test(s[i + 2])) {
          push({ t: strong ? 'b' : 's', c: inline(s.slice(i + 2, end), depth + 1) }, end + 2);
          continue;
        }
      } else if (c === '*' || (c === '_' && /\W/.test(before))) {
        const end = find(s, c, i + 1);
        if (end > i + 1 && !/\s/.test(s[i + 1]) && !/\s/.test(s[end - 1]) && (c === '*' || !/\w/.test(s[end + 1] ?? ''))) {
          push({ t: 'i', c: inline(s.slice(i + 1, end), depth + 1) }, end + 1);
          continue;
        }
      }
      // Pictures are not fetched, they would tell strangers who reads this. Their description becomes the link.
      const at = c === '!' && s[i + 1] === '[' ? i + 1 : i;
      if (s[at] === '[') {
        const mid = find(s, '](', at + 1);
        const end = mid < 0 ? -1 : closing(s, mid + 2);
        if (end > 0) {
          const label = inline(s.slice(at + 1, mid), depth + 1);
          const href = safeLink(s.slice(mid + 2, end).replace(/\s+["'(].*$/, ''));
          if (href) push({ t: 'a', href, c: label.length ? label : [{ t: 'text', v: href }] }, end + 1);
          else {
            flush();
            out.push(...label);
            i = end + 1;
          }
          continue;
        }
      }
      if (c === '<' || ((c === 'h' || c === 'm') && /\W/.test(before))) {
        const rest = s.slice(i, i + REACH);
        const m = c === '<' ? /^<((?:https?:\/\/|mailto:)[^\s<>]+)>/i.exec(rest) : /^(https?:\/\/[^\s<>"]+[^\s<>"'.,;:!?)\]*_])/i.exec(rest);
        const href = m && safeLink(m[1]);
        if (href) {
          push({ t: 'a', href, c: [{ t: 'text', v: m[1] }] }, i + m[0].length);
          continue;
        }
      }
    }
    plain += c;
    i++;
  }
  flush();
  return out;
}

const cells = (line: string): string[] =>
  line
    .trim()
    .replace(/^\||\|$/g, '')
    .split('|')
    .map((x) => x.trim());
const BULLET = /^( {0,3})([-*+]|\d{1,9}[.)])( +|$)/;
const RULE = /^ {0,3}([-*_])[ \t]*(\1[ \t]*){2,}$/;

/** Turns Markdown into plain data. HTML in it is not run and not hidden, it appears as the text it is. */
export function markdown(text: string, depth = 0): Block[] {
  const lines = text.replace(/\r\n?/g, '\n').replace(/\t/g, '    ').split('\n');
  const out: Block[] = [];
  let para: string[] = [];
  const flush = () => {
    if (para.length) out.push({ t: 'p', c: inline(para.join('\n').trim()) });
    para = [];
  };
  let i = 0;
  while (i < lines.length) {
    const line = lines[i];
    if (!line.trim()) {
      flush();
      i++;
      continue;
    }
    const fence = /^ {0,3}(`{3,}|~{3,})\s*([\w+#-]*)/.exec(line);
    if (fence) {
      flush();
      const body: string[] = [];
      for (i++; i < lines.length && !lines[i].trimStart().startsWith(fence[1]); i++) body.push(lines[i]);
      i++;
      out.push({ t: 'pre', v: body.join('\n'), lang: fence[2].toLowerCase() });
      continue;
    }
    const head = /^ {0,3}(#{1,6}) +(.*)$/.exec(line);
    if (head) {
      flush();
      out.push({ t: 'h', n: head[1].length, c: inline(head[2].trim().replace(/ #+$/, '')) });
      i++;
      continue;
    }
    if (para.length === 1 && /^ {0,3}(=+|-+) *$/.test(line)) {
      out.push({ t: 'h', n: line.includes('=') ? 1 : 2, c: inline(para[0].trim()) });
      para = [];
      i++;
      continue;
    }
    if (RULE.test(line)) {
      flush();
      out.push({ t: 'hr' });
      i++;
      continue;
    }
    if (depth < DEEPEST && /^ {0,3}>/.test(line)) {
      flush();
      const body: string[] = [];
      for (; i < lines.length && lines[i].trim() && (/^ {0,3}>/.test(lines[i]) || !BULLET.test(lines[i])); i++) body.push(lines[i].replace(/^ {0,3}> ?/, ''));
      out.push({ t: 'q', b: markdown(body.join('\n'), depth + 1) });
      continue;
    }
    const bullet = BULLET.exec(line);
    if (depth < DEEPEST && bullet && (!para.length || bullet[3])) {
      flush();
      const ordered = /\d/.test(bullet[2]);
      const items: Item[] = [];
      while (i < lines.length) {
        const m = BULLET.exec(lines[i]);
        if (!m || /\d/.test(m[2]) !== ordered || RULE.test(lines[i])) break;
        const deep = m[1].length + m[2].length + 1;
        const body = [lines[i].slice(deep)];
        for (i++; i < lines.length; i++) {
          const l = lines[i];
          const indent = l.length - l.trimStart().length;
          if (!l.trim()) {
            // An empty line belongs to the item only if something indented follows.
            const after = lines[i + 1] ?? '';
            if (after.trim() && after.length - after.trimStart().length >= deep) body.push('');
            else break;
          } else if (indent >= deep) body.push(l.slice(deep));
          else if (indent >= 2 && BULLET.test(l.trimStart())) body.push(l.slice(indent));
          else if (BULLET.test(l) || /^ {0,3}(#{1,6} |>|```|~~~)/.test(l)) break;
          else body.push(l.trimStart());
        }
        const box = /^ *\[([ xX])\] +/.exec(body[0]);
        if (box) body[0] = body[0].slice(box[0].length);
        items.push({ b: markdown(body.join('\n'), depth + 1), ...(box ? { done: box[1] !== ' ' } : {}) });
        if (!lines[i]?.trim() && BULLET.test(lines[i + 1] ?? '')) i++;
      }
      out.push({ t: 'list', ordered, start: ordered ? parseInt(bullet[2], 10) : 1, items });
      continue;
    }
    if (line.includes('|') && !para.length && /^ {0,3}\|?[ :]*-+[ :]*(\|[ :]*-+[ :]*)*\|? *$/.test((lines[i + 1] ?? '').slice(0, REACH)) && lines[i + 1].includes('-')) {
      const top = cells(line);
      const rows: Inline[][][] = [];
      for (i += 2; i < lines.length && lines[i].includes('|'); i++) {
        const row = cells(lines[i]);
        rows.push(top.map((_, n) => inline(row[n] ?? '')));
      }
      out.push({ t: 'table', head: top.map((x) => inline(x)), rows });
      continue;
    }
    para.push(line.trimStart());
    i++;
  }
  flush();
  return out;
}

import { highlight, languageOf } from './highlight';
import { Block, inline, markdown, safeLink } from './markdown-parser';

describe('safeLink', () => {
  for (const good of ['https://example.org/a?b=1#c', 'http://example.org', 'mailto:someone@example.org', 'HTTPS://EXAMPLE.org'])
    it(`lets ${good} through`, () => expect(safeLink(good)).not.toBeNull());
  for (const bad of ['javascript:alert(1)', 'JaVaScRiPt:alert(1)', 'java\nscript:alert(1)', 'data:text/html,<b>', '//example.org', '/admin', 'vbscript:x', 'https://a b', 'ftp://x.org', ''])
    it(`refuses ${JSON.stringify(bad)}`, () => expect(safeLink(bad)).toBeNull());
});

describe('markdown', () => {
  it('knows the usual blocks', () => {
    const kinds = markdown('# A\n\ntext\nmore\n\n- a\n- b\n\n1. x\n\n> q\n\n---\n\n```js\nlet a\n```\n\n| a | b |\n|---|---|\n| 1 | 2 |').map((b) => b.t);
    expect(kinds).toEqual(['h', 'p', 'list', 'list', 'q', 'hr', 'pre', 'table']);
  });
  it('keeps lists in lists and ticks', () => {
    const [list] = markdown('- [x] a\n  - b\n- [ ] c') as [Extract<Block, { t: 'list' }>];
    expect(list.items.map((i) => i.done)).toEqual([true, false]);
    expect(list.items[0].b.map((b) => b.t)).toEqual(['p', 'list']);
  });
  it('never makes HTML or a dangerous link', () => {
    expect(inline('<img src=x onerror=alert(1)>')).toEqual([{ t: 'text', v: '<img src=x onerror=alert(1)>' }]);
    expect(inline('[x](javascript:alert(1))')).toEqual([{ t: 'text', v: 'x' }]);
    expect(inline('![image](https://example.org/a.png)')).toEqual([{ t: 'a', href: 'https://example.org/a.png', c: [{ t: 'text', v: 'image' }] }]);
  });
  it('leaves names with underscores alone', () => expect(inline('a_b_c 2 * 3 * 4')).toEqual([{ t: 'text', v: 'a_b_c 2 * 3 * 4' }]));
  it('stays fast with files made to be slow', () => {
    const began = performance.now();
    for (const s of ['[', '*a ', '**a', '> ', '`', '![](', '_a', '- ', '|', '~~a', '<http://', '# ']) markdown(s.repeat(100_000 / s.length));
    markdown('- a\n'.repeat(25_000));
    markdown('a|b\n-|-\n'.repeat(12_000));
    expect(performance.now() - began).toBeLessThan(6000);
  });
});

describe('highlight', () => {
  const words = (text: string, language: string) => highlight(text, language).map((m) => `${m.tone}:${text.slice(m.from, m.to)}`);
  it('finds words, texts, numbers and notes', () =>
    expect(words('const a = "x\\"y" + 12; // const', 'ts')).toEqual(['key:const', 'text:"x\\"y"', 'number:12', 'note:// const']));
  it('tells names from values in JSON', () => expect(words('{"a": "b", "c": true}', 'json')).toEqual(['key:"a"', 'text:"b"', 'key:"c"', 'key:true']));
  it('does not take a colour for a note', () => expect(words('a: x#y # z', 'yaml')).toEqual(['key:a', 'note:# z']));
  it('marks what a patch adds and removes', () => expect(words('+a\n-b\n c', 'diff')).toEqual(['plus:+a', 'minus:-b']));
  it('survives what has no end', () => {
    for (const s of ['/* a', '`a', '"a', '"\\', '<!-- a', '"""a', '<']) for (const l of ['ts', 'py', 'html', 'json']) for (const m of highlight(s, l)) expect(m.to).toBeLessThanOrEqual(s.length);
  });
  it('knows the ending of a name', () => expect(['a.TS', 'b.patch', 'x.yml', 'golang'].map(languageOf)).toEqual(['ts', 'diff', 'yaml', 'go']));
});

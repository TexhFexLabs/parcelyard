import { accentColours, contrast, parseHex } from './accent';
import { parseInline, parseText, safeHref } from './page-text';
import { qrCode } from './qr';

describe('page text', () => {
  it('knows the common forms', () => {
    const t = parseText('# Titel\n\nEin **fetter** und *schräger* `Text`\nmit [Link](https://a.de/x_(y)).\n\n- eins\n- zwei\n  weiter\n\n3. drei\n\n> Zitat\n\n```\n<b>\n```\n---');
    expect(t.map((b) => b.kind)).toEqual(['heading', 'text', 'list', 'list', 'quote', 'code', 'line']);
    expect(t[1]).toEqual({
      kind: 'text',
      children: [
        { kind: 'text', text: 'Ein ' },
        { kind: 'strong', children: [{ kind: 'text', text: 'fetter' }] },
        { kind: 'text', text: ' und ' },
        { kind: 'em', children: [{ kind: 'text', text: 'schräger' }] },
        { kind: 'text', text: ' ' },
        { kind: 'code', text: 'Text' },
        { kind: 'text', text: '\nmit ' },
        { kind: 'link', href: 'https://a.de/x_(y)', children: [{ kind: 'text', text: 'Link' }] },
        { kind: 'text', text: '.' },
      ],
    });
    expect(t[2]).toMatchObject({ ordered: false, items: [[{ text: 'eins' }], [{ text: 'zwei\nweiter' }]] });
    expect(t[3]).toMatchObject({ ordered: true, start: 3 });
  });
  it('opens nothing but pages and mails', () => {
    for (const bad of ['javascript:alert(1)', 'JaVaScRiPt:alert(1)', ' https://a.de', 'data:text/html,x', '//a.de', '/admin', 'https://', 'java\nscript:x', 'vbscript:x', 'file:///etc', 'https:\\\\a.de']) expect(safeHref(bad)).toBeNull();
    expect(safeHref('mailto:a@b.de')).toBe('mailto:a@b.de');
    expect(JSON.stringify(parseInline('[x](javascript:alert(1)) <img src=x onerror=y>'))).not.toContain('"link"');
  });
  it('leaves names_with_lines and 2*3*4 alone', () => expect(parseInline('a_b_c 2*3*4')).toEqual([{ kind: 'text', text: 'a_b_c 2*3*4' }]));
  it('takes long nonsense in its stride', () => {
    const began = performance.now();
    for (const s of ['*', '[', '`', '**a ', '>', '_a', '[a](', 'https://']) parseText(s.repeat(10000 / s.length));
    expect(performance.now() - began).toBeLessThan(3000);
  });
});

describe('accent', () => {
  it('can be read on both grounds, whatever was picked', () => {
    const grounds = { dark: ['#101113', '#17181b', '#0a0b0c'], light: ['#f2eee5', '#faf7f0', '#e9e4d8'] };
    for (const hex of ['#000000', '#ffffff', '#ffff00', '#0000ff', '#ff5a36', '#808080', '#00ff88'])
      for (const mode of ['dark', 'light'] as const) {
        const c = accentColours(hex, mode)!;
        for (const g of grounds[mode]) {
          expect(contrast(parseHex(c.accent)!, parseHex(g)!)).toBeGreaterThanOrEqual(3);
          expect(contrast(parseHex(c.ink)!, parseHex(g)!)).toBeGreaterThanOrEqual(4.5);
        }
        expect(contrast(parseHex(c.on)!, parseHex(c.accent)!)).toBeGreaterThanOrEqual(4.3);
      }
    expect(accentColours('red', 'dark')).toBeNull();
  });
});

describe('qrCode', () => {
  it('has the size its text needs', () => {
    expect(qrCode('A').length).toBe(21);
    expect(qrCode('https://files.example.org/s/abcdefghijklmnopqrstuvwxyz').length).toBe(33);
    expect(qrCode('x'.repeat(287)).length).toBe(65);
    expect(() => qrCode('x'.repeat(288))).toThrow();
  });
});

import { signal } from '@angular/core';
import { visible } from '../ui/window';
import { NO_FILTERS, activeFilters, isSearch, sorted, toQuery } from './filters';
import { inLanes } from './lanes';
import { Selection } from './selection';

const up = { by: 'name', desc: false } as const;

describe('filters', () => {
  it('turn the address into a question for the server', () => {
    const q = new URLSearchParams(toQuery({ ...NO_FILTERS, q: ' a&b=100% ', kind: 'image', size: '1-100', tag: 't', within: '1' }, 'ordner', { by: 'size', desc: true }));
    expect(Object.fromEntries(q)).toEqual({ q: 'a&b=100%', kind: 'image', min: '1000000', max: '100000000', tag: 't', folder: 'ordner', sort: 'size', desc: '1' });
  });
  it('ignore nonsense in the address', () => {
    const q = new URLSearchParams(toQuery({ ...NO_FILTERS, size: 'abc', from: 'gestern', until: '1' }, undefined, up));
    expect(Object.fromEntries(q)).toEqual({ sort: 'name' });
  });
  it('last until the end of the chosen day', () => {
    const q = new URLSearchParams(toQuery({ ...NO_FILTERS, from: '2026-12-01', until: '2026-12-01' }, undefined, up));
    expect(Number(q.get('until')) - Number(q.get('from'))).toBe(86399);
  });
  it('are only a search if they limit something', () => {
    expect(isSearch({ ...NO_FILTERS, within: '1', q: '  ' })).toBe(false);
    expect(activeFilters({ ...NO_FILTERS, from: '2026-01-01', until: '2026-02-01', kind: 'image' })).toBe(2);
  });
});

describe('sorted', () => {
  const f = (name: string, size: number, createdAt = 0) => ({ name, size, createdAt });
  const names = (by: 'name' | 'size' | 'date', desc: boolean) => sorted([f('Blatt 10', 1, 3), f('blatt 2', 1, 1), f('Äpfel', 9, 2)], { by, desc }, (x) => x.size).map((x) => x.name);
  it('counts like people', () => expect(names('name', false)).toEqual(['Äpfel', 'blatt 2', 'Blatt 10']));
  it('goes by size and then by name', () => expect(names('size', false)).toEqual(['blatt 2', 'Blatt 10', 'Äpfel']));
  it('goes backwards', () => expect(names('date', true)).toEqual(['Blatt 10', 'Äpfel', 'blatt 2']));
});

describe('visible', () => {
  it('draws short lists as a whole', () => expect(visible(0, 800, 48, 80)).toEqual({ from: 0, to: 80 }));
  it('draws a small part of a long one', () => {
    for (const above of [-300, 0, 5000, 120_000, 239_000, 999_999]) {
      const { from, to } = visible(above, 800, 48, 5000);
      expect(to - from).toBeLessThan(60);
      expect(from).toBeGreaterThanOrEqual(0);
      if (above >= 0 && above < 239_000) {
        expect(from * 48).toBeLessThanOrEqual(above);
        expect(to * 48).toBeGreaterThanOrEqual(above + 800);
      }
    }
  });
});

describe('Selection', () => {
  const ids = signal(['a', 'b', 'c', 'd', 'e']);
  it('takes a whole range with Shift, in both directions, and gives it back', () => {
    const s = new Selection(ids);
    s.toggle('d');
    s.toggle('b', true);
    expect(s.list()).toEqual(['b', 'c', 'd']);
    s.toggle('e');
    s.toggle('c', true);
    expect(s.list()).toEqual(['b']);
    s.toggleAll();
    expect(s.all()).toBe(true);
  });
  it('begins anew if the first one has gone', () => {
    const s = new Selection(ids);
    s.toggle('weg');
    s.toggle('c', true);
    s.keep();
    expect(s.list()).toEqual(['c']);
    expect(s.size()).toBe(1);
  });
});

describe('inLanes', () => {
  it('does everything, but nothing new after an error', async () => {
    const done: number[] = [];
    await inLanes([1, 2, 3, 4, 5], async (n) => done.push(n), 2);
    expect(done.sort()).toEqual([1, 2, 3, 4, 5]);
    let begun = 0;
    await expect(
      inLanes(Array.from({ length: 50 }), async () => {
        begun++;
        throw new Error('x');
      }, 3),
    ).rejects.toThrow('x');
    expect(begun).toBeLessThanOrEqual(3);
  });
});

import { dayOf, endOfDay } from './dates';
import { MIN_SHARE_PASSWORD, makePassword } from './password';
import { detectPlatform } from './platform';
import { de, en } from './texts';
import { Pace } from './uploads';

describe('detectPlatform', () => {
  const cases: [string, number, string][] = [
    ['Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)', 0, 'mac'],
    ['Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)', 5, 'ios'],
    ['Mozilla/5.0 (Windows NT 10.0; Win64; x64)', 0, 'windows'],
    ['Mozilla/5.0 (Linux; Android 16; Pixel 10)', 5, 'android'],
    ['Mozilla/5.0 (X11; Linux x86_64)', 0, 'linux'],
    ['curl/8', 0, ''],
  ];
  for (const [ua, touch, want] of cases) it(`${ua} with ${touch} touch points`, () => expect(detectPlatform(ua, touch)).toBe(want));
});

describe('makePassword', () => {
  it('is long enough, readable and never the same', () => {
    const many = Array.from({ length: 200 }, makePassword);
    expect(many.every((p) => /^[a-km-z2-9]{5}(-[a-km-z2-9]{5}){2}$/.test(p) && p.length >= MIN_SHARE_PASSWORD)).toBe(true);
    expect(new Set(many).size).toBe(200);
  });
});

describe('Pace', () => {
  /** A line that gives every part 5 MB/s, up to what it can carry in total. */
  const settle = (line: number) => {
    const p = new Pace();
    const seen: number[] = [];
    for (let i = 0; i < 40; i++) {
      p.report(Math.min(line, p.lanes * 5));
      seen.push(p.lanes);
    }
    return seen;
  };
  it('uses more lanes as long as they help', () => expect(settle(1000).at(-1)).toBe(8));
  it('does not pile up parts on a slow line', () => expect(Math.max(...settle(12))).toBeLessThanOrEqual(4));
  it('halves after trouble', () => {
    const p = new Pace();
    p.lanes = 8;
    p.stumble();
    expect(p.lanes).toBe(4);
  });
});

describe('dates', () => {
  it('lasts until the end of the chosen day', () => {
    const end = endOfDay('2026-12-31');
    expect(dayOf(end)).toBe('2026-12-31');
    expect(dayOf(end + 1)).toBe('2027-01-01');
  });
});

describe('texts', () => {
  const empty = (o: object, path = ''): string[] =>
    Object.entries(o).flatMap(([k, v]) => (typeof v === 'object' ? empty(v, `${path}${k}.`) : v === '' && k !== '' ? [path + k] : []));
  const keys = (o: object, path = ''): string[] => Object.entries(o).flatMap(([k, v]) => (typeof v === 'object' ? keys(v, `${path}${k}.`) : [path + k])).sort();
  it('exist in both languages', () => {
    expect(keys(en)).toEqual(keys(de));
    expect([...empty(de), ...empty(en)]).toEqual([]);
  });
});

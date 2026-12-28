import { forecast, fromMbit, lineSpeed, parseNumber, span, toMbit } from './forecast';
import { rate } from './line-test';
import { Pulse, Transfer } from './space';

describe('forecast', () => {
  it('goes at the pace of the slowest link', () => {
    const f = forecast(16e9, [
      { what: 'read', speed: 500e6 },
      { what: 'home', speed: fromMbit(40) },
      { what: 'receiver', speed: fromMbit(100) },
    ]);
    expect(f.slowest?.what).toBe('home');
    expect(f.seconds).toBe(3200);
    expect(f.unknown).toEqual([]);
  });
  it('names what nobody has measured', () => {
    const f = forecast(1e9, [
      { what: 'line', speed: 0 },
      { what: 'write', speed: 100e6 },
    ]);
    expect(f.seconds).toBe(10);
    expect(f.unknown.map((l) => l.what)).toEqual(['line']);
    expect(forecast(1e9, [{ what: 'line', speed: 0 }]).slowest).toBeNull();
  });
  it('writes lines like the providers do', () => {
    expect(lineSpeed(fromMbit(42.5), 'de')).toBe('42,5 Mbit/s');
    expect(lineSpeed(fromMbit(940), 'de')).toBe('940 Mbit/s');
    expect(lineSpeed(fromMbit(2500), 'en')).toBe('2.5 Gbit/s');
  });
  it('converts megabits both ways', () => expect(toMbit(fromMbit(42.5))).toBeCloseTo(42.5));
});

describe('span', () => {
  const cases: [number, string][] = [
    [0, '< 1 s'],
    [0.4, '< 1 s'],
    [59.6, '60 s'],
    [125, '2 min 5 s'],
    [180, '3 min'],
    [3200, '53 min'],
    [9600, '2 h 40 min'],
    [7200, '2 h'],
    [200000, '2 d 8 h'],
    [NaN, '< 1 s'],
  ];
  for (const [s, want] of cases) it(`${s} is ${want}`, () => expect(span(s)).toBe(want));
});

describe('parseNumber', () => {
  it('takes comma and point', () => {
    expect(parseNumber(' 42,5 ')).toBe(42.5);
    expect(parseNumber('42.5')).toBe(42.5);
    expect(parseNumber('')).toBeNaN();
    expect(parseNumber('-3')).toBeNaN();
    expect(parseNumber('1e9')).toBeNaN();
  });
});

describe('rate', () => {
  it('counts only what lies between the two moments', () => {
    // Four seconds at 1000 bytes per second, of which the middle two count.
    expect(rate([{ from: 0, to: 4000, bytes: 4000 }], 1000, 3000)).toBe(1000);
  });
  it('adds up requests that run side by side', () => {
    expect(
      rate(
        [
          { from: 0, to: 2000, bytes: 2000 },
          { from: 1000, to: 3000, bytes: 4000 },
        ],
        1000,
        2000,
      ),
    ).toBe(3000);
  });
  it('is zero without anything to count', () => expect(rate([], 5, 5)).toBe(0));
});

describe('Pulse', () => {
  const at = (done: number, id = 'a') => ({ kind: 'download', id, done }) as Transfer;
  it('follows the last seconds and forgets what has ended', () => {
    const p = new Pulse();
    p.note(0, [at(0)]);
    expect(p.speed(at(0))).toBe(0);
    p.note(1000, [at(5000)]);
    expect(p.speed(at(5000))).toBe(5000);
    for (let s = 2; s <= 12; s++) p.note(s * 1000, [at(5000 + (s - 1) * 1000)]);
    expect(p.speed(at(0))).toBe(1000);
    p.note(13000, []);
    expect(p.speed(at(0))).toBe(0);
  });
});

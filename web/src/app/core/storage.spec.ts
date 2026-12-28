import { TestBed } from '@angular/core/testing';
import { Place } from './api';
import { I18n } from './i18n';
import { Storage } from './storage';

describe('Storage.explain', () => {
  const place = (p: Partial<Place>): Place => ({ choice: '', effective: 'auto', state: 'server', percent: 0, reason: '', ...p });
  let storage: Storage;
  let i18n: I18n;
  beforeEach(() => {
    storage = TestBed.inject(Storage);
    i18n = TestBed.inject(I18n);
    i18n.lang.set('de');
  });

  it('names the rule if it was followed', () => {
    expect(storage.explain(place({ state: 'ready' }), 83e6, 'default')).toBe('Liegt in R2, weil sie mindestens 50 MB groß und offen freigegeben ist.');
    expect(storage.explain(place({ state: 'copying', percent: 42 }), 83e6, 'default')).toContain('(42 %)');
  });
  it('names what keeps the file here', () => {
    expect(storage.explain(place({ reason: 'small' }), 9, 'default')).toContain('kleiner als 50 MB');
    expect(storage.explain(place({ reason: 'small', effective: 'r2' }), 0, 'file')).toBe('Liegt nur auf deinem Server, weil sie leer ist.');
    expect(storage.explain(place({ reason: 'password', effective: 'r2', choice: 'r2' }), 9, 'file')).toContain('Passwort');
    expect(storage.explain(place({ state: 'waiting', reason: 'budget' }), 9, 'file')).toContain('Wartet');
    expect(storage.explain(place({ state: 'ready', reason: 'reads' }), 9, 'file')).toContain('dein Server liefert aus');
  });
  it('adds up how much is in R2', () => {
    const files = (...p: [number, Partial<Place>][]) => p.map(([size, x]) => ({ size, place: place(x) }));
    expect(Storage.travel(files([100, {}]))).toEqual({ level: 0, flow: '' });
    expect(Storage.travel(files([300, { state: 'ready' }], [100, { state: 'copying', percent: 40 }]))).toEqual({ level: 85, flow: 'in' });
    expect(Storage.travel(files([0, { state: 'ready' }], [3, { state: 'ready' }]))).toEqual({ level: 100, flow: '' });
    expect(Storage.travel(files([9, { state: 'waiting' }]))).toEqual({ level: 0, flow: 'in' });
    expect(Storage.travel(files([9, { state: 'waiting', reason: 'budget' }]))).toEqual({ level: 0, flow: '' });
    expect(Storage.travel(files([9, { state: 'removing' }]))).toEqual({ level: 0, flow: 'out' });
  });
  it('names who chose', () => {
    expect(storage.explain(place({ effective: 'server', choice: 'server' }), 9, 'file')).toBe('Liegt nur auf deinem Server, weil du das für diese Datei so gewählt hast.');
    expect(storage.explain(place({ effective: 'server' }), 9, 'share')).toContain('für ihre Freigabe');
    expect(storage.explain(place({ effective: 'server' }), 9, 'default')).toContain('Vorgabe');
  });
  it('has a clause for every reason in both languages', () => {
    for (const lang of ['de', 'en'] as const) {
      i18n.lang.set(lang);
      const t = i18n.t().storage;
      for (const reason of Object.keys(t.reasons)) expect(t.why[reason], reason).toBeDefined();
    }
  });
});

import { describe, expect, it } from 'vitest';
import { passage } from '../ui/who-gets-in';
import { PREFIXES, Wish, hostsFor, notes, notPrivate, pages, settle, steps } from './wish';
import { de, en } from './texts';

const WAYS = ['home', 'proxy', 'cloudflare', 'tailscale'] as const;
const GUARDS = ['devices', 'inside', 'nothing'] as const;
const SHARINGS = ['link', 'password', 'private', 'off'] as const;
const every = WAYS.flatMap((way) => GUARDS.flatMap((guard) => SHARINGS.map((sharing) => ({ way, guard, sharing }) as Wish)));

describe('the assistant', () => {
  it('asks only what matters', () => {
    expect(pages('links', { way: 'home', guard: 'devices', sharing: 'link' })).toEqual(['start', 'reach', 'sum', 'run']);
    expect(pages('own', { way: 'cloudflare', guard: 'devices', sharing: 'link' })).toEqual(['start', 'reach', 'admin', 'share', 'address', 'sum', 'run', 'devices']);
    expect(pages('own', { way: 'tailscale', guard: 'devices', sharing: 'link' })).not.toContain('admin');
    expect(pages('own', { way: 'proxy', guard: 'inside', sharing: 'link' })).not.toContain('devices');
  });

  it('never leaves a choice the server would refuse', () => {
    for (const w of every) for (const p of ['links', 'private', 'own'] as const) for (const r2 of [true, false]) {
      const s = settle(p, w, r2);
      if (s.sharing === 'private') expect(notPrivate(s, r2)).toBe('');
      if (p === 'links') expect(s).toMatchObject({ guard: 'devices', sharing: 'link' });
    }
    // Whoever wants it private does not get open links instead without being told, unless nothing is open anyway.
    expect(settle('private', { way: 'cloudflare', guard: 'devices', sharing: 'link' }, true).sharing).toBe('password');
  });

  it('locks before it opens', () => {
    const names = steps({ way: 'cloudflare', guard: 'devices', sharing: 'link' }, { share: 'files.example.org', admin: 'files-admin.example.org' }, true).map(([k]) => k);
    expect(names.indexOf('lock')).toBeLessThan(names.indexOf('dns'));
  });

  it('has words for everything', () => {
    for (const t of [de, en]) for (const w of every) {
      for (const [k, host] of steps(w, { share: 'a', admin: 'b' }, true)) expect(t.welcome.todos[k](host)).toBeTruthy();
      for (const n of notes(w, true)) expect(t.welcome.notes[n], n).toBeTruthy();
      for (const who of ['stranger', 'guest', 'away', 'home'] as const) for (const target of ['share', 'admin'] as const) expect(t.welcome.passages[passage(target, who, w)[2]], `${target} ${who}`).toHaveLength(2);
    }
    expect(Object.keys(de.connect.states)).toEqual(Object.keys(en.connect.states));
    expect(Object.keys(de.device.todo)).toEqual(Object.keys(en.device.todo));
  });

  it('shows strangers a closed door unless the owner wants otherwise', () => {
    for (const w of every) {
      expect(passage('admin', 'stranger', w)[0]).toBe('stop');
      if (w.sharing === 'private' && w.way !== 'home') expect(passage('share', 'guest', w)[0]).toBe('stop');
    }
  });

  it('proposes two different names right below the domain', () => {
    for (const p of PREFIXES) {
      const h = hostsFor(p, 'example.org');
      expect(h.shareHost).not.toBe(h.adminHost);
      for (const host of Object.values(h)) expect(host.replace('.example.org', '')).toMatch(/^[a-z-]+$/);
    }
  });
});

describe('the small signs', () => {
  it('have an explanation in both languages', () => {
    expect(Object.keys(de.tips)).toEqual(Object.keys(en.tips));
    for (const t of [de.tips, en.tips] as Record<string, string[]>[]) for (const [k, [what, text]] of Object.entries(t)) {
      expect(what.length, k).toBeGreaterThan(2);
      expect(text.length, k).toBeLessThan(260); // it is a hint, not a chapter
    }
  });
});

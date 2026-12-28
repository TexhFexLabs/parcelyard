import { Guard, Sharing, Way } from './connection';

/** What the assistant offers, apart from the page so it can be tested. */
export type Page = 'start' | 'reach' | 'admin' | 'share' | 'address' | 'sum' | 'run' | 'devices';
export type Preset = 'links' | 'private' | 'own';
export interface Wish {
  way: Way;
  guard: Guard;
  sharing: Sharing;
}

/** Certificates only make sense where a browser meets strangers. */
export const guarded = (w: Wish) => (w.way === 'proxy' || w.way === 'cloudflare') && w.guard === 'devices';

/** The pages, which depend on the answers. */
export function pages(preset: Preset, w: Wish): Page[] {
  const domain = w.way === 'proxy' || w.way === 'cloudflare';
  return ['start', 'reach', ...(preset === 'own' && domain ? (['admin'] as const) : []), ...(preset === 'own' ? (['share'] as const) : []), ...(domain ? (['address'] as const) : []), 'sum', 'run', ...(guarded(w) ? (['devices'] as const) : [])];
}

/** Why shares cannot be private: the name of the text, or nothing. */
export function notPrivate(w: Wish, r2: boolean): '' | 'privateHome' | 'privateGuard' | 'privateR2' {
  if (w.way === 'home') return 'privateHome';
  if (w.way !== 'tailscale' && w.guard !== 'devices') return 'privateGuard';
  return r2 ? 'privateR2' : '';
}

/** Answers what the preset decides, and never leaves something chosen that is not possible. */
export function settle(preset: Preset, w: Wish, r2: boolean): Wish {
  const out = { ...w };
  if (preset !== 'own') {
    out.guard = 'devices';
    out.sharing = preset === 'private' ? 'private' : 'link';
  }
  if (out.sharing === 'private' && notPrivate(out, r2)) out.sharing = 'password';
  if (preset === 'private' && out.way === 'home') out.sharing = 'link';
  return out;
}

/** What happens, as names of texts, with the address they are about. */
export function steps(w: Wish, hosts: { share: string; admin: string }, http3: boolean): [string, string][] {
  const lock = guarded(w);
  switch (w.way) {
    case 'home':
      return [['home', '']];
    case 'tailscale':
      return [['tailscale', ''], ['check', '']];
    case 'proxy':
      return [...(lock ? [['ca', ''] as [string, string]] : []), ['template', ''], ['check', '']];
    default:
      return [...(lock ? ([['lock', hosts.admin], ['stock', '']] as [string, string][]) : []), ...(lock && http3 ? [['http3', ''] as [string, string]] : []), ['tunnel', ''], ['dns', hosts.share], ...(lock ? [['dns', hosts.admin] as [string, string]] : []), ['check', '']];
  }
}

/** What the owner should know before, as names of texts. */
export function notes(w: Wish, left: boolean): string[] {
  const domain = w.way === 'proxy' || w.way === 'cloudflare';
  return [
    ...(guarded(w) ? ['devices'] : []),
    ...(guarded(w) && w.way === 'cloudflare' ? ['stock'] : []),
    ...(domain && w.guard === 'nothing' ? ['open'] : []),
    ...(domain && w.guard === 'inside' ? ['inside'] : []),
    ...(w.way === 'home' && w.sharing !== 'off' ? ['links'] : []),
    ...(w.sharing === 'password' || w.sharing === 'private' ? ['preview'] : []),
    ...(w.way === 'cloudflare' && w.sharing !== 'off' ? ['tunnel'] : []),
    ...(w.way === 'tailscale' && w.sharing !== 'off' ? ['funnel'] : []),
    'home',
    ...(left ? ['left'] : []),
  ];
}

/** Names to try below a domain, until one of them is free. */
export const PREFIXES = ['files', 'parcelyard', 'send', 'drop'];
export const hostsFor = (prefix: string, zone: string) => ({ shareHost: `${prefix}.${zone}`, adminHost: `${prefix}-admin.${zone}` });

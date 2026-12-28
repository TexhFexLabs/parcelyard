/** One link in the chain a file has to go through. Speed in bytes per second, 0: not known. */
export interface Link {
  what: 'line' | 'write' | 'read' | 'home' | 'receiver' | 'r2';
  speed: number;
}
export interface Forecast {
  links: Link[];
  /** The slowest of the links whose speed is known. */
  slowest: Link | null;
  seconds: number;
  /** Links nobody has measured yet. It may take longer because of them. */
  unknown: Link[];
}

/** Everything goes at the pace of the slowest link, because all of them work at the same time. */
export function forecast(bytes: number, links: Link[]): Forecast {
  const known = links.filter((l) => l.speed > 0);
  const slowest = known.length ? known.reduce((a, b) => (b.speed < a.speed ? b : a)) : null;
  return { links, slowest, seconds: slowest ? bytes / slowest.speed : 0, unknown: links.filter((l) => !(l.speed > 0)) };
}

/** Megabits, as the providers write them, in bytes per second. */
export const fromMbit = (mbit: number): number => (mbit * 1e6) / 8;
export const toMbit = (bytes: number): number => (bytes * 8) / 1e6;

/** The speed of a line the way providers write it. */
export function lineSpeed(bytes: number, lang: string): string {
  const mbit = toMbit(bytes);
  const [value, unit] = mbit < 1000 ? [mbit, 'Mbit/s'] : [mbit / 1000, 'Gbit/s'];
  return `${value.toLocaleString(lang, { maximumFractionDigits: value < 100 ? 1 : 0 })} ${unit}`;
}

/** A time span with the two units that matter, the same in every language. */
export function span(seconds: number): string {
  if (!(seconds >= 1)) return '< 1 s';
  const s = Math.round(seconds);
  if (s < 90) return `${s} s`;
  const m = Math.round(s / 60);
  if (s < 600) return s % 60 ? `${Math.floor(s / 60)} min ${s % 60} s` : `${s / 60} min`;
  if (m < 90) return `${m} min`;
  if (m < 48 * 60) return m % 60 ? `${Math.floor(m / 60)} h ${m % 60} min` : `${m / 60} h`;
  const h = Math.round(m / 60);
  return h % 24 ? `${Math.floor(h / 24)} d ${h % 24} h` : `${h / 24} d`;
}

/** Reads a number with a comma or a point. NaN if it is none. */
export const parseNumber = (text: string): number => (/^\s*\d+([.,]\d+)?\s*$/.test(text) ? Number(text.trim().replace(',', '.')) : NaN);

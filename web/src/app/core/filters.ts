import { endOfDay } from './dates';

/** A search as it stands in the address. Everything is text, empty means: does not matter. */
export interface Filters {
  q: string;
  kind: string;
  /** Megabytes, "1-100", "-1" or "1000-". */
  size: string;
  from: string;
  until: string;
  disk: string;
  tag: string;
  /** "1": only in the open folder and below. */
  within: string;
}
export const NO_FILTERS: Filters = { q: '', kind: '', size: '', from: '', until: '', disk: '', tag: '', within: '' };

export type SortBy = 'name' | 'size' | 'date';
export interface Sort {
  by: SortBy;
  desc: boolean;
}

/** How many filters are set beside the text. Where to look is not a filter of its own. */
export const activeFilters = (f: Filters): number => [f.kind, f.size, f.from || f.until, f.disk, f.tag].filter(Boolean).length;
export const isSearch = (f: Filters): boolean => !!f.q.trim() || activeFilters(f) > 0;

const day = /^\d{4}-\d\d-\d\d$/;

/** The same search for the server. What makes no sense in the address is left out. */
export function toQuery(f: Filters, folder: string | undefined, sort: Sort, offset = 0): string {
  const p = new URLSearchParams();
  const set = (k: string, v: string | number | undefined) => v && p.set(k, String(v));
  set('q', f.q.trim());
  set('kind', f.kind);
  const size = /^(\d*)-(\d*)$/.exec(f.size);
  if (size) {
    set('min', Number(size[1]) * 1e6);
    set('max', Number(size[2]) * 1e6);
  }
  if (day.test(f.from)) set('from', Math.floor(new Date(f.from + 'T00:00:00').getTime() / 1000));
  if (day.test(f.until)) set('until', endOfDay(f.until));
  set('volume', f.disk);
  set('tag', f.tag);
  if (f.within) set('folder', folder);
  p.set('sort', sort.by);
  if (sort.desc) p.set('desc', '1');
  set('offset', offset);
  return p.toString();
}

const names = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' });

/** Names in the order people expect: 2 before 10, a beside A. */
export function sorted<T extends { name: string; createdAt: number }>(list: readonly T[], { by, desc }: Sort, size: (x: T) => number): T[] {
  const way = desc ? -1 : 1;
  return [...list].sort((a, b) => {
    const d = by === 'size' ? size(a) - size(b) : by === 'date' ? a.createdAt - b.createdAt : 0;
    return (d || names.compare(a.name, b.name)) * way;
  });
}

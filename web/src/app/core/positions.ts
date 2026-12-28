import { Injectable, signal } from '@angular/core';

/** Where someone stopped: seconds, length in seconds, and when that was (seconds since 1970). */
export interface Spot {
  at: number;
  of: number;
  when: number;
}
export type Spots = ReadonlyMap<string, Spot>;

export const MOST_SPOTS = 200;
const OLDEST = 180 * 86400;
const STORE = 'parcelyard_positions';

/** Files are known by the beginning of their checksum. So the same recording is recognised everywhere, and no link is written down. */
export const spotKey = (sha: string | undefined): string => (sha ?? '').slice(0, 16);

/** Reads what is stored, and leaves out whatever is broken or old. */
export function readSpots(raw: string | null, now: number): Spots {
  const out = new Map<string, Spot>();
  try {
    for (const [key, v] of Object.entries(JSON.parse(raw ?? '{}') as Record<string, unknown>)) {
      if (!Array.isArray(v) || v.length !== 3 || !v.every((n) => typeof n === 'number' && Number.isFinite(n))) continue;
      const [at, of, when] = v as [number, number, number];
      if (at > 0 && at < of && now - when < OLDEST) out.set(key, { at, of, when });
    }
  } catch {
    /* not ours, start anew */
  }
  return out;
}

export function writeSpots(spots: Spots): string {
  return JSON.stringify(Object.fromEntries([...spots].map(([k, s]) => [k, [Math.round(s.at), Math.round(s.of), s.when]])));
}

/** Notes a position. The very beginning and the very end are none, very short sounds have none. The oldest ones go. */
export function noteSpot(spots: Spots, key: string, at: number, of: number, now: number): Spots {
  const next = new Map(spots);
  next.delete(key);
  if (key && Number.isFinite(of) && of >= 30 && at >= 5 && of - at > Math.min(15, of * 0.05)) next.set(key, { at, of, when: now });
  if (next.size <= MOST_SPOTS) return next;
  return new Map([...next].sort((a, b) => b[1].when - a[1].when).slice(0, MOST_SPOTS));
}

/** Remembers positions, only in this browser. If it keeps nothing, they last as long as the page. */
@Injectable({ providedIn: 'root' })
export class Positions {
  readonly all = signal<Spots>(this.stored() ?? new Map());

  constructor() {
    addEventListener('storage', (e) => {
      if (e.key === STORE) this.all.set(this.stored() ?? new Map());
    });
  }

  of(sha: string | undefined): Spot | undefined {
    return this.all().get(spotKey(sha));
  }
  note(sha: string | undefined, at: number, of: number): void {
    // Another tab may have written meanwhile.
    this.all.set(noteSpot(this.stored() ?? this.all(), spotKey(sha), at, of, Math.floor(Date.now() / 1000)));
    try {
      localStorage.setItem(STORE, writeSpots(this.all()));
    } catch {
      /* private mode, or full */
    }
  }

  private stored(): Spots | null {
    try {
      const raw = localStorage.getItem(STORE);
      return raw === null ? null : readSpots(raw, Date.now() / 1000);
    } catch {
      return null;
    }
  }
}

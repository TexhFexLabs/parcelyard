import { SystemData } from './api';

/** What the page about storage gets from the server. */
export interface Used {
  files: number;
  trash: number;
  earlier: number;
  uploads: number;
}
export interface Large {
  id: string;
  name: string;
  folderId: string | null;
  folder: string;
  size: number;
}
export interface SpaceDay {
  day: string;
  used: number;
  other: number;
  free: number;
}
export interface Health {
  model: string;
  passed: boolean | null;
  temperature: number | null;
  wear: number | null;
  written: number | null;
  hours: number | null;
  errors: number | null;
  reallocated: number | null;
  state: 'good' | 'warn' | 'bad';
  reasons: string[];
}
export interface Disk {
  name: string;
  default: boolean;
  error: boolean;
  total: number;
  free: number;
  /** Of it for new files, without the reserve. */
  room: number;
  other: number;
  used: Used;
  largest: Large[];
  days: SpaceDay[];
  health: Health | null;
}
/** One measurement in bytes per second. up goes towards the place, down comes from there. */
export interface Speed {
  place: string;
  at: number;
  up: number;
  down: number;
}
export interface Space {
  disks: Disk[];
  r2: SystemData['r2'] & { largest: Large[]; days: SpaceDay[] };
  reserve: number;
  speeds: Speed[];
  health: { state: 'off' | 'missing' | 'broken' | 'old' | 'ok'; at: number };
  /** Megabits per second, 0: not known. */
  homeUpload: number;
  homeSeen: number;
  trashDays: number;
  keptVersions: number;
}

export interface Transfer {
  kind: 'download' | 'view' | 'upload' | 'check' | 'move' | 'r2';
  id: string;
  name: string;
  share: string;
  size: number;
  done: number;
  /** Milliseconds since it began. */
  elapsed: number;
  country: string;
  target: string;
  waiting: boolean;
  /** Name of the account it belongs to. Then the server does not tell what it is. */
  account?: string;
}

export const sumUsed = (u: Used): number => u.files + u.trash + u.earlier + u.uploads;
/** The newest measurement of a place. The server sends the newest first. */
export const latest = (speeds: Speed[], place: string): Speed | undefined => speeds.find((s) => s.place === place);

/** Bytes per second of running transfers, taken over the last seconds of what the server says. */
export class Pulse {
  private readonly seen = new Map<string, [number, number][]>();

  /** Takes in one answer. at is the clock of the server in milliseconds. */
  note(at: number, list: Transfer[]): void {
    const now = new Set(list.map((t) => t.kind + t.id));
    for (const key of this.seen.keys()) if (!now.has(key)) this.seen.delete(key);
    for (const t of list) {
      const points = this.seen.get(t.kind + t.id) ?? [];
      points.push([at, t.done]);
      while (points.length > 2 && at - points[0][0] > 6000) points.shift();
      this.seen.set(t.kind + t.id, points);
    }
  }

  /** 0 as long as there are not two points far enough apart. */
  speed(t: Transfer): number {
    const points = this.seen.get(t.kind + t.id);
    if (!points || points.length < 2) return 0;
    const [first, last] = [points[0], points[points.length - 1]];
    return last[0] - first[0] < 500 ? 0 : Math.max(0, ((last[1] - first[1]) / (last[0] - first[0])) * 1000);
  }
}

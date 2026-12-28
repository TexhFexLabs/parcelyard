import { Injectable, inject } from '@angular/core';
import { Api, failure } from './api';
import { Speed } from './space';

/** One request that has ended: when it ran, in milliseconds, and how much it carried. */
export interface Sample {
  from: number;
  to: number;
  bytes: number;
}

/**
 * Bytes per second between two moments. A request that reaches beyond them counts with the share that lies inside. So
 * neither the start of the connection nor the end of the last requests distorts the result.
 */
export function rate(samples: Sample[], start: number, end: number): number {
  const bytes = samples.reduce((sum, s) => {
    const inside = Math.min(end, s.to) - Math.max(start, s.from);
    return inside > 0 ? sum + s.bytes * (inside / Math.max(1, s.to - s.from)) : sum;
  }, 0);
  return end > start ? (bytes / (end - start)) * 1000 : 0;
}

const LANES = 4;
const WARM_UP = 800;
const PHASE = 4500;
/** So long the last requests may take to end before they are cut off. */
const GRACE = 9000;
const FIRST = 256 * 1024;

/** Measures the line between this browser and the server in both directions, several requests at once. */
@Injectable({ providedIn: 'root' })
export class LineTest {
  private readonly api = inject(Api);

  async run(phase: (p: 'down' | 'up') => void, stop: AbortSignal): Promise<Speed> {
    const { run, max } = await this.api.post<{ run: string; max: number }>('/speed/line');
    const path = '/speed/line/' + run;
    let kept = false;
    try {
      phase('down');
      const down = await this.direction(max, stop, async (bytes, signal) => {
        const res = await fetch(`/api/admin${path}/down?bytes=${bytes}`, { headers: { 'X-Parcelyard': '1' }, cache: 'no-store', signal });
        if (!res.ok) throw failure(res.status, await res.text());
        return (await res.arrayBuffer()).byteLength;
      });
      phase('up');
      const data = noise(max);
      const up = await this.direction(max, stop, async (bytes, signal) => {
        const res = await fetch(`/api/admin${path}/up`, { method: 'POST', headers: { 'X-Parcelyard': '1', 'Content-Type': 'application/octet-stream' }, body: data.slice(0, bytes), signal });
        if (!res.ok) throw failure(res.status, await res.text());
        return ((await res.json()) as { bytes: number }).bytes;
      });
      const result = await this.api.post<Speed>(path + '/end', { up: Math.round(up), down: Math.round(down) });
      kept = true;
      return result;
    } finally {
      if (!kept) void this.api.post(path + '/end', { up: 0, down: 0 }).catch(() => undefined);
    }
  }

  private async direction(max: number, stop: AbortSignal, request: (bytes: number, signal: AbortSignal) => Promise<number>): Promise<number> {
    const began = performance.now();
    const samples: Sample[] = [];
    const signal = AbortSignal.any([stop, AbortSignal.timeout(PHASE + GRACE)]);
    const lane = async () => {
      let size = FIRST;
      while (performance.now() - began < PHASE) {
        const from = performance.now();
        const bytes = await request(size, signal);
        const to = performance.now();
        samples.push({ from, to, bytes });
        // About a second per request: long enough for the line to show what it can, short enough to end in time.
        size = Math.round(Math.min(max, size * 4, Math.max(64 * 1024, (bytes / Math.max(1, to - from)) * 1000)));
      }
    };
    const lanes = await Promise.allSettled(Array.from({ length: LANES }, lane));
    const broken = lanes.find((l) => l.status === 'rejected');
    // On a very slow line a request may be cut off. What has arrived until then still says something.
    if (broken && (stop.aborted || !samples.length || !signal.aborted)) throw broken.reason;
    const end = Math.min(began + PHASE, Math.max(...samples.map((s) => s.to)));
    return rate(samples, Math.min(began + WARM_UP, (began + end) / 2), end);
  }
}

/** Random bytes that nothing on the way can compress. */
function noise(length: number): Blob {
  const parts: Uint8Array<ArrayBuffer>[] = [];
  for (let left = length; left > 0; left -= 65536) parts.push(crypto.getRandomValues(new Uint8Array(Math.min(left, 65536))));
  return new Blob(parts);
}

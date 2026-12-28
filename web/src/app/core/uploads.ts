import { Injectable, computed, inject, signal } from '@angular/core';
import { Api, ApiError, Choice, ServerUpload, failure } from './api';
import { I18n } from './i18n';

export type UploadState = 'waiting' | 'running' | 'checking' | 'paused' | 'done' | 'error';

const FILES_AT_ONCE = 3;
const TRIES = 12;
/** How many parts of one file may be on their way together. The pace finds the best number in between. */
const LANES = { first: 3, min: 2, max: 8 };

const wait = (ms: number) => new Promise<void>((done) => setTimeout(done, ms));

async function sha256(data: ArrayBuffer): Promise<string> {
  // Only on https or localhost. The server computes the checksum in any case.
  if (!globalThis.crypto?.subtle) return '';
  const hash = new Uint8Array(await crypto.subtle.digest('SHA-256', data));
  return Array.from(hash, (b) => b.toString(16).padStart(2, '0')).join('');
}

/** What the server, or the way to it, may get over by itself. Waiting is all it takes. */
const offline = (err: unknown) => err instanceof ApiError && (err.status === 0 || [502, 503, 504, 520, 521, 522, 523, 524, 530].includes(err.status));

/**
 * Looks for the number of parts at once that brings the most. It tries one more as long as that makes a clear difference,
 * and takes one back when it does not. A break starts it again from few.
 */
export class Pace {
  lanes = LANES.first;
  private best = 0;
  private direction = 1;

  /** Bytes per second since the last call. */
  report(speed: number): void {
    if (speed > this.best * 1.08) this.direction = 1;
    else if (speed < this.best * 0.85) this.direction = -1;
    else this.direction = 0;
    this.best = this.direction ? speed : Math.max(this.best * 0.97, speed);
    this.lanes = Math.min(LANES.max, Math.max(LANES.min, this.lanes + this.direction));
  }
  stumble(): void {
    this.lanes = Math.max(LANES.min, Math.floor(this.lanes / 2));
    this.best = 0;
  }
}

export type PartState = 0 | 1 | 2; // missing, on its way, confirmed by the server
export interface PartNote {
  index: number;
  sha: string;
  ms: number;
  bytes: number;
}

/** One file on its way to the server. */
export class UploadJob {
  readonly state = signal<UploadState>('waiting');
  readonly error = signal('');
  readonly sent = signal(0);
  readonly speed = signal(0);
  readonly percent = computed(() => (this.file.size ? Math.min(100, Math.floor((this.sent() / this.file.size) * 100)) : 100));
  readonly secondsLeft = computed(() => (this.speed() > 0 ? (this.file.size - this.sent()) / this.speed() : 0));

  /** Everything below is for those who want to look closely. */
  readonly parts = signal<readonly PartState[]>([]);
  readonly notes = signal<readonly PartNote[]>([]);
  readonly lanes = signal(0);
  readonly repeats = signal(0);
  readonly chunk = signal(0);
  readonly speeds = signal<readonly number[]>([]);
  readonly offline = signal(false);
  readonly sha = signal('');

  /** Id of the upload, and later of the file. */
  id = '';
  controller = new AbortController();
  readonly running = new Map<number, number>();
  confirmed = 0;
  samples: [number, number][] = [];
  private plotted = 0;

  constructor(
    readonly key: number,
    readonly file: File,
    readonly folder: string | null,
    readonly replace = false,
  ) {}

  mark(index: number, state: PartState): void {
    this.parts.update((p) => p.map((x, i) => (i === index ? state : x)));
  }

  measure(): void {
    let sent = this.confirmed;
    for (const n of this.running.values()) sent += n;
    this.sent.set(sent);
    const now = performance.now();
    this.samples.push([now, sent]);
    while (this.samples.length > 2 && now - this.samples[0][0] > 8000) this.samples.shift();
    const [t0, s0] = this.samples[0];
    if (now - t0 > 700) this.speed.set(Math.max(0, ((sent - s0) / (now - t0)) * 1000));
    if (now - this.plotted > 500 && this.speed()) {
      this.plotted = now;
      this.speeds.update((l) => [...l.slice(-59), this.speed()]);
    }
  }
}

/** Sends files in parts, several at once, and continues after a break. */
@Injectable({ providedIn: 'root' })
export class Uploads {
  protected readonly api = inject(Api);
  private readonly i18n = inject(I18n);
  private nextKey = 0;

  readonly jobs = signal<UploadJob[]>([]);
  readonly active = computed(() => this.jobs().filter((j) => ['waiting', 'running', 'checking'].includes(j.state())));
  readonly finished = computed(() => this.jobs().filter((j) => j.state() === 'done'));
  /** Where the files of this round are kept. */
  readonly storage = signal<Choice>('');
  /** Disk for the files that come next, empty: like the folder. */
  readonly volume = signal('');
  /** Goes up with every file that arrived, so lists know when to reload. */
  readonly arrived = signal(0);

  constructor() {
    addEventListener('beforeunload', (e) => {
      if (this.active().length) e.preventDefault();
    });
  }

  add(files: { file: File; folder: string | null; replace?: boolean }[]): void {
    this.jobs.update((l) => [...l, ...files.map((f) => new UploadJob(this.nextKey++, f.file, f.folder, f.replace))]);
    this.next();
  }

  pause(job: UploadJob): void {
    job.state.set('paused');
    job.controller.abort();
    this.next();
  }

  resume(job: UploadJob): void {
    job.error.set('');
    job.controller = new AbortController();
    job.state.set('waiting');
    this.next();
  }

  async cancel(job: UploadJob): Promise<void> {
    job.controller.abort();
    this.jobs.update((l) => l.filter((j) => j !== job));
    this.next();
    if (job.id && job.state() !== 'done') await this.ask(job, 'DELETE', job.id).catch(() => undefined);
  }

  /** Holds for everything in the list, also for what is on its way or has arrived. */
  async keep(choice: Choice): Promise<void> {
    this.storage.set(choice);
    for (const j of this.jobs()) if (j.id) await this.api.put(`/files/${j.id}/storage`, { storage: choice });
    this.arrived.update((n) => n + 1);
  }

  clear(): void {
    this.jobs.update((l) => l.filter((j) => j.state() !== 'done'));
    if (!this.jobs().length) {
      this.storage.set('');
      this.volume.set('');
    }
  }

  /** Everything that concerns one upload. Guests go another way, see GuestUploads. */
  protected ask<T = void>(_job: UploadJob, method: string, path: string, body?: unknown): Promise<T> {
    return this.api.call<T>(method, '/api/admin/uploads/' + path, body);
  }
  protected partTarget(_job: UploadJob, id: string, index: number): { url: string; headers: Record<string, string> } {
    return { url: `/api/admin/uploads/${id}/parts/${index}`, headers: {} };
  }
  protected async checksum(job: UploadJob, _upload: ServerUpload): Promise<string> {
    return (await this.api.get<{ sha256: string }>('/files/' + job.id).catch(() => null))?.sha256 ?? '';
  }

  private next(): void {
    const running = this.jobs().filter((j) => j.state() === 'running' || j.state() === 'checking').length;
    for (const job of this.jobs()
      .filter((j) => j.state() === 'waiting')
      .slice(0, Math.max(0, FILES_AT_ONCE - running))) {
      job.state.set('running');
      void this.run(job, job.controller.signal);
    }
  }

  private async run(job: UploadJob, stop: AbortSignal): Promise<void> {
    try {
      let upload = await this.prepare(job, stop);
      for (let round = 0; ; round++) {
        await this.sendParts(job, upload, stop);
        await this.retry(stop, () => this.ask(job, 'POST', upload.id + '/complete', {}));
        if (stop.aborted) return;
        job.state.set('checking');
        for (let ms = 150; ; ms = Math.min(1500, ms * 1.5)) {
          upload = await this.retry(stop, () => this.ask<ServerUpload>(job, 'GET', upload.id));
          if (upload.state !== 'finishing') break;
          await wait(ms);
        }
        if (stop.aborted) return;
        if (upload.state === 'done') break;
        if (upload.state === 'failed' || round === 3) throw new Error(this.i18n.t().uploads.failed);
        job.state.set('running');
      }
      job.sent.set(job.file.size);
      job.sha.set(await this.checksum(job, upload));
      job.state.set('done');
      this.arrived.update((n) => n + 1);
    } catch (err) {
      if (stop.aborted) return;
      job.controller.abort();
      job.state.set('error');
      job.error.set(err instanceof ApiError ? this.i18n.error(err) : err instanceof DOMException ? this.i18n.t().uploads.unreadable : (err as Error).message);
    } finally {
      this.next();
    }
  }

  /** Finds the parts an earlier try left on the server, or starts anew. */
  protected async prepare(job: UploadJob, stop: AbortSignal): Promise<ServerUpload> {
    const f = job.file;
    const open = await this.retry(stop, () => this.api.get<ServerUpload[]>('/uploads'));
    const taken = new Set(this.jobs().filter((j) => j !== job).map((j) => j.id));
    for (const u of open) {
      if (u.name !== f.name.normalize('NFC') || u.size !== f.size || u.modified !== f.lastModified || taken.has(u.id)) continue;
      if (!(await this.sameStart(f, u))) continue;
      job.id = u.id;
      const wish = this.storage();
      if (wish) await this.retry(stop, () => this.api.put(`/files/${u.id}/storage`, { storage: wish }));
      return u;
    }
    const u = await this.retry(stop, () => this.api.post<ServerUpload>('/uploads', { folder: job.folder, name: f.name, size: f.size, modified: f.lastModified, storage: this.storage(), volume: this.volume(), replace: job.replace }));
    job.id = u.id;
    return u;
  }

  /** Compares one part, so that another file of the same name and size is not mixed in. */
  protected async sameStart(f: File, u: ServerUpload): Promise<boolean> {
    if (!u.parts.length) return true;
    const probe = u.parts[u.parts.length - 1];
    const own = await sha256(await f.slice(probe.index * u.chunkSize, (probe.index + 1) * u.chunkSize).arrayBuffer());
    return !own || own === probe.sha256;
  }

  private async sendParts(job: UploadJob, u: ServerUpload, stop: AbortSignal): Promise<void> {
    const there = new Set(u.parts.map((p) => p.index));
    const length = (i: number) => Math.min(u.chunkSize, u.size - i * u.chunkSize);
    job.running.clear();
    job.samples = [];
    job.confirmed = [...there].reduce((sum, i) => sum + length(i), 0);
    job.measure();
    const count = Math.ceil(u.size / u.chunkSize);
    job.chunk.set(u.chunkSize);
    job.parts.set(Array.from({ length: count }, (_, i): PartState => (there.has(i) ? 2 : 0)));
    const missing = Array.from({ length: count }, (_, i) => i).filter((i) => !there.has(i));
    const pace = new Pace();
    let broken: unknown;
    let busy = 0;
    let since = performance.now();
    let before = job.confirmed;

    const send = async (i: number) => {
      const data = await job.file.slice(i * u.chunkSize, i * u.chunkSize + length(i)).arrayBuffer();
      const sum = await sha256(data);
      job.mark(i, 1);
      let started = 0;
      await this.retry(
        stop,
        () => {
          started = performance.now();
          return this.sendPart(job, u.id, i, data, sum, stop);
        },
        (err) => {
          job.repeats.update((n) => n + 1);
          job.offline.set(offline(err));
          pace.stumble();
        },
      );
      job.offline.set(false);
      job.running.delete(i);
      job.confirmed += length(i);
      job.mark(i, 2);
      job.notes.update((l) => [{ index: i, sha: sum, ms: performance.now() - started, bytes: data.byteLength }, ...l.slice(0, 7)]);
      job.measure();
      // One look after as many parts as are on their way, so every lane has had its turn.
      const now = performance.now();
      if (job.confirmed - before >= pace.lanes * u.chunkSize && now - since > 1000) {
        pace.report(((job.confirmed - before) / (now - since)) * 1000);
        since = now;
        before = job.confirmed;
      }
    };
    await new Promise<void>((resolve) => {
      const fill = () => {
        while (busy < pace.lanes && missing.length && !broken && !stop.aborted) {
          busy++;
          send(missing.shift()!)
            .catch((err) => (broken ??= err))
            .finally(() => {
              busy--;
              fill();
            });
        }
        job.lanes.set(busy);
        if (!busy) resolve();
      };
      fill();
    });
    if (broken) throw broken;
    stop.throwIfAborted();
  }

  /** XMLHttpRequest, because fetch does not report how much of a body has been sent. */
  private sendPart(job: UploadJob, id: string, index: number, data: ArrayBuffer, sum: string, stop: AbortSignal): Promise<void> {
    return new Promise((resolve, reject) => {
      const x = new XMLHttpRequest();
      const abort = () => x.abort();
      const end = (err?: unknown) => {
        stop.removeEventListener('abort', abort);
        job.running.delete(index);
        if (err) reject(err);
        else resolve();
      };
      const target = this.partTarget(job, id, index);
      x.open('PUT', target.url);
      x.setRequestHeader('X-Parcelyard', '1');
      for (const [name, value] of Object.entries(target.headers)) x.setRequestHeader(name, value);
      if (sum) x.setRequestHeader('X-Part-Sha256', sum);
      x.upload.onprogress = (e) => {
        job.running.set(index, e.loaded);
        job.measure();
      };
      x.onload = () => end(x.status < 300 ? undefined : failure(x.status, x.responseText));
      x.onerror = () => end(new ApiError(0, 'offline', 'offline'));
      x.onabort = () => end(new DOMException('aborted', 'AbortError'));
      stop.addEventListener('abort', abort);
      if (stop.aborted) return end(new DOMException('aborted', 'AbortError'));
      x.send(data);
    });
  }

  /** Tries again after trouble that passes. While the server cannot be reached it never gives up. */
  protected async retry<T>(stop: AbortSignal, attempt: () => Promise<T>, failed?: (err: unknown) => void): Promise<T> {
    for (let n = 0, waits = 0; ; waits++) {
      stop.throwIfAborted();
      try {
        return await attempt();
      } catch (err) {
        const temporary = err instanceof ApiError && (err.status === 0 || err.status >= 500 || [408, 409, 422, 429].includes(err.status)) && err.status !== 507 && err.code !== 'request_full';
        if (!temporary || (!offline(err) && n++ >= TRIES)) throw err;
        failed?.(err);
        // Wakes up early when the connection is back.
        const back = new AbortController();
        const early = new Promise((r) => {
          addEventListener('online', r, { once: true, signal: back.signal });
          stop.addEventListener('abort', r, { once: true, signal: back.signal });
        });
        await Promise.race([wait(Math.min(20_000, 500 * 2 ** Math.min(waits, 6))), early]);
        back.abort();
      }
    }
  }
}

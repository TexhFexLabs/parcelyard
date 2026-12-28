import { Injectable, computed, signal } from '@angular/core';
import { ApiError, ServerUpload, failure } from './api';
import { UploadJob, Uploads } from './uploads';

type GuestUpload = ServerUpload & { token?: string; sha256?: string };
interface Kept {
  id: string;
  token: string;
  name: string;
  size: number;
  modified: number;
}

/**
 * Uploads of someone who answers a request. The same engine as for the owner, but every upload has a secret of its own.
 * It is kept in this browser until the file has arrived, so an upload can go on after a break.
 */
@Injectable()
export class GuestUploads extends Uploads {
  readonly slug = signal('');
  readonly room = computed(() => this.active().reduce((n, j) => n + j.file.size, 0));
  private readonly tokens = new Map<string, string>();

  private get base(): string {
    return `/api/share/${encodeURIComponent(this.slug())}/uploads`;
  }

  protected override async ask<T = void>(job: UploadJob, method: string, path: string, body?: unknown): Promise<T> {
    const id = path.split('/')[0];
    const headers: Record<string, string> = { 'X-Upload-Token': this.tokens.get(id) ?? '' };
    if (body !== undefined) headers['Content-Type'] = 'application/json';
    let res: Response;
    try {
      res = await fetch(path ? `${this.base}/${path}` : this.base, { method, headers, body: body === undefined ? undefined : JSON.stringify(body) });
    } catch {
      throw new ApiError(0, 'offline', 'offline');
    }
    if (!res.ok) throw failure(res.status, await res.text());
    if (method === 'DELETE') this.forget(job.id);
    return (res.status === 204 ? undefined : await res.json()) as T;
  }

  protected override partTarget(_job: UploadJob, id: string, index: number) {
    return { url: `${this.base}/${id}/parts/${index}`, headers: { 'X-Upload-Token': this.tokens.get(id) ?? '' } };
  }

  protected override async checksum(job: UploadJob, upload: ServerUpload): Promise<string> {
    this.forget(job.id);
    return (upload as GuestUpload).sha256 ?? '';
  }

  protected override async prepare(job: UploadJob, stop: AbortSignal): Promise<ServerUpload> {
    const f = job.file;
    const name = f.name.normalize('NFC');
    const taken = new Set(this.jobs().filter((j) => j !== job).map((j) => j.id));
    for (const k of this.kept()) {
      if (k.name !== name || k.size !== f.size || k.modified !== f.lastModified || taken.has(k.id)) continue;
      this.tokens.set(k.id, k.token);
      const u = await this.retry(stop, () => this.ask<GuestUpload>(job, 'GET', k.id)).catch((err) => {
        if (err instanceof ApiError && err.status === 404) return null; // given up by the server
        throw err;
      });
      if (u?.state === 'open' && (await this.sameStart(f, u))) {
        job.id = u.id;
        return u;
      }
      if (u?.state !== 'open') this.forget(k.id);
    }
    const u = await this.retry(stop, () => this.ask<GuestUpload>(job, 'POST', '', { name: f.name, size: f.size, modified: f.lastModified }));
    this.tokens.set(u.id, u.token!);
    this.keepList([...this.kept(), { id: u.id, token: u.token!, name, size: f.size, modified: f.lastModified }]);
    job.id = u.id;
    return u;
  }

  private kept(): Kept[] {
    try {
      return JSON.parse(localStorage.getItem('parcelyard_sent_' + this.slug()) ?? '[]') as Kept[];
    } catch {
      return [];
    }
  }
  private keepList(list: Kept[]): void {
    try {
      if (list.length) localStorage.setItem('parcelyard_sent_' + this.slug(), JSON.stringify(list.slice(-100)));
      else localStorage.removeItem('parcelyard_sent_' + this.slug());
    } catch {
      /* private mode: then it cannot go on after a reload */
    }
  }
  private forget(id: string): void {
    this.keepList(this.kept().filter((k) => k.id !== id));
  }
}

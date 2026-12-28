import { Injectable, computed, inject, signal } from '@angular/core';
import { Api, ApiError } from './api';
import { pause } from './connection';
import { recallNumber, recallText, remember } from './memory';

export type UpdateMode = 'ask' | 'auto' | 'off';
export interface UpdateState {
  version: string;
  mode: UpdateMode;
  /** Set by an environment variable. */
  fixed: boolean;
  /** Built from the source, so there is nothing to compare with. */
  selfBuilt: boolean;
  state: '' | 'checking' | 'loading' | 'restarting';
  percent: number;
  problem: '' | 'offline' | 'signature' | 'failed';
  checkedAt: number;
  available: { version: string; date: string; notes: Partial<Record<string, string[]>> } | null;
  /** Needs a new image, so it cannot be done from here. */
  image: boolean;
  page: string;
}

const LATER = 3 * 86_400;

/** Newer versions of the server: whether there is one, and the way to it. Only for the admin. */
@Injectable({ providedIn: 'root' })
export class Updates {
  readonly now = signal<UpdateState | null>(null);
  /** On the way to another version. Nothing else can be done meanwhile. */
  readonly going = signal(false);
  private readonly skipped = signal(recallText('update_skipped'));
  private readonly later = signal(recallNumber('update_later'));
  /** The version to tell about, unless the owner does not want to hear of it. */
  readonly news = computed(() => {
    const u = this.now();
    if (!u?.available || u.problem === 'failed' || u.mode === 'off' || this.skipped() === u.available.version) return null;
    return this.later() * 1000 > Date.now() ? null : u.available;
  });
  private readonly api = inject(Api);
  private timer?: ReturnType<typeof setInterval>;

  /** Looks what the server knows, now and once in a while as long as the page is open. */
  async watch(): Promise<void> {
    if (!this.timer) this.timer = setInterval(() => !document.hidden && !this.going() && this.load().catch(() => {}), 15 * 60_000);
    await this.load();
  }
  async load(): Promise<void> {
    this.now.set(await this.api.get<UpdateState>('/update'));
  }
  async check(): Promise<void> {
    this.now.set(await this.api.post<UpdateState>('/update/check'));
  }
  async choose(mode: UpdateMode): Promise<void> {
    this.now.set(await this.api.put<UpdateState>('/update', { mode }));
  }
  remindLater(): void {
    const at = Math.floor(Date.now() / 1000) + LATER;
    this.later.set(at);
    remember('update_later', String(at));
  }
  skip(): void {
    const v = this.now()?.available?.version ?? '';
    this.skipped.set(v);
    remember('update_skipped', v);
  }

  /** Installs the new version and loads the page anew once the server is back with it. */
  async install(): Promise<void> {
    const before = this.now()?.version;
    this.going.set(true);
    try {
      await this.api.post('/update/install');
      for (const end = Date.now() + 16 * 60_000; Date.now() < end; ) {
        await pause(700);
        try {
          await this.load();
        } catch (err) {
          if (err instanceof ApiError && err.status === 401) throw err;
          continue; // it is starting anew
        }
        const u = this.now()!;
        if (u.version !== before) {
          sessionStorage.setItem('parcelyard_updated', u.version);
          location.reload();
          return new Promise(() => {}); // until the new page is there
        }
        if (!u.state && u.problem) return;
        // Back with the old version: the new one did not start.
        if (!u.state && !u.available) await this.check();
      }
    } finally {
      this.going.set(false);
    }
  }

  /** The version this page has just been loaded with, once. */
  static fresh(): string {
    try {
      const v = sessionStorage.getItem('parcelyard_updated') ?? '';
      sessionStorage.removeItem('parcelyard_updated');
      return v;
    } catch {
      return '';
    }
  }
}

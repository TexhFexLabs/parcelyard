import { Injectable, inject, signal } from '@angular/core';
import { Api, ApiError } from './api';

export type Way = 'home' | 'proxy' | 'cloudflare' | 'tailscale';
export type Guard = 'devices' | 'inside' | 'nothing';
export type Sharing = 'link' | 'password' | 'private' | 'off';
export type ProxyKind = 'caddy' | 'nginx' | 'traefik';
export interface WayState {
  state: '' | 'off' | 'starting' | 'on' | 'problem' | 'login' | 'approve' | 'locked' | 'https' | 'funnel';
  login?: string;
  host?: string;
  detail?: string;
}
/** How the server is reached. Secrets are never in it. */
export interface Connection {
  /** Another one after every start of the server. */
  run: string;
  done: boolean;
  way: Way;
  shareHost: string;
  adminHost: string;
  guard: Guard;
  homeClosed: boolean;
  sharing: Sharing;
  noRequests: boolean;
  proxyKind: ProxyKind | '';
  state: WayState;
  /** We are talking through the port for the own network. */
  atHome: boolean;
  adminUrl: string;
  tunnel: boolean;
  /** Set by environment variables, so not to be changed here. */
  fixed: string[];
  reserveGB: number;
  uploadDays: number;
  r2: { set: boolean; endpoint: string; bucket: string; keyId: string; maxGB: number; minMB: number };
  /** What exists at Cloudflare because of us. */
  made: { kind: string; note: string }[];
  zoneName: string;
  /** What a token for Cloudflare needs, and where to make one with all of it filled in. */
  token: { rights: { name: string; devices: boolean }[]; link: string; linkDevices: string };
}
export interface CloudJob {
  state: 'idle' | 'working' | 'failed' | 'done';
  what: string;
  step: string;
  n: number;
  of: number;
  error: string;
  /** Not everything could be taken back. */
  left: boolean;
}
export interface Outside {
  share: 'ok' | 'unreachable' | 'other' | 'redirect' | 'none';
  admin: 'closed' | 'open' | 'unreachable' | 'redirect' | 'none';
  /** Where a redirect leads that is not ours. */
  to?: string;
}

export const pause = (ms: number) => new Promise((r) => setTimeout(r, ms));

/** The connection of the server, and changes to it. A change starts the server anew, which takes a moment. */
@Injectable({ providedIn: 'root' })
export class Connections {
  readonly now = signal<Connection | null>(null);
  private readonly api = inject(Api);

  async load(): Promise<Connection> {
    const c = await this.api.get<Connection>('/connection');
    this.now.set(c);
    return c;
  }

  /** Sends a change and waits until the server is back with it. */
  async change(send: () => Promise<unknown>): Promise<Connection> {
    const { run } = this.now() ?? (await this.load());
    await send();
    return this.back(run);
  }

  /** The body that leaves everything as it is. */
  same(c: Connection): Record<string, unknown> {
    return { way: c.way, shareHost: c.shareHost, adminHost: c.adminHost, guard: c.guard, sharing: c.sharing, proxyKind: c.proxyKind, homeClosed: c.homeClosed, noRequests: c.noRequests, done: true };
  }

  async back(run: string, seconds = 40): Promise<Connection> {
    for (const end = Date.now() + seconds * 1000; Date.now() < end; ) {
      await pause(400);
      try {
        const c = await this.api.get<Connection>('/connection');
        if (c.run === run) continue;
        this.now.set(c);
        return c;
      } catch (err) {
        if (err instanceof ApiError && err.status === 401) throw err;
      }
    }
    throw new ApiError(0, 'restart', 'restart');
  }

  /** Takes back what exists at Cloudflare because of us. The server is only reachable at home afterwards. */
  async clean(token: string, password: string): Promise<void> {
    const { run } = this.now() ?? (await this.load());
    await this.api.post('/cloudflare/remove', { token, password });
    const job = await this.follow(run, () => {});
    if (job.state !== 'failed') return;
    await this.back(run);
    throw new ApiError(502, 'cloud_remove', job.error);
  }

  /** Follows work at Cloudflare to its end and then waits for the new start. */
  async follow(run: string, seen: (job: CloudJob) => void): Promise<CloudJob> {
    for (let lost = 0; ; ) {
      await pause(700);
      let job: CloudJob;
      try {
        job = await this.api.get<CloudJob>('/cloudflare');
        lost = 0;
      } catch (err) {
        if (err instanceof ApiError && err.status === 401) throw err;
        if (++lost > 60) throw err;
        continue;
      }
      // After the new start the server no longer knows of the work, so what it is connected to tells how it went.
      if (job.state === 'idle') job = { ...job, state: 'done' };
      else seen(job);
      if (job.state === 'working') continue;
      if (job.state === 'done' && job.what !== 'refill') await this.back(run);
      return job;
    }
  }
}

import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { Api } from './api';
import { I18n } from './i18n';
import { Toasts } from './toasts';

interface Progress {
  done: number;
  total: number;
  ended: boolean;
}

export interface Download {
  number: string;
  name: string;
  done: number;
  total: number;
  speed: number;
  state: 'running' | 'done' | 'broken';
}

/** How long we wait for the server to report anything before we only say that it has started. */
const PATIENCE = 6000;
const STEP = 1000;

/**
 * Shows how far the browser's own downloads are. The server counts what it sends. The bar only appears once it reports
 * something. Files that Cloudflare delivers never report, then a message has to do. The download itself does not depend
 * on any of this.
 */
@Injectable({ providedIn: 'root' })
export class Downloads {
  readonly list = signal<readonly Download[]>([]);
  private readonly api = inject(Api);
  private readonly i18n = inject(I18n);
  private readonly toasts = inject(Toasts);

  constructor() {
    const clicked = (e: MouseEvent) => this.clicked(e);
    document.addEventListener('click', clicked, { capture: true });
    inject(DestroyRef).onDestroy(() => document.removeEventListener('click', clicked, { capture: true }));
  }

  close(number: string): void {
    this.list.update((l) => l.filter((d) => d.number !== number));
  }

  /** Gives the address a number just for this click. */
  private clicked(e: MouseEvent): void {
    const link = (e.target as Element | null)?.closest?.<HTMLAnchorElement>('a[download]');
    if (!link || e.button !== 0) return;
    const url = new URL(link.href);
    if (url.origin !== location.origin || !/^\/(d|api\/admin\/files)\//.test(url.pathname)) return;
    const number = Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, '0')).join('');
    const before = link.getAttribute('href')!;
    url.searchParams.set('n', number);
    link.setAttribute('href', url.pathname + url.search);
    setTimeout(() => link.setAttribute('href', before));
    void this.follow(number, link.dataset['name'] ?? decodeURIComponent(url.pathname.split('/').at(-1) ?? ''));
  }

  private async follow(number: string, name: string): Promise<void> {
    const began = performance.now();
    const samples: [number, number][] = [];
    let shown = false;
    let told = false;
    let still = 0;
    let broken = 0;
    const tell = () => {
      if (!told) this.toasts.show(this.i18n.t().visit.downloadStarted);
      told = true;
    };
    for (;;) {
      await new Promise((r) => setTimeout(r, shown ? STEP : 600));
      if (shown && !this.list().some((d) => d.number === number)) return;
      const p = await this.api.call<Progress>('GET', '/api/progress/' + number).catch(() => null);
      const now = performance.now();
      if (!shown) {
        // Over before there was anything to show. If it broke off, the browser asked and somebody said no.
        if (p?.ended) return p.done >= p.total ? tell() : undefined;
        if (now - began > PATIENCE) {
          tell();
          if (!p) return; // nobody reports
        }
      }
      if (!p) {
        if (shown && ++still > 20) return this.close(number);
        continue;
      }
      still = 0;
      const before = samples.at(-1)?.[1] ?? 0;
      samples.push([now, p.done]);
      // The first bytes only fill the buffers on the way. It has begun when more follow.
      if (!shown && (!before || p.done <= before)) continue;
      while (samples.length > 2 && now - samples[0][0] > 8000) samples.shift();
      const [t0, d0] = samples[0];
      const speed = now - t0 > 500 ? Math.max(0, ((p.done - d0) / (now - t0)) * 1000) : 0;
      const state = !p.ended ? 'running' : p.done >= p.total ? 'done' : 'broken';
      const d: Download = { number, name, done: p.done, total: p.total, speed, state };
      this.list.update((l) => (shown ? l.map((x) => (x.number === number ? d : x)) : [...l, d]));
      // The browser may go on by itself. If it does not, the news is old after a while.
      broken = state === 'broken' ? broken + 1 : 0;
      if (broken > 12) return this.close(number);
      if (!shown && document.querySelector('dialog[open]')) tell(); // it covers the bar
      shown = true;
      if (state === 'done') {
        setTimeout(() => this.close(number), 6000);
        return;
      }
    }
  }
}

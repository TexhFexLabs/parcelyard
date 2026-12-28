import { Component, DestroyRef, computed, inject, output, signal } from '@angular/core';
import { I18n } from '../core/i18n';

interface Alive {
  ok: boolean;
  database: boolean;
  storage: boolean;
  delivery?: boolean;
  /** The management can be reached at this address. */
  manage: boolean;
}
interface Connection {
  ms: number;
  tls: string;
  edge: string;
}

/** Cloudflare names its places after airports. Others are shown by their code. */
const PLACES: Record<string, string> = {
  FRA: 'Frankfurt', MUC: 'München', DUS: 'Düsseldorf', HAM: 'Hamburg', TXL: 'Berlin', BER: 'Berlin', STR: 'Stuttgart', VIE: 'Wien', ZRH: 'Zürich', GVA: 'Genf',
  AMS: 'Amsterdam', BRU: 'Brüssel', CDG: 'Paris', LHR: 'London', PRG: 'Prag', MXP: 'Mailand', FCO: 'Rom', MAD: 'Madrid', CPH: 'Kopenhagen', ARN: 'Stockholm', OSL: 'Oslo', WAW: 'Warschau',
};
const EVERY = 30_000;

/** Says whether Parcelyard works and how this visitor reaches it. Everything is measured, what is unknown is left out. */
@Component({
  selector: 'py-system-status',
  template: `
    @let t = i18n.t().home;
    <section [attr.aria-label]="summary()">
      <p class="state head" role="status" [attr.data-state]="tone()">{{ summary() }}</p>
      <dl>
        @for (r of rows(); track r.name) {
          <div><dt>{{ r.name }}</dt><dd class="mono" [class.bad]="!r.good">{{ r.text }}</dd></div>
        }
      </dl>
      @if (connection(); as c) {
        <h2>{{ t.connection }}</h2>
        <dl>
          <div><dt>{{ t.latency }}</dt><dd class="mono">{{ c.ms }} ms</dd></div>
          @if (c.tls) {
            <div><dt>{{ t.encryption }}</dt><dd class="mono">{{ c.tls }}</dd></div>
          }
          @if (c.edge) {
            <div><dt>{{ t.edge }}</dt><dd class="mono">{{ c.edge }}</dd></div>
          }
        </dl>
      }
    </section>
  `,
  styles: `
    :host { display: block; min-height: 300px; }
    .head { font-size: 14px; font-weight: 550; color: var(--fg); }
    [data-state='good'] { --tone: var(--good); }
    [data-state='bad'] { --tone: var(--error); }
    [data-state='partly'] { --tone: var(--warn); }
    dl { margin-top: 12px; border-top: 1px solid var(--rule); }
    dl > div { display: flex; align-items: baseline; justify-content: space-between; gap: 16px; padding: 9px 0; border-bottom: 1px solid var(--rule); }
    dt { font-size: 13.5px; color: var(--fg-2); }
    dd { font-size: 12.5px; animation: fade var(--dur-2); }
    .bad { color: var(--error); }
    h2 { margin-top: 26px; font: 550 13.5px/1.4 var(--font-sans); letter-spacing: 0; }
  `,
})
export class SystemStatus {
  readonly manage = output<boolean>();
  protected readonly i18n = inject(I18n);
  /** undefined: not asked yet, null: no answer. */
  private readonly alive = signal<Alive | null | undefined>(undefined);
  protected readonly connection = signal<Connection | null>(null);

  protected readonly tone = computed(() => {
    const a = this.alive();
    return a === undefined ? '' : a === null ? 'bad' : a.ok ? 'good' : 'partly';
  });
  protected readonly summary = computed(() => {
    const t = this.i18n.t().home;
    return { '': t.checking, bad: t.down, good: t.fine, partly: t.partly }[this.tone()];
  });
  protected readonly rows = computed(() => {
    const t = this.i18n.t().home;
    const a = this.alive();
    if (a === undefined) return [];
    if (a === null) return [{ name: t.server, good: false, text: t.unreachable }];
    const row = (name: string, good: boolean) => ({ name, good, text: good ? t.works : t.broken });
    return [row(t.server, true), row(t.database, a.database), row(t.storage, a.storage), ...(a.delivery === undefined ? [] : [row(t.delivery, a.delivery)])];
  });

  constructor() {
    void this.look().then(() => this.measure());
    const timer = setInterval(() => document.visibilityState === 'visible' && void this.look(), EVERY);
    inject(DestroyRef).onDestroy(() => clearInterval(timer));
  }

  private async look(): Promise<void> {
    try {
      const res = await fetch('/api/status', { cache: 'no-store', signal: AbortSignal.timeout(10_000) });
      // Too many visitors at once is no disruption, the last answer still holds.
      if (res.ok) {
        const alive = (await res.json()) as Alive;
        this.alive.set(alive);
        this.manage.emit(alive.manage);
      } else if (res.status >= 500 && res.status !== 503) this.alive.set(null);
    } catch {
      this.alive.set(null);
    }
  }

  /** The best of a few short answers. The connection is open by then, so this is the way there and back. */
  private async measure(): Promise<void> {
    if (!this.alive()) return;
    let ms = Infinity;
    try {
      for (let i = 0; i < 4; i++) {
        const began = performance.now();
        await (await fetch('/healthz', { cache: 'no-store' })).text();
        ms = Math.min(ms, performance.now() - began);
      }
    } catch {
      return;
    }
    // Cloudflare answers this address itself. Without Cloudflare there is nothing to tell.
    const trace = await fetch('/cdn-cgi/trace', { cache: 'no-store' }).then((r) => (r.ok ? r.text() : ''), () => '');
    const facts = Object.fromEntries(trace.split('\n').map((l) => l.split('=', 2) as [string, string]));
    const code = /^[A-Z]{3}$/.test(facts['colo'] ?? '') ? facts['colo'] : '';
    const tls = /^TLSv[\d.]+$/.test(facts['tls'] ?? '') ? facts['tls'].replace('v', ' ') : '';
    this.connection.set({ ms: Math.max(1, Math.round(ms)), tls, edge: code && (PLACES[code] ?? code) });
  }
}

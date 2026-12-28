import { Component, DestroyRef, computed, inject, signal } from '@angular/core';
import { Api, ApiError } from '../core/api';
import { span } from '../core/forecast';
import { I18n } from '../core/i18n';
import { Pulse, Transfer } from '../core/space';
import { Toasts } from '../core/toasts';
import { Confirm } from '../ui/confirm';
import { Icon, IconName } from '../ui/icon';

const ICONS: Record<Transfer['kind'], IconName> = { download: 'download', view: 'image', upload: 'upload', check: 'check', move: 'right', r2: 'external' };

/** What is being transferred right now. Asks the server once a second, but only while somebody can see it. */
@Component({
  selector: 'py-space-transfers',
  imports: [Icon],
  template: `
    @let t = i18n.t().space;
    <header>
      <h2>{{ t.live }}</h2>
      @if (rows().length) {
        <p class="mono sums"><span>↑ {{ i18n.size(out()) }}/s {{ t.out }}</span><span>↓ {{ i18n.size(into()) }}/s {{ t.in }}</span></p>
      }
    </header>
    @if (trouble()) {
      <p class="note" data-tone="error">{{ trouble() }}</p>
    }
    @if (rows().length) {
      <ul>
        @for (r of rows(); track r.kind + r.id) {
          <li>
            <span class="icon" [class.is-waiting]="r.waiting"><py-icon [name]="icons[r.kind]" /></span>
            <div class="what">
              <b class="cut">{{ title(r) }}</b>
              <small class="cut">{{ label(r) }}@if (r.share) {, {{ r.share }}}@if (r.country) {, {{ country(r.country) }}}</small>
            </div>
            <div class="how mono">
              @if (r.waiting) {
                <span>{{ i18n.size(r.size) }}</span><span>{{ t.waiting }}</span>
              } @else {
                <span class="speed">{{ r.speed ? i18n.size(r.speed) + '/s' : '…' }}</span>
                <span>{{ i18n.t().uploads.of(i18n.size(r.done), i18n.size(r.size)) }}</span>
                <span>{{ t.since(time(r.elapsed / 1000)) }}@if (r.speed) {, {{ t.left(time((r.size - r.done) / r.speed)) }}}</span>
              }
            </div>
            @if (r.kind === 'check') {
              <span class="none"></span>
            } @else {
              <button type="button" class="btn btn-icon btn-ghost" [attr.aria-label]="t.stop(label(r), title(r))" (click)="stop(r)"><py-icon name="close" /></button>
            }
            <div class="track" role="progressbar" [attr.aria-label]="title(r)" aria-valuemin="0" aria-valuemax="100" [attr.aria-valuenow]="percent(r)"><div [style.width.%]="percent(r)"></div></div>
          </li>
        }
      </ul>
    } @else if (loaded()) {
      <p class="none-text soft">{{ t.liveNone }}</p>
    }
    <p class="hint">{{ t.liveText }}</p>
  `,
  styles: `
    :host { display: block; }
    header { display: flex; flex-wrap: wrap; align-items: baseline; justify-content: space-between; gap: 4px 20px; padding: 20px 24px 14px; }
    .sums { display: flex; gap: 18px; font-size: 12px; color: var(--fg-2); }
    .note { margin: 0 24px 14px; }
    li { display: grid; grid-template-columns: 32px minmax(0, 1fr) auto 32px; align-items: center; gap: 8px 14px; padding: 12px 14px 14px 24px; border-top: 1px solid var(--rule); }
    .icon { display: grid; place-items: center; width: 32px; height: 32px; border-radius: var(--r-ui); background: var(--accent-glow); color: var(--accent-ink); }
    .icon.is-waiting { background: var(--fill); color: var(--fg-2); }
    .what b { display: block; font-size: 13.5px; font-weight: 550; }
    .what small { display: block; font-size: 12.5px; color: var(--fg-2); }
    .how { display: grid; grid-template-columns: 9ch 21ch 32ch; gap: 0 12px; white-space: nowrap; font-size: 12px; color: var(--fg-2); text-align: right; }
    .how .speed { color: var(--fg); font-weight: 600; }
    .track { grid-column: 2 / 4; }
    .none-text { padding: 6px 24px 18px; font-size: 13.5px; }
    .hint { padding: 14px 24px 18px; border-top: 1px solid var(--rule); }
    @media (max-width: 860px) {
      li { grid-template-columns: 32px minmax(0, 1fr) 40px; padding-inline: 16px 8px; }
      .how { grid-column: 2 / 4; grid-row: 2; display: flex; flex-wrap: wrap; gap: 0 14px; text-align: left; }
      .track { grid-column: 2 / 3; grid-row: 3; }
      li > .btn, li > .none { grid-column: 3; grid-row: 1; }
      header, .hint, .none-text { padding-inline: 16px; }
      .note { margin-inline: 16px; }
    }
  `,
})
export class SpaceTransfers {
  protected readonly i18n = inject(I18n);
  protected readonly icons = ICONS;
  protected readonly time = span;
  protected readonly loaded = signal(false);
  protected readonly trouble = signal('');
  protected readonly rows = signal<(Transfer & { speed: number })[]>([]);
  protected readonly out = computed(() => this.sum(['download', 'view', 'r2']));
  protected readonly into = computed(() => this.sum(['upload']));
  private readonly pulse = new Pulse();
  private readonly api = inject(Api);
  private readonly confirm = inject(Confirm);
  private readonly toasts = inject(Toasts);
  private timer = 0;
  private gone = false;
  private asking = false;

  constructor() {
    const seen = () => {
      clearTimeout(this.timer);
      if (document.visibilityState === 'visible') void this.ask();
    };
    document.addEventListener('visibilitychange', seen);
    inject(DestroyRef).onDestroy(() => {
      this.gone = true;
      clearTimeout(this.timer);
      document.removeEventListener('visibilitychange', seen);
    });
    void this.ask();
  }

  /** One question after the other. While the page is hidden or gone there is none. */
  private async ask(): Promise<void> {
    if (this.asking) return;
    this.asking = true;
    let pause = 1000;
    try {
      const { at, list } = await this.api.get<{ at: number; list: Transfer[] }>('/transfers');
      this.pulse.note(at, list);
      this.rows.set(list.map((t) => ({ ...t, speed: t.waiting ? 0 : this.pulse.speed(t) })).sort((a, b) => Number(a.waiting) - Number(b.waiting) || b.elapsed - a.elapsed));
      this.trouble.set('');
      this.loaded.set(true);
      if (!list.length) pause = 2000;
    } catch (err) {
      this.trouble.set(this.i18n.error(err));
      if (err instanceof ApiError && err.status === 401) return; // signed out, no point in asking on
      pause = 5000;
    } finally {
      this.asking = false;
    }
    if (!this.gone && document.visibilityState === 'visible') this.timer = window.setTimeout(() => void this.ask(), pause);
  }

  private sum(kinds: Transfer['kind'][]): number {
    return this.rows().reduce((n, r) => (kinds.includes(r.kind) ? n + r.speed : n), 0);
  }
  protected percent(r: Transfer): number {
    return r.size ? Math.min(100, Math.floor((r.done / r.size) * 100)) : 0;
  }
  protected label(r: Transfer): string {
    const t = this.i18n.t().space;
    return r.target ? t.to(t.kinds[r.kind], r.target) : t.kinds[r.kind];
  }
  protected title(r: Transfer): string {
    return r.account ? this.i18n.t().users.transfer(r.account) : r.name || this.i18n.t().space.unnamed;
  }
  protected country(code: string): string {
    try {
      return new Intl.DisplayNames(this.i18n.lang(), { type: 'region' }).of(code) ?? code;
    } catch {
      return code;
    }
  }

  protected async stop(r: Transfer): Promise<void> {
    const t = this.i18n.t().space;
    if (!(await this.confirm.ask({ title: t.stopTitle(this.label(r)), text: t.stopTexts[r.kind], action: t.stopAction }))) return;
    try {
      await this.api.delete(`/transfers/${r.kind}/${r.id}`);
      this.rows.update((l) => l.filter((x) => x.kind !== r.kind || x.id !== r.id));
    } catch (err) {
      // It ended by itself while the question was open.
      if (!(err instanceof ApiError && err.status === 404)) this.toasts.fail(err);
    }
  }
}

import { Component, computed, effect, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { Api, StatsData } from '../core/api';
import { I18n } from '../core/i18n';
import { Toasts } from '../core/toasts';
import { Chart } from '../ui/chart';
import { Loading } from '../ui/loading';
import { SumList, countryName, namedSums } from '../ui/sum-list';
import { Info } from '../ui/info';

@Component({
  selector: 'py-stats',
  imports: [Chart, Info, Loading, RouterLink, SumList],
  template: `
    @let t = i18n.t();
    <div class="page-head">
      <h1>{{ t.stats.title }}<py-info tip="stats" /></h1>
      <div class="range" role="group" [attr.aria-label]="t.stats.range">
        @for (n of [7, 30, 90]; track n) {
          <button type="button" [class.is-on]="days() === n" [attr.aria-pressed]="days() === n" (click)="days.set(n)">{{ t.stats.days(n) }}</button>
        }
      </div>
    </div>
    @if (data(); as d) {
      @if (!sums().views && !sums().downloads) {
        <section class="box empty"><h2>{{ t.stats.none }}</h2><p>{{ t.stats.text }}</p></section>
      } @else {
        <div class="room">
          <div class="grid" [class.is-old]="busy()" [attr.aria-busy]="busy()">
            <section class="box main">
              <dl>
                <div><dt>{{ t.stats.downloads }}</dt><dd class="mono">{{ i18n.number(sums().downloads) }}</dd></div>
                <div><dt>{{ t.stats.views }}</dt><dd class="mono">{{ i18n.number(sums().views) }}</dd></div>
                <div><dt>{{ t.stats.traffic }}</dt><dd class="mono">{{ i18n.size(sums().bytes) }}</dd></div>
              </dl>
              <h2>{{ t.stats.perDay }}</h2>
              <py-chart [bars]="bars()" [height]="190" [label]="t.stats.perDay" />
            </section>
            @if (d.countries.length || d.devices.length) {
              <section class="box main split">
                <py-sum-list [heading]="t.sums.countries" [rows]="countries()" />
                <py-sum-list [heading]="t.sums.devices" [rows]="devices()" />
              </section>
            }
            <section class="box shares">
              <table>
                <thead>
                  <tr><th>{{ t.shares.name }}</th><th class="num">{{ t.stats.views }}</th><th class="num">{{ t.stats.downloads }}</th><th class="num traffic">{{ t.stats.traffic }}</th></tr>
                </thead>
                <tbody>
                  @for (s of d.shares; track s.id) {
                    <tr>
                      <td class="cut"><a class="plain" [routerLink]="['/admin/shares', s.id]">{{ s.name }}</a></td>
                      <td class="num">{{ i18n.number(s.views) }}</td>
                      <td class="num">{{ i18n.number(s.downloads) }}</td>
                      <td class="num traffic">{{ i18n.size(s.bytes) }}</td>
                    </tr>
                  }
                </tbody>
              </table>
            </section>
          </div>
        </div>
        <p class="hint">{{ t.stats.text }} {{ t.sums.since }}</p>
      }
    } @else {
      <section class="box"><py-loading /></section>
    }
  `,
  styles: `
    .range { display: flex; padding: 2px; border: 1px solid var(--rule-2); border-radius: var(--r-ui); }
    .range button { min-height: calc(var(--control) - 6px); padding: 0 12px; border-radius: 4px; font: 600 12px/1 var(--font-mono); color: var(--fg-2); }
    .range button:hover { color: var(--fg); }
    .range .is-on { background: var(--fg); color: var(--bg); }
    .range .is-on:hover { color: var(--bg); }
    .room { container-type: inline-size; }
    .grid { display: grid; grid-template-columns: minmax(0, 1fr); gap: 24px; align-items: start; transition: opacity var(--dur-2) 0.15s; }
    .is-old { opacity: 0.6; }
    .main { padding: 24px; }
    .empty { padding-block: 72px; }
    .main h2 { font: 500 13px/1.4 var(--font-sans); letter-spacing: 0; color: var(--fg-2); margin: 28px 0 24px; }
    .split { display: grid; grid-template-columns: 1fr 1fr; gap: 24px 56px; }
    dl { display: flex; flex-wrap: wrap; gap: 20px 56px; }
    dl div { display: flex; flex-direction: column-reverse; }
    dt { font-size: 13px; color: var(--fg-2); }
    dd { font-size: 30px; font-weight: 740; line-height: 1.2; letter-spacing: -0.05em; }
    table { width: 100%; border-collapse: collapse; table-layout: fixed; }
    th, td { height: 48px; padding: 0 20px 0 0; text-align: left; font-size: 13.5px; }
    th { height: 40px; font-size: 12px; font-weight: 500; color: var(--fg-3); }
    th:first-child, td:first-child { padding-left: 24px; font-weight: 550; }
    th:first-child { font-weight: 500; }
    td { border-top: 1px solid var(--rule); }
    td:first-child { position: relative; }
    td a::after { content: ''; position: absolute; inset: 0; }
    td a:focus-visible { outline: none; }
    td:has(a:focus-visible) { outline: 2px solid var(--accent); outline-offset: -2px; }
    tbody tr:hover { background: var(--hover); }
    .num { width: 130px; text-align: right; font-variant-numeric: tabular-nums; }
    td.num { color: var(--fg-2); }
    .hint { max-width: 96ch; margin-top: 18px; }
    /* With enough room the lists stand beside the chart. */
    @container (min-width: 1160px) {
      .grid:has(> .split) { grid-template-columns: minmax(0, 1fr) 360px; grid-template-rows: auto 1fr; }
      .split { grid-column: 2; grid-row: 1 / 3; grid-template-columns: minmax(0, 1fr); gap: 32px; }
      .num { width: 15%; }
    }
    @media (max-width: 720px) {
      .main { padding: 20px 16px; }
      .split { grid-template-columns: 1fr; }
      dl { gap: 16px 32px; }
      dd { font-size: 24px; }
      .traffic { display: none; }
      .num { width: 94px; }
      th:first-child, td:first-child { padding-left: 16px; }
      td, th { padding-right: 16px; }
      .grid { gap: 16px; }
    }
    @media (max-width: 720px), (pointer: coarse) { .range { padding: 0; } .range button { min-height: 40px; } }
  `,
})
export class Stats {
  protected readonly i18n = inject(I18n);
  protected readonly days = signal(30);
  protected readonly data = signal<StatsData | null>(null);
  protected readonly busy = signal(false);
  protected readonly bars = computed(() => this.data()?.days.map((d) => ({ day: d.day, value: d.downloads })) ?? []);
  protected readonly sums = computed(() =>
    (this.data()?.days ?? []).reduce((a, d) => ({ views: a.views + d.views, downloads: a.downloads + d.downloads, bytes: a.bytes + d.bytes }), { views: 0, downloads: 0, bytes: 0 }),
  );
  protected readonly countries = computed(() => namedSums(this.data()?.countries ?? [], (c) => countryName(c, this.i18n.lang(), this.i18n.t().sums.unknown), 'downloads', this.i18n.t().more));
  protected readonly devices = computed(() => namedSums(this.data()?.devices ?? [], (d) => this.i18n.t().sums.device[d] ?? this.i18n.t().sums.unknown, 'downloads', this.i18n.t().more));
  private readonly api = inject(Api);
  private readonly toasts = inject(Toasts);

  constructor() {
    effect(() => {
      const days = this.days();
      this.busy.set(true);
      this.api
        .get<StatsData>('/stats?days=' + days)
        .then(
          (d) => days === this.days() && this.data.set(d),
          (err) => this.toasts.fail(err),
        )
        .finally(() => days === this.days() && this.busy.set(false));
    });
  }
}

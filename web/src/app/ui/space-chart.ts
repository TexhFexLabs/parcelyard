import { Component, computed, inject, input, signal } from '@angular/core';
import { I18n } from '../core/i18n';
import { SpaceDay } from '../core/space';

const DAY = 86_400_000;
const at = (day: string) => Date.parse(day + 'T00:00Z');

/** What a place held on every day: Parcelyard below, everything else on top. Every value is also in a table. */
@Component({
  selector: 'py-space-chart',
  template: `
    @let t = i18n.t().space;
    <div class="plot" (pointermove)="point($event)" (pointerdown)="point($event)" (pointerleave)="over.set(-1)">
      @for (line of scale(); track line) {
        <div class="line" [style.bottom.%]="(line / top()) * 100"><span>{{ i18n.size(line) }}</span></div>
      }
      <svg viewBox="0 0 1000 100" preserveAspectRatio="none" aria-hidden="true">
        @if (others()) {
          <path class="other" [attr.d]="area(true)" />
        }
        <path class="used" [attr.d]="area(false)" />
        <path class="edge" [attr.d]="edge()" />
      </svg>
      @if (days()[over()]; as d) {
        <div class="cross" [style.left.%]="x(d) * 100"></div>
        <div class="tip" [style.left.%]="x(d) * 100" [class.to-left]="x(d) > 0.6">
          <b>{{ i18n.date(date(d)) }}</b>
          <span><i class="used"></i>{{ t.parcelyard }} <em>{{ i18n.size(d.used) }}</em></span>
          @if (others()) {
            <span><i class="other"></i>{{ t.other }} <em>{{ i18n.size(d.other) }}</em></span>
          }
          <span><i></i>{{ t.freeWord }} <em>{{ i18n.size(d.free) }}</em></span>
        </div>
      }
    </div>
    <div class="ends" aria-hidden="true"><span>{{ i18n.date(date(days()[0])) }}</span><span>{{ i18n.date(date(days()[days().length - 1])) }}</span></div>
    <div class="sr">
      <table>
        <caption>{{ label() }}</caption>
        <thead><tr><th>{{ i18n.t().stats.day }}</th><th>{{ t.parcelyard }}</th><th>{{ t.other }}</th><th>{{ t.freeWord }}</th></tr></thead>
        <tbody>
          @for (d of days(); track d.day) {
            <tr><th scope="row">{{ i18n.date(date(d)) }}</th><td>{{ i18n.size(d.used) }}</td><td>{{ i18n.size(d.other) }}</td><td>{{ i18n.size(d.free) }}</td></tr>
          }
        </tbody>
      </table>
    </div>
  `,
  styles: `
    :host { display: block; }
    .plot { position: relative; height: 170px; margin-right: 62px; touch-action: pan-y; }
    .line { position: absolute; left: 0; right: 0; border-top: 1px solid var(--rule); }
    .line span { position: absolute; left: calc(100% + 8px); top: -8px; font: 10.5px/16px var(--font-mono); color: var(--fg-3); white-space: nowrap; }
    svg { position: absolute; inset: 0; width: 100%; height: 100%; }
    path.used { fill: var(--accent); fill-opacity: 0.22; }
    path.other { fill: var(--fg-3); fill-opacity: 0.26; }
    .edge { fill: none; stroke: var(--accent); stroke-width: 2; stroke-linejoin: round; vector-effect: non-scaling-stroke; }
    .cross { position: absolute; top: 0; bottom: 0; width: 1px; background: var(--rule-2); pointer-events: none; }
    .tip { position: absolute; top: 8px; margin-left: 10px; padding: 8px 11px; border: var(--box-border); border-radius: var(--r-ui); background: var(--bg-float); box-shadow: var(--shadow-md); font-size: 12px; color: var(--fg-2); white-space: nowrap; pointer-events: none; }
    .tip.to-left { translate: calc(-100% - 20px) 0; }
    .tip b { display: block; margin-bottom: 4px; font-weight: 550; color: var(--fg); }
    .tip span { display: flex; align-items: center; gap: 7px; }
    .tip em { margin-left: auto; padding-left: 14px; font: 12px/1.6 var(--font-mono); color: var(--fg); }
    .tip i { width: 8px; height: 8px; border-radius: 2px; background: var(--fill); box-shadow: inset 0 0 0 1px var(--rule-2); }
    .tip i.used { background: var(--accent); }
    .tip i.other { background: var(--fg-3); }
    .ends { display: flex; justify-content: space-between; margin: 8px 62px 0 0; font: 10.5px/16px var(--font-mono); color: var(--fg-3); }
  `,
})
export class SpaceChart {
  /** At least two, in order. */
  readonly days = input.required<SpaceDay[]>();
  readonly label = input.required<string>();
  protected readonly i18n = inject(I18n);
  protected readonly over = signal(-1);
  protected readonly others = computed(() => this.days().some((d) => d.other > 0));
  /** The next round number above the highest point. */
  protected readonly top = computed(() => {
    const max = Math.max(1000, ...this.days().map((d) => d.used + d.other));
    const power = 10 ** Math.floor(Math.log10(max));
    return [1, 2, 4, 6, 8, 10].map((n) => n * power).find((n) => n >= max) ?? max;
  });
  protected readonly scale = computed(() => [0, this.top() / 2, this.top()]);

  protected date(d: SpaceDay): number {
    return at(d.day) / 1000 + 43_200;
  }
  /** Days without a point, because the server was off, stay a gap in time. */
  protected x(d: SpaceDay): number {
    const list = this.days();
    const first = at(list[0].day);
    return (at(d.day) - first) / Math.max(DAY, at(list[list.length - 1].day) - first);
  }
  protected point(e: PointerEvent): void {
    const box = (e.currentTarget as HTMLElement).getBoundingClientRect();
    const want = (e.clientX - box.left) / box.width;
    this.over.set(this.days().reduce((best, d, i, all) => (Math.abs(this.x(d) - want) < Math.abs(this.x(all[best]) - want) ? i : best), 0));
  }
  protected area(all: boolean): string {
    const list = this.days();
    const y = (v: number) => (100 - (v / this.top()) * 100).toFixed(2);
    const up = list.map((d) => `${(this.x(d) * 1000).toFixed(1)} ${y(d.used + (all ? d.other : 0))}`);
    // The two areas meet and do not overlap, so each keeps its own colour.
    const down = all ? [...list].reverse().map((d) => `${(this.x(d) * 1000).toFixed(1)} ${y(d.used)}`) : ['1000 100', '0 100'];
    return `M${up.join(' L')} L${down.join(' L')} Z`;
  }
  protected edge(): string {
    return 'M' + this.days().map((d) => `${(this.x(d) * 1000).toFixed(1)} ${(100 - (d.used / this.top()) * 100).toFixed(2)}`).join(' L');
  }
}

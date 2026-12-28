import { Component, computed, inject, input, signal } from '@angular/core';
import { I18n } from '../core/i18n';

export interface Bar {
  day: string;
  value: number;
}

/** Bars per day, one series. Every value is also in a table for screen readers. */
@Component({
  selector: 'py-chart',
  template: `
    <div class="plot" [style.height.px]="height()" (pointerleave)="over.set(-1)">
      @for (line of scale(); track line) {
        <div class="line" [style.bottom.%]="(line / top()) * 100"><span>{{ i18n.number(line) }}</span></div>
      }
      <div class="bars" aria-hidden="true">
        @for (b of bars(); track b.day; let i = $index) {
          <div class="slot" [class.is-over]="over() === i" (pointerenter)="over.set(i)" (pointerdown)="over.set(i)">
            <div class="bar" [style.height.%]="(b.value / top()) * 100"></div>
          </div>
        }
      </div>
      @if (bars()[over()]; as b) {
        <div class="tip" [style.left.%]="((over() + 0.5) / bars().length) * 100" [class.to-left]="over() > bars().length * 0.7" [class.to-right]="over() < bars().length * 0.3">
          <b>{{ i18n.number(b.value) }}</b> {{ day(b.day) }}
        </div>
      }
    </div>
    <div class="ends" aria-hidden="true"><span>{{ day(bars()[0].day) }}</span><span>{{ day(bars()[bars().length - 1].day) }}</span></div>
    <table class="sr">
      <caption>{{ label() }}</caption>
      <tbody>
        @for (b of bars(); track b.day) {
          <tr><th scope="row">{{ day(b.day) }}</th><td>{{ i18n.number(b.value) }}</td></tr>
        }
      </tbody>
    </table>
  `,
  styles: `
    :host { display: block; }
    .plot { position: relative; margin-right: 34px; }
    .line { position: absolute; left: 0; right: 0; border-top: 1px solid var(--rule); }
    .line span { position: absolute; left: calc(100% + 8px); top: -8px; font: 10.5px/16px var(--font-mono); color: var(--fg-3); }
    .bars { position: absolute; inset: 0; display: flex; }
    .slot { flex: 1; display: flex; align-items: flex-end; justify-content: center; }
    .bar { width: calc(100% - 2px); max-width: 22px; border-radius: 3px 3px 0 0; background: var(--fg-2); transition: background-color var(--dur-1); }
    .is-over .bar { background: var(--accent); }
    .tip { position: absolute; bottom: calc(100% + 4px); translate: -50% 0; padding: 5px 9px; border: var(--box-border); border-radius: var(--r-ui); background: var(--bg-float); box-shadow: var(--shadow-md); font-size: 12px; color: var(--fg-2); white-space: nowrap; pointer-events: none; }
    .tip.to-left { translate: -100% 0; }
    .tip.to-right { translate: 0 0; }
    .tip b { color: var(--fg); font-family: var(--font-mono); margin-right: 4px; }
    .ends { display: flex; justify-content: space-between; margin: 8px 34px 0 0; font: 10.5px/16px var(--font-mono); color: var(--fg-3); }
  `,
})
export class Chart {
  readonly bars = input.required<Bar[]>();
  readonly label = input.required<string>();
  readonly height = input(150);
  protected readonly i18n = inject(I18n);
  protected readonly over = signal(-1);
  /** The next round number above the highest bar, split into two whole steps. */
  protected readonly top = computed(() => {
    const max = Math.max(2, ...this.bars().map((b) => b.value));
    const power = 10 ** Math.floor(Math.log10(max));
    return [1, 2, 3, 4, 5, 6, 8, 10].map((n) => n * power).find((n) => n >= max && n % 2 === 0) ?? max;
  });
  protected readonly scale = computed(() => [0, this.top() / 2, this.top()]);

  protected day(iso: string): string {
    return new Date(iso + 'T12:00').toLocaleDateString(this.i18n.lang() === 'de' ? 'de-DE' : 'en-GB', { day: 'numeric', month: 'short' });
  }
}

import { Component, computed, inject, input, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Forecast, Link, forecast, fromMbit, lineSpeed, parseNumber, span } from '../core/forecast';
import { I18n } from '../core/i18n';
import { Space, latest } from '../core/space';

const SIZES = [1, 4.7, 16, 100];

/** Says how long a file takes on its way, and which link of the chain is to blame. */
@Component({
  selector: 'py-space-forecast',
  imports: [FormsModule],
  template: `
    @let t = i18n.t().space;
    <header><h2>{{ t.forecast }}</h2><p class="soft">{{ t.forecastText }}</p></header>
    <div class="ask">
      <div class="field">
        <label class="label" for="forecast-size">{{ t.size }}</label>
        <div class="sizes">
          <input id="forecast-size" class="input mono" inputmode="decimal" autocomplete="off" maxlength="9" [attr.aria-invalid]="!(gigabytes() > 0)" aria-describedby="forecast-bad" [ngModel]="size()" (ngModelChange)="size.set($event)" />
          @for (n of sizes; track n) {
            <button type="button" class="chip" [attr.aria-pressed]="gigabytes() === n" (click)="size.set(text(n))">{{ i18n.number(n) }}</button>
          }
        </div>
      </div>
      <div class="field">
        <label class="label" for="forecast-receiver">{{ t.receiver }}</label>
        <input id="forecast-receiver" class="input mono" inputmode="decimal" autocomplete="off" maxlength="9" [ngModel]="receiver()" (ngModelChange)="receiver.set($event)" />
      </div>
    </div>
    <div id="forecast-bad" role="status">
      @if (!(gigabytes() > 0)) {
        <p class="wrong">{{ t.sizeBad }}</p>
      }
    </div>
    @if (gigabytes() > 0) {
      @for (p of places(); track p.name) {
        <section [attr.aria-label]="p.name">
          <h3>{{ p.name }}</h3>
          @for (w of p.ways; track w.label) {
            <div class="way">
              <span class="label">{{ w.label }}</span>
              <strong class="mono">{{ answer(w.to) }}</strong>
              <ol>
                @for (l of w.to.links; track l.what) {
                  <li [class.is-slowest]="l === w.to.slowest" [class.is-unknown]="!(l.speed > 0)">
                    <span>{{ t.links[l.what] }}</span><span class="mono">{{ speed(l) }}</span>
                    @if (l === w.to.slowest && w.to.links.length > 1) {
                      <em>{{ t.slowest }}</em>
                    }
                  </li>
                }
              </ol>
              @if (w.after) {
                <p class="hint">{{ t.checkAfter(time(w.after)) }}</p>
              }
            </div>
          }
        </section>
      }
    }
  `,
  styles: `
    :host { display: block; }
    header { padding: 20px 24px 16px; p { font-size: 13.5px; margin-top: 2px; max-width: 70ch; } }
    .ask { display: flex; flex-wrap: wrap; gap: 16px 32px; padding: 0 24px 18px; }
    .field { margin: 0; }
    .field .input { width: 110px; }
    .sizes { display: flex; flex-wrap: wrap; gap: 6px; }
    .chip { min-width: 40px; min-height: var(--control); padding: 0 10px; border: 1px solid var(--rule-2); border-radius: var(--r-ui); font: 600 12px/1 var(--font-mono); color: var(--fg-2); text-align: center; transition: color var(--dur-1), border-color var(--dur-1); }
    .chip:hover { color: var(--fg); border-color: var(--fg); }
    .chip[aria-pressed='true'] { background: var(--fg); border-color: var(--fg); color: var(--bg); }
    .wrong { padding: 0 24px 18px; font-size: 12.5px; color: var(--error); }
    section { padding: 16px 24px 18px; border-top: 1px solid var(--rule); }
    h3 { margin-bottom: 6px; }
    .way { display: grid; grid-template-columns: minmax(0, 180px) 164px minmax(0, 1fr); align-items: baseline; gap: 4px 16px; padding: 6px 0; }
    .way .label { font-weight: 400; color: var(--fg-2); }
    strong { font-size: 17px; font-weight: 700; letter-spacing: -0.04em; white-space: nowrap; }
    ol { display: flex; flex-wrap: wrap; gap: 6px 24px; }
    li { position: relative; display: inline-flex; flex-wrap: wrap; align-items: baseline; gap: 0 7px; min-height: 24px; padding: 2px 9px; border: 1px solid var(--rule); border-radius: 5px; font-size: 12px; color: var(--fg-2); }
    li:not(:last-child)::after { content: '→'; position: absolute; left: calc(100% + 8px); color: var(--fg-3); font-family: var(--font-mono); }
    li span, li em { white-space: nowrap; }
    li .mono { font-size: 11.5px; color: var(--fg); }
    li em { font-style: normal; color: var(--accent-ink); }
    .is-slowest { border-color: var(--accent); background: var(--accent-glow); }
    .is-unknown { border-style: dashed; border-color: var(--rule-2); }
    .is-unknown .mono { color: var(--fg-3); }
    .way .hint { grid-column: 3; }
    @media (max-width: 860px) { .way { grid-template-columns: minmax(0, 1fr) auto; } ol, .way .hint { grid-column: 1 / -1; } ol { padding-right: 18px; } .way + .way { margin-top: 12px; } }
    @media (max-width: 600px) { header, .ask, section, .wrong { padding-inline: 16px; } .field { width: 100%; } .field .input { width: 100%; } .sizes .input { flex: 1 0 100%; } .chip { flex: 1; } }
  `,
})
export class SpaceForecast {
  readonly space = input.required<Space>();
  protected readonly i18n = inject(I18n);
  protected readonly sizes = SIZES;
  protected readonly time = span;
  protected readonly size = signal('16');
  protected readonly receiver = signal('100');
  protected readonly gigabytes = computed(() => parseNumber(this.size()));

  protected readonly places = computed(() => {
    const t = this.i18n.t().space;
    const s = this.space();
    const bytes = this.gigabytes() * 1e9;
    const line = latest(s.speeds, 'line');
    const cloud = latest(s.speeds, 'r2');
    const home: Link = { what: 'home', speed: fromMbit(s.homeUpload || s.homeSeen) };
    const receiver: Link = { what: 'receiver', speed: fromMbit(parseNumber(this.receiver()) || 0) };
    const places: { name: string; ways: { label: string; to: Forecast; after?: number }[] }[] = s.disks.map((d) => {
      const disk = latest(s.speeds, 'volume:' + d.name);
      return {
        name: d.name,
        ways: [
          { label: t.here, to: forecast(bytes, [{ what: 'line', speed: line?.up ?? 0 }, { what: 'write', speed: disk?.up ?? 0 }]), after: disk && bytes / disk.down },
          { label: t.load, to: forecast(bytes, [{ what: 'read', speed: disk?.down ?? 0 }, home, receiver]) },
        ],
      };
    });
    if (s.r2.enabled) {
      places.push({
        name: 'Cloudflare R2',
        ways: [
          { label: t.copy, to: forecast(bytes, [home, { what: 'r2', speed: cloud?.up ?? 0 }]) },
          { label: t.load, to: forecast(bytes, [receiver]) },
        ],
      });
    }
    return places;
  });

  protected text(n: number): string {
    return n.toLocaleString(this.i18n.lang());
  }
  protected answer(f: Forecast): string {
    const t = this.i18n.t().space;
    if (!f.slowest) return t.noForecast;
    return f.unknown.length ? t.atLeast(span(f.seconds)) : span(f.seconds);
  }
  protected speed(l: Link): string {
    const t = this.i18n.t().space;
    if (!(l.speed > 0)) return l.what === 'home' || l.what === 'receiver' ? t.notKnown : t.notMeasured;
    if (l.what === 'write' || l.what === 'read') return this.i18n.size(l.speed) + '/s';
    return lineSpeed(l.speed, this.i18n.lang());
  }
}

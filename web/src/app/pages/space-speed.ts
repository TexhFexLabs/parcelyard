import { Component, DestroyRef, computed, effect, inject, input, output, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Api } from '../core/api';
import { fromMbit, lineSpeed, parseNumber } from '../core/forecast';
import { I18n } from '../core/i18n';
import { LineTest } from '../core/line-test';
import { Space, Speed, latest } from '../core/space';
import { Toasts } from '../core/toasts';

interface Row {
  place: string;
  name: string;
  hint: string;
  line: boolean;
  last?: Speed;
}

/** Measures on request, one place after the other, and asks for the speed of the line at home. */
@Component({
  selector: 'py-space-speed',
  imports: [FormsModule],
  template: `
    @let t = i18n.t().space;
    <header><h2>{{ t.speed }}</h2><p class="soft">{{ t.speedText }}</p></header>
    <ul>
      @for (r of rows(); track r.place) {
        <li [class.is-running]="running() === r.place">
          <div class="what"><b>{{ r.name }}</b><small>{{ r.hint }}</small></div>
          <dl>
            <div><dt>{{ r.line || r.place === 'r2' ? t.toPlace : t.write }}</dt><dd class="mono">{{ r.last ? speed(r.last.up, r.line) : '–' }}</dd></div>
            <div><dt>{{ r.line || r.place === 'r2' ? t.fromPlace : t.read }}</dt><dd class="mono">{{ r.last ? speed(r.last.down, r.line) : '–' }}</dd></div>
            <div class="when"><dt>{{ t.when }}</dt><dd>{{ r.last ? when(r.last.at) : t.never }}</dd></div>
          </dl>
          <button type="button" class="btn btn-outline btn-sm" [disabled]="!!running()" [attr.aria-label]="t.measureOf(r.name)" (click)="measure(r)">{{ running() === r.place ? stage() : t.measure }}</button>
          <div class="pulse" aria-hidden="true"></div>
        </li>
      }
    </ul>
    <p class="sr" role="status">{{ said() }}</p>
    <form (ngSubmit)="saveHome()">
      <label for="home-line"><b>{{ t.home }}</b><small>{{ t.homeHint }}</small></label>
      <div class="entry">
        <div class="unit"><input id="home-line" class="input mono" name="home" inputmode="decimal" autocomplete="off" maxlength="12" [attr.aria-invalid]="!!problem()" aria-describedby="home-note" [ngModel]="home()" (ngModelChange)="home.set($event); problem.set('')" /><span aria-hidden="true">Mbit/s</span></div>
        <button class="btn btn-outline" [disabled]="home() === saved()">{{ i18n.t().save }}</button>
      </div>
      <div id="home-note" class="after" role="status">
        @if (problem()) {
          <p class="wrong">{{ problem() }}</p>
        } @else if (space().homeSeen) {
          <p class="hint">{{ t.homeSeen(i18n.number(space().homeSeen)) }}
            @if (space().homeSeen !== space().homeUpload) {
              <button type="button" class="link" (click)="take()">{{ t.homeTake }}</button>
            }
          </p>
        }
      </div>
    </form>
  `,
  styles: `
    :host { display: block; }
    header { padding: 20px 24px 16px; p { font-size: 13.5px; margin-top: 2px; } }
    li { position: relative; display: grid; grid-template-columns: minmax(0, 1fr) auto 124px; align-items: center; gap: 12px 24px; padding: 14px 24px; border-top: 1px solid var(--rule); }
    b { display: block; font-size: 13.5px; font-weight: 550; }
    small { display: block; font-size: 12.5px; line-height: 1.5; color: var(--fg-3); text-wrap: pretty; }
    dl { display: grid; grid-template-columns: 96px 96px 104px; gap: 12px; }
    dt { font-size: 11.5px; color: var(--fg-3); }
    dd { font-size: 13px; white-space: nowrap; }
    dd.mono { font-weight: 600; }
    .when dd { color: var(--fg-2); }
    li .btn { width: 100%; }
    .pulse { display: none; position: absolute; left: 0; right: 0; bottom: -1px; height: 2px; overflow: hidden; }
    .is-running .pulse { display: block; }
    .pulse::before { content: ''; display: block; width: 30%; height: 100%; background: var(--accent); animation: sweep 1.4s ease-in-out infinite; }
    @keyframes sweep { from { transform: translateX(-100%); } to { transform: translateX(340%); } }
    form { display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: center; gap: 6px 24px; padding: 18px 24px 20px; border-top: 1px solid var(--rule); }
    .entry { display: flex; gap: 8px; }
    .unit { position: relative; width: 148px; }
    .unit .input { padding-right: 62px; text-align: right; }
    .unit span { position: absolute; right: 11px; top: 50%; translate: 0 -50%; font-size: 12px; color: var(--fg-3); pointer-events: none; }
    .after { grid-column: 1 / -1; }
    .wrong { font-size: 12.5px; color: var(--error); }
    .link { margin-left: 6px; color: var(--fg); text-decoration: underline; text-decoration-color: var(--accent); text-underline-offset: 3px; }
    @media (max-width: 860px) { li { grid-template-columns: minmax(0, 1fr) 124px; } .what { grid-column: 1 / -1; } dl { grid-template-columns: repeat(3, auto); justify-content: start; gap: 18px; } }
    @media (max-width: 600px) {
      header, li, form { padding-inline: 16px; }
      li { grid-template-columns: 1fr; }
      dl { grid-template-columns: 1fr 1fr 1fr; gap: 8px; }
      form { grid-template-columns: 1fr; gap: 12px; }
      .unit { flex: 1; width: auto; }
    }
  `,
})
export class SpaceSpeed {
  readonly space = input.required<Space>();
  /** Something was measured or saved, so the page should load again. */
  readonly changed = output<void>();
  protected readonly i18n = inject(I18n);
  protected readonly running = signal('');
  protected readonly stage = signal('');
  protected readonly said = signal('');
  protected readonly home = signal('');
  protected readonly problem = signal('');
  protected readonly saved = computed(() => (this.space().homeUpload ? this.space().homeUpload.toLocaleString(this.i18n.lang(), { useGrouping: false, maximumFractionDigits: 2 }) : ''));
  protected readonly rows = computed<Row[]>(() => {
    const t = this.i18n.t().space;
    const s = this.space();
    const rows: Row[] = s.disks.map((d) => ({ place: 'volume:' + d.name, name: d.name, hint: t.diskHint, line: false }));
    rows.push({ place: 'line', name: t.line, hint: t.lineHint, line: true });
    if (s.r2.enabled) rows.push({ place: 'r2', name: 'Cloudflare R2', hint: t.r2Hint, line: false });
    return rows.map((r) => ({ ...r, last: latest(s.speeds, r.place) }));
  });
  private readonly api = inject(Api);
  private readonly line = inject(LineTest);
  private readonly toasts = inject(Toasts);
  private readonly stop = new AbortController();

  constructor() {
    inject(DestroyRef).onDestroy(() => this.stop.abort());
    effect(() => this.home.set(this.saved()));
  }

  protected speed(bytes: number, line: boolean): string {
    return line ? lineSpeed(bytes, this.i18n.lang()) : this.i18n.size(bytes) + '/s';
  }
  protected when(at: number): string {
    return new Date(at * 1000).toLocaleString(this.i18n.lang() === 'de' ? 'de-DE' : 'en-GB', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' });
  }

  protected async measure(r: Row): Promise<void> {
    const t = this.i18n.t().space;
    this.running.set(r.place);
    this.stage.set(t.running);
    this.said.set(t.running);
    try {
      const got = r.line
        ? await this.line.run((p) => this.stage.set(p === 'down' ? t.lineDown : t.lineUp), this.stop.signal)
        : await this.api.post<Speed>(r.place === 'r2' ? '/speed/r2' : '/speed/volumes/' + encodeURIComponent(r.name));
      this.said.set(t.measured(this.speed(got.up, r.line), this.speed(got.down, r.line)));
      this.changed.emit();
    } catch (err) {
      this.said.set('');
      if (!this.stop.signal.aborted) this.toasts.fail(err);
    } finally {
      this.running.set('');
    }
  }

  protected take(): void {
    this.home.set(this.space().homeSeen.toLocaleString(this.i18n.lang(), { useGrouping: false }));
    void this.saveHome();
  }

  protected async saveHome(): Promise<void> {
    const text = this.home().trim();
    const mbit = text ? parseNumber(text) : 0;
    if (!(mbit >= 0 && fromMbit(mbit) <= 12.5e9)) {
      this.problem.set(this.i18n.t().space.homeBad);
      return;
    }
    try {
      await this.api.put('/home-line', { upload: mbit });
      this.toasts.show(this.i18n.t().saved);
      this.changed.emit();
    } catch (err) {
      this.toasts.fail(err);
    }
  }
}

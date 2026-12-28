import { Component, inject, signal } from '@angular/core';
import { I18n } from '../core/i18n';
import { Toasts } from '../core/toasts';
import { UpdateMode, Updates } from '../core/updates';
import { Choices } from '../ui/choices';
import { Info } from '../ui/info';

/** In the settings: which version this is, whether there is a newer one, and what should happen then. */
@Component({
  selector: 'py-update-box',
  imports: [Choices, Info],
  template: `
    @let t = i18n.t().updates;
    @if (updates.now(); as u) {
      <section class="box">
        <header>
          <div>
            <h2>{{ t.title }}<py-info tip="updates" /></h2>
            <p class="soft">{{ u.selfBuilt ? t.selfBuilt : t.version(u.version) }}@if (u.checkedAt) {. {{ t.checked(i18n.moment(u.checkedAt)) }}}</p>
          </div>
          @if (!u.selfBuilt) {<button type="button" class="btn btn-outline" [disabled]="busy()" (click)="check()">{{ busy() ? t.checking : t.check }}</button>}
        </header>
        @if (!u.selfBuilt) {
          <div class="part">
            <p class="state" role="status" [attr.data-state]="u.problem ? 'locked' : u.available ? 'expired' : u.checkedAt ? 'open' : ''">{{ u.problem ? t.problems[u.problem] : u.available ? t.there(u.available.version) : u.checkedAt ? t.newest : t.notYet }}</p>
          </div>
          <div class="part">
            <py-choices [label]="t.title" [options]="[{ id: 'ask', title: t.ask, text: t.askText, tip: i18n.t().welcome.recommended }, { id: 'auto', title: t.auto, text: t.autoText }, { id: 'off', title: t.off, text: t.offText }]" [value]="u.mode" (valueChange)="choose($any($event))" />
            @if (u.fixed) {<p class="hint">{{ i18n.t().connect.fixed }}</p>}
          </div>
        }
      </section>
    }
  `,
  styles: `
    :host { display: block; }
    section { margin-bottom: 24px; }
    header { display: flex; align-items: center; justify-content: space-between; gap: 24px; padding: 20px 24px; p { margin-top: 2px; font-size: 13.5px; } .btn { flex: none; } }
    .part { padding: 16px 24px; border-top: 1px solid var(--rule); }
    .part:last-child { padding-block: 20px 24px; }
    .state { white-space: normal; }
    .hint { margin-top: 12px; }
    @media (max-width: 600px) { header { flex-direction: column; align-items: stretch; gap: 14px; padding: 18px 16px; } .part { padding-inline: 16px; } }
  `,
})
export class UpdateBox {
  protected readonly i18n = inject(I18n);
  protected readonly updates = inject(Updates);
  protected readonly busy = signal(false);
  private readonly toasts = inject(Toasts);

  constructor() {
    this.updates.load().catch((err) => this.toasts.fail(err));
  }

  protected async check(): Promise<void> {
    this.busy.set(true);
    try {
      await this.updates.check();
    } catch (err) {
      this.toasts.fail(err);
    } finally {
      this.busy.set(false);
    }
  }
  protected async choose(mode: UpdateMode): Promise<void> {
    if (this.updates.now()?.fixed) return;
    try {
      await this.updates.choose(mode);
      this.toasts.show(this.i18n.t().saved);
    } catch (err) {
      this.toasts.fail(err);
    }
  }
}

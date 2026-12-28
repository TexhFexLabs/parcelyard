import { Component, inject, signal } from '@angular/core';
import { I18n } from '../core/i18n';
import { Toasts } from '../core/toasts';
import { Updates } from '../core/updates';
import { Dialog } from './dialog';
import { Icon } from './icon';

/** Tells the owner that there is a newer version, and brings it in with one click. */
@Component({
  selector: 'py-update-banner',
  imports: [Dialog, Icon],
  template: `
    @let t = i18n.t();
    @if (updates.news(); as n) {
      @if (!updates.going()) {
        <section class="banner" [attr.aria-label]="t.updates.title">
          <span class="mark" aria-hidden="true"><i></i></span>
          <p><b>{{ t.updates.there(n.version) }}</b> <button type="button" class="link" (click)="reading.set(true)">{{ t.updates.whatsNew }}</button></p>
          <span class="do">
            @if (!updates.now()!.image) {<button type="button" class="btn btn-primary btn-sm" (click)="install()">{{ t.updates.install }}</button>}
            <button type="button" class="btn btn-ghost btn-sm" (click)="updates.remindLater()">{{ t.updates.later }}</button>
            <button type="button" class="btn btn-icon btn-ghost" [attr.aria-label]="t.updates.skip" [title]="t.updates.skip" (click)="updates.skip()"><py-icon name="close" [size]="14" /></button>
          </span>
        </section>
      }
      @if (reading()) {
        <py-dialog #d [light]="true" [heading]="t.updates.version(n.version)" (closed)="reading.set(false)">
          <ul class="notes">@for (x of n.notes[i18n.lang()] ?? n.notes['en'] ?? []; track x) {<li>{{ x }}</li>}</ul>
          @if (updates.now()!.image) {
            <p class="soft">{{ t.updates.image }}</p>
            <div class="code"><code>docker compose pull && docker compose up -d</code></div>
          } @else {
            <p class="hint">{{ t.updates.safe }}</p>
          }
          <ng-container actions>
            <a class="btn btn-ghost" [href]="updates.now()!.page" target="_blank" rel="noopener">{{ t.updates.page }}</a>
            @if (!updates.now()!.image) {<button type="button" class="btn btn-primary" (click)="d.close(); install()">{{ t.updates.install }}</button>}
          </ng-container>
        </py-dialog>
      }
    }
    @if (updates.going()) {
      <div class="screen" role="status">
        <div>
          <h2>{{ t.updates.going(updates.now()?.available?.version ?? '') }}</h2>
          <div class="track" aria-hidden="true"><div [style.scale]="(updates.now()?.state === 'loading' ? updates.now()!.percent : 100) / 100 + ' 1'"></div></div>
          <p class="soft">{{ updates.now()?.state === 'loading' ? t.updates.loading(updates.now()!.percent) : t.updates.restarting }}</p>
        </div>
      </div>
    }
  `,
  styles: `
    .banner { display: flex; align-items: center; gap: 14px; margin-bottom: 22px; padding: 11px 10px 11px 18px; border: 1px solid color-mix(in oklab, var(--accent) 38%, var(--rule)); border-radius: var(--r-box); background: var(--accent-glow); font-size: 13.5px; p { flex: 1; min-width: 0; } b { font-weight: 600; } }
    .mark { position: relative; flex: none; width: 18px; height: 18px; border: 2px solid currentColor; border-top: 0; i { position: absolute; left: 3px; top: -3px; width: 8px; height: 8px; background: var(--accent); } }
    @media (prefers-reduced-motion: no-preference) { .mark i { animation: drop 0.7s 0.25s cubic-bezier(0.5, 0, 0.3, 1.25) backwards; } }
    @keyframes drop { from { translate: 0 -12px; opacity: 0; } }
    .link { margin-left: 8px; color: var(--fg-2); text-decoration: underline; text-decoration-color: var(--accent); text-underline-offset: 3px; &:hover { color: var(--fg); } }
    .do { display: flex; align-items: center; gap: 4px; }
    .notes { display: grid; gap: 10px; margin-bottom: 18px; li { position: relative; padding-left: 20px; font-size: 14px; line-height: 1.5; &::before { content: ''; position: absolute; left: 0; top: 7px; width: 8px; height: 8px; border-radius: 2px; background: var(--accent); } } }
    .code { margin-top: 10px; }
    .screen { position: fixed; inset: 0; z-index: 100; display: grid; place-items: center; padding: 24px; background: var(--bg); > div { width: min(420px, 100%); display: grid; gap: 16px; } .track > div { width: 100%; transition: scale var(--dur-2); } }
    @media (max-width: 720px) { .banner { flex-wrap: wrap; padding: 12px 14px; p { flex: 1 0 calc(100% - 40px); } .do { width: 100%; } .do .btn-icon { margin-left: auto; } } }
  `,
})
export class UpdateBanner {
  protected readonly i18n = inject(I18n);
  protected readonly updates = inject(Updates);
  protected readonly reading = signal(false);
  private readonly toasts = inject(Toasts);

  constructor() {
    this.updates.watch().catch(() => {}); // then there is nothing to tell
    const v = Updates.fresh();
    if (v) this.toasts.show(this.i18n.t().updates.done(v));
  }

  async install(): Promise<void> {
    try {
      await this.updates.install();
      const p = this.updates.now()?.problem;
      if (p) this.toasts.show(this.i18n.t().updates.problems[p], true);
    } catch (err) {
      this.toasts.fail(err);
    }
  }
}

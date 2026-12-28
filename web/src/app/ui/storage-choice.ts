import { NgTemplateOutlet } from '@angular/common';
import { Component, ElementRef, Injector, afterNextRender, computed, inject, input, linkedSignal, output, signal } from '@angular/core';
import { Choice } from '../core/api';
import { I18n } from '../core/i18n';
import { Storage } from '../core/storage';

let next = 0;

/**
 * Chooses where files are kept: as cards that explain every way, or [compact] as a list with one line of text. A copy at
 * Cloudflare costs money and leaves the house, so a choice only holds after a second click.
 */
@Component({
  selector: 'py-storage-choice',
  imports: [NgTemplateOutlet],
  template: `
    @let t = i18n.t();
    @if (compact()) {
      <select class="input" [attr.aria-label]="t.storage.title" [attr.aria-describedby]="id" (change)="pick($any($event.target).value)">
        @for (c of options(); track c) {
          <option [value]="c" [selected]="c === shown()">{{ name(c) }}</option>
        }
      </select>
      <p class="hint" [id]="id">{{ t.storage.texts[holds()](i18n.size(storage.minBytes())) }}<br />{{ t.storage.costs(cost(holds()) === t.storage.free ? t.storage.nothing : cost(holds())) }}</p>
      @if (armed()) {
        <ng-container [ngTemplateOutlet]="ask" />
      }
    } @else {
      <div role="radiogroup" [attr.aria-label]="t.storage.title">
        @for (c of options(); track c) {
          <div class="way" [class.is-on]="c === value()" [class.is-armed]="armed() && c === shown()">
            <label>
              <input type="radio" [name]="id" [value]="c" [checked]="c === shown()" (change)="pick(c)" />
              <span class="text"><b>{{ name(c) }}</b><small>{{ c ? t.storage.texts[c](i18n.size(storage.minBytes())) : ofShare() ? t.storage.inheritShareText : t.storage.inheritText }}</small></span>
              <span class="cost mono">{{ cost(c || parent()) }}</span>
            </label>
            @if (armed() && c === shown()) {
              <ng-container [ngTemplateOutlet]="ask" />
            }
          </div>
        }
      </div>
    }
    <ng-template #ask>
      <div class="ask" (animationend)="reveal($event)"><div>
        <p role="status">{{ t.storage.confirmText }}</p>
        <span><button type="button" class="btn btn-primary" (click)="confirm()">{{ t.storage.confirm[shown()] }}</button><button type="button" class="btn btn-ghost" (click)="leave()">{{ t.cancel }}</button></span>
      </div></div>
    </ng-template>
    @if (problem()) {
      <p class="note" data-tone="warn">{{ problem() }}</p>
    }
  `,
  styles: `
    :host { display: block; }
    .hint { margin-top: 8px; }
    .note { margin-top: 12px; }
    [role='radiogroup'] { border: 1px solid var(--rule-2); border-radius: var(--r-box); overflow: hidden; }
    label { display: grid; grid-template-columns: auto minmax(0, 1fr) auto; gap: 2px 12px; padding: 13px 16px; cursor: pointer; }
    .way { transition: background-color var(--dur-2); }
    .way + .way { border-top: 1px solid var(--rule); }
    .way:hover { background: var(--hover); }
    .way.is-on { background: var(--fill); }
    .way.is-armed { background: var(--accent-glow); }
    label:has(:focus-visible) { outline: 2px solid var(--accent); outline-offset: -2px; }
    input { margin-top: 3px; outline: none; }
    b { display: block; font-size: 14px; font-weight: 600; }
    small { display: block; margin-top: 2px; font-size: 13px; line-height: 1.5; color: var(--fg-2); text-wrap: pretty; }
    .cost { padding-top: 2px; font-size: 12px; color: var(--fg-2); text-align: right; white-space: nowrap; }
    /* The question unfolds out of the choice it belongs to. */
    .ask { scroll-margin-bottom: 12px; display: grid; grid-template-rows: 1fr; animation: unfold var(--dur-3) var(--ease-out); }
    .ask > div { min-height: 0; overflow: hidden; padding: 0 16px 0 44px; }
    .ask p { font-size: 13px; line-height: 1.5; }
    .ask span { display: flex; flex-wrap: wrap; gap: 8px; padding: 10px 0 14px; }
    select ~ .ask { margin-top: 10px; border-radius: var(--r-ui); background: var(--accent-glow); }
    select ~ .ask > div { padding: 10px 12px 0; }
    select ~ .ask span { gap: 4px; padding-bottom: 12px; }
    @keyframes unfold { from { grid-template-rows: 0fr; opacity: 0; } }
    @media (max-width: 600px) { .ask > div { padding-left: 16px; } label { grid-template-columns: auto 1fr; } .cost { grid-column: 2; text-align: left; padding-top: 4px; } }
  `,
})
export class StorageChoice {
  readonly value = input.required<Choice>();
  /** Sizes of the files it is about, for the costs. */
  readonly sizes = input<number[]>([]);
  /** What holds without a choice, for example the default of the share. undefined: there must be a choice. */
  readonly inherits = input<Choice>();
  /** What holds without a choice comes from the share, not from the settings. */
  readonly ofShare = input(false);
  readonly compact = input(false);
  /** Says that a copy in R2 cannot be had, and why. */
  readonly problem = input('');
  /** The form around it is sent with a button of its own, so there is nothing to confirm here. */
  readonly direct = input(false);
  readonly chosen = output<Choice>();

  protected readonly i18n = inject(I18n);
  protected readonly storage = inject(Storage);
  protected readonly id = `storage-${next++}`;
  protected readonly options = computed<Choice[]>(() => (this.inherits() ? ['', 'server', 'r2', 'auto'] : ['server', 'r2', 'auto']));
  protected readonly parent = computed(() => this.inherits() || 'auto');
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly injector = inject(Injector);
  /** Picked, but not confirmed. */
  protected readonly wish = signal<Choice | null>(null);
  /** Confirmed, but the answer is not there yet. */
  private readonly sent = linkedSignal<Choice, Choice | null>({ source: this.value, computation: () => null });
  readonly armed = computed(() => this.wish() !== null && this.wish() !== this.value());
  protected readonly shown = computed(() => this.wish() ?? this.sent() ?? this.value());
  /** What would hold with the choice that is shown. */
  readonly holds = computed(() => this.shown() || this.parent());

  protected pick(c: Choice): void {
    if (this.direct()) this.chosen.emit(c);
    else this.wish.set(c === this.value() ? null : c);
  }
  /** The last choice unfolds below the edge of a dialog. */
  protected reveal(e: Event): void {
    const calm = matchMedia('(prefers-reduced-motion: reduce)').matches;
    (e.currentTarget as HTMLElement).scrollIntoView({ block: 'nearest', behavior: calm ? 'auto' : 'smooth' });
  }
  protected confirm(): void {
    const c = this.shown();
    this.sent.set(c);
    setTimeout(() => this.sent.set(null), 3000); // if it failed, show again what holds
    this.leave();
    this.chosen.emit(c);
  }
  /** The buttons go away. The keyboard goes back to the choice they belong to. */
  protected leave(): void {
    this.wish.set(null);
    afterNextRender(() => this.host.nativeElement.querySelector<HTMLElement>('select, input:checked')?.focus({ preventScroll: true }), { injector: this.injector });
  }

  protected name(c: Choice): string {
    const t = this.i18n.t().storage;
    return c ? t.names[c] : this.ofShare() ? t.inheritShare(this.parent()) : this.compact() ? t.inheritShort(this.parent()) : t.inherit(this.parent());
  }
  protected cost(c: Choice): string {
    return this.storage.cost(this.sizes(), c);
  }
}

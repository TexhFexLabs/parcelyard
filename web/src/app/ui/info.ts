import { Component, ElementRef, inject, input, signal, viewChild } from '@angular/core';
import { I18n } from '../core/i18n';
import { Icon } from './icon';

let next = 0;
// Where the kind for hints is unknown it would never close by itself, so there it is an ordinary one.
const KIND = (() => {
  const probe = document.createElement('div');
  probe.popover = 'hint';
  return probe.popover === 'hint' ? 'hint' : 'auto';
})();

/**
 * A small sign beside a word that explains it: on hover, with the keyboard, and with a tap. Only for what helps to know
 * more. Whatever everybody needs in order to go on belongs on the page itself.
 */
@Component({
  selector: 'py-info',
  imports: [Icon],
  template: `
    <button #button type="button" [attr.aria-label]="i18n.t().moreAbout(about() || i18n.t().tips[tip()]?.[0] || '')" [attr.aria-expanded]="open()" [attr.aria-controls]="id" (pointerenter)="soon($event)" (pointerleave)="later()" (focus)="focused()" (blur)="later()" (click)="press($event)"><py-icon name="info" [size]="14" /></button>
    <span #box class="box" [id]="id" [attr.popover]="kind" role="tooltip" (toggle)="open.set($any($event).newState === 'open')" (pointerenter)="stay()" (pointerleave)="later()">{{ text() || i18n.t().tips[tip()]?.[1] }}</span>
  `,
  styles: `
    :host { display: inline-flex; vertical-align: -3px; }
    button { position: relative; display: grid; place-items: center; width: 20px; height: 20px; margin: -2px 0; border-radius: 50%; color: var(--fg-3); transition: color var(--dur-1); &:hover, &[aria-expanded='true'] { color: var(--accent-ink); } &::after { content: ''; position: absolute; inset: -8px; } }
    .box { position: fixed; inset: auto; margin: 0; width: max-content; max-width: min(320px, calc(100vw - 24px)); padding: 10px 13px; border: var(--box-border); border-radius: var(--r-ui); background: var(--bg-float); color: var(--fg); box-shadow: var(--shadow-md); font: 400 13px/1.5 var(--font-sans); letter-spacing: 0; text-align: left; text-wrap: pretty; white-space: pre-line; }
    .box:popover-open { animation: fade var(--dur-1) var(--ease-out); }
  `,
})
export class Info {
  readonly text = input('');
  /** Or the name of an explanation in the texts. */
  readonly tip = input('');
  /** What it is about, for those who hear the page. */
  readonly about = input('');
  protected readonly i18n = inject(I18n);
  protected readonly kind = KIND;
  protected readonly id = `info-${next++}`;
  protected readonly open = signal(false);
  private readonly button = viewChild.required<ElementRef<HTMLElement>>('button');
  private readonly box = viewChild.required<ElementRef<HTMLElement>>('box');
  private timer?: ReturnType<typeof setTimeout>;

  protected soon(e: PointerEvent): void {
    if (e.pointerType !== 'mouse') return; // a finger presses
    clearTimeout(this.timer);
    this.timer = setTimeout(() => this.show(), 120);
  }
  protected focused(): void {
    if (this.button().nativeElement.matches(':focus-visible')) this.show();
  }
  protected stay(): void {
    clearTimeout(this.timer);
  }
  /** Leaves enough time to get from the sign to the text. */
  protected later(): void {
    clearTimeout(this.timer);
    this.timer = setTimeout(() => this.box().nativeElement.matches(':popover-open') && this.box().nativeElement.hidePopover(), 160);
  }
  protected press(e: Event): void {
    e.preventDefault(); // inside of a label it would press the field as well
    e.stopPropagation();
    this.stay();
    this.show();
  }

  private show(): void {
    const box = this.box().nativeElement;
    if (!box.isConnected || box.matches(':popover-open')) return;
    box.showPopover();
    const at = this.button().nativeElement.getBoundingClientRect();
    const above = at.top - 8 - box.offsetHeight > 8;
    box.style.left = Math.max(12, Math.min(innerWidth - box.offsetWidth - 12, at.left + at.width / 2 - box.offsetWidth / 2)) + 'px';
    box.style.top = (above ? at.top - 8 - box.offsetHeight : at.bottom + 8) + 'px';
  }
}

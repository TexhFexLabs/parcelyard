import { Component, ElementRef, input, output, signal, viewChild } from '@angular/core';
import { Icon } from '../icon';

let next = 0;

/** A small button that shows what is chosen, and a list to choose from. The content is the face of the button. */
@Component({
  selector: 'py-choice',
  imports: [Icon],
  template: `
    <button #button type="button" class="btn btn-ghost face" aria-haspopup="menu" [class.is-set]="lit()" [attr.aria-expanded]="open()" [attr.aria-label]="label() + ': ' + now()" [title]="label()" [attr.popovertarget]="id"><ng-content /></button>
    <div #menu [id]="id" class="menu" popover role="menu" [attr.aria-label]="label()" (toggle)="place($event)" (keydown)="move($event)">
      <p aria-hidden="true">{{ label() }}</p>
      @for (o of options(); track o.value) {
        <button type="button" role="menuitemradio" [attr.aria-checked]="o.value === value()" (click)="chosen.emit(o.value); menu.hidePopover()"><span>{{ o.text }}</span>@if (o.value === value()) {<py-icon name="check" />}</button>
      }
    </div>
  `,
  styles: `
    :host { display: inline-flex; }
    .face { min-width: 44px; min-height: 44px; padding: 0 10px; color: var(--face, var(--fg-2)); font-size: 13px; font-variant-numeric: tabular-nums; }
    .face.is-set { color: var(--accent-ink); }
    .menu { position: fixed; inset: auto; margin: 0; min-width: 190px; padding: 5px; border: var(--box-border); border-radius: var(--r-box); background: var(--bg-float); color: var(--fg); box-shadow: var(--shadow-md); }
    .menu:popover-open { animation: pop var(--dur-1) var(--ease-out); }
    p { padding: 7px 10px 6px; font: 600 11px/1.3 var(--font-mono); color: var(--fg-3); }
    .menu button { display: flex; align-items: center; justify-content: space-between; gap: 18px; width: 100%; min-height: 36px; padding: 0 10px; border-radius: 5px; font-size: 13.5px; font-variant-numeric: tabular-nums; py-icon { color: var(--accent-ink); } }
    .menu button:hover, .menu button:focus-visible { background: var(--fill); outline: none; }
    .menu [aria-checked='true'] { font-weight: 600; }
    @media (max-width: 720px), (pointer: coarse) { .menu button { min-height: 44px; } }
  `,
})
export class Choice<T extends string | number> {
  readonly label = input.required<string>();
  readonly value = input.required<T>();
  readonly now = input.required<string>();
  readonly options = input.required<readonly { value: T; text: string }[]>();
  /** Something other than usual is chosen. */
  readonly lit = input(false);
  readonly chosen = output<T>();
  readonly open = signal(false);
  protected readonly id = `choice-${next++}`;
  private readonly button = viewChild.required<ElementRef<HTMLElement>>('button');
  private readonly menu = viewChild.required<ElementRef<HTMLElement>>('menu');

  protected place(e: Event): void {
    this.open.set((e as ToggleEvent).newState === 'open');
    if (!this.open()) return;
    const menu = this.menu().nativeElement;
    const at = this.button().nativeElement.getBoundingClientRect();
    const above = at.top - 6 - menu.offsetHeight > 8;
    menu.style.left = Math.max(8, Math.min(innerWidth - menu.offsetWidth - 8, at.left + at.width / 2 - menu.offsetWidth / 2)) + 'px';
    menu.style.top = Math.max(8, above ? at.top - 6 - menu.offsetHeight : Math.min(at.bottom + 6, innerHeight - menu.offsetHeight - 8)) + 'px';
    (menu.querySelector<HTMLElement>('[aria-checked=true]') ?? this.items()[0])?.focus();
  }

  protected move(e: KeyboardEvent): void {
    e.stopPropagation(); // the player behind it listens to the same keys
    const items = this.items();
    const at = items.indexOf(document.activeElement as HTMLElement);
    const to = { ArrowDown: at + 1, ArrowUp: at - 1 + items.length, Home: 0, End: items.length - 1 }[e.key];
    if (e.key === 'Tab') this.menu().nativeElement.hidePopover();
    if (to === undefined) return;
    e.preventDefault();
    items[to % items.length]?.focus();
  }
  private items(): HTMLElement[] {
    return Array.from(this.menu().nativeElement.querySelectorAll<HTMLElement>('[role=menuitemradio]'));
  }
}

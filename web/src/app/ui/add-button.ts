import { Component, ElementRef, input, signal, viewChild } from '@angular/core';
import { Icon } from './icon';

let next = 0;

/** The round button for the thumb. What can be done rises from it; the projected buttons need role="menuitem". */
@Component({
  selector: 'py-add-button',
  imports: [Icon],
  template: `
    <button #button type="button" class="round" aria-haspopup="menu" [attr.aria-expanded]="open()" [attr.aria-label]="label()" [attr.popovertarget]="id"><py-icon name="plus" [size]="24" /></button>
    <div #menu [id]="id" class="sheet-menu" popover role="menu" [attr.aria-label]="label()" (toggle)="toggled($event)" (click)="menu.hidePopover()" (keydown)="move($event)">
      <div class="items"><ng-content /></div>
    </div>
  `,
  styles: `
    .round { position: fixed; z-index: 15; right: calc(18px + env(safe-area-inset-right)); bottom: calc(20px + var(--below) + env(safe-area-inset-bottom)); display: grid; place-items: center; width: 58px; height: 58px; border-radius: 50%; background: var(--accent); color: var(--on-accent); box-shadow: var(--shadow-md); transition: scale var(--dur-1), rotate var(--dur-2) var(--ease-out); &:active { scale: 0.94; } &[aria-expanded='true'] { rotate: 45deg; } }
    .sheet-menu { position: fixed; inset: 0; width: 100%; height: 100%; max-width: none; max-height: none; margin: 0; padding: 0; border: 0; background: var(--overlay); color: var(--fg); }
    .sheet-menu:popover-open { animation: fade var(--dur-1); }
    .items { position: absolute; right: calc(18px + env(safe-area-inset-right)); bottom: calc(92px + var(--below) + env(safe-area-inset-bottom)); display: flex; flex-direction: column; align-items: flex-end; gap: 10px; }
    :host ::ng-deep .items > button { display: flex; align-items: center; gap: 14px; min-height: 50px; padding: 0 17px 0 20px; border: var(--box-border); border-radius: 25px; background: var(--bg-float); box-shadow: var(--shadow-md); font-size: 15px; font-weight: 550; animation: pop var(--dur-2) var(--ease-out) backwards; py-icon { color: var(--accent-ink); } &:active { background: var(--fill); } }
    :host ::ng-deep .items > button:nth-last-child(2) { animation-delay: 25ms; }
    :host ::ng-deep .items > button:nth-last-child(3) { animation-delay: 50ms; }
    :host ::ng-deep .items > button:nth-last-child(4) { animation-delay: 75ms; }
  `,
})
export class AddButton {
  readonly label = input.required<string>();
  protected readonly id = `add-${next++}`;
  protected readonly open = signal(false);
  private readonly menu = viewChild.required<ElementRef<HTMLElement>>('menu');

  protected toggled(e: Event): void {
    this.open.set((e as ToggleEvent).newState === 'open');
    if (this.open()) this.items().at(-1)?.focus({ preventScroll: true });
  }
  protected move(e: KeyboardEvent): void {
    const items = this.items();
    const by = { ArrowDown: 1, ArrowUp: -1 }[e.key];
    if (!by) return;
    e.preventDefault();
    items[(items.indexOf(document.activeElement as HTMLElement) + by + items.length) % items.length]?.focus();
  }
  private items(): HTMLElement[] {
    return Array.from(this.menu().nativeElement.querySelectorAll<HTMLElement>('[role=menuitem]'));
  }
}

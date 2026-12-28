import { Component, ElementRef, input, viewChild } from '@angular/core';
import { Icon } from './icon';

let next = 0;

/** A button with three dots and a menu. The projected buttons need role="menuitem". */
@Component({
  selector: 'py-menu',
  imports: [Icon],
  template: `
    <button #button type="button" class="btn btn-icon btn-ghost" aria-haspopup="menu" [attr.aria-label]="label()" [attr.popovertarget]="id"><py-icon name="more" /></button>
    <div #menu [id]="id" class="menu" popover role="menu" [attr.aria-label]="label()" (toggle)="place($event)" (click)="menu.hidePopover()" (keydown)="move($event)"><ng-content /></div>
  `,
  styles: `
    .menu {
      position: fixed; inset: auto; margin: 0; min-width: 190px; padding: 5px; border: var(--box-border); border-radius: var(--r-box);
      background: var(--bg-float); color: var(--fg); box-shadow: var(--shadow-md); --r-inner: 5px;
    }
    .menu:popover-open { animation: pop var(--dur-1) var(--ease-out); }
  `,
})
export class Menu {
  readonly label = input.required<string>();
  protected readonly id = `menu-${next++}`;
  private readonly button = viewChild.required<ElementRef<HTMLElement>>('button');
  private readonly menu = viewChild.required<ElementRef<HTMLElement>>('menu');

  protected place(e: Event): void {
    if ((e as ToggleEvent).newState !== 'open') return;
    const menu = this.menu().nativeElement;
    const at = this.button().nativeElement.getBoundingClientRect();
    const below = at.bottom + 4 + menu.offsetHeight < innerHeight;
    menu.style.left = Math.max(8, at.right - menu.offsetWidth) + 'px';
    menu.style.top = (below ? at.bottom + 4 : at.top - 4 - menu.offsetHeight) + 'px';
    this.items()[0]?.focus();
  }

  protected move(e: KeyboardEvent): void {
    const items = this.items();
    const at = items.indexOf(document.activeElement as HTMLElement);
    const to = { ArrowDown: at + 1, ArrowUp: at - 1 + items.length, Home: 0, End: items.length - 1 }[e.key];
    if (e.key === 'Tab') this.menu().nativeElement.hidePopover();
    if (to === undefined) return;
    e.preventDefault();
    items[to % items.length]?.focus();
  }

  private items(): HTMLElement[] {
    return Array.from(this.menu().nativeElement.querySelectorAll<HTMLElement>('[role=menuitem]:not([disabled])'));
  }
}

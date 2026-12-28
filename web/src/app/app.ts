import { Component, ElementRef, effect, inject, viewChild } from '@angular/core';
import { RouterOutlet } from '@angular/router';
import { watchKeyboard } from './core/keyboard';
import { Toasts } from './core/toasts';
import { DownloadDock } from './ui/download-dock';
import { PlayerBar } from './ui/player/player-bar';

@Component({
  selector: 'py-root',
  imports: [DownloadDock, PlayerBar, RouterOutlet],
  template: `
    <router-outlet />
    <py-player-bar />
    <py-download-dock />
    <div #box class="toasts" popover="manual" role="status" aria-live="polite">
      @for (t of toasts.list(); track t.id) {
        <p class="toast" [class.is-error]="t.error" animate.leave="leave">{{ t.text }}</p>
      }
    </div>
  `,
  styles: `.toasts { inset: auto; bottom: calc(24px + var(--below) + env(safe-area-inset-bottom) + var(--keyboard, 0px)); left: 50%; border: 0; background: none; overflow: visible; color: inherit; } .toasts:not(:popover-open) { display: none; }`,
})
export class App {
  protected readonly toasts = inject(Toasts);
  private readonly box = viewChild.required<ElementRef<HTMLElement>>('box');

  constructor() {
    watchKeyboard();
    // Showing the popover again puts messages above a dialog that was opened in between.
    let shown = 0;
    effect(() => {
      const count = this.toasts.list().length;
      const box = this.box().nativeElement;
      if (count > shown) {
        if (box.matches(':popover-open')) box.hidePopover();
        box.showPopover();
      }
      shown = count;
    });
  }
}

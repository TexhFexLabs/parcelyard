import { Component, inject, input, signal } from '@angular/core';
import { I18n } from '../core/i18n';
import { Toasts } from '../core/toasts';
import { Icon } from './icon';

/** Copies a text and shows a check mark for a moment. */
@Component({
  selector: 'py-copy',
  imports: [Icon],
  template: `<button type="button" class="btn btn-icon btn-ghost" [attr.aria-label]="label() || i18n.t().copy" (click)="copy()"><py-icon [name]="done() ? 'check' : 'copy'" [size]="15" /></button>`,
})
export class Copy {
  readonly text = input.required<string>();
  readonly label = input('');
  protected readonly i18n = inject(I18n);
  protected readonly done = signal(false);
  private readonly toasts = inject(Toasts);

  protected async copy(): Promise<void> {
    if (!(await this.toasts.copy(this.text()))) return;
    this.done.set(true);
    setTimeout(() => this.done.set(false), 1600);
  }
}

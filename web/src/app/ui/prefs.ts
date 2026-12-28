import { Component, inject } from '@angular/core';
import { I18n } from '../core/i18n';
import { Theme } from '../core/theme';
import { Icon } from './icon';

/** Language and light or dark. */
@Component({
  selector: 'py-prefs',
  imports: [Icon],
  template: `
    <button type="button" class="btn btn-icon btn-ghost lang" [attr.aria-label]="i18n.t().otherLanguage" (click)="i18n.toggle()">{{ i18n.lang() === 'de' ? 'EN' : 'DE' }}</button>
    <button type="button" class="btn btn-icon btn-ghost" [attr.aria-label]="theme.dark() ? i18n.t().toLight : i18n.t().toDark" (click)="theme.toggle()"><py-icon [name]="theme.dark() ? 'sun' : 'moon'" /></button>
  `,
  styles: `:host { display: inline-flex; gap: 2px; } .lang { font-size: 11px; letter-spacing: 0.04em; }`,
})
export class Prefs {
  protected readonly i18n = inject(I18n);
  protected readonly theme = inject(Theme);
}

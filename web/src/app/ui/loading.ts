import { Component, inject } from '@angular/core';
import { I18n } from '../core/i18n';

/** Rows without content while a list is on its way. They only appear if that takes a moment. */
@Component({
  selector: 'py-loading',
  template: `<p class="sr" role="status">{{ i18n.t().side.loading }}</p>@for (n of [1, 4, 2, 5, 3]; track n) {<i aria-hidden="true" [style.--n]="n"></i>}`,
  styles: `
    :host { display: block; }
    i { display: block; height: 50px; border-top: 1px solid var(--rule); background: linear-gradient(var(--rule-2), var(--rule-2)) 20px center / calc(18% + var(--n) * 26px) 8px no-repeat; animation: fade 0.4s 0.25s both, pulse 1.6s 0.65s ease-in-out infinite; }
    i:first-of-type { border-top: 0; }
  `,
})
export class Loading {
  protected readonly i18n = inject(I18n);
}

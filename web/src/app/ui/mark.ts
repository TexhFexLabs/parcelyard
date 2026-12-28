import { Component, input } from '@angular/core';

/** The mark: a tray, and a block that lies in it. */
@Component({
  selector: 'py-mark',
  template: `<svg viewBox="0 0 32 32" [attr.width]="size()" [attr.height]="size()" aria-hidden="true">
    <path class="tray" d="M3 11h4v14h18V11h4v18H3z" />
    <path class="block" d="M11 5h10v10H11z" />
  </svg>`,
  styles: `
    :host { display: inline-flex; flex: none; }
    .tray { fill: currentColor; }
    .block { fill: var(--accent); transition: transform 0.45s cubic-bezier(0.5, 0, 0.3, 1.25); }
    :host(.is-down) .block { transform: translateY(8px); }
  `,
  host: { '[class.is-down]': 'down()' },
})
export class Mark {
  readonly size = input(20);
  readonly down = input(false);
}

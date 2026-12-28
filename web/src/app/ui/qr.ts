import { Component, computed, input } from '@angular/core';
import { qrPath } from '../core/qr';

/** A link as a QR code. Always dark on white with a white edge, whatever the theme: readers need that. */
@Component({
  selector: 'py-qr',
  template: `<svg [attr.viewBox]="'0 0 ' + code().size + ' ' + code().size" shape-rendering="crispEdges" role="img" [attr.aria-label]="label()"><path class="ground" [attr.d]="'M0 0h' + code().size + 'v' + code().size + 'H0z'" /><path class="squares" [attr.d]="code().path" /></svg>`,
  styles: `
    :host { display: block; }
    svg { display: block; width: 100%; border-radius: var(--r-ui); outline: 1px solid var(--image-edge); }
    .ground { fill: #fff; }
    .squares { fill: #101113; }
  `,
})
export class Qr {
  readonly text = input.required<string>();
  readonly label = input.required<string>();
  protected readonly code = computed(() => qrPath(this.text()));
}

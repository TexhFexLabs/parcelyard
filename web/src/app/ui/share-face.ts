import { Component, input } from '@angular/core';

/**
 * The frame of a share page: cover, name, description, the box for downloading beside it, and the rest below. The public
 * page and the preview while editing both use it. It follows the width it gets, not that of the window.
 */
@Component({
  selector: 'py-share-face',
  template: `
    @if (cover()) {
      <img class="cover" [src]="cover()" alt="" fetchpriority="high" />
    }
    <div class="grid" [class.is-low]="!cover() && !tight()">
      <header>
        @if (tight()) {
          <p class="name">{{ name() }}</p>
        } @else {
          <h1>{{ name() }}</h1>
        }
        @if (description()) {
          <p class="description lines">{{ description() }}</p>
        }
      </header>
      <ng-content select="[get]" />
      <ng-content select="[more]" />
    </div>
  `,
  styles: `
    :host { display: block; container-type: inline-size; }
    .cover { display: block; width: 100%; aspect-ratio: 21 / 9; object-fit: cover; border-radius: 14px; outline: 1px solid var(--image-edge); outline-offset: -1px; background: var(--bg-3); margin-bottom: 44px; }
    .grid { display: grid; grid-template-columns: minmax(0, 1fr) 328px; grid-template-rows: auto 1fr; column-gap: 64px; padding-bottom: 72px; }
    .is-low { padding-top: 9vh; }
    h1, .name { font: 760 clamp(30px, 4.6cqi, 46px) / 1.04 var(--font-mono); letter-spacing: -0.055em; overflow-wrap: anywhere; text-wrap: balance; }
    .description { max-width: 60ch; margin-top: 18px; font-size: 16px; line-height: 1.65; color: var(--fg-2); text-wrap: pretty; }
    @container (max-width: 812px) {
      .grid { grid-template-columns: minmax(0, 1fr); padding-bottom: 48px; }
    }
    @container (max-width: 552px) {
      .cover { aspect-ratio: 16 / 9; margin-bottom: 26px; border-radius: 12px; }
      .description { font-size: 15px; margin-top: 12px; }
    }
  `,
})
export class ShareFace {
  readonly name = input.required<string>();
  readonly description = input('');
  /** Address of the picture, empty without one. */
  readonly cover = input('');
  /** For the preview: less room around it, and no heading of the first order. */
  readonly tight = input(false);
}

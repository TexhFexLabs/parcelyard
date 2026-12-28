import { Component, inject } from '@angular/core';
import { Volume } from '../core/api';
import { I18n } from '../core/i18n';
import { Storage } from '../core/storage';

/** How full the disks are: what Parcelyard keeps there in the accent colour, everything else in grey. */
@Component({
  selector: 'py-disks',
  template: `
    @let t = i18n.t();
    @for (v of storage.volumes(); track v.name) {
      <div [title]="about(v)">
        <p class="mono"><b>{{ v.name }}</b><span>{{ v.error ? t.side.diskError : t.side.diskFree(i18n.size(v.free)) }}</span></p>
        <div class="bar" role="img" [attr.aria-label]="about(v)"><i [style.width.%]="own(v)"></i><i class="rest" [style.width.%]="rest(v)"></i></div>
      </div>
    }
  `,
  styles: `
    :host { display: grid; gap: 11px; }
    p { display: flex; justify-content: space-between; gap: 8px; margin-bottom: 5px; font-size: 11px; line-height: 1.3; color: var(--fg-3); }
    b { font-weight: 600; color: var(--fg-2); }
    .bar { display: flex; gap: 1px; height: 4px; border-radius: 2px; background: var(--fill); overflow: hidden; }
    i { background: var(--accent); transition: width var(--dur-3) var(--ease-out); }
    .rest { background: color-mix(in oklab, var(--fg) 32%, transparent); }
  `,
})
export class Disks {
  protected readonly i18n = inject(I18n);
  protected readonly storage = inject(Storage);

  /** Something should be visible as soon as there is a file. */
  protected own(v: Volume): number {
    return v.used && v.total ? Math.max(1.5, (v.used / v.total) * 100) : 0;
  }
  protected rest(v: Volume): number {
    return v.total ? Math.max(0, ((v.total - v.free - v.used) / v.total) * 100) : 0;
  }
  protected about(v: Volume): string {
    return this.i18n.t().side.diskAbout(v.name, this.i18n.size(v.used), this.i18n.size(v.total), this.i18n.size(v.free));
  }
}

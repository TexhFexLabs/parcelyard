import { Component, inject } from '@angular/core';
import { Download, Downloads } from '../core/downloads';
import { I18n } from '../core/i18n';
import { Icon } from './icon';

/** Running downloads of this page. Where it sits is in styles.scss, because it makes room for the uploads. */
@Component({
  selector: 'py-download-dock',
  imports: [Icon],
  template: `
    @let t = i18n.t();
    @if (downloads.list().length) {
      <section class="download-dock" [attr.aria-label]="t.visit.downloads" animate.leave="leave">
        @for (d of downloads.list(); track d.number) {
          <div class="one" role="status">
            <div class="line">
              <py-icon [name]="d.state === 'done' ? 'check' : 'download'" [class.good]="d.state === 'done'" />
              <span class="cut">{{ d.name }}</span>
              <button type="button" class="btn btn-icon btn-ghost" [attr.aria-label]="t.close" (click)="downloads.close(d.number)"><py-icon name="close" [size]="14" /></button>
            </div>
            <div class="track" role="progressbar" [attr.aria-label]="d.name" aria-valuemin="0" aria-valuemax="100" [attr.aria-valuenow]="percent(d)"><div [style.width.%]="percent(d) || 1" [class.still]="d.state === 'broken'"></div></div>
            <p class="facts mono" aria-hidden="true"><span>{{ t.uploads.of(i18n.size(d.done), i18n.size(d.total)) }}</span><span>{{ side(d) }}</span></p>
          </div>
        }
      </section>
    }
  `,
  styles: `
    section { border: var(--box-border); border-radius: 12px; background: var(--bg-float); box-shadow: var(--shadow-lg); animation: rise var(--dur-3) var(--ease-out); }
    .one { padding: 10px 16px 12px; }
    .one + .one { border-top: 1px solid var(--rule); }
    .line { display: flex; align-items: center; gap: 10px; min-height: 32px; margin-right: -8px; font-size: 13.5px; font-weight: 500; py-icon { color: var(--fg-3); } .cut { flex: 1; } }
    .line .good { color: var(--good); }
    .track { margin: 4px 0 8px; }
    .still { background: var(--fg-3); }
    .facts { display: flex; justify-content: space-between; gap: 12px; font-size: 11.5px; line-height: 1.4; color: var(--fg-2); }
  `,
})
export class DownloadDock {
  protected readonly i18n = inject(I18n);
  protected readonly downloads = inject(Downloads);

  protected percent(d: Download): number {
    return d.total ? Math.min(100, Math.floor((d.done / d.total) * 100)) : 100;
  }
  protected side(d: Download): string {
    const t = this.i18n.t();
    if (d.state === 'done') return t.visit.downloadSent;
    if (d.state === 'broken') return t.visit.downloadBroken;
    return d.speed ? `${this.i18n.size(d.speed)}/s, ${t.uploads.left(this.i18n.duration((d.total - d.done) / d.speed))}` : '';
  }
}

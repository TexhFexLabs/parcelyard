import { Component, inject, input, output } from '@angular/core';
import { PublicFile } from '../core/api';
import { clock, isForeignMedia } from '../core/clock';
import { I18n } from '../core/i18n';
import { Player } from '../core/player';
import { Positions } from '../core/positions';
import { Icon } from '../ui/icon';
import { Thumb } from '../ui/thumb';

/** Files on the page of a share, as rows or as [tiles]. Whatever can be shown opens with a click anywhere on it. */
@Component({
  selector: 'py-public-files',
  imports: [Icon, Thumb],
  template: `
    @let t = i18n.t();
    <ul [class.tiles]="tiles()">
      @for (f of files(); track f.id) {
        <li [class.is-open]="opens(f)">
          <py-thumb [file]="f" [base]="base()" [large]="tiles()" />
          <div class="what">
            @if (opens(f)) {
              <button type="button" class="name open" [title]="f.name" [attr.aria-label]="label(f)" (click)="viewed.emit(f)"><span class="cut">{{ f.name }}</span></button>
            } @else {
              <span class="name cut" [title]="f.name">{{ f.name }}</span>
            }
            @if (tiles()) {
              <small class="mono">{{ i18n.size(f.size) }}</small>
            }
          </div>
          @if (!tiles()) {
            @if (f.preview) {
              @if (left(f); as l) {
                <small class="mono left">{{ t.player.left(l) }}</small>
              }
              <span class="look mono" aria-hidden="true">{{ !plays(f) ? t.visit.preview : on(f) ? t.player.pause : t.player.play }}</span>
            } @else if (foreign(f.name)) {
              <span class="look mono" [title]="t.player.foreign">{{ t.player.downloadOnly }}</span>
            }
            @if (f.createdAt) {
              <small class="mono date">{{ i18n.date(f.createdAt) }}</small>
            }
            <small class="mono size">{{ i18n.size(f.size) }}</small>
          }
          <a class="btn btn-icon btn-ghost" [href]="f.url" download [attr.data-name]="f.name" [attr.aria-label]="t.visit.downloadFile(f.name)" (click)="started.emit(f.id)"><py-icon name="download" /></a>
        </li>
      }
    </ul>
  `,
  styles: `
    /* Safari only shortens text over several lines inside of a span, not in the button itself. */
    .open, .open > span { display: block; max-width: 100%; min-width: 0; }
    li { position: relative; }
    .is-open:hover { background: linear-gradient(var(--hover), var(--hover)); }
    .name { display: block; width: 100%; font-size: 14px; font-weight: 500; }
    button.name::after { content: ''; position: absolute; inset: 0; }
    button.name:focus-visible { outline: none; }
    li:has(.name:focus-visible) { outline: 2px solid var(--accent); outline-offset: -2px; border-radius: var(--r-ui); }
    .what { flex: 1; min-width: 0; }
    .left { color: var(--accent-ink); }
    small { flex: none; font-size: 12px; color: var(--fg-2); }
    .btn { position: relative; z-index: 1; }

    ul:not(.tiles) {
      li { display: flex; align-items: center; gap: 12px; min-height: 50px; border-top: 1px solid var(--rule); }
      py-thumb { flex: none; width: 30px; height: 30px; border-radius: 5px; }
      .look { margin-right: 6px; font-size: 12px; font-weight: 600; color: var(--fg-3); transition: color var(--dur-1); }
      .is-open:hover .look { color: var(--accent-ink); }
      .date { color: var(--fg-3); }
      .size { min-width: 7ch; text-align: right; }
    }

    .tiles { display: grid; grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); gap: 12px;
      li { display: flex; flex-wrap: wrap; align-items: center; border: 1px solid var(--rule); border-radius: 8px; background: var(--bg-2); overflow: hidden; transition: border-color var(--dur-1); }
      li:hover { border-color: var(--rule-2); }
      py-thumb { flex: 0 0 100%; aspect-ratio: 4 / 3; background: var(--bg-3); border-bottom: 1px solid var(--rule); }
      .what { padding: 7px 0 8px 12px; line-height: 1.4; }
      .name { font-size: 12.5px; font-weight: 550; line-height: 1.4; }
      small { display: block; font-size: 11px; }
      .btn { margin: 0 3px; }
    }

    @container (max-width: 560px) { .date { display: none; } }
    @container (max-width: 480px) { .look, .left { display: none; } ul:not(.tiles) li { gap: 10px; padding-block: 5px; span.name, .open > span { display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; white-space: normal; overflow-wrap: anywhere; line-height: 1.35; } } .tiles { grid-template-columns: repeat(auto-fill, minmax(136px, 1fr)); gap: 8px; } }
  `,
})
export class PublicFiles {
  readonly files = input.required<readonly PublicFile[]>();
  /** Address of the files, for small pictures. */
  readonly base = input.required<string>();
  readonly tiles = input(false);
  readonly viewed = output<PublicFile>();
  readonly started = output<string>();
  protected readonly i18n = inject(I18n);
  protected readonly foreign = isForeignMedia;
  private readonly player = inject(Player);
  private readonly positions = inject(Positions);

  /** What no browser plays opens as well, to say so and to offer the download. */
  protected opens(f: PublicFile): boolean {
    return !!f.preview || isForeignMedia(f.name);
  }
  protected plays(f: PublicFile): boolean {
    return f.preview === 'audio' || f.preview === 'video';
  }
  protected on(f: PublicFile): boolean {
    return this.player.playing() && this.player.track()?.id === f.id;
  }
  protected label(f: PublicFile): string {
    const t = this.i18n.t();
    return !this.plays(f) ? t.visit.previewOf(f.name) : this.on(f) ? t.player.pauseFile(f.name) : t.player.playFile(f.name);
  }
  /** What is left of a recording that was begun. */
  protected left(f: PublicFile): string {
    const spot = this.plays(f) ? this.positions.of(f.sha256) : undefined;
    return spot ? clock(spot.of - spot.at) : '';
  }
}

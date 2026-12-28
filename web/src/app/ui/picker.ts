import { Component, inject, input, output, signal } from '@angular/core';
import { Api, Folder, Listing, StoredFile } from '../core/api';
import { I18n } from '../core/i18n';
import { Toasts } from '../core/toasts';
import { fileIcon } from './file-icon';
import { Icon } from './icon';
import { Loading } from './loading';

/** Browses the folders: to choose files, or with [foldersOnly] to choose a place. */
@Component({
  selector: 'py-picker',
  imports: [Icon, Loading],
  template: `
    @let t = i18n.t();
    <div class="frame">
      <p class="trail">
        <button type="button" (click)="open(null)">{{ t.files.title }}</button>
        @for (f of listing()?.path; track f.id) {
          <py-icon name="right" [size]="12" /><button type="button" (click)="open(f.id)">{{ f.name }}</button>
        }
      </p>
      <ul [attr.aria-busy]="!listing()">
        @if (!listing()) {
          <li><py-loading /></li>
        }
        @for (f of listing()?.folders; track f.id) {
          <li><button type="button" [disabled]="hidden().includes(f.id)" (click)="open(f.id)"><py-icon name="folder" /><span class="cut">{{ f.name }}</span><py-icon name="right" [size]="14" /></button></li>
        }
        @if (!foldersOnly()) {
          @for (f of listing()?.files; track f.id) {
            <li>
              <label><py-icon [name]="icon(f)" /><span class="cut">{{ f.name }}</span><small class="mono">{{ i18n.size(f.size) }}</small><input type="checkbox" [checked]="chosen().includes(f.id)" (change)="toggled.emit(f)" /></label>
            </li>
          }
        }
        @if (listing() && !listing()!.folders.length && (foldersOnly() || !listing()!.files.length)) {
          <li class="nothing">{{ foldersOnly() ? t.side.noFolders : t.files.empty }}</li>
        }
      </ul>
    </div>
  `,
  styles: `
    .frame { border: 1px solid var(--rule-2); border-radius: var(--r-ui); overflow: hidden; }
    .trail { display: flex; flex-wrap: wrap; align-items: center; gap: 2px 4px; padding: 7px 8px; border-bottom: 1px solid var(--rule); background: var(--fill); font-size: 13px; }
    .trail button { padding: 2px 4px; border-radius: 4px; color: var(--fg-2); }
    .trail button:last-child { color: var(--fg); font-weight: 550; }
    .trail button:hover { color: var(--fg); }
    ul { height: 216px; overflow-y: auto; }
    li button, li label { display: flex; align-items: center; gap: 10px; width: 100%; min-height: 38px; padding: 0 12px; font-size: 13.5px; cursor: pointer; }
    li button:hover:not(:disabled), li label:hover { background: var(--hover); }
    li button:disabled { opacity: 0.4; }
    li button:focus-visible { outline-offset: -2px; }
    .cut { flex: 1; }
    py-icon { color: var(--fg-2); }
    small { font-size: 11.5px; color: var(--fg-3); }
    @media (max-width: 720px), (pointer: coarse) { .trail { padding: 0 4px; } .trail button { min-height: 40px; min-width: 40px; padding: 0 6px; } li button, li label { min-height: 44px; } }
    .nothing { display: grid; place-items: center; height: 100%; color: var(--fg-3); font-size: 13px; }
  `,
})
export class Picker {
  readonly foldersOnly = input(false);
  readonly chosen = input<string[]>([]);
  readonly hidden = input<string[]>([]);
  readonly toggled = output<StoredFile>();
  readonly folder = output<string | null>();
  /** Name of the folder on show, empty at the top. */
  readonly opened = output<string>();
  protected readonly i18n = inject(I18n);
  protected readonly listing = signal<Listing | null>(null);
  protected readonly icon = fileIcon;
  private readonly api = inject(Api);
  private readonly toasts = inject(Toasts);

  constructor() {
    void this.open(null);
  }

  protected async open(id: Folder['id'] | null): Promise<void> {
    try {
      this.listing.set(await this.api.get<Listing>('/browse' + (id ? '?folder=' + id : '')));
      this.folder.emit(id);
      this.opened.emit(this.listing()?.path.at(-1)?.name ?? '');
    } catch (err) {
      this.toasts.fail(err);
    }
  }
}

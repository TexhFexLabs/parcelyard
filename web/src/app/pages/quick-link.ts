import { Component, Injectable, inject, output, signal } from '@angular/core';
import { Api, Share } from '../core/api';
import { I18n } from '../core/i18n';
import { Toasts } from '../core/toasts';
import { Uploads } from '../core/uploads';
import { Copy } from '../ui/copy';
import { DropZone } from '../ui/drop-zone';
import { Icon } from '../ui/icon';
import { UploadRow } from '../ui/upload-row';

/** Uploads of a quick link stay in this panel and out of the dock. */
@Injectable()
class QuickUploads extends Uploads {}

class Cancelled extends Error {}

/** Choose or drop a file, one click, and the link is in the clipboard. It runs out after seven days. */
@Component({
  selector: 'py-quick-link',
  imports: [Copy, DropZone, Icon, UploadRow],
  providers: [QuickUploads],
  template: `
    @let t = i18n.t();
    <h2 id="h-quick">{{ t.quick.title }}</h2>
    @if (made(); as s) {
      <div class="made">
        <p role="status"><py-icon name="check" />{{ copied() ? t.quick.ready : t.quick.readyCopy }}</p>
        <div class="code"><code>{{ s.url }}</code><py-copy [text]="s.url" /></div>
        <div class="foot"><span class="hint">{{ t.quick.until(i18n.date(s.expiresAt!)) }}</span><button type="button" class="btn btn-ghost btn-sm" (click)="reset()">{{ t.quick.again }}</button></div>
      </div>
    } @else if (working()) {
      <ul>
        @for (j of uploads.jobs(); track j.key) {
          <li><py-upload-row [job]="j" [uploads]="uploads" /></li>
        }
      </ul>
      <p class="hint">{{ t.quick.working }}</p>
    } @else if (files().length) {
      <ul class="chosen">
        @for (f of files(); track $index) {
          <li><span class="cut">{{ f.name }}</span><small class="mono">{{ i18n.size(f.size) }}</small><button type="button" class="btn btn-icon btn-ghost" [attr.aria-label]="t.share.removeItem(f.name)" (click)="drop(f)"><py-icon name="close" [size]="14" /></button></li>
        }
      </ul>
      <button type="button" class="btn btn-primary btn-block" autofocus (click)="make()"><py-icon name="copy" [size]="15" />{{ t.quick.make }}</button>
    } @else {
      <py-drop-zone [action]="t.quick.choose" [hint]="t.quick.text" [dropText]="t.quick.drop" (files)="files.set($event)" />
    }
  `,
  styles: `
    :host { display: block; padding: 18px 20px 20px; }
    h2 { margin-bottom: 14px; font-size: 15px; }
    li + li { border-top: 1px solid var(--rule); }
    .chosen { margin-bottom: 14px; border: 1px solid var(--rule); border-radius: var(--r-ui); }
    .chosen li { display: flex; align-items: center; gap: 10px; min-height: 42px; padding: 0 4px 0 12px; font-size: 13.5px; font-weight: 500; }
    .chosen .cut { flex: 1; }
    small { flex: none; font-size: 12px; font-weight: 400; color: var(--fg-2); }
    .made > p { display: flex; align-items: center; gap: 8px; margin-bottom: 12px; font-weight: 550; }
    .made > p py-icon { color: var(--good); }
    .foot { display: flex; align-items: center; justify-content: space-between; margin-top: 8px; }
  `,
})
export class QuickLink {
  readonly created = output<Share>();
  protected readonly i18n = inject(I18n);
  protected readonly uploads: Uploads = inject(QuickUploads);
  protected readonly files = signal<File[]>([]);
  protected readonly working = signal(false);
  protected readonly made = signal<Share | null>(null);
  protected readonly copied = signal(false);
  private readonly api = inject(Api);
  private readonly toasts = inject(Toasts);

  protected drop(f: File): void {
    this.files.update((l) => l.filter((x) => x !== f));
  }

  protected reset(): void {
    this.files.set([]);
    this.made.set(null);
    this.copied.set(false);
    this.working.set(false);
    this.uploads.clear();
  }

  protected async make(): Promise<void> {
    this.working.set(true);
    const link = this.build();
    // The browser only allows writing to the clipboard because of this click. So it gets the promise of a text now, and
    // the text when the upload is through.
    const copying = this.copy(link).then(
      () => true,
      () => false,
    );
    try {
      const share = await link;
      this.copied.set(await copying);
      this.made.set(share);
      this.created.emit(share);
    } catch (err) {
      if (!(err instanceof Cancelled)) this.toasts.fail(err);
      this.reset();
    }
  }

  private async copy(link: Promise<Share>): Promise<void> {
    try {
      const text = link.then((s) => new Blob([s.url], { type: 'text/plain' }));
      await navigator.clipboard.write([new ClipboardItem({ 'text/plain': text })]);
    } catch {
      // An older browser, or one that does not wait.
      await navigator.clipboard.writeText((await link).url);
    }
  }

  private async build(): Promise<Share> {
    const { id } = await this.api.post<{ id: string }>('/folders/ensure', { parent: null, path: ['Schnell-Links'] });
    this.uploads.add(this.files().map((file) => ({ file, folder: id })));
    // Whoever cancels every file has changed their mind. What failed can be tried again, so it is waited for.
    while (this.uploads.jobs().some((j) => j.state() !== 'done')) await new Promise((done) => setTimeout(done, 150));
    const jobs = this.uploads.jobs();
    if (!jobs.length) throw new Cancelled();
    return this.api.post<Share>('/shares/quick', { files: jobs.map((j) => j.id) });
  }
}

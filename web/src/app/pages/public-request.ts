import { Component, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { PublicRequest, PublicShareData } from '../core/api';
import { Api } from '../core/api';
import { GuestUploads } from '../core/guest-uploads';
import { I18n } from '../core/i18n';
import { DropZone } from '../ui/drop-zone';
import { UploadRow } from '../ui/upload-row';

/** Where strangers put files for the owner. They see their own files and the limits, nothing else. */
@Component({
  selector: 'py-public-request',
  imports: [DropZone, UploadRow],
  providers: [GuestUploads],
  template: `
    @let t = i18n.t();
    @let r = limits();
    <section class="box" [attr.aria-label]="t.guest.send">
      @if (full() && !uploads.active().length) {
        <p class="full">{{ t.guest.full }}</p>
      } @else {
        <py-drop-zone [action]="t.guest.choose" [hint]="t.guest.drop" [dropText]="t.guest.dropNow" [strong]="true" (files)="add($event)" />
      }
      <div role="alert">
        @for (p of problems(); track p) {
          <p class="note" data-tone="error">{{ p }}</p>
        }
      </div>
      <dl class="mono">
        <div><dt>{{ t.guest.perFile }}</dt><dd>{{ i18n.size(r.maxFile) }}</dd></div>
        <div><dt>{{ t.guest.left }}</dt><dd>{{ i18n.size(r.bytes) }}, {{ t.guest.leftFiles(r.files) }}</dd></div>
      </dl>
      @if (uploads.jobs().length) {
        <h2>{{ t.guest.yours }}</h2>
        <ul>
          @for (j of uploads.jobs(); track j.key) {
            <li><py-upload-row [job]="j" [uploads]="uploads" /></li>
          }
        </ul>
      }
      <p class="sr" role="status">{{ uploads.finished().length ? t.guest.arrived(uploads.finished().length) : '' }}</p>
      @if (uploads.finished().length && !uploads.active().length) {
        <p class="note" data-tone="good">{{ t.guest.arrived(uploads.finished().length) }}</p>
      }
      <p class="hint">{{ t.guest.private }}</p>
    </section>
  `,
  styles: `
    section { padding: 20px; }
    dl { display: flex; flex-wrap: wrap; justify-content: space-between; gap: 4px 24px; margin: 14px 2px 0; font-size: 11.5px; color: var(--fg-2); }
    dl div { display: flex; gap: 8px; }
    dt { color: var(--fg-3); }
    h2 { margin: 24px 0 6px; font-size: 14px; }
    li { border-top: 1px solid var(--rule); }
    .note { margin-top: 12px; }
    .full { padding: 28px 12px; text-align: center; color: var(--fg-2); }
    .hint { margin-top: 16px; text-wrap: pretty; }
  `,
})
export class PublicRequestView {
  readonly slug = input.required<string>();
  readonly request = input.required<PublicRequest>();
  protected readonly i18n = inject(I18n);
  protected readonly uploads = inject(GuestUploads);
  protected readonly problems = signal<string[]>([]);
  private readonly fresh = signal<PublicRequest | null>(null);
  protected readonly limits = computed(() => this.fresh() ?? this.request());
  protected readonly full = computed(() => this.limits().files <= 0 || this.limits().bytes <= 0);
  private readonly api = inject(Api);

  constructor() {
    effect(() => this.uploads.slug.set(this.slug()));
    effect(() => {
      if (this.uploads.arrived()) untracked(() => void this.refresh());
    });
  }

  protected add(files: File[]): void {
    const max = this.limits().maxFile;
    const t = this.i18n.t().guest;
    this.problems.set(files.filter((f) => f.size > max).map((f) => t.tooBig(f.name, this.i18n.size(max))));
    this.uploads.add(files.filter((f) => f.size <= max).map((file) => ({ file, folder: null })));
  }

  private async refresh(): Promise<void> {
    const d = await this.api.call<PublicShareData>('GET', '/api/share/' + encodeURIComponent(this.slug())).catch(() => null);
    if (d?.request) this.fresh.set(d.request);
  }
}

import { Component, computed, effect, inject, input, output, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { Api, Earlier, FileShare, StoredFile } from '../core/api';
import { I18n } from '../core/i18n';
import { Session } from '../core/session';
import { Storage } from '../core/storage';
import { Tags } from '../core/tags';
import { Toasts } from '../core/toasts';
import { Copy } from '../ui/copy';
import { PlaceLabel } from '../ui/place';
import { TagChip } from '../ui/tag-chip';
import { Facts } from '../ui/viewer/viewer';

/** Everything Parcelyard knows about a file, beside the large view. */
@Component({
  selector: 'py-file-details',
  imports: [Copy, PlaceLabel, RouterLink, TagChip],
  template: `
    @let t = i18n.t();
    @let f = file();
    <dl>
      <div><dt>{{ t.viewer.bytes }}</dt><dd>{{ i18n.size(f.size) }}@if (f.size >= 1000) {<small class="mono">{{ t.viewer.exactly(i18n.number(f.size)) }}</small>}</dd></div>
      @if (facts().width; as w) {
        <div><dt>{{ t.viewer.dimensions }}</dt><dd class="mono">{{ w }} × {{ facts().height }}</dd></div>
      }
      @if (facts().seconds; as s) {
        <div><dt>{{ t.viewer.length }}</dt><dd class="mono">{{ clock(s) }}</dd></div>
      }
      <div><dt>{{ t.viewer.uploaded }}</dt><dd>{{ i18n.date(f.createdAt) }}<small class="mono">{{ time(f.createdAt) }}</small></dd></div>
      <div><dt>{{ t.viewer.folder }}</dt><dd>{{ place() }}</dd></div>
      @if (session.admin()) {
        <div><dt>{{ t.viewer.disk }}</dt><dd class="mono">{{ f.volume }}@if (storage.enabled()) {<py-place [place]="f.storage" />}</dd></div>
      }
      <div><dt>{{ t.viewer.tags }}</dt><dd class="chips">@for (tag of tags.of(f.tags); track tag.id) {<py-tag [tag]="tag" />} @empty {<span class="soft">{{ t.viewer.noTags }}</span>}@if (session.mayChange()) {<button type="button" class="more" (click)="tagging.emit()">{{ t.edit }}</button>}</dd></div>
    </dl>
    <h3>SHA-256</h3>
    <div class="code"><code>{{ f.sha256 }}</code><py-copy [text]="f.sha256" [label]="t.visit.checksumCopy" /></div>
    <h3>{{ t.viewer.id }}</h3>
    <div class="code"><code>{{ f.id }}</code><py-copy [text]="f.id" [label]="t.viewer.copyId" /></div>
    @if (session.mayChange()) {
      <h3>{{ t.viewer.shares }}</h3>
    }
    @if (session.mayChange() && shares(); as list) {
      <ul>
        @for (s of list; track $index) {
          <li><a class="cut" [routerLink]="['/admin/shares', s.id]">{{ s.name }}</a><small class="mono">{{ s.version }}</small></li>
        } @empty {
          <li class="soft">{{ t.viewer.noShares }}</li>
        }
      </ul>
    }
    <h3>{{ t.files.history }}</h3>
    @if (past(); as list) {
      <ul>
        @for (e of list; track e.id) {
          <li><span>{{ i18n.date(e.createdAt) }}<small class="mono">{{ i18n.size(e.size) }} · {{ e.sha256.slice(0, 12) }}</small></span>@if (session.mayChange()) {<button type="button" class="btn btn-ghost btn-sm" (click)="back(e)">{{ t.files.historyBack }}</button>}</li>
        } @empty {
          <li class="soft">{{ t.files.historyNone }}</li>
        }
      </ul>
    }
  `,
  styles: `
    :host { display: block; font-size: 13px; }
    dl { display: grid; gap: 12px; }
    dl > div { display: grid; grid-template-columns: 104px 1fr; gap: 10px; }
    dt { color: var(--fg-3); }
    dd { min-width: 0; overflow-wrap: anywhere; font-weight: 500; }
    dd.mono { font-size: 12.5px; }
    dd small, li small { display: block; font-size: 11.5px; font-weight: 400; color: var(--fg-3); }
    .chips { display: flex; flex-wrap: wrap; gap: 6px 12px; align-items: center; }
    .more { font-size: 12px; color: var(--fg-2); text-decoration: underline; text-decoration-color: var(--rule-2); text-underline-offset: 3px; &:hover { color: var(--fg); text-decoration-color: var(--accent); } }
    h3 { margin: 24px 0 8px; font-size: 12.5px; }
    .code { min-height: 36px; code { font-size: 11.5px; } }
    li { display: flex; align-items: center; justify-content: space-between; gap: 10px; min-height: 40px; padding: 5px 0; border-top: 1px solid var(--rule); }
    li.soft { line-height: 1.5; }
  `,
})
export class FileDetails {
  readonly file = input.required<StoredFile>();
  readonly facts = input<Facts>({});
  /** Name of the folder, if it does not come with the file. */
  readonly folder = input('');
  /** The file has another id now. */
  readonly replaced = output<string>();
  readonly tagging = output<void>();
  protected readonly i18n = inject(I18n);
  protected readonly storage = inject(Storage);
  protected readonly session = inject(Session);
  protected readonly tags = inject(Tags);
  protected readonly shares = signal<FileShare[] | null>(null);
  protected readonly past = signal<Earlier[] | null>(null);
  protected readonly place = computed(() => {
    const top = this.i18n.t().files.title;
    const path = this.file().path;
    return path ? [top, ...path.map((s) => s.name)].join(' / ') : this.folder() || top;
  });
  private readonly id = computed(() => this.file().id);
  private readonly api = inject(Api);
  private readonly toasts = inject(Toasts);

  constructor() {
    effect((done) => {
      const id = this.id();
      let here = true;
      done(() => (here = false));
      this.shares.set(null);
      this.past.set(null);
      Promise.all([this.session.mayChange() ? this.api.get<FileShare[]>(`/files/${id}/shares`) : [], this.api.get<Earlier[]>(`/files/${id}/history`)]).then(
        ([shares, past]) => {
          if (!here) return;
          this.shares.set(shares);
          this.past.set(past);
        },
        (err) => here && this.toasts.fail(err),
      );
    });
  }

  protected time(seconds: number): string {
    return new Date(seconds * 1000).toLocaleTimeString(this.i18n.lang(), { hour: '2-digit', minute: '2-digit', second: '2-digit' });
  }
  protected clock(s: number): string {
    const pad = (n: number) => String(Math.floor(n)).padStart(2, '0');
    return (s >= 3600 ? Math.floor(s / 3600) + ':' : '') + pad((s % 3600) / 60) + ':' + pad(s % 60);
  }

  protected async back(e: Earlier): Promise<void> {
    try {
      this.replaced.emit((await this.api.post<{ id: string }>(`/files/${this.id()}/history/${e.id}`)).id);
    } catch (err) {
      this.toasts.fail(err);
    }
  }
}

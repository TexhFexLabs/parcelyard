import { Component, DestroyRef, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { Router, RouterLink } from '@angular/router';
import { Api, PublicFile, PublicFolder } from '../core/api';
import { Given, GivenItem } from '../core/given';
import { I18n } from '../core/i18n';
import { Origin, Player, trackOf } from '../core/player';
import { Toasts } from '../core/toasts';
import { Icon } from '../ui/icon';
import { Info } from '../ui/info';
import { Loading } from '../ui/loading';
import { Thumb } from '../ui/thumb';
import { ViewItem, Viewer } from '../ui/viewer/viewer';
import { PublicFolderView } from './public-folder';

const BASE = '/api/admin/given/files/';

/** What others on this server have shared with this account: a list, and the folders in it to look through. */
@Component({
  selector: 'py-given',
  imports: [Icon, Info, Loading, PublicFolderView, RouterLink, Thumb, Viewer],
  template: `
    @let t = i18n.t();
    <div class="page-head">
      <div class="where">
        @if (at()) {<nav class="trail" [attr.aria-label]="t.given.nav"><a class="plain" routerLink="/admin/given">{{ t.given.nav }}</a></nav>}
        <h1>{{ at() ? folder()?.path?.[0]?.name : t.given.nav }}@if (!at()) {<py-info [text]="t.given.info" [about]="t.given.nav" />}</h1>
      </div>
    </div>
    @if (at()) {
      <section class="box inside">
        @if (folder(); as f) {
          <py-public-folder [folder]="f" [base]="base" (viewed)="look(f.files, $event)" />
        } @else {
          <py-loading />
        }
      </section>
    } @else if (given.items(); as all) {
      <section class="box">
        @if (all.length) {
          <ul>
            @for (x of all; track x.id) {
              <li>
                @if (x.kind === 'folder') {<span class="mini"><py-icon name="folder" /></span>} @else {<py-thumb class="mini" [file]="x" [base]="base" />}
                <div class="what">
                  @if (x.kind === 'folder') {
                    <a class="plain name cut" [routerLink]="[]" [queryParams]="{ at: x.id }">{{ x.name }}</a>
                  } @else if (x.preview) {
                    <button type="button" class="name" (click)="look(files(), asFile(x))"><span class="cut">{{ x.name }}</span></button>
                  } @else {
                    <span class="name cut">{{ x.name }}</span>
                  }
                  <small class="cut">{{ t.given.from(x.from || t.given.owner) }}, {{ i18n.date(x.createdAt) }}</small>
                </div>
                @if (given.isNew(x)) {<span class="tag">{{ t.given.fresh }}</span>}
                <small class="mono size">{{ x.kind === 'folder' ? t.files.items(x.items) : i18n.size(x.size) }}</small>
                @if (x.url) {<a class="btn btn-icon btn-ghost" [href]="x.url" download [attr.aria-label]="t.visit.downloadFile(x.name)"><py-icon name="download" /></a>} @else {<span class="end"><py-icon name="right" [size]="14" /></span>}
              </li>
            }
          </ul>
        } @else {
          <div class="empty"><h2>{{ t.given.empty }}</h2><p>{{ t.given.emptyText }}</p></div>
        }
      </section>
    } @else {
      <section class="box"><py-loading /></section>
    }
    @if (viewing(); as v) {
      <py-viewer [items]="v.items" [start]="v.start" [origin]="origin()" (closed)="viewing.set(null)" />
    }
  `,
  styles: `
    :host { display: block; }
    h1 { display: flex; align-items: center; gap: 10px; }
    .trail { margin-bottom: 4px; font-size: 13px; a { color: var(--fg-2); &:hover { color: var(--fg); } } }
    .inside { padding: 18px 24px 22px; container-type: inline-size; }
    li { position: relative; display: flex; align-items: center; gap: 14px; min-height: 60px; padding: 8px 12px 8px 20px; &:hover { background: var(--hover); } }
    li + li { border-top: 1px solid var(--rule); }
    .mini { flex: none; display: grid; place-items: center; width: 34px; height: 34px; border-radius: 5px; overflow: hidden; }
    span.mini { color: var(--accent); }
    .what { flex: 1; min-width: 0; }
    .name { display: block; max-width: 100%; font-size: 14px; font-weight: 500; text-align: left; }
    a.name::after, button.name::after { content: ''; position: absolute; inset: 0; }
    li:has(.name:focus-visible) { outline: 2px solid var(--accent); outline-offset: -2px; }
    .name:focus-visible { outline: none; }
    small { display: block; font-size: 12.5px; color: var(--fg-2); }
    .size { flex: none; min-width: 9ch; text-align: right; }
    .btn { position: relative; z-index: 1; }
    .end { display: grid; place-items: center; width: 32px; color: var(--fg-3); }
    @media (max-width: 600px) { li { padding-left: 14px; gap: 10px; } .size { display: none; } .inside { padding-inline: 14px; } }
  `,
})
export class GivenPage {
  /** The folder on show, out of the address. */
  readonly at = input<string>();
  protected readonly i18n = inject(I18n);
  protected readonly given = inject(Given);
  protected readonly base = BASE;
  protected readonly folder = signal<PublicFolder | null>(null);
  protected readonly viewing = signal<{ items: ViewItem[]; start: string } | null>(null);
  protected readonly files = computed(() => (this.given.items() ?? []).filter((x) => x.kind === 'file').map((x) => this.asFile(x)));
  protected readonly origin = computed<Origin>(() => ({ name: this.folder()?.path[0]?.name ?? this.i18n.t().given.nav, cover: '', accent: '', guarded: true, link: this.router.url }));
  private readonly api = inject(Api);
  private readonly router = inject(Router);
  private readonly player = inject(Player);
  private readonly toasts = inject(Toasts);

  constructor() {
    effect(() => {
      const id = this.at();
      this.folder.set(null);
      untracked(() => void this.load(id));
    });
    inject(DestroyRef).onDestroy(() => this.given.looked());
  }

  private async load(id?: string): Promise<void> {
    try {
      if (!id) return await this.given.load();
      const f = await this.api.get<PublicFolder>(`/given/folders/${encodeURIComponent(id)}`);
      if (this.at() === id) this.folder.set(f);
    } catch (err) {
      this.toasts.fail(err);
      if (id) void this.router.navigateByUrl('/admin/given'); // it is no longer shared
    }
  }

  protected asFile(x: GivenItem): PublicFile {
    return { id: x.id, name: x.name, size: x.size, sha256: x.sha256 ?? '', platform: '', preview: x.preview, thumb: x.thumb, url: x.url ?? '' };
  }

  protected look(files: readonly PublicFile[], f: PublicFile): void {
    const items: ViewItem[] = files.filter((x) => x.preview || x.id === f.id).map((x) => ({ ...trackOf(x, BASE, x.url), kind: x.preview }));
    if (f.preview === 'audio') return this.player.play(items.filter((x) => x.kind === 'audio'), f.id, this.origin());
    this.viewing.set({ items, start: f.id });
  }
}

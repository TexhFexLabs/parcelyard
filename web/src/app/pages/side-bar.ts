import { Component, computed, effect, inject, output, signal, untracked } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { NavigationEnd, Router, RouterLink, RouterLinkActive } from '@angular/router';
import { filter, map } from 'rxjs';
import { Given } from '../core/given';
import { I18n } from '../core/i18n';
import { Moves } from '../core/moves';
import { Session } from '../core/session';
import { Storage } from '../core/storage';
import { Tags } from '../core/tags';
import { Toasts } from '../core/toasts';
import { Tree } from '../core/tree';
import { Uploads } from '../core/uploads';
import { Disks } from '../ui/disks';
import { DropFolder } from '../ui/drop-folder';
import { FolderTree } from '../ui/folder-tree';
import { Icon } from '../ui/icon';
import { Mark } from '../ui/mark';
import { OwnRoom } from '../ui/own-room';
import { Prefs } from '../ui/prefs';
import { TagChip } from '../ui/tag-chip';
import { TagsDialog } from './tags-dialog';

/** Beside every page of the management, if the window is wide enough. */
@Component({
  selector: 'py-side-bar',
  imports: [Disks, DropFolder, FolderTree, Icon, Mark, OwnRoom, Prefs, RouterLink, RouterLinkActive, TagChip, TagsDialog],
  template: `
    @let t = i18n.t();
    <a class="brand" routerLink="/admin"><py-mark />Parcelyard</a>
    <nav [attr.aria-label]="t.nav.label">
      <a routerLink="/admin/files" routerLinkActive="is-on" ariaCurrentWhenActive="page" [pyDropFolder]="null" [dropName]="t.files.title"><py-icon name="folder" />{{ t.nav.files }}</a>
      @if (given.others()) {
        <a routerLink="/admin/given" routerLinkActive="is-on" ariaCurrentWhenActive="page"><py-icon name="inbox" />{{ t.given.nav }}@if (given.fresh(); as n) {<span class="new mono" [attr.aria-label]="t.given.news(n)">{{ n }}</span>}</a>
      }
      @if (session.mayChange()) {
        <a routerLink="/admin/shares" routerLinkActive="is-on" ariaCurrentWhenActive="page"><py-icon name="link" />{{ t.nav.shares }}</a>
      }
      @if (session.admin()) {
        <a routerLink="/admin/storage" routerLinkActive="is-on" ariaCurrentWhenActive="page"><py-icon name="disk" />{{ t.side.storage }}</a>
      }
      @if (session.mayChange()) {
        <a routerLink="/admin/trash" routerLinkActive="is-on" ariaCurrentWhenActive="page"><py-icon name="trash" />{{ t.side.trash }}</a>
        <a routerLink="/admin/stats" routerLinkActive="is-on" ariaCurrentWhenActive="page"><py-icon name="chart" />{{ t.nav.stats }}</a>
      }
      @if (session.admin()) {
        <a routerLink="/admin/accounts" routerLinkActive="is-on" ariaCurrentWhenActive="page"><py-icon name="people" />{{ t.users.title }}</a>
        <a routerLink="/admin/devices" routerLinkActive="is-on" ariaCurrentWhenActive="page"><py-icon name="key" />{{ t.devices.title }}</a>
      }
      <a routerLink="/admin/settings" routerLinkActive="is-on" ariaCurrentWhenActive="page"><py-icon name="gear" />{{ t.nav.settings }}</a>
    </nav>
    <div class="middle">
      <section>
        <h2>{{ t.side.folders }}</h2>
        <py-folder-tree [current]="folder()" />
      </section>
      <section>
        <h2>{{ t.tags.title }}@if (session.mayChange()) {<button type="button" class="btn btn-icon btn-ghost" [attr.aria-label]="t.tags.manage" [title]="t.tags.manage" (click)="managing.set(true)"><py-icon name="edit" [size]="13" /></button>}</h2>
        @if (tags.list().length) {
          <ul>
            @for (tag of tags.list(); track tag.id) {
              <li><a class="plain" routerLink="/admin/files" [queryParams]="{ tag: tag.id }" [class.is-on]="tag.id === chosen()" [attr.aria-label]="t.tags.show(tag.name)"><py-tag [tag]="tag" /><small class="mono">{{ i18n.number(tag.files) }}</small></a></li>
            }
          </ul>
        }
      </section>
    </div>
    @if (session.admin()) {
      <a class="plain disks" routerLink="/admin/storage" [attr.aria-label]="t.side.disks"><py-disks /></a>
    } @else {
      <a class="plain disks" routerLink="/admin/settings"><py-own-room /></a>
    }
    <footer>
      <py-prefs />
      <button type="button" class="btn btn-icon btn-ghost" [attr.aria-label]="t.nav.signOut" [title]="t.nav.signOut" (click)="signOut.emit()"><py-icon name="signout" /></button>
    </footer>
    @if (managing()) {
      <py-tags-dialog (closed)="managing.set(false)" />
    }
  `,
  styles: `
    :host { position: sticky; top: 0; display: flex; flex-direction: column; height: calc(100dvh - var(--below)); padding: 0 12px 12px; border-right: 1px solid var(--rule); background: color-mix(in oklab, var(--bg-2) 55%, var(--bg)); }
    .brand { flex: none; height: 64px; padding: 0 10px; }
    nav { display: grid; gap: 1px; }
    nav a { display: flex; align-items: center; gap: 11px; height: 34px; padding: 0 10px; border-radius: var(--r-ui); font-size: 13.5px; font-weight: 500; color: var(--fg-2); text-decoration: none; transition: background-color var(--dur-1), color var(--dur-1); }
    nav py-icon { color: var(--fg-3); transition: color var(--dur-1); }
    nav a:hover { background: var(--hover); color: var(--fg); }
    nav a.is-on { background: var(--fill); color: var(--fg); }
    nav a.is-on py-icon { color: var(--accent-ink); }
    .new { display: grid; place-items: center; min-width: 20px; height: 18px; margin-left: auto; padding: 0 5px; border-radius: 9px; background: var(--accent); color: var(--on-accent); font-size: 11px; font-weight: 700; }
    nav a.is-target { background: var(--accent-glow); box-shadow: inset 0 0 0 1px var(--accent); color: var(--fg); }
    .middle { flex: 1; min-height: 0; margin: 18px -12px 0; padding: 0 12px 16px; overflow-y: auto; scrollbar-width: thin; }
    h2 { display: flex; align-items: center; justify-content: space-between; min-height: 32px; padding: 0 2px 0 10px; font: 600 11px/1 var(--font-mono); letter-spacing: 0; color: var(--fg-3); }
    h2 .btn { width: 28px; min-height: 28px; }
    section + section { margin-top: 14px; }
    li a { display: flex; align-items: center; justify-content: space-between; gap: 8px; height: 29px; padding: 0 10px; border-radius: 5px; }
    li a:hover { background: var(--hover); }
    li a.is-on { background: var(--fill); }
    small { font-size: 11px; color: var(--fg-3); }
    .disks { flex: none; padding: 14px 10px 12px; border-top: 1px solid var(--rule); }
    footer { display: flex; justify-content: space-between; padding: 0 2px; }
  `,
})
export class SideBar {
  readonly signOut = output<void>();
  protected readonly i18n = inject(I18n);
  protected readonly tags = inject(Tags);
  protected readonly given = inject(Given);
  protected readonly session = inject(Session);
  protected readonly managing = signal(false);
  private readonly router = inject(Router);
  private readonly tree = inject(Tree);
  private readonly storage = inject(Storage);
  private readonly toasts = inject(Toasts);
  private readonly moves = inject(Moves);
  private readonly uploads = inject(Uploads);
  private readonly url = toSignal(this.router.events.pipe(filter((e) => e instanceof NavigationEnd), map((e) => e.urlAfterRedirects)), { initialValue: this.router.url });
  protected readonly folder = computed(() => /^\/admin\/dateien\/([^/?#]+)/.exec(this.url())?.[1] ?? '');
  protected readonly chosen = computed(() => this.router.parseUrl(this.url()).queryParams['tag'] ?? '');

  constructor() {
    effect((done) => {
      this.moves.changed();
      this.uploads.arrived();
      // Many files may arrive or change shortly after each other.
      const timer = setTimeout(() => untracked(() => void this.read()), this.tree.loaded() ? 400 : 0);
      done(() => clearTimeout(timer));
    });
  }

  private async read(): Promise<void> {
    try {
      await Promise.all([this.tree.reload(), this.tags.load(), this.storage.load()]);
    } catch (err) {
      this.toasts.fail(err);
    }
  }
}

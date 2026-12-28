import { Component, inject, signal } from '@angular/core';
import { RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';
import { Api } from '../core/api';
import { Given } from '../core/given';
import { I18n } from '../core/i18n';
import { Screen } from '../core/screen';
import { Session } from '../core/session';
import { Storage } from '../core/storage';
import { Tags } from '../core/tags';
import { Toasts } from '../core/toasts';
import { ConfirmHost } from '../ui/confirm';
import { Icon } from '../ui/icon';
import { Mark } from '../ui/mark';
import { Menu } from '../ui/menu';
import { Prefs } from '../ui/prefs';
import { UpdateBanner } from '../ui/update-banner';
import { SideBar } from './side-bar';
import { TagsDialog } from './tags-dialog';
import { UploadDock } from './upload-dock';

@Component({
  selector: 'py-shell',
  imports: [ConfirmHost, Icon, Mark, Menu, Prefs, RouterLink, RouterLinkActive, RouterOutlet, SideBar, TagsDialog, UpdateBanner, UploadDock],
  template: `
    @let t = i18n.t();
    <a class="btn btn-primary skip" href="#main" (click)="skip($event)">{{ t.skip }}</a>
    <div [class.with-side]="screen.wide()">
      @if (screen.wide()) {
        <py-side-bar (signOut)="signOut()" />
      } @else {
        <header>
          <div class="bar">
            <a class="brand" routerLink="/admin"><py-mark />Parcelyard</a>
            <nav [attr.aria-label]="t.nav.label">
              <a routerLink="/admin/files" routerLinkActive="is-on" ariaCurrentWhenActive="page">{{ t.nav.files }}</a>
              @if (session.mayChange()) {
                <a routerLink="/admin/shares" routerLinkActive="is-on" ariaCurrentWhenActive="page">{{ t.nav.shares }}</a>
              }
              @if (session.admin()) {
                <a routerLink="/admin/storage" routerLinkActive="is-on" ariaCurrentWhenActive="page">{{ t.side.storage }}</a>
              }
              @if (session.mayChange()) {
                <a routerLink="/admin/stats" routerLinkActive="is-on" ariaCurrentWhenActive="page">{{ t.nav.stats }}</a>
              }
            </nav>
            <div class="end">
              <py-prefs />
              <py-menu [label]="t.more">
                @if (given.others()) {
                  <a role="menuitem" class="plain" routerLink="/admin/given"><py-icon name="inbox" />{{ t.given.nav }}@if (given.fresh(); as n) { ({{ n }})}</a>
                }
                @if (session.mayChange()) {
                  <a role="menuitem" class="plain" routerLink="/admin/trash"><py-icon name="trash" />{{ t.side.trash }}</a>
                  <button type="button" role="menuitem" (click)="managing.set(true)"><py-icon name="tag" />{{ t.tags.title }}</button>
                }
                @if (session.admin()) {
                  <a role="menuitem" class="plain" routerLink="/admin/accounts"><py-icon name="people" />{{ t.users.title }}</a>
                  <a role="menuitem" class="plain" routerLink="/admin/devices"><py-icon name="key" />{{ t.devices.title }}</a>
                }
                <a role="menuitem" class="plain" routerLink="/admin/settings"><py-icon name="gear" />{{ t.nav.settings }}</a>
                <button type="button" role="menuitem" (click)="signOut()"><py-icon name="signout" />{{ t.nav.signOut }}</button>
              </py-menu>
            </div>
          </div>
        </header>
      }
      <main id="main" class="page" tabindex="-1">@if (session.admin()) {<py-update-banner />}<router-outlet /></main>
    </div>
    @if (managing()) {
      <py-tags-dialog (closed)="managing.set(false)" />
    }
    <py-upload-dock />
    <py-confirm />
  `,
  styleUrl: './shell.scss',
})
export class Shell {
  protected readonly i18n = inject(I18n);
  protected readonly screen = inject(Screen);
  protected readonly session = inject(Session);
  protected readonly managing = signal(false);
  protected readonly given = inject(Given);
  private readonly api = inject(Api);
  private readonly toasts = inject(Toasts);
  private readonly storage = inject(Storage);
  private readonly tags = inject(Tags);

  constructor() {
    this.given.load().catch(() => {}); // then the entry is missing, everything else works
    // The side bar reads these by itself, and again after every change.
    if (!this.screen.wide()) Promise.all([this.storage.load(), this.tags.load()]).catch((err) => this.toasts.fail(err));
  }

  protected skip(e: Event): void {
    e.preventDefault();
    document.getElementById('main')?.focus();
  }

  protected async signOut(): Promise<void> {
    try {
      await this.api.post('/logout');
      Session.enter('/admin/sign-in');
    } catch (err) {
      this.toasts.fail(err);
    }
  }
}

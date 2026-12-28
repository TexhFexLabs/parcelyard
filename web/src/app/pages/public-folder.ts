import { Component, computed, inject, input, output, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { PublicFile, PublicFolder } from '../core/api';
import { I18n } from '../core/i18n';
import { Icon } from '../ui/icon';
import { PublicFiles } from './public-files';

/** What is in a shared folder. The folder on show is part of the address, so going back works. */
@Component({
  selector: 'py-public-folder',
  imports: [Icon, PublicFiles, RouterLink],
  template: `
    @let t = i18n.t();
    @let f = folder();
    <section aria-labelledby="folder-title">
      <div class="head">
        <nav [attr.aria-label]="t.guest.path">
          @for (p of f.path; track p.id; let last = $last, first = $first) {
            @if (!first) {
              <span class="slash" aria-hidden="true">/</span>
            }
            @if (last) {
              <h2 id="folder-title" class="cut">{{ first ? t.visit.allFiles : p.name }}</h2>
            } @else {
              <a class="plain cut" [routerLink]="[]" [queryParams]="{ at: first ? null : p.id }">{{ first ? t.visit.allFiles : p.name }}</a>
            }
          }
        </nav>
        @if (hasPictures()) {
          <div class="views" role="group" [attr.aria-label]="t.find.view">
            @for (v of views; track v) {
              <button type="button" [class.is-on]="view() === v" [attr.aria-pressed]="view() === v" [attr.aria-label]="t.find[v]" [title]="t.find[v]" (click)="chosen.set(v)"><py-icon [name]="v" [size]="15" /></button>
            }
          </div>
        }
      </div>
      <ul>
        @if (f.path.length > 1) {
          <li class="up"><py-icon name="folder" /><a class="plain name" [routerLink]="[]" [queryParams]="{ at: f.path.length > 2 ? f.path[f.path.length - 2].id : null }" [attr.aria-label]="t.guest.up">..</a></li>
        }
        @for (d of f.folders; track d.id) {
          <li><py-icon name="folder" /><a class="plain name cut" [routerLink]="[]" [queryParams]="{ at: d.id }">{{ d.name }}</a><small class="mono">{{ t.guest.items(d.items ?? 0) }}</small><span class="end"><py-icon name="right" [size]="14" /></span></li>
        }
      </ul>
      <py-public-files [class.has-tiles]="view() === 'tiles'" [files]="f.files" [base]="base()" [tiles]="view() === 'tiles'" (viewed)="viewed.emit($event)" (started)="started.emit($event)" />
      @if (empty()) {
        <p class="none soft">{{ t.guest.empty }}</p>
      }
      <p class="hint">{{ f.more ? t.guest.more(f.more) : t.guest.updated }}</p>
    </section>
  `,
  styles: `
    .head { display: flex; align-items: center; gap: 16px; min-height: 32px; margin-bottom: 10px; }
    nav { display: flex; flex: 1; align-items: center; gap: 8px; min-width: 0; font: 500 15px/1.5 var(--font-mono); letter-spacing: -0.035em; }
    h2 { font-size: 15px; line-height: inherit; }
    nav a { flex-shrink: 2; color: var(--fg-2); }
    nav a:hover { color: var(--fg); text-decoration: underline; text-decoration-color: var(--accent); }
    .slash { color: var(--accent); }
    li { position: relative; display: flex; align-items: center; gap: 12px; min-height: 50px; border-top: 1px solid var(--rule); }
    li:hover { background: linear-gradient(var(--hover), var(--hover)); }
    li > py-icon { justify-content: center; width: 30px; color: var(--accent); }
    .name { flex: 1; min-width: 0; font-size: 14px; font-weight: 500; }
    .name::after { content: ''; position: absolute; inset: 0; }
    small { flex: none; font-size: 12px; color: var(--fg-2); }
    .end { display: grid; place-items: center; width: 32px; color: var(--fg-3); }
    ul:has(li) + .has-tiles { display: block; margin-top: 12px; }
    .none { padding: 28px 0; border-top: 1px solid var(--rule); }
    .hint { margin-top: 14px; padding-top: 14px; border-top: 1px solid var(--rule); }
    @media (max-width: 720px) { .end { width: 40px; } nav a { padding-block: 9px; } }
  `,
})
export class PublicFolderView {
  readonly folder = input.required<PublicFolder>();
  /** Address of the files, for small pictures. */
  readonly base = input.required<string>();
  readonly viewed = output<PublicFile>();
  readonly started = output<string>();
  protected readonly i18n = inject(I18n);
  protected readonly empty = computed(() => !this.folder().folders.length && !this.folder().files.length);
  protected readonly views = ['list', 'tiles'] as const;
  protected readonly chosen = signal<'' | 'list' | 'tiles'>('');
  protected readonly hasPictures = computed(() => this.folder().files.some((f) => f.thumb));
  /** A folder that is mostly pictures shows them, unless the visitor wants it otherwise. */
  protected readonly view = computed(() => {
    const files = this.folder().files;
    return !this.hasPictures() ? 'list' : this.chosen() || (files.filter((f) => f.thumb || f.preview === 'video').length * 2 > files.length && files.length > 1 ? 'tiles' : 'list');
  });
}

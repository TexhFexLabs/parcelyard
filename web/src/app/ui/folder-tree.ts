import { Component, ElementRef, computed, inject, input, signal } from '@angular/core';
import { Router, RouterLink } from '@angular/router';
import { I18n } from '../core/i18n';
import { Toasts } from '../core/toasts';
import { Node, Tree } from '../core/tree';
import { DropFolder } from './drop-folder';
import { Icon } from './icon';

/** The folders as a tree. One Tab stop, then the arrow keys: right opens, left closes or goes up. */
@Component({
  selector: 'py-folder-tree',
  imports: [DropFolder, Icon, RouterLink],
  template: `
    @let t = i18n.t();
    @if (!tree.loaded()) {
      <p class="soft wait">{{ t.side.loading }}</p>
    } @else if (!tree.nodes().length) {
      <p class="soft">{{ t.side.noFolders }}</p>
    } @else {
      <div role="tree" [attr.aria-label]="t.side.folders" (keydown)="key($event)">
        @for (n of tree.nodes(); track n.id) {
          <div class="row" [style.padding-left.px]="(n.level - 1) * 14" [class.is-on]="n.id === current()" [pyDropFolder]="n.id" [dropName]="n.name" (lingered)="open(n)">
            <button type="button" class="fold" tabindex="-1" aria-hidden="true" [class.is-open]="n.open" [class.is-leaf]="!n.folders" (click)="flip(n)"><py-icon name="right" [size]="12" /></button>
            <a
              role="treeitem" class="plain cut" [attr.data-id]="n.id" [routerLink]="['/admin/files', n.id]" [title]="n.name"
              [attr.aria-level]="n.level" [attr.aria-posinset]="n.at" [attr.aria-setsize]="n.of" [attr.aria-expanded]="n.folders ? n.open : null"
              [attr.aria-selected]="n.id === current()" [attr.aria-current]="n.id === current() ? 'page' : null" [tabindex]="n.id === stop() ? 0 : -1" (focus)="at.set(n.id)">{{ n.name }}</a>
          </div>
        }
      </div>
    }
  `,
  styles: `
    :host { display: block; font-size: 13px; }
    p { padding: 6px 10px; font-size: 12.5px; }
    .wait { animation: fade 0.4s 0.4s both; }
    .row { display: flex; align-items: center; height: 29px; border-radius: 5px; color: var(--fg-2); transition: background-color var(--dur-1); }
    .row:hover { background: var(--hover); color: var(--fg); }
    .row.is-on { background: var(--fill); color: var(--fg); font-weight: 550; }
    .row.is-on py-icon { color: var(--accent-ink); }
    .row.is-target { background: var(--accent-glow); box-shadow: inset 0 0 0 1px var(--accent); color: var(--fg); }
    .fold { display: grid; place-items: center; flex: none; width: 24px; height: 100%; color: var(--fg-3); }
    .fold py-icon { transition: rotate var(--dur-1) var(--ease-out); }
    .fold.is-open py-icon { rotate: 90deg; }
    .fold.is-leaf { visibility: hidden; }
    a { flex: 1; min-width: 0; height: 100%; padding-right: 8px; line-height: 29px; color: inherit; }
    a:focus-visible { outline-offset: -2px; border-radius: 5px; }
  `,
})
export class FolderTree {
  /** Id of the folder that is shown beside the tree. */
  readonly current = input('');
  protected readonly i18n = inject(I18n);
  protected readonly tree = inject(Tree);
  protected readonly at = signal('');
  /** The one entry that Tab reaches. */
  protected readonly stop = computed(() => {
    const nodes = this.tree.nodes();
    return [this.at(), this.current()].find((id) => nodes.some((n) => n.id === id)) ?? nodes[0]?.id;
  });
  private readonly toasts = inject(Toasts);
  private readonly router = inject(Router);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);

  protected open(n: Node): void {
    if (n.folders && !n.open) this.tree.expand(n.id).catch((err) => this.toasts.fail(err));
  }
  protected flip(n: Node): void {
    if (n.open) this.tree.collapse(n.id);
    else this.open(n);
  }

  protected key(e: KeyboardEvent): void {
    if (e.ctrlKey || e.metaKey || e.altKey) return;
    const nodes = this.tree.nodes();
    const i = nodes.findIndex((n) => n.id === (document.activeElement as HTMLElement)?.dataset['id']);
    const n = nodes[i];
    if (!n) return;
    let to = -1;
    switch (e.key) {
      case 'ArrowDown':
        to = i + 1;
        break;
      case 'ArrowUp':
        to = i - 1;
        break;
      case 'Home':
        to = 0;
        break;
      case 'End':
        to = nodes.length - 1;
        break;
      case 'ArrowRight':
        if (n.open) to = i + 1;
        else this.open(n);
        break;
      case 'ArrowLeft':
        if (n.open) this.tree.collapse(n.id);
        else for (to = i - 1; to >= 0 && nodes[to].level >= n.level; ) to--;
        break;
      case ' ':
        void this.router.navigate(['/admin/files', n.id]);
        break;
      default:
        return;
    }
    e.preventDefault();
    const next = nodes[to];
    if (next) this.host.nativeElement.querySelector<HTMLElement>(`[data-id="${next.id}"]`)?.focus();
  }
}

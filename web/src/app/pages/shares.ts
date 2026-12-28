import { Component, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { Api, Share } from '../core/api';
import { I18n } from '../core/i18n';
import { Toasts } from '../core/toasts';
import { Confirm } from '../ui/confirm';
import { Copy } from '../ui/copy';
import { Icon } from '../ui/icon';
import { Menu } from '../ui/menu';
import { Loading } from '../ui/loading';
import { QuickLink } from './quick-link';
import { ShareDialog } from './share-dialog';
import { Info } from '../ui/info';

type Column = 'name' | 'month' | 'views' | 'downloads' | 'sent' | 'ends' | 'state';
const DAY = 86400;

@Component({
  selector: 'py-shares',
  imports: [Copy, Icon, Info, Loading, Menu, QuickLink, RouterLink, ShareDialog],
  template: `
    @let t = i18n.t();
    <div class="page-head">
      <h1>{{ t.shares.title }}<py-info tip="shares" /></h1>
      <div class="page-actions"><button type="button" class="btn btn-primary" (click)="creating.set(true)"><py-icon name="plus" />{{ t.shares.create }}</button></div>
    </div>
    <section class="box quick" aria-labelledby="h-quick"><py-quick-link (created)="load()" /></section>
    @if (shares(); as all) {
      <section class="box list" [attr.aria-label]="t.shares.title">
        @if (!all.length) {
          <div class="empty">
            <h2>{{ t.shares.empty }}</h2>
            <p>{{ t.shares.emptyText }}</p>
          </div>
        } @else {
          @if (all.length > 5) {
            <label class="search"><py-icon name="search" /><span class="sr">{{ t.shares.search }}</span><input type="search" [placeholder]="t.shares.search" [value]="term()" (input)="term.set($any($event.target).value)" /></label>
          }
          <div class="head mono">
            @for (c of columns; track c) {
              <button type="button" [attr.data-c]="c" [class.is-on]="by() === c" [attr.aria-label]="t.shares.sortBy(title(c))" (click)="order(c)">{{ title(c) }}@if (by() === c) {<py-icon [name]="desc() ? 'down' : 'up'" [size]="12" />}</button>
            }
          </div>
          <ul>
            @for (s of list(); track s.id) {
              <li>
                <py-icon class="kind" [name]="s.kind === 'folder' ? 'folder' : s.kind === 'request' ? 'upload' : 'file'" [size]="18" />
                <div class="name">
                  <a class="plain cut" [routerLink]="['/admin/shares', s.id]">{{ s.name }}</a>
                  <p class="cut">{{ about(s) }}</p>
                  <p class="tags">
                    @if (s.kind !== 'files') {
                      <span>{{ t.kinds.names[s.kind] }}</span>
                    }
                    @if (s.links.length > 1) {
                      <span><py-icon name="link" [size]="11" />{{ t.shares.links(s.links.length) }}</span>
                    }
                    @if (locked(s)) {
                      <span><py-icon name="lock" [size]="11" />{{ t.shares.password }}</span>
                    }
                  </p>
                </div>
                <div class="month" role="img" [attr.aria-label]="t.shares.monthText(s.recent?.downloads ?? 0)" [title]="t.shares.monthText(s.recent?.downloads ?? 0)">
                  <svg viewBox="0 0 120 26" preserveAspectRatio="none" aria-hidden="true">
                    @for (h of bars(s); track $index) {
                      <rect [attr.x]="$index * 4" [attr.y]="26 - h" width="3" [attr.height]="h" [class.some]="h > 1" />
                    }
                  </svg>
                </div>
                <p class="views mono">{{ i18n.number(s.recent?.views ?? 0) }}<small>{{ t.shares.views }}</small></p>
                <div class="downloads mono">
                  <p>{{ count(s) }}<small>{{ s.kind === 'request' ? t.share.files : t.shares.downloads }}</small></p>
                  @if (share(s) >= 0) {
                    <div class="track" aria-hidden="true"><div [style.width.%]="share(s)"></div></div>
                  }
                </div>
                <p class="sent mono">{{ i18n.size(s.recent?.bytes ?? 0) }}</p>
                <p class="ends mono" [class.soon]="soon(s)" [title]="ends(s) ? i18n.date(ends(s)!) : ''"><small>{{ t.shares.ends }}</small>{{ until(s) }}</p>
                <span class="state" [attr.data-state]="s.status">{{ t.shares.status[s.status] }}</span>
                <py-copy [text]="s.url" [label]="t.shares.copyLink(s.name)" />
                <py-menu [label]="t.share.menu(s.name)">
                  <a role="menuitem" class="plain" [routerLink]="['/admin/shares', s.id]">{{ t.share.edit }}</a>
                  <a role="menuitem" class="plain" [href]="s.url" target="_blank" rel="noopener">{{ t.share.visit }}</a>
                  <button type="button" role="menuitem" class="danger" (click)="remove(s)">{{ t.share.remove }}</button>
                </py-menu>
              </li>
            } @empty {
              <li class="none soft">{{ t.shares.nothing }}</li>
            }
          </ul>
        }
      </section>
    } @else {
      <section class="box"><py-loading /></section>
    }
    @if (creating()) {
      <py-share-dialog (closed)="creating.set(false); load()" />
    }
  `,
  styles: `
    :host { display: block; container-type: inline-size; }
    .quick { margin-bottom: 24px; }
    .search { display: flex; align-items: center; gap: 10px; height: 52px; padding: 0 20px; border-bottom: 1px solid var(--rule); color: var(--fg-3); &:focus-within { color: var(--accent-ink); } }
    .search input { flex: 1; min-width: 0; height: 100%; border: 0; background: none; outline: none; color: var(--fg); &::placeholder { color: var(--fg-3); } }
    .head, li { display: grid; grid-template-columns: 18px minmax(180px, 1fr) 132px 72px 104px 92px 104px 104px 32px 32px; align-items: center; column-gap: clamp(14px, 2cqw, 36px); padding: 0 12px 0 20px; }
    .head { height: 38px; border-bottom: 1px solid var(--rule); font-size: 11.5px; color: var(--fg-3); }
    .head button { display: inline-flex; align-items: center; gap: 5px; height: 100%; white-space: nowrap; &:hover, &.is-on { color: var(--fg); } }
    .head [data-c='name'] { grid-column: 2; }
    .head :is([data-c='views'], [data-c='downloads'], [data-c='sent']) { justify-content: flex-end; }
    li { position: relative; min-height: 76px; }
    li + li { border-top: 1px solid var(--rule); }
    li:hover { background: var(--hover); }
    li:last-child { border-radius: 0 0 var(--r-box) var(--r-box); }
    .none { display: block; padding: 28px 20px; }
    .kind { color: var(--fg-3); }
    .name { min-width: 0; }
    .name a { display: block; font-size: 14.5px; font-weight: 600; }
    .name a::after { content: ''; position: absolute; inset: 0; }
    .name p { font-size: 12.5px; color: var(--fg-2); }
    .tags { display: flex; flex-wrap: wrap; gap: 2px 12px; &:empty { display: none; } span { display: inline-flex; align-items: center; gap: 4px; font-size: 11.5px; color: var(--fg-3); } }
    svg { display: block; width: 100%; height: 26px; }
    rect { fill: var(--rule-2); }
    rect.some { fill: var(--accent); }
    li p.mono, .downloads p { font-size: 13px; white-space: nowrap; }
    li small { display: none; }
    .views, .downloads, .sent { text-align: right; }
    .sent, .ends { color: var(--fg-2); }
    .soon { color: var(--warn); }
    .track { margin-top: 5px; }
    py-copy, py-menu { position: relative; }
    @container (max-width: 1080px) {
      .head, li { grid-template-columns: 18px minmax(160px, 1fr) 72px 104px 104px 104px 32px 32px; }
      .month, .sent, .head :is([data-c='month'], [data-c='sent']) { display: none; }
    }
    @container (max-width: 760px) {
      .head { display: none; }
      li { grid-template-columns: 18px minmax(0, 1fr) 40px 40px; gap: 6px 10px; padding: 14px 6px 14px 16px; }
      .kind { align-self: start; margin-top: 3px; }
      li .name { grid-column: 2; }
      py-copy { grid-column: 3; grid-row: 1; }
      py-menu { grid-column: 4; grid-row: 1; }
      .views, .state, .downloads, .ends { grid-column: 2 / -1; }
      li small { display: inline; margin-left: 5px; font: 12.5px var(--font-sans); color: var(--fg-2); }
      .ends small { margin: 0 6px 0 0; }
      .downloads { grid-row: 2; text-align: left; }
      .views { grid-row: 2; padding-right: 10px; }
      .state { grid-row: 3; }
      .ends { grid-row: 3; padding-right: 10px; text-align: right; }
      .track { max-width: 140px; }
    }
  `,
})
export class Shares {
  protected readonly i18n = inject(I18n);
  protected readonly shares = signal<Share[] | null>(null);
  protected readonly creating = signal(false);
  private readonly api = inject(Api);
  private readonly toasts = inject(Toasts);
  private readonly confirm = inject(Confirm);

  constructor() {
    void this.load();
  }

  // ─── Order and search ───────────────────────────────────────────

  protected readonly columns: Column[] = ['name', 'month', 'views', 'downloads', 'sent', 'ends', 'state'];
  protected readonly term = signal('');
  /** Empty: the last changed first, as the server sends them. */
  protected readonly by = signal<Column | ''>('');
  protected readonly desc = signal(false);
  protected readonly list = computed(() => {
    const term = this.term().trim().toLocaleLowerCase();
    const found = (this.shares() ?? []).filter((s) => !term || [s.name, s.description, ...s.links.map((l) => l.name)].some((x) => x.toLocaleLowerCase().includes(term)));
    const by = this.by();
    if (!by) return found;
    const states = ['open', 'exhausted', 'expired', 'locked'];
    const value = (s: Share): number =>
      ({ name: 0, month: s.recent?.downloads ?? 0, views: s.recent?.views ?? 0, downloads: this.loaded(s), sent: s.recent?.bytes ?? 0, ends: this.ends(s) ?? Infinity, state: states.indexOf(s.status) })[by];
    const way = this.desc() ? -1 : 1;
    return found.sort((a, b) => {
      const [x, y] = [value(a), value(b)];
      return x === y ? a.name.localeCompare(b.name, undefined, { numeric: true }) * (by === 'name' ? way : 1) : (x < y ? -1 : 1) * way;
    });
  });

  protected title(c: Column): string {
    const t = this.i18n.t().shares;
    return { name: t.name, month: t.month, views: t.views, downloads: t.downloads, sent: t.sent, ends: t.ends, state: t.state }[c];
  }
  /** Numbers start with the largest, names and dates with the first. */
  protected order(c: Column): void {
    const first = ['month', 'views', 'downloads', 'sent'].includes(c);
    this.desc.set(this.by() === c ? !this.desc() : first);
    this.by.set(c);
  }

  // ─── What a row tells ───────────────────────────────────────────

  protected bars(s: Share): number[] {
    const days = s.recent?.days ?? Array<number>(30).fill(0);
    const top = Math.max(1, ...days);
    return days.map((n) => (n ? Math.max(4, Math.round((n / top) * 26)) : 1));
  }
  protected locked(s: Share): boolean {
    return s.links.some((l) => l.hasPassword);
  }
  private loaded(s: Share): number {
    return s.received?.files ?? s.links.reduce((sum, l) => sum + l.downloadCount, 0);
  }
  private most(s: Share): number | null {
    return s.kind === 'request' ? s.maxFiles : s.links.length === 1 ? s.links[0].maxDownloads : null;
  }
  protected count(s: Share): string {
    const most = this.most(s);
    return this.i18n.number(this.loaded(s)) + (most ? ' / ' + this.i18n.number(most) : '');
  }
  /** How much of the limit is used up, in percent. Below zero without one. */
  protected share(s: Share): number {
    const most = this.most(s);
    return most ? Math.min(100, (this.loaded(s) / most) * 100) : -1;
  }
  /** When the last of its links ends. */
  protected ends(s: Share): number | null {
    return s.links.some((l) => !l.expiresAt) ? null : Math.max(...s.links.map((l) => l.expiresAt!));
  }
  protected until(s: Share): string {
    const t = this.i18n.t().shares;
    const at = this.ends(s);
    if (!at) return t.never;
    const midnight = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
    const days = Math.round((midnight(new Date(at * 1000)) - midnight(new Date())) / DAY / 1000);
    if (days < 0 || at * 1000 <= Date.now()) return this.i18n.date(at);
    return days === 0 ? t.today : days < 60 ? t.inDays(days) : this.i18n.date(at);
  }
  protected soon(s: Share): boolean {
    const left = (this.ends(s) ?? Infinity) - Date.now() / 1000;
    return left > 0 && left < 3 * DAY;
  }

  protected about(s: Share): string {
    const t = this.i18n.t();
    const made = t.shares.made(this.i18n.date(s.createdAt));
    if (s.kind !== 'files') return [s.folderPath?.join(' / ') ?? t.kinds.gone, made].join(' · ');
    if (!s.versionCount || !s.totalSize) return t.share.hollow;
    const parts = [this.i18n.size(s.totalSize), made];
    if (s.latest) parts.unshift(t.visit.version(s.latest));
    return parts.join(' · ');
  }

  protected async remove(s: Share): Promise<void> {
    const t = this.i18n.t();
    if (!(await this.confirm.ask({ title: `${t.share.remove}: ${s.name}?`, text: t.share.removeText, action: t.delete }))) return;
    try {
      await this.api.delete('/shares/' + s.id);
    } catch (err) {
      this.toasts.fail(err);
    }
    await this.load();
  }

  protected async load(): Promise<void> {
    try {
      this.shares.set(await this.api.get<Share[]>('/shares'));
    } catch (err) {
      this.toasts.fail(err);
    }
  }
}

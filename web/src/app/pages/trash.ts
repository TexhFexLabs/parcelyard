import { Component, ElementRef, computed, inject, signal, viewChild } from '@angular/core';
import { Api, Trashed } from '../core/api';
import { I18n } from '../core/i18n';
import { inLanes } from '../core/lanes';
import { Moves } from '../core/moves';
import { Screen } from '../core/screen';
import { Selection } from '../core/selection';
import { Toasts } from '../core/toasts';
import { Confirm } from '../ui/confirm';
import { Icon } from '../ui/icon';
import { Loading } from '../ui/loading';
import { Windowed } from '../ui/window';
import { Info } from '../ui/info';

/** What was deleted, until it is gone for good. */
@Component({
  selector: 'py-trash',
  imports: [Icon, Info, Loading],
  template: `
    @let t = i18n.t();
    <div class="page-head">
      <h1>{{ t.trash.title }}<py-info tip="trash" /></h1>
      @if (files()?.length) {
        <div class="page-actions"><button type="button" class="btn btn-danger" (click)="clear()">{{ t.trash.clear }}</button></div>
      }
    </div>
    <section class="box" [attr.aria-label]="t.trash.title" [style.--row.px]="height()">
      @if (files(); as list) {
        @if (!list.length) {
          <div class="empty"><h2>{{ t.trash.empty }}</h2><p>{{ t.trash.text(days()) }}</p></div>
        } @else {
          <div class="tools">
            <label><input type="checkbox" [attr.aria-label]="t.files.all" [checked]="picked.all()" [indeterminate]="picked.some()" (change)="picked.toggleAll()" /><span aria-live="polite">{{ picked.size() ? t.files.selected(picked.size()) : t.trash.text(days()) }}</span></label>
            @if (picked.size()) {
              <button type="button" class="btn btn-outline btn-sm" (click)="restore(picked.list())">{{ t.trash.restore }}</button>
              <button type="button" class="btn btn-icon btn-ghost" [attr.aria-label]="t.trash.purge" [title]="t.trash.purge" (click)="purge(picked.list())"><py-icon name="trash" /></button>
            }
          </div>
          <ul #rows [style.padding-top.px]="drawn.before()" [style.padding-bottom.px]="drawn.after()">
            @for (f of shown(); track f.id) {
              <li [class.is-on]="picked.has(f.id)" (click)="picked.pick($event, f.id)" (mousedown)="picked.calm($event)">
                <input type="checkbox" [attr.aria-label]="t.files.select(f.name)" [checked]="picked.has(f.id)" (click)="picked.toggle(f.id, $event.shiftKey)" />
                <div class="what">
                  <b class="cut" [title]="f.name">{{ f.name }}</b>
                  <small class="cut">{{ t.trash.from }} {{ f.path.length ? f.path.join(' / ') : t.trash.top }}</small>
                </div>
                <span class="size">{{ i18n.size(f.size) }}</span>
                <span class="date" [title]="t.trash.deleted + ': ' + i18n.date(f.deletedAt)">{{ t.bin.left(left(f)) }}</span>
                <button type="button" class="btn btn-ghost btn-sm" (click)="restore([f.id])">{{ t.trash.restore }}</button>
                <button type="button" class="btn btn-icon btn-ghost" [attr.aria-label]="t.trash.purge + ': ' + f.name" [title]="t.trash.purge" (click)="purge([f.id])"><py-icon name="trash" /></button>
              </li>
            }
          </ul>
        }
      } @else {
        <py-loading />
      }
    </section>
  `,
  styles: `
    .tools { display: flex; align-items: center; gap: 8px; min-height: 52px; padding: 0 12px 0 16px; font-size: 13px; color: var(--fg-2); }
    .tools label { display: flex; flex: 1; align-items: center; gap: 16px; min-width: 0; cursor: pointer; }
    .empty { padding-block: 72px; }
    li { display: flex; align-items: center; gap: 16px; height: var(--row); padding: 0 12px 0 16px; box-shadow: inset 0 1px 0 var(--rule); }
    li:hover { background: var(--hover); }
    li.is-on { background: var(--fill); }
    .what { flex: 1; min-width: 0; }
    b { display: block; font-size: 13.5px; font-weight: 500; }
    small { display: block; font-size: 12px; color: var(--fg-3); }
    .size, .date { font-size: 13px; color: var(--fg-2); white-space: nowrap; font-variant-numeric: tabular-nums; }
    .size { width: 84px; text-align: right; }
    .date { width: 104px; }
    @media (max-width: 720px) { li { gap: 10px; padding: 0 6px 0 14px; } .date, .size { display: none; } .tools { padding: 0 6px 0 14px; } }
  `,
})
export class Trash {
  protected readonly i18n = inject(I18n);
  protected readonly files = signal<Trashed[] | null>(null);
  protected readonly days = signal(30);
  private readonly ids = computed(() => (this.files() ?? []).map((f) => f.id));
  protected readonly picked = new Selection(this.ids);
  private readonly screen = inject(Screen);
  private readonly rows = viewChild<ElementRef<HTMLElement>>('rows');
  protected readonly height = computed(() => (this.screen.narrow() ? 62 : 56));
  protected readonly drawn = new Windowed(this.rows, computed(() => this.ids().length), this.height);
  protected readonly shown = computed(() => (this.files() ?? []).slice(this.drawn.from(), this.drawn.to()));
  private readonly api = inject(Api);
  private readonly toasts = inject(Toasts);
  private readonly confirm = inject(Confirm);
  private readonly moves = inject(Moves);

  constructor() {
    void this.load();
  }

  protected left(f: Trashed): number {
    return Math.max(0, Math.ceil(this.days() - (Date.now() / 1000 - f.deletedAt) / 86400));
  }

  private async load(): Promise<void> {
    try {
      const { files, days } = await this.api.get<{ files: Trashed[]; days: number }>('/trash');
      this.files.set(files);
      this.days.set(days);
      this.picked.keep();
    } catch (err) {
      this.toasts.fail(err);
    }
  }

  private async act(what: () => Promise<unknown>, done = ''): Promise<void> {
    try {
      await what();
      if (done) this.toasts.show(done);
    } catch (err) {
      this.toasts.fail(err);
    }
    this.moves.changed.update((n) => n + 1); // the tree and the disks beside it
    await this.load();
  }

  protected restore(ids: string[]): Promise<void> {
    const t = this.i18n.t();
    return this.act(() => inLanes(ids, (id) => this.api.post(`/trash/${id}/restore`)), ids.length > 1 ? t.bin.restored(ids.length) : t.trash.restored);
  }
  protected async purge(ids: string[]): Promise<void> {
    const t = this.i18n.t();
    const title = ids.length > 1 ? t.bin.purgeTitle(ids.length) : t.trash.purgeTitle(this.files()?.find((f) => f.id === ids[0])?.name ?? '');
    if (await this.confirm.ask({ title, text: t.trash.purgeText, action: t.trash.purge })) await this.act(() => inLanes(ids, (id) => this.api.delete('/trash/' + id)));
  }
  protected async clear(): Promise<void> {
    const t = this.i18n.t().trash;
    if (await this.confirm.ask({ title: t.clearTitle, text: t.clearText, action: t.clear })) await this.act(() => this.api.delete('/trash'));
  }
}

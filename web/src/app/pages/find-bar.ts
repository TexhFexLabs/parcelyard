import { Component, computed, inject, input, linkedSignal, output, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Filters, NO_FILTERS, activeFilters } from '../core/filters';
import { I18n } from '../core/i18n';
import { Storage } from '../core/storage';
import { Tags } from '../core/tags';
import { Icon } from '../ui/icon';

const KINDS = ['image', 'video', 'audio', 'document', 'code', 'archive', 'program', 'other'];
const SIZES = ['0-1', '1-100', '100-1000', '1000-'];

/** The search field and its filters. What is chosen here goes into the address, the page reads it from there. */
@Component({
  selector: 'py-find-bar',
  imports: [FormsModule, Icon],
  template: `
    @let t = i18n.t();
    <div class="line">
      <label class="search"><py-icon name="search" /><span class="sr">{{ t.files.search }}</span><input type="search" autocomplete="off" [placeholder]="t.files.search" [ngModel]="term()" (ngModelChange)="type($event)" (keydown.escape)="reset()" /></label>
      <button type="button" class="btn btn-ghost btn-sm" [class.is-set]="count()" [attr.aria-expanded]="open()" [attr.aria-label]="count() ? t.find.filter + ', ' + t.find.filterCount(count()) : t.find.filter" (click)="open.set(!open())">
        <py-icon name="filter" [size]="15" /><span class="word">{{ t.find.filter }}</span>@if (count()) {<b>{{ count() }}</b>}
      </button>
    </div>
    @if (open()) {
      <div id="filters" class="filters">
        <label><span>{{ t.find.kind }}</span>
          <select class="input" (change)="set({ kind: $any($event.target).value })">
            <option value="">{{ t.find.any }}</option>
            @for (k of kinds; track k) {
              <option [value]="k" [selected]="k === filters().kind">{{ t.find.kinds[k] }}</option>
            }
          </select>
        </label>
        <label><span>{{ t.find.size }}</span>
          <select class="input" (change)="set({ size: $any($event.target).value })">
            <option value="">{{ t.find.any }}</option>
            @for (s of sizes(); track s) {
              <option [value]="s" [selected]="s === filters().size">{{ t.find.sizes[s] || s + ' MB' }}</option>
            }
          </select>
        </label>
        <label><span>{{ t.find.from }}</span><input class="input" type="date" [value]="filters().from" [max]="filters().until" (change)="set({ from: $any($event.target).value })" /></label>
        <label><span>{{ t.find.until }}</span><input class="input" type="date" [value]="filters().until" [min]="filters().from" (change)="set({ until: $any($event.target).value })" /></label>
        @if (storage.volumes().length > 1) {
          <label><span>{{ t.find.disk }}</span>
            <select class="input" (change)="set({ disk: $any($event.target).value })">
              <option value="">{{ t.find.any }}</option>
              @for (v of storage.volumes(); track v.name) {
                <option [value]="v.name" [selected]="v.name === filters().disk">{{ v.name }}</option>
              }
            </select>
          </label>
        }
        @if (tags.list().length) {
          <label><span>{{ t.find.tag }}</span>
            <select class="input" (change)="set({ tag: $any($event.target).value })">
              <option value="">{{ t.find.any }}</option>
              @for (tag of tags.list(); track tag.id) {
                <option [value]="tag.id" [selected]="tag.id === filters().tag">{{ tag.name }}</option>
              }
            </select>
          </label>
        }
        <div class="last">
          @if (folder()) {
            <label class="here"><input type="checkbox" [checked]="filters().within === '1'" (change)="set({ within: $any($event.target).checked ? '1' : '' })" /><span class="cut">{{ t.find.here(folder()) }}</span></label>
          }
          <button type="button" class="btn btn-ghost btn-sm" [disabled]="!count() && !filters().within" (click)="reset(true)">{{ t.find.reset }}</button>
        </div>
      </div>
    }
  `,
  styles: `
    :host { display: contents; }
    .line { display: flex; flex: 1; align-items: center; min-width: 0; height: 52px; }
    .search { display: flex; flex: 1; align-items: center; gap: 10px; min-width: 0; height: 100%; color: var(--fg-3); }
    .search input { flex: 1; min-width: 0; height: 100%; border: 0; background: none; outline: none; color: var(--fg); font-size: 14px; &::placeholder { color: var(--fg-3); } }
    .search:focus-within { color: var(--accent-ink); }
    .is-set { color: var(--fg); }
    b { display: grid; place-items: center; min-width: 18px; height: 18px; border-radius: 5px; background: var(--accent); color: var(--on-accent); font-size: 11px; }
    .filters { order: 5; flex: 0 0 100%; display: flex; flex-wrap: wrap; align-items: flex-end; gap: 12px; padding: 12px 4px 16px 0; border-top: 1px solid var(--rule); animation: fade var(--dur-2); }
    .filters > label { flex: 1 1 124px; max-width: 190px; min-width: 0; }
    .filters > label > span { display: block; margin-bottom: 4px; font-size: 12px; color: var(--fg-3); }
    .filters .input { font-size: 13px; }
    .last { display: flex; flex: 1 0 auto; align-items: center; justify-content: flex-end; gap: 16px; min-width: 0; min-height: var(--control); }
    .here { display: flex; align-items: center; gap: 10px; min-width: 0; font-size: 13px; cursor: pointer; }
    @media (max-width: 720px) { .search input, .filters .input { font-size: 16px; } .word { display: none; } .filters { padding-right: 6px; } .filters > label { flex: 1 1 calc(50% - 6px); max-width: none; } .last { flex-basis: 100%; justify-content: space-between; } .filters .input { padding-inline: 9px; min-width: 0; } }
  `,
})
export class FindBar {
  readonly filters = input.required<Filters>();
  /** Name of the open folder, empty at the top. */
  readonly folder = input('');
  readonly changed = output<Partial<Filters>>();
  protected readonly i18n = inject(I18n);
  protected readonly storage = inject(Storage);
  protected readonly tags = inject(Tags);
  protected readonly kinds = KINDS;
  /** An address made by hand may hold another size. */
  protected readonly sizes = computed(() => [...new Set([...SIZES, this.filters().size].filter(Boolean))]);
  protected readonly count = computed(() => activeFilters(this.filters()));
  protected readonly open = signal(false);
  /** What was typed wins over an address that is a moment behind. */
  protected readonly term = linkedSignal<string, string>({ source: () => this.filters().q, computation: (q, before) => (before && q === this.sent ? before.value : q) });
  private sent = '';
  private timer = 0;

  protected type(q: string): void {
    this.term.set(q);
    clearTimeout(this.timer);
    this.timer = window.setTimeout(() => {
      this.sent = q;
      this.set({ q });
    }, 180);
  }
  protected set(part: Partial<Filters>): void {
    this.changed.emit(part);
  }
  /** Takes the filters away, or everything. */
  protected reset(keepText = false): void {
    clearTimeout(this.timer);
    this.sent = '';
    if (!keepText) this.term.set('');
    this.changed.emit({ ...NO_FILTERS, q: keepText ? this.filters().q : '' });
  }
}

import { Component, computed, inject, input } from '@angular/core';
import { Sums } from '../core/api';
import { I18n } from '../core/i18n';

export interface SumRow extends Sums {
  name: string;
}

/** A short list of sums with a bar for each. The numbers stand beside it, so nothing depends on the bars alone. */
@Component({
  selector: 'py-sum-list',
  template: `
    @let t = i18n.t();
    <h3>{{ heading() }}</h3>
    @if (rows().length) {
      <ul>
        @for (r of rows(); track $index) {
          <li><span class="cut">{{ r.name }}</span><span class="num mono"><span aria-hidden="true">{{ i18n.number(of(r)) }}</span><span class="sr">{{ t.sums.row(r.views, r.downloads) }}</span></span><i aria-hidden="true"><b [style.width.%]="(of(r) / top()) * 100"></b></i></li>
        }
      </ul>
    } @else {
      <p class="hint">{{ t.sums.none }}</p>
    }
  `,
  styles: `
    :host { display: block; min-width: 0; }
    h3 { margin-bottom: 10px; font: 550 13px/1.4 var(--font-sans); letter-spacing: 0; }
    li { display: grid; grid-template-columns: 1fr auto; gap: 3px 12px; padding: 6px 0; font-size: 13px; }
    .num { font-size: 12px; color: var(--fg-2); }
    i { grid-column: 1 / 3; height: 3px; border-radius: 2px; background: var(--fill); overflow: hidden; }
    b { display: block; height: 100%; border-radius: 2px; background: var(--fg-2); }
  `,
})
export class SumList {
  readonly heading = input.required<string>();
  readonly rows = input.required<SumRow[]>();
  readonly by = input<'views' | 'downloads'>('downloads');
  protected readonly i18n = inject(I18n);
  protected readonly top = computed(() => Math.max(1, ...this.rows().map((r) => r[this.by()])));
  protected of(r: SumRow): number {
    return r[this.by()];
  }
}

const SHOWN = 8;

/** Turns codes into names and puts what is far down the list together. */
export function namedSums(rows: (Sums & { value: string })[], name: (value: string) => string, by: 'views' | 'downloads', rest: string): SumRow[] {
  // A row that only has zeros beside others tells nothing.
  const all = (rows.some((r) => r[by]) ? rows.filter((r) => r[by]) : rows)
    .map((r) => ({ ...r, name: name(r.value) }))
    .sort((a, b) => b[by] - a[by]);
  if (all.length <= SHOWN) return all;
  const others = all.slice(SHOWN - 1).reduce((a, r) => ({ ...a, views: a.views + r.views, downloads: a.downloads + r.downloads, bytes: a.bytes + r.bytes }), { name: rest, views: 0, downloads: 0, bytes: 0 });
  return [...all.slice(0, SHOWN - 1), others];
}

export function countryName(code: string, lang: string, unknown: string): string {
  if (!code) return unknown;
  try {
    return new Intl.DisplayNames([lang], { type: 'region' }).of(code) ?? code;
  } catch {
    return code;
  }
}

import { Component, computed, inject, input } from '@angular/core';
import { Place } from '../core/api';
import { I18n } from '../core/i18n';
import { Storage } from '../core/storage';

/** Where a file is right now, in one line. The reason is written out only if a wish is not met. */
@Component({
  selector: 'py-place',
  template: `<span class="state" [class.is-long]="sentence()" [attr.data-place]="tone()">{{ text() }}</span>`,
  styles: `
    .state { font-size: inherit; white-space: normal; text-align: left; }
    .is-long { align-items: flex-start; }
    .is-long::before { margin-top: 0.52em; }
    [data-place='r2'] { --tone: var(--good); }
    [data-place='busy'] { --tone: var(--accent); }
    [data-place='busy']::before { animation: pulse 1.6s ease-in-out infinite; }
    [data-place='unmet'] { --tone: var(--warn); }
    [data-place='server']::before { background: none; border: 1.5px solid var(--fg-3); }
  `,
})
export class PlaceLabel {
  readonly place = input.required<Place>();
  /** Instead of the few words. */
  readonly sentence = input('');
  private readonly i18n = inject(I18n);
  protected readonly tone = computed(() => {
    const p = this.place();
    if (Storage.unmet(p)) return 'unmet';
    return p.state === 'ready' ? 'r2' : p.state === 'server' ? 'server' : 'busy';
  });
  protected readonly text = computed(() => {
    const p = this.place();
    const t = this.i18n.t().storage;
    if (this.sentence()) return this.sentence();
    if (Storage.unmet(p)) return `${p.state === 'server' ? t.states.server : t.states[p.state]}, ${t.short[p.reason] ?? ''}`.replace(/, $/, '');
    return p.state === 'copying' ? t.copying(p.percent) : t.states[p.state];
  });
}

import { Component, input } from '@angular/core';
import { Tag } from '../core/api';

/** A tag as a word with a dot. */
@Component({
  selector: 'py-tag',
  template: `<i [attr.data-tag]="tag().color"></i><span class="cut">{{ tag().name }}</span>`,
  styles: `
    :host { display: inline-flex; align-items: center; gap: 6px; min-width: 0; max-width: 160px; font: 500 11.5px/1.3 var(--font-mono); color: var(--fg-2); }
    i { flex: none; width: 8px; height: 8px; border-radius: 3px; background: var(--tag); }
  `,
})
export class TagChip {
  readonly tag = input.required<Pick<Tag, 'name' | 'color'>>();
}

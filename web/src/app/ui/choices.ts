import { Component, input, model } from '@angular/core';

export interface Option {
  id: string;
  title: string;
  text?: string;
  /** A short word beside the title. */
  tip?: string;
  /** Why it cannot be chosen right now. */
  off?: string;
}
let next = 0;

/** One of a few answers that need a sentence each. */
@Component({
  selector: 'py-choices',
  template: `
    <div role="radiogroup" [attr.aria-label]="label()" [class.grid]="grid()">
      @for (o of options(); track o.id) {
        <label [class.is-off]="o.off">
          <input type="radio" [name]="name" [value]="o.id" [checked]="o.id === value()" [disabled]="!!o.off" (change)="value.set(o.id)" />
          <span>
            <b>{{ o.title }}</b>
            @if (o.tip && !o.off) {<i>{{ o.tip }}</i>}
            @if (o.text) {<small>{{ o.text }}</small>}
            @if (o.off) {<small class="why">{{ o.off }}</small>}
          </span>
        </label>
      }
    </div>
  `,
  styles: `
    :host { display: block; }
    div { border: var(--box-border); border-radius: var(--r-box); background: var(--bg-2); box-shadow: var(--box-shadow); overflow: hidden; }
    label { display: grid; grid-template-columns: 18px minmax(0, 1fr); gap: 0 14px; padding: 15px 20px; cursor: pointer; transition: background-color var(--dur-2); }
    label + label { border-top: 1px solid var(--rule); }
    label:hover:not(.is-off) { background: var(--hover); }
    label:has(:checked) { background: var(--fill); }
    label:has(:focus-visible) { outline: 2px solid var(--accent); outline-offset: -2px; }
    input { appearance: none; width: 18px; height: 18px; margin-top: 2px; border: 1.5px solid color-mix(in oklab, var(--fg) 45%, transparent); border-radius: 50%; cursor: inherit; outline: none; transition: border-width var(--dur-1), border-color var(--dur-1); &:checked { border: 5.5px solid var(--accent); } }
    b { font-size: 14.5px; font-weight: 600; }
    i { margin-left: 8px; padding: 2px 6px; border: 1px solid var(--rule-2); border-radius: 5px; font: 500 11px/1 var(--font-mono); color: var(--fg-2); white-space: nowrap; }
    small { display: block; margin-top: 2px; font-size: 13.5px; line-height: 1.5; color: var(--fg-2); text-wrap: pretty; }
    .why { color: var(--warn); }
    .is-off { cursor: not-allowed; b, small:not(.why) { color: var(--fg-3); } input { opacity: 0.4; } }
    .grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(150px, 1fr)); gap: 1px; background: var(--rule); label { border: 0; background: var(--bg-2); } label:has(:checked) { background: color-mix(in oklab, var(--fg) 8%, var(--bg-2)); } }
    @media (max-width: 560px) { label { padding-inline: 16px; } }
  `,
})
export class Choices {
  readonly options = input.required<Option[]>();
  readonly label = input.required<string>();
  readonly grid = input(false);
  readonly value = model.required<string>();
  protected readonly name = `choices-${next++}`;
}

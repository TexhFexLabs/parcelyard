import { Component, ElementRef, OnDestroy, afterRenderEffect, computed, input, viewChild } from '@angular/core';
import { Tone, highlight } from './highlight';

/** Text of fixed width, with line numbers and quiet colours. The colours are painted over one single piece of text, so
    even long files stay fast. Browsers without that feature show the text plain. */
@Component({
  selector: 'py-code',
  template: `<pre [class.is-plain]="!numbers()" tabindex="0" [attr.aria-label]="label() || null">@if (numbers()) {<span class="gutter" aria-hidden="true">{{ gutter() }}</span>}<code #code>{{ text() }}</code></pre>`,
  styles: `
    :host { display: block; min-width: 0; min-height: 0; }
    pre { display: flex; max-height: inherit; height: 100%; overflow: auto; background: var(--bg-3); font: 12.5px/1.65 var(--font-mono); tab-size: 4; overscroll-behavior: contain; }
    pre:focus-visible { outline-offset: -2px; }
    .gutter { position: sticky; left: 0; flex: none; align-self: flex-start; min-height: 100%; padding: 16px 12px 16px 16px; border-right: 1px solid var(--rule); background: var(--bg-3); color: var(--fg-3); text-align: right; user-select: none; }
    code { flex: 1; padding: 16px; font: inherit; }
    .is-plain code { white-space: pre-wrap; overflow-wrap: anywhere; }
  `,
})
export class Code implements OnDestroy {
  readonly text = input.required<string>();
  readonly language = input('');
  readonly numbers = input(true);
  readonly label = input('');
  protected readonly gutter = computed(() => {
    const t = this.text();
    let lines = 1;
    for (let i = t.indexOf('\n'); i >= 0 && i < t.length - 1; i = t.indexOf('\n', i + 1)) lines++;
    return Array.from({ length: lines }, (_, i) => i + 1).join('\n');
  });
  private readonly code = viewChild.required<ElementRef<HTMLElement>>('code');
  private painted: [Highlight, AbstractRange][] = [];

  constructor() {
    afterRenderEffect(() => {
      const text = this.text();
      const language = this.language();
      this.clear();
      const node = this.code().nativeElement.firstChild;
      if (!node || !globalThis.CSS?.highlights) return;
      for (const m of highlight(text, language)) {
        const range = new StaticRange({ startContainer: node, startOffset: m.from, endContainer: node, endOffset: m.to });
        const all = registered(m.tone);
        all.add(range);
        this.painted.push([all, range]);
      }
    });
  }
  ngOnDestroy(): void {
    this.clear();
  }
  private clear(): void {
    for (const [all, range] of this.painted) all.delete(range);
    this.painted = [];
  }
}

function registered(tone: Tone): Highlight {
  const name = 'py-' + tone;
  let all = CSS.highlights.get(name);
  if (!all) CSS.highlights.set(name, (all = new Highlight()));
  return all;
}

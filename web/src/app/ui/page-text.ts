import { NgTemplateOutlet } from '@angular/common';
import { Component, computed, input } from '@angular/core';
import { parseText } from '../core/page-text';

/** Draws the text of a share page, element by element. */
@Component({
  selector: 'py-page-text',
  imports: [NgTemplateOutlet],
  template: `
    <ng-template #words let-list>
      @for (x of list; track $index) {
        @switch (x.kind) {
          @case ('text') {{{ x.text }}}
          @case ('code') {<code>{{ x.text }}</code>}
          @case ('break') {<br />}
          @case ('strong') {<strong><ng-container [ngTemplateOutlet]="words" [ngTemplateOutletContext]="{ $implicit: x.children }" /></strong>}
          @case ('em') {<em><ng-container [ngTemplateOutlet]="words" [ngTemplateOutletContext]="{ $implicit: x.children }" /></em>}
          @case ('link') {<a [href]="x.href" target="_blank" rel="noopener noreferrer nofollow"><ng-container [ngTemplateOutlet]="words" [ngTemplateOutletContext]="{ $implicit: x.children }" /></a>}
        }
      }
    </ng-template>
    <ng-template #blocks let-list>
      @for (b of list; track $index) {
        @switch (b.kind) {
          @case ('heading') {
            @if (b.level === 2) {
              <h2><ng-container [ngTemplateOutlet]="words" [ngTemplateOutletContext]="{ $implicit: b.children }" /></h2>
            } @else {
              <h3><ng-container [ngTemplateOutlet]="words" [ngTemplateOutletContext]="{ $implicit: b.children }" /></h3>
            }
          }
          @case ('text') {
            <p><ng-container [ngTemplateOutlet]="words" [ngTemplateOutletContext]="{ $implicit: b.children }" /></p>
          }
          @case ('list') {
            @if (b.ordered) {
              <ol [attr.start]="b.start">
                @for (item of b.items; track $index) {
                  <li><ng-container [ngTemplateOutlet]="words" [ngTemplateOutletContext]="{ $implicit: item }" /></li>
                }
              </ol>
            } @else {
              <ul>
                @for (item of b.items; track $index) {
                  <li><ng-container [ngTemplateOutlet]="words" [ngTemplateOutletContext]="{ $implicit: item }" /></li>
                }
              </ul>
            }
          }
          @case ('quote') {
            <blockquote><ng-container [ngTemplateOutlet]="blocks" [ngTemplateOutletContext]="{ $implicit: b.blocks }" /></blockquote>
          }
          @case ('code') {
            <pre tabindex="0"><code>{{ b.text }}</code></pre>
          }
          @case ('line') {
            <hr />
          }
        }
      }
    </ng-template>
    <ng-container [ngTemplateOutlet]="blocks" [ngTemplateOutletContext]="{ $implicit: tree() }" />
  `,
  styles: `
    :host { display: block; max-width: 64ch; font-size: 15px; line-height: 1.68; color: var(--fg-2); overflow-wrap: anywhere; }
    :host > * + *, blockquote > * + * { margin-top: 12px; }
    h2 { margin-top: 28px; font-size: 18px; color: var(--fg); }
    h3 { margin-top: 22px; font-size: 15px; color: var(--fg); }
    :host > :first-child { margin-top: 0; }
    strong { font-weight: 620; color: var(--fg); }
    ul, ol { padding-left: 1.5em; }
    ul { list-style: none; }
    ul li { position: relative; }
    ul li::before { content: ''; position: absolute; left: -1.15em; top: 0.62em; width: 6px; height: 6px; background: var(--accent); }
    ol { list-style: decimal; }
    ol li::marker { font: 500 0.88em var(--font-mono); color: var(--accent-ink); }
    li + li { margin-top: 4px; }
    blockquote { padding-left: 16px; border-left: 2px solid var(--accent); }
    code { padding: 1px 5px; border-radius: 4px; background: var(--fill); font: 0.88em/1.5 var(--font-mono); color: var(--fg); }
    pre { padding: 12px 14px; border: 1px solid var(--rule); border-radius: var(--r-ui); background: var(--bg-3); overflow-x: auto; }
    pre code { padding: 0; background: none; font-size: 12.5px; }
    hr { border: 0; border-top: 1px solid var(--rule); margin: 24px 0; }
  `,
})
export class PageText {
  readonly text = input.required<string>();
  protected readonly tree = computed(() => parseText(this.text()));
}

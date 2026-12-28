import { NgTemplateOutlet } from '@angular/common';
import { Component, computed, input } from '@angular/core';
import { Code } from './code';
import { languageOf } from './highlight';
import { markdown } from './markdown-parser';

/** Shows Markdown. Every element comes from the template below, nothing from the file is ever taken as HTML. */
@Component({
  selector: 'py-markdown',
  imports: [Code, NgTemplateOutlet],
  template: `
    <ng-template #inline let-list>@for (x of list; track $index) {@switch (x.t) {@case ('text') {{{ x.v }}}@case ('code') {<code>{{ x.v }}</code>}@case ('br') {<br />}@case ('b') {<strong><ng-container [ngTemplateOutlet]="inline" [ngTemplateOutletContext]="{ $implicit: x.c }" /></strong>}@case ('i') {<em><ng-container [ngTemplateOutlet]="inline" [ngTemplateOutletContext]="{ $implicit: x.c }" /></em>}@case ('s') {<s><ng-container [ngTemplateOutlet]="inline" [ngTemplateOutletContext]="{ $implicit: x.c }" /></s>}@case ('a') {<a [href]="x.href" target="_blank" rel="noopener noreferrer nofollow"><ng-container [ngTemplateOutlet]="inline" [ngTemplateOutletContext]="{ $implicit: x.c }" /></a>}}}</ng-template>
    <ng-template #blocks let-list>
      @for (x of list; track $index) {
        @switch (x.t) {
          @case ('p') {
            <p><ng-container [ngTemplateOutlet]="inline" [ngTemplateOutletContext]="{ $implicit: x.c }" /></p>
          }
          @case ('h') {
            <div class="h" role="heading" [attr.aria-level]="x.n + 2 > 6 ? 6 : x.n + 2" [attr.data-n]="x.n"><ng-container [ngTemplateOutlet]="inline" [ngTemplateOutletContext]="{ $implicit: x.c }" /></div>
          }
          @case ('pre') {
            <py-code [text]="x.v" [language]="lang(x.lang)" [numbers]="false" />
          }
          @case ('q') {
            <blockquote><ng-container [ngTemplateOutlet]="blocks" [ngTemplateOutletContext]="{ $implicit: x.b }" /></blockquote>
          }
          @case ('hr') {
            <hr />
          }
          @case ('list') {
            @if (x.ordered) {
              <ol [attr.start]="x.start">
                @for (item of x.items; track $index) {
                  <li><ng-container [ngTemplateOutlet]="blocks" [ngTemplateOutletContext]="{ $implicit: item.b }" /></li>
                }
              </ol>
            } @else {
              <ul>
                @for (item of x.items; track $index) {
                  <li [class.is-box]="item.done !== undefined">@if (item.done !== undefined) {<span class="tick mono">{{ item.done ? '[x]' : '[ ]' }}</span>}<ng-container [ngTemplateOutlet]="blocks" [ngTemplateOutletContext]="{ $implicit: item.b }" /></li>
                }
              </ul>
            }
          }
          @case ('table') {
            <div class="wide" tabindex="0">
              <table>
                <thead><tr>@for (c of x.head; track $index) {<th scope="col"><ng-container [ngTemplateOutlet]="inline" [ngTemplateOutletContext]="{ $implicit: c }" /></th>}</tr></thead>
                <tbody>
                  @for (row of x.rows; track $index) {
                    <tr>@for (c of row; track $index) {<td><ng-container [ngTemplateOutlet]="inline" [ngTemplateOutletContext]="{ $implicit: c }" /></td>}</tr>
                  }
                </tbody>
              </table>
            </div>
          }
        }
      }
    </ng-template>
    <ng-container [ngTemplateOutlet]="blocks" [ngTemplateOutletContext]="{ $implicit: tree() }" />
  `,
  styles: `
    :host { display: block; font-size: 15px; line-height: 1.7; overflow-wrap: anywhere; }
    :host > :first-child, li > :first-child, blockquote > :first-child { margin-top: 0; }
    p, ul, ol, blockquote, py-code, .wide { margin: 0 0 1em; }
    li > p { margin-bottom: 0.3em; }
    .h { margin: 1.7em 0 0.6em; font: 700 16px/1.3 var(--font-mono); letter-spacing: -0.03em; text-wrap: balance; }
    .h[data-n='1'] { font-size: 25px; font-weight: 760; letter-spacing: -0.045em; }
    .h[data-n='2'] { font-size: 19px; }
    ul, ol { padding-left: 1.6em; }
    ul { list-style: disc; } ol { list-style: decimal; }
    li::marker { color: var(--fg-3); }
    li ul, li ol { margin-bottom: 0.3em; }
    .is-box { list-style: none; position: relative; }
    .tick { position: absolute; left: -2.3em; font-size: 12px; line-height: 2; color: var(--fg-3); }
    blockquote { padding-left: 16px; border-left: 2px solid var(--accent); color: var(--fg-2); }
    code { padding: 2px 5px; border-radius: 4px; background: var(--fill); font: 0.88em var(--font-mono); }
    py-code { border: 1px solid var(--rule); border-radius: var(--r-ui); overflow: hidden; }
    hr { height: 1px; margin: 2em 0; border: 0; background: var(--rule-2); }
    .wide { overflow-x: auto; }
    table { border-collapse: collapse; font-size: 13.5px; }
    th, td { padding: 7px 14px 7px 0; border-bottom: 1px solid var(--rule); text-align: left; vertical-align: top; }
    th { font-weight: 600; }
  `,
})
export class Markdown {
  readonly text = input.required<string>();
  protected readonly tree = computed(() => markdown(this.text()));
  protected readonly lang = languageOf;
}

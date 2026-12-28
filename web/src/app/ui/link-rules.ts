import { Component, computed, inject, input, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { LinkRulesInput, ShareLink } from '../core/api';
import { dayOf, endOfDay, inDays, today } from '../core/dates';
import { I18n } from '../core/i18n';
import { MIN_SHARE_PASSWORD, makePassword } from '../core/password';
import { Copy } from './copy';
import { Info } from './info';

/** The rules of a link while someone edits them. null means the rule is off. */
export class RuleForm {
  readonly password = signal<string | null>(null);
  /** There is a password already, an empty field leaves it alone. */
  readonly keepPassword = signal(false);
  readonly expires = signal<string | null>(null);
  readonly limit = signal<number | null>(null);
  readonly valid = computed(
    () => (this.password() === null || (this.password() === '' && this.keepPassword()) || this.password()!.length >= MIN_SHARE_PASSWORD) && this.expires() !== '' && (this.limit() === null || this.limit()! >= 1),
  );

  from(l: Pick<ShareLink, 'hasPassword' | 'expiresAt' | 'maxDownloads'>): void {
    this.password.set(l.hasPassword ? '' : null);
    this.keepPassword.set(l.hasPassword);
    this.expires.set(l.expiresAt ? dayOf(l.expiresAt) : null);
    this.limit.set(l.maxDownloads);
  }

  /** What to send. before: the state of a link that is there already. */
  toInput(before?: Pick<ShareLink, 'expiresAt'>): LinkRulesInput {
    const rules: LinkRulesInput = {};
    if (before || this.limit()) rules.maxDownloads = this.limit() ?? 0;
    // Unchanged days keep their exact second.
    if ((before?.expiresAt ? dayOf(before.expiresAt) : null) !== this.expires()) rules.expiresAt = this.expires() ? endOfDay(this.expires()!) : 0;
    if (this.password()) rules.password = this.password()!;
    else if (before && this.password() === null) rules.password = '';
    return rules;
  }
}

/** Password, date and number, each with a switch. */
@Component({
  selector: 'py-link-rules',
  imports: [Copy, FormsModule, Info],
  template: `
    @let t = i18n.t();
    @let f = form();
    <div class="rule">
      <label><span>{{ t.share.password }}<py-info tip="linkPassword" /></span><input type="checkbox" role="switch" class="switch" [checked]="f.password() !== null" (change)="f.password.set(f.password() === null ? (f.keepPassword() ? '' : makePassword()) : null)" /></label>
      @if (f.password() !== null) {
        <div class="with-button"><input class="input mono" type="text" name="password" autocomplete="off" spellcheck="false" [attr.aria-label]="f.keepPassword() ? t.share.passwordNew : t.share.password" [placeholder]="f.keepPassword() ? t.share.passwordNew : ''" [ngModel]="f.password()" (ngModelChange)="f.password.set($event)" />@if (f.password(); as word) {<py-copy class="copy" [text]="word" />}<button type="button" class="btn btn-outline" (click)="f.password.set(makePassword())">{{ t.share.passwordMake }}</button></div>
        <p class="hint">{{ f.keepPassword() ? t.share.passwordSet : t.share.passwordHint }}</p>
      }
    </div>
    <div class="rule">
      <label><span>{{ t.share.expires }}<py-info tip="linkExpires" /></span><input type="checkbox" role="switch" class="switch" [checked]="f.expires() !== null" (change)="f.expires.set(f.expires() === null ? inDays(14) : null)" /></label>
      @if (f.expires() !== null) {
        <input class="input short" type="date" name="expires" [min]="today" [attr.aria-label]="t.share.expires" [ngModel]="f.expires()" (ngModelChange)="f.expires.set($event)" />
        <p class="hint">{{ t.share.expiresHint }}</p>
      }
    </div>
    @if (!request()) {
      <div class="rule">
        <label><span>{{ t.share.limit }}<py-info tip="linkLimit" /></span><input type="checkbox" role="switch" class="switch" [checked]="f.limit() !== null" (change)="f.limit.set(f.limit() === null ? 10 : null)" /></label>
        @if (f.limit() !== null) {
          <input class="input short" type="number" name="limit" min="1" step="1" inputmode="numeric" [attr.aria-label]="t.share.limit" [ngModel]="f.limit()" (ngModelChange)="f.limit.set($event ?? 0)" />
          <p class="hint">{{ t.share.limitHint }}</p>
        }
      </div>
    }
  `,
  styles: `
    :host { display: block; }
    .rule { padding: 12px 0; border-bottom: 1px solid var(--rule); }
    .rule:last-child { border: 0; padding-bottom: 0; }
    label { display: flex; align-items: center; justify-content: space-between; gap: 16px; min-height: 24px; font-size: 13.5px; cursor: pointer; }
    .input { margin-top: 10px; }
    .hint { margin-top: 6px; }
    .short { width: 180px; }
    .copy { align-self: center; margin: 0 -4px; }
    @media (max-width: 720px), (pointer: coarse) { .rule { padding: 4px 0; } label { min-height: 44px; } .input { margin-top: 4px; } .hint { margin-bottom: 8px; } }
  `,
})
export class LinkRules {
  readonly form = input.required<RuleForm>();
  /** Nobody downloads from a request, so there is nothing to limit. */
  readonly request = input(false);
  protected readonly i18n = inject(I18n);
  protected readonly today = today();
  protected readonly inDays = inDays;
  protected readonly makePassword = makePassword;
}

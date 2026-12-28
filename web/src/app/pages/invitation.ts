import { Component, DestroyRef, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { Api } from '../core/api';
import { I18n } from '../core/i18n';
import { PLATFORM_NAMES, ownPlatform } from '../core/platform';
import { Session, cancelled } from '../core/session';
import { Icon } from '../ui/icon';
import { Mark } from '../ui/mark';
import { Prefs } from '../ui/prefs';

interface Invited {
  name: string;
  role: 'member' | 'reader';
  quota: number;
  /** The account was in use before, this replaces the old way in. */
  again: boolean;
}

/** Opened through the one-time link of an invitation. The code is behind the #, so it is never sent as an address. */
@Component({
  selector: 'py-invitation',
  imports: [FormsModule, Icon, Mark, Prefs, RouterLink],
  template: `
    @let t = i18n.t().invitation;
    <div class="centre">
      <header><a class="brand" routerLink="/"><py-mark />Parcelyard</a><py-prefs /></header>
      <main>
        @if (invited(); as x) {
          <h1>{{ x.again ? t.again(x.name) : t.title(x.name) }}</h1>
          <p class="soft">{{ x.again ? t.againText : t.text }}</p>
          <dl class="mono">
            <div><dt>{{ i18n.t().signIn.name }}</dt><dd>{{ x.name }}</dd></div>
            <div><dt>{{ i18n.t().users.role }}</dt><dd>{{ i18n.t().users.roles[x.role] }}</dd></div>
            <div><dt>{{ i18n.t().users.quota }}</dt><dd>{{ i18n.size(x.quota) }}</dd></div>
          </dl>
          @if (passkeysWork) {
            <button type="button" class="btn btn-primary btn-block" [disabled]="busy()" (click)="passkey()"><py-icon name="key" />{{ t.passkey }}</button>
            <p class="hint">{{ t.passkeyText }}</p>
            <p class="or">{{ i18n.t().signIn.or }}</p>
          }
          <form (ngSubmit)="submit()">
            <input type="text" name="username" [value]="x.name" autocomplete="username" hidden />
            <label class="field">
              <span class="label">{{ i18n.t().setup.password }}</span>
              <input class="input" type="password" name="password" autocomplete="new-password" minlength="14" required [(ngModel)]="password" />
              <span class="hint">{{ i18n.t().setup.passwordHint }}</span>
            </label>
            <button class="btn btn-block" [class.btn-primary]="!passkeysWork" [class.btn-outline]="passkeysWork" [disabled]="busy() || password().length < 14">{{ i18n.t().setup.submit }}</button>
          </form>
        } @else if (error()) {
          <h1>{{ t.bad }}</h1>
        }
        <div role="alert">
          @if (error()) {
            <p class="note" data-tone="error">{{ error() }}</p>
          }
        </div>
      </main>
    </div>
  `,
  styles: `
    header { display: flex; align-items: center; justify-content: space-between; }
    dl { display: grid; gap: 7px; margin: 22px 0 24px; padding: 14px 16px; border: 1px solid var(--rule); border-radius: var(--r-ui); background: var(--bg-3); font-size: 12.5px; }
    dl > div { display: flex; justify-content: space-between; gap: 16px; }
    dt { color: var(--fg-3); }
    dd { font-weight: 600; text-align: right; }
    .btn + .hint { margin-top: 10px; }
    form .btn { margin-top: 16px; }
    .or { display: flex; align-items: center; gap: 14px; margin: 18px 0; font-size: 13px; color: var(--fg-3); &::before, &::after { content: ''; flex: 1; height: 1px; background: var(--rule); } }
    [role='alert'] { margin-top: 16px; }
  `,
})
export class Invitation {
  protected readonly i18n = inject(I18n);
  protected readonly passkeysWork = Session.passkeysWork;
  protected readonly invited = signal<Invited | null>(null);
  protected readonly password = signal('');
  protected readonly error = signal('');
  protected readonly busy = signal(false);
  private readonly code = location.hash.slice(1);
  private readonly api = inject(Api);
  private readonly session = inject(Session);

  constructor() {
    const again = () => location.reload(); // another link in the same tab
    addEventListener('hashchange', again);
    inject(DestroyRef).onDestroy(() => removeEventListener('hashchange', again));
    this.api.post<Invited>('/invite', { code: this.code }).then(
      (x) => this.invited.set(x),
      (err) => this.error.set(this.i18n.error(err)),
    );
  }

  protected submit(): Promise<void> {
    return this.attempt(() => this.api.post('/invite/accept', { code: this.code, password: this.password() }));
  }
  protected passkey(): Promise<void> {
    return this.attempt(() => this.session.acceptWithPasskey(this.code, PLATFORM_NAMES[ownPlatform()] || 'Passkey'));
  }

  private async attempt(how: () => Promise<void>): Promise<void> {
    this.busy.set(true);
    this.error.set('');
    try {
      await how();
      Session.enter('/admin');
    } catch (err) {
      if (!cancelled(err)) this.error.set(this.i18n.error(err));
      this.busy.set(false);
    }
  }
}

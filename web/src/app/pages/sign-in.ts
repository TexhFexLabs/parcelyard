import { Component, inject, input, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { Api } from '../core/api';
import { I18n } from '../core/i18n';
import { Session, Status, cancelled } from '../core/session';
import { Icon } from '../ui/icon';
import { Mark } from '../ui/mark';
import { Prefs } from '../ui/prefs';

@Component({
  selector: 'py-sign-in',
  imports: [FormsModule, Icon, Mark, Prefs, RouterLink],
  template: `
    @let t = i18n.t().signIn;
    <div class="centre">
      <header><a class="brand" routerLink="/"><py-mark />Parcelyard</a><py-prefs /></header>
      <main>
        <h1>{{ t.title }}</h1>
        @if (status(); as s) {
          @if (!s.ready) {
            <p class="soft">{{ t.notReady }}</p>
            <p class="code command"><code>docker compose exec parcelyard parcelyard setup</code></p>
          } @else {
            @if (passkeysWork) {
              <button type="button" class="btn btn-block" [class.btn-primary]="s.passkeys" [class.btn-outline]="!s.passkeys" [disabled]="busy()" (click)="passkey()"><py-icon name="key" />{{ t.passkey }}</button>
              <p class="or">{{ t.or }}</p>
            }
            <form (ngSubmit)="submit()">
              <label class="field">
                <span class="label">{{ t.name }}<small>{{ t.nameHint }}</small></span>
                <input class="input" name="username" autocomplete="username" autocapitalize="none" spellcheck="false" maxlength="40" [(ngModel)]="name" />
              </label>
              <label class="field">
                <span class="label">{{ t.password }}</span>
                <input class="input" type="password" name="password" autocomplete="current-password" required [(ngModel)]="password" [attr.aria-invalid]="!!error()" aria-describedby="problem" />
              </label>
              <button class="btn btn-block" [class.btn-primary]="!s.passkeys || !passkeysWork" [class.btn-outline]="s.passkeys && passkeysWork" [disabled]="busy()">{{ t.submit }}</button>
            </form>
          }
        }
        <div id="problem" role="alert">
          @if (error()) {
            <p class="note" data-tone="error">{{ error() }}</p>
          }
        </div>
      </main>
    </div>
  `,
  styles: `
    header { display: flex; align-items: center; justify-content: space-between; }
    main > h1 { margin-bottom: 22px; }
    form .btn { margin-top: 16px; }
    .or { display: flex; align-items: center; gap: 14px; margin: 18px 0; font-size: 13px; color: var(--fg-3); &::before, &::after { content: ''; flex: 1; height: 1px; background: var(--rule); } }
    .command { margin-top: 16px; }
    #problem { margin-top: 16px; }
  `,
})
export class SignIn {
  readonly next = input<string>();
  protected readonly i18n = inject(I18n);
  protected readonly passkeysWork = Session.passkeysWork;
  protected readonly status = signal<Status | null>(null);
  protected readonly name = signal('');
  protected readonly password = signal('');
  protected readonly error = signal('');
  protected readonly busy = signal(false);
  private readonly api = inject(Api);
  private readonly session = inject(Session);
  private readonly router = inject(Router);

  constructor() {
    this.session.status().then(
      (s) => (s.signedIn ? void this.router.navigateByUrl(this.target()) : this.status.set(s)),
      (err) => this.error.set(this.i18n.error(err)),
    );
  }

  protected async submit(): Promise<void> {
    if (this.password()) await this.attempt(() => this.api.post('/login', { name: this.name(), password: this.password() }));
  }
  protected passkey(): Promise<void> {
    return this.attempt(() => this.session.signInWithPasskey());
  }

  private async attempt(how: () => Promise<void>): Promise<void> {
    this.busy.set(true);
    this.error.set('');
    try {
      await how();
      Session.enter(this.target());
    } catch (err) {
      if (!cancelled(err)) this.error.set(this.i18n.error(err));
    } finally {
      this.busy.set(false);
    }
  }

  private target(): string {
    const to = this.next();
    return to?.startsWith('/admin/') ? to : '/admin';
  }
}

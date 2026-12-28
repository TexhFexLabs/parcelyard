import { Component, DestroyRef, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { Api } from '../core/api';
import { I18n } from '../core/i18n';
import { Mark } from '../ui/mark';
import { Prefs } from '../ui/prefs';

/** Opened through the one-time link of "parcelyard setup". The code is behind the #, so it is never sent as an address. */
@Component({
  selector: 'py-setup',
  imports: [FormsModule, Mark, Prefs, RouterLink],
  template: `
    @let t = i18n.t().setup;
    <div class="centre">
      <header><a class="brand" routerLink="/"><py-mark />Parcelyard</a><py-prefs /></header>
      <main>
        <h1>{{ t.title }}</h1>
        <p class="soft">{{ t.text }}</p>
        <form (ngSubmit)="submit()">
          <input type="text" name="username" value="parcelyard" autocomplete="username" hidden />
          @if (!linked) {
            <label class="field">
              <span class="label">{{ t.code }}</span>
              <input class="input mono" name="code" autocomplete="off" spellcheck="false" required [(ngModel)]="code" />
              <span class="hint">{{ t.codeHint }}</span>
            </label>
          }
          <label class="field">
            <span class="label">{{ t.password }}</span>
            <input class="input" type="password" name="password" autocomplete="new-password" minlength="14" required [(ngModel)]="password" />
            <span class="hint">{{ t.passwordHint }}</span>
          </label>
          <button class="btn btn-primary btn-block" [disabled]="busy() || !code() || password().length < 14">{{ t.submit }}</button>
        </form>
        <div role="alert">
          @if (error()) {
            <p class="note" data-tone="error">{{ error() }}</p>
          }
        </div>
      </main>
    </div>
  `,
  styles: `header { display: flex; align-items: center; justify-content: space-between; } form { margin: 26px 0 16px; } .btn-block { margin-top: 20px; }`,
})
export class Setup {
  protected readonly i18n = inject(I18n);
  protected readonly code = signal(location.hash.slice(1));
  protected linked = this.code() !== '';
  protected readonly password = signal('');
  protected readonly error = signal('');
  protected readonly busy = signal(false);
  private readonly api = inject(Api);
  private readonly router = inject(Router);

  constructor() {
    // A new link opened in the same tab only changes what is behind the #, and the page stays.
    const changed = () => {
      this.linked = location.hash.length > 1;
      this.code.set(location.hash.slice(1));
      this.error.set('');
    };
    addEventListener('hashchange', changed);
    inject(DestroyRef).onDestroy(() => removeEventListener('hashchange', changed));
  }

  protected async submit(): Promise<void> {
    this.busy.set(true);
    this.error.set('');
    try {
      await this.api.post('/setup', { code: this.code().trim(), password: this.password() });
      await this.router.navigateByUrl('/admin');
    } catch (err) {
      this.error.set(this.i18n.error(err));
    } finally {
      this.busy.set(false);
    }
  }
}

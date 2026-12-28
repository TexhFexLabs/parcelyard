import { Component, OnInit, computed, inject, input, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Api, Platform } from '../core/api';
import { I18n } from '../core/i18n';
import { PLATFORM_NAMES, ownPlatform } from '../core/platform';
import { Copy } from '../ui/copy';
import { Loading } from '../ui/loading';
import { Mark } from '../ui/mark';
import { Prefs } from '../ui/prefs';

/** Where the link for a new device leads. It hands out the certificate and says how to install it here. */
@Component({
  selector: 'py-device',
  imports: [Copy, FormsModule, Loading, Mark, Prefs],
  template: `
    @let t = i18n.t().device;
    <div class="centre">
      <header><span class="brand"><py-mark />Parcelyard</span><py-prefs /></header>
      <main>
        @if (gone()) {
          <h1>{{ t.bad }}</h1>
          <p class="soft">{{ t.badText }}</p>
        } @else if (device(); as d) {
          <h1>{{ t.title(d.name) }}</h1>
          @if (d.kind === 'cli') {
            <p class="soft">{{ t.cli }}</p>
            <div class="code"><code>parcelyard device {{ here }}</code><py-copy [text]="'parcelyard device ' + here" /></div>
          } @else if (open(); as o) {
            <div class="field system"><label class="label" for="system">{{ t.system }}</label>
              <select class="input" id="system" (change)="system.set($any($event.target).value)">
                @for (s of systems; track s) {<option [value]="s" [selected]="s === system()">{{ s === 'ios' ? i18n.t().devices.kinds['iphone'] : names[s] }}</option>}
              </select>
            </div>
            @if (system() === 'ios' && !safari) {<p class="note" data-tone="warn">{{ t.safari }}</p>}
            <a class="btn btn-primary btn-block" [href]="file()" download>{{ t.load }}</a>
            <div class="field"><span class="label">{{ t.copyPassword }}</span><div class="code"><code class="pass">{{ o.password }}</code><py-copy [text]="o.password" /></div></div>
            <h2>{{ t.then }}</h2>
            <ol>
              @for (step of t.todo[system()]; track step[0]) {<li><b>{{ step[0] }}</b><small>{{ step[1] }}</small></li>}
              <li><b>{{ t.test }}</b><small>{{ t.testText }}</small></li>
            </ol>
            <a class="btn btn-outline btn-block" [href]="o.test" target="_blank" rel="noopener">{{ t.test }}</a>
            @if (system() === 'mac') {<p class="hint other"><a [href]="base() + '/p12'" download>{{ t.otherFile }}</a></p>}
          } @else {
            <p class="soft">{{ t.text }}</p>
            <form (ngSubmit)="submit()">
              <label class="field"><span class="label">{{ t.password }}</span><input class="input pass" name="code" autocomplete="off" autocapitalize="none" autocorrect="off" spellcheck="false" required [(ngModel)]="password" /></label>
              <button class="btn btn-primary btn-block" [disabled]="busy() || !password().trim()">{{ t.submit }}</button>
            </form>
          }
          <div role="alert">@if (error()) {<p class="note" data-tone="error">{{ error() }}</p>}</div>
        } @else {
          <py-loading />
        }
      </main>
    </div>
  `,
  styles: `
    header { display: flex; align-items: center; justify-content: space-between; }
    form { margin: 26px 0 16px; display: grid; gap: 18px; }
    .btn-block { min-height: 44px; }
    .system { margin: 22px 0 14px; }
    .btn-block + .field { margin-top: 18px; }
    .note { margin-bottom: 14px; }
    .code { margin-top: 2px; } p + .code { margin-top: 18px; }
    .pass { font: 600 16px var(--font-mono) !important; letter-spacing: 0.04em; }
    h2 { margin: 30px 0 14px; }
    ol { counter-reset: n; display: grid; gap: 16px; margin-bottom: 22px; }
    li { position: relative; padding-left: 38px; counter-increment: n; &::before { content: counter(n); position: absolute; left: 0; top: 1px; display: grid; place-items: center; width: 24px; height: 24px; border: 1.5px solid var(--rule-2); border-radius: var(--r-ui); font: 600 12px/1 var(--font-mono); } b { font-weight: 600; } small { display: block; font-size: 13.5px; line-height: 1.5; color: var(--fg-2); } }
    .other { margin-top: 14px; text-align: center; }
  `,
})
export class DevicePage implements OnInit {
  readonly token = input.required<string>();
  protected readonly i18n = inject(I18n);
  protected readonly names = PLATFORM_NAMES;
  protected readonly systems: Platform[] = ['ios', 'android', 'mac', 'windows', 'linux'];
  protected readonly here = location.href;
  // Other browsers on the iPhone name themselves in front of "Safari".
  protected readonly safari = !/CriOS|FxiOS|EdgiOS|DuckDuckGo|OPT\//.test(navigator.userAgent);
  protected readonly system = signal<Platform>('ios');
  protected readonly device = signal<{ name: string; kind: string } | null>(null);
  protected readonly open = signal<{ ticket: string; password: string; test: string } | null>(null);
  protected readonly gone = signal(false);
  protected readonly password = signal('');
  protected readonly error = signal('');
  protected readonly busy = signal(false);
  protected readonly base = computed(() => `/api/device/${encodeURIComponent(this.token())}/${encodeURIComponent(this.open()?.ticket ?? '')}`);
  protected readonly file = computed(() => this.base() + (this.system() === 'ios' || this.system() === 'mac' ? '/profile' : '/p12'));
  private readonly api = inject(Api);

  async ngOnInit(): Promise<void> {
    try {
      const d = await this.api.call<{ name: string; kind: string }>('GET', `/api/device/${encodeURIComponent(this.token())}`);
      this.system.set(ownPlatform() || ({ iphone: 'ios', android: 'android', mac: 'mac', windows: 'windows', linux: 'linux' } as Record<string, Platform>)[d.kind] || 'linux');
      this.device.set(d);
    } catch {
      this.gone.set(true);
    }
  }

  protected async submit(): Promise<void> {
    this.busy.set(true);
    this.error.set('');
    try {
      this.open.set(await this.api.call('POST', `/api/device/${encodeURIComponent(this.token())}`, { password: this.password() }));
    } catch (err) {
      if ((err as { status?: number }).status === 404) this.gone.set(true);
      else this.error.set(this.i18n.error(err));
    } finally {
      this.busy.set(false);
    }
  }
}

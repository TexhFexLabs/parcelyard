import { Component, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Api } from '../core/api';
import { Connections } from '../core/connection';
import { I18n } from '../core/i18n';
import { Copy } from '../ui/copy';
import { Dialog } from '../ui/dialog';

interface WipeData {
  host: string;
  files: number;
  bytes: number;
  shares: number;
  accounts: number;
  r2: number;
  r2Bytes: number;
  r2Off: boolean;
  problem: string;
}

/** Starting over and uninstalling, folded in at the very end of the settings. While the server deletes, nothing else of it
 *  answers. That is why this page stays and asks until it is through. */
@Component({
  selector: 'py-wipe',
  imports: [Copy, Dialog, FormsModule],
  template: `
    @let t = i18n.t();
    <details class="box" (toggle)="look($any($event.target).open)">
      <summary>{{ t.wipe.title }}</summary>
      <div class="inside">
        <p class="soft">{{ t.wipe.text }}</p>
        @if (data()?.problem) {
          <p class="note" data-tone="error">{{ t.wipe.problem }}</p>
        }
        @if (data()?.r2Off) {
          <p class="note" data-tone="warn">{{ t.wipe.r2Off }}</p>
        }
      </div>
      <ul>
        @for (m of modes; track m) {
          <li>
            <div><b>{{ t.wipe[m] }}</b><small>{{ m === 'reset' ? t.wipe.resetText : t.wipe.uninstallText }}</small></div>
            <button type="button" class="btn btn-outline btn-sm" [disabled]="!data() || data()!.r2Off" (click)="open(m)">{{ t.wipe[m] }}</button>
          </li>
        }
      </ul>
    </details>

    @if (mode(); as m) {
      @if (data(); as d) {
        <py-dialog #box [heading]="t.wipe[m]" (closed)="mode.set(null)">
          <form id="wipe-form" (ngSubmit)="submit()">
            <p>{{ t.wipe.what }}</p>
            <ul class="gone">
              <li>{{ t.wipe.files(d.files, i18n.size(d.bytes)) }}</li>
              @if (d.r2) {<li>{{ t.wipe.r2(d.r2, i18n.size(d.r2Bytes)) }}</li>}
              @if (d.shares) {<li>{{ t.wipe.shares(d.shares) }}</li>}
              @if (d.accounts) {<li>{{ t.wipe.accounts(d.accounts) }}</li>}
              <li>{{ t.wipe.rest }}</li>
            </ul>
            <p class="soft">{{ t.wipe.keep }}</p>
            @if (connections.now()?.made?.length) {
              <label class="field"><span class="label">{{ t.welcome.token }} <small>{{ t.optional }}</small></span><input class="input mono" type="password" name="cf-token" autocomplete="off" [(ngModel)]="token" /><span class="hint">{{ t.wipe.cloud(connections.now()!.zoneName) }} <a [href]="connections.now()!.token.linkDevices" target="_blank" rel="noopener">{{ t.welcome.tokenOpen }}</a></span></label>
            }
            <label class="field"><span class="label">{{ t.wipe.confirm(d.host) }}</span><input class="input" name="confirm" autocomplete="off" autocapitalize="none" spellcheck="false" required [(ngModel)]="typed" /></label>
            <input type="text" name="username" value="parcelyard" autocomplete="username" hidden />
            <label class="field"><span class="label">{{ t.wipe.password }}</span><input class="input" type="password" name="password" autocomplete="current-password" required [(ngModel)]="password" /></label>
            <div role="alert">
              @if (error()) {<p class="note" data-tone="error">{{ error() }}</p>}
            </div>
          </form>
          <ng-container actions>
            <button type="button" class="btn btn-ghost" (click)="box.close()">{{ t.cancel }}</button>
            <button form="wipe-form" class="btn btn-danger" [disabled]="busy() || !ready()">{{ t.wipe[m] }}</button>
          </ng-container>
        </py-dialog>
      }
    }

    @if (phase(); as p) {
      <div class="screen">
        <div role="status">
          <h1>{{ p === 'removed' ? t.wipe.removed : t.wipe.running }}</h1>
          @if (p === 'removed') {
            <p>{{ t.wipe.removedText }}</p>
            <div class="code"><code>{{ command }}</code><py-copy [text]="command" /></div>
            <p class="soft">{{ t.wipe.outside }}</p>
          } @else {
            <p class="mono">{{ step() }}</p>
            <p class="soft">{{ t.wipe.wait }}</p>
          }
        </div>
      </div>
    }
  `,
  styles: `
    :host { display: block; margin-top: 48px; }
    summary { display: flex; align-items: center; justify-content: space-between; min-height: 58px; padding: 0 24px; font: 700 15px var(--font-mono); letter-spacing: -0.03em; color: var(--fg-2); cursor: pointer; list-style: none; &::-webkit-details-marker { display: none; }
      &::after { content: ''; width: 8px; height: 8px; border: solid; border-width: 0 1.5px 1.5px 0; transform: translateY(-2px) rotate(45deg); transition: transform var(--dur-1); } }
    [open] > summary { color: var(--fg); &::after { transform: translateY(2px) rotate(225deg); } }
    .inside { padding: 0 24px 18px; font-size: 13.5px; max-width: 64ch; .note { margin-top: 12px; } }
    details > ul > li { display: flex; align-items: center; justify-content: space-between; gap: 16px; min-height: 62px; padding: 10px 14px 10px 24px; border-top: 1px solid var(--rule); font-size: 13.5px; b { display: block; font-weight: 550; } small { font-size: 12.5px; color: var(--fg-2); } .btn { flex: none; } }
    form { display: grid; gap: 14px; }
    .gone { display: grid; gap: 6px; list-style: disc; padding-left: 20px; }
    .screen { position: fixed; inset: 0; z-index: 100; display: grid; place-items: center; padding: 24px; background: var(--bg); > div { width: min(520px, 100%); display: grid; gap: 14px; } }
    @media (max-width: 600px) { summary, .inside, details > ul > li { padding-inline: 16px; } details > ul > li { flex-wrap: wrap; } }
  `,
})
export class Wipe {
  protected readonly i18n = inject(I18n);
  protected readonly modes = ['reset', 'uninstall'] as const;
  protected readonly command = './deploy/uninstall.sh';
  protected readonly data = signal<WipeData | null>(null);
  protected readonly mode = signal<'reset' | 'uninstall' | null>(null);
  protected readonly typed = signal('');
  protected readonly password = signal('');
  protected readonly error = signal('');
  protected readonly busy = signal(false);
  protected readonly phase = signal<'running' | 'removed' | null>(null);
  protected readonly step = signal('');
  protected readonly ready = computed(() => this.typed().trim().toLowerCase() === this.data()?.host.toLowerCase() && !!this.password());
  protected readonly token = signal('');
  protected readonly connections = inject(Connections);
  private readonly api = inject(Api);

  protected async look(open = true): Promise<void> {
    if (!open) return;
    try {
      this.data.set(await this.api.get<WipeData>('/wipe'));
    } catch {
      this.data.set(null); // then the buttons stay off
    }
  }

  protected open(m: 'reset' | 'uninstall'): void {
    for (const field of [this.typed, this.password, this.token, this.error]) field.set('');
    this.mode.set(m);
  }

  protected async submit(): Promise<void> {
    if (!this.ready() || this.busy()) return;
    this.busy.set(true);
    this.error.set('');
    try {
      let confirm = this.typed();
      if (this.token()) {
        await this.connections.clean(this.token(), this.password());
        this.token.set('');
        // Without its address at Cloudflare the server has another name. The person has confirmed the one before.
        const now = await this.api.get<WipeData>('/wipe');
        this.data.set(now);
        this.typed.set((confirm = now.host));
      }
      const { url } = await this.api.post<{ url?: string }>('/wipe', { mode: this.mode(), confirm, password: this.password() });
      this.mode.set(null);
      this.password.set('');
      this.phase.set('running');
      await this.follow(url);
    } catch (err) {
      this.error.set(this.i18n.error(err));
    } finally {
      this.busy.set(false);
    }
  }

  /** Asks until the server is through: gone, empty, or back as it was because R2 could not be emptied. */
  private async follow(url?: string): Promise<void> {
    for (let stopped = false; ; ) {
      await new Promise((r) => setTimeout(r, 700));
      let res: Response;
      try {
        res = await fetch('/api/admin/status', { cache: 'no-store' });
      } catch {
        stopped = true; // between two servers nobody answers
        continue;
      }
      if (res.status === 410) return this.phase.set('removed');
      if (res.status === 503) {
        stopped = true;
        const { step } = (await res.json().catch(() => ({}))) as { step?: { what: string; gone: number } };
        this.step.set(step?.what ? (this.i18n.t().wipe.steps[step.what]?.(step.gone) ?? '') : '');
        continue;
      }
      if (!res.ok) continue;
      const { ready } = (await res.json()) as { ready: boolean };
      if (!ready && url) return location.assign(url);
      if (ready && stopped) {
        this.phase.set(null);
        return this.look();
      }
    }
  }
}

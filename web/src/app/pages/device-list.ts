import { Component, DestroyRef, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Api } from '../core/api';
import { Connections } from '../core/connection';
import { I18n } from '../core/i18n';
import { ownPlatform } from '../core/platform';
import { Toasts } from '../core/toasts';
import { Choices } from '../ui/choices';
import { Confirm } from '../ui/confirm';
import { Copy } from '../ui/copy';
import { Dialog } from '../ui/dialog';
import { Qr } from '../ui/qr';

interface Device {
  id: string;
  name: string;
  kind: string;
  createdAt: number;
  /** A day, empty: never. */
  seen: string;
  state: 'waiting' | 'ready' | 'blocked';
  current: boolean;
}
interface Handover {
  device: Device;
  url: string;
  password: string;
}

/** The approved devices, and a link for every new one. */
@Component({
  selector: 'py-device-list',
  imports: [Choices, Copy, Dialog, FormsModule, Qr],
  template: `
    @let t = i18n.t();
    @let d = t.devices;
    @if (data(); as x) {
      <section class="box">
        @if (x.devices.length) {
          <ul>
            @for (v of x.devices; track v.id) {
              <li>
                <div><b>{{ v.name }}</b><small>{{ d.kinds[v.kind] }}@if (v.current) {, {{ d.current }}} @else if (v.seen) {, {{ d.seen(i18n.day(day(v.seen))) }}}</small></div>
                <span class="state" [attr.data-state]="v.state === 'ready' ? 'open' : v.state === 'blocked' ? 'locked' : 'expired'">{{ d.states[v.state] }}</span>
                <span class="end">
                  @if (v.state === 'waiting') {<button type="button" class="btn btn-outline btn-sm" (click)="show(v)">{{ d.showLink }}</button>}
                  @if (!v.current) {
                    @if (v.state === 'ready') {<button type="button" class="btn btn-ghost btn-sm" (click)="block(v)">{{ d.block }}</button>}
                    @else {<button type="button" class="btn btn-ghost btn-sm" (click)="drop(v)">{{ t.remove }}</button>}
                  }
                </span>
              </li>
            }
          </ul>
        } @else {
          <div class="empty"><h2>{{ d.empty }}</h2><p>{{ d.emptyText }}</p></div>
        }
        <footer>
          <span class="soft">@if (x.cloudflare) {{{ d.stock(x.stock) }}}</span>
          @if (x.cloudflare && x.stock < 3) {<button type="button" class="btn btn-outline" (click)="open('refill')">{{ d.refill }}</button>}
          @if (!x.cloudflare || x.stock) {<button type="button" class="btn btn-primary" (click)="open('add')">{{ d.add }}</button>}
        </footer>
      </section>
      <p class="hint">{{ connections.now()?.homeClosed ? d.lostClosed : d.lost }}</p>
    }

    @if (dialog(); as which) {
      <py-dialog #box [heading]="which === 'refill' ? d.refill : which === 'add' ? d.add : ready() ? d.arrived(handover()!.device.name) : d.ready(handover()!.device.name)" (closed)="close()">
        @if (which === 'link') {
          @let h = handover()!;
          <p class="soft">{{ h.device.kind === 'cli' ? d.readyCli : d.readyText }}</p>
          <div class="hand">
            @if (h.device.kind !== 'cli') {<py-qr [text]="h.url" [label]="d.qrOf(h.device.name)" />}
            <div>
              <span class="label">{{ d.link }}</span>
              <div class="code"><code>{{ h.device.kind === 'cli' ? 'parcelyard device ' + h.url : h.url }}</code><py-copy [text]="h.device.kind === 'cli' ? 'parcelyard device ' + h.url : h.url" /></div>
              <span class="label">{{ d.linkPassword }}</span>
              <div class="code"><code class="pass">{{ h.password }}</code><py-copy [text]="h.password" /></div>
            </div>
          </div>
          <p class="hint">{{ d.facts }}</p>
          <p class="state" role="status" [attr.data-state]="ready() ? 'open' : 'expired'">{{ ready() ? d.arrived(h.device.name) : d.waiting }}</p>
        } @else {
          <form id="device-form" (ngSubmit)="submit(box)">
            @if (which === 'add') {
              <py-choices [grid]="true" [label]="d.kind" [options]="kinds()" [value]="kind()" (valueChange)="pick($event)" />
              <label class="field"><span class="label">{{ d.name }}</span><input class="input" name="name" autocomplete="off" maxlength="60" required [ngModel]="name()" (ngModelChange)="name.set($event); named = true" /></label>
              <input type="text" name="username" value="parcelyard" autocomplete="username" hidden />
              <label class="field"><span class="label">{{ d.password }}</span><input class="input" type="password" name="password" autocomplete="current-password" required [(ngModel)]="password" /><span class="hint">{{ d.passwordText }}</span></label>
            } @else {
              <p class="soft">{{ d.refillText }}</p>
              <label class="field"><span class="label">{{ t.welcome.token }}</span><input class="input mono" type="password" name="cf-token" autocomplete="off" required [(ngModel)]="token" /></label>
            }
            <div role="alert">@if (error()) {<p class="note" data-tone="error">{{ error() }}</p>}</div>
          </form>
        }
        <ng-container actions>
          @if (which === 'link') {
            <button type="button" class="btn btn-primary" (click)="box.close()">{{ d.done }}</button>
          } @else {
            <button type="button" class="btn btn-ghost" (click)="box.close()">{{ t.cancel }}</button>
            <button form="device-form" class="btn btn-primary" [disabled]="busy() || (which === 'add' ? !name().trim() || !password() : !token())">{{ which === 'add' ? d.create : d.refill }}</button>
          }
        </ng-container>
      </py-dialog>
    }
  `,
  styles: `
    :host { display: block; }
    li { display: grid; grid-template-columns: minmax(0, 1fr) auto auto; align-items: center; gap: 6px 16px; min-height: 62px; padding: 10px 14px 10px 24px; font-size: 13.5px; & + & { border-top: 1px solid var(--rule); } b { display: block; font-weight: 550; overflow-wrap: anywhere; } small { font-size: 12.5px; color: var(--fg-2); } }
    .end { display: flex; justify-content: flex-end; gap: 6px; min-width: 88px; }
    footer { display: flex; align-items: center; justify-content: flex-end; flex-wrap: wrap; gap: 10px; padding: 14px 14px 14px 24px; border-top: 1px solid var(--rule); .soft { flex: 1; font-size: 13px; } }
    section + .hint { margin-top: 14px; }
    form { display: grid; gap: 18px; .field { margin: 0; } }
    .hand { display: grid; grid-template-columns: 150px minmax(0, 1fr); gap: 22px; align-items: center; margin: 18px 0; &:not(:has(py-qr)) { grid-template-columns: minmax(0, 1fr); } .code { margin: 4px 0 12px; } .code:last-child { margin-bottom: 0; } }
    .pass { font-size: 15px !important; font-weight: 600; letter-spacing: 0.04em; }
    p.state { margin-top: 16px; }
    @media (max-width: 600px) { li { grid-template-columns: minmax(0, 1fr) auto; padding-inline: 16px; .end { grid-column: 1 / -1; justify-content: flex-start; } } footer { padding-inline: 16px; } .hand { grid-template-columns: minmax(0, 1fr); } py-qr { width: 200px; margin-inline: auto; } }
  `,
})
export class DeviceList {
  protected readonly i18n = inject(I18n);
  protected readonly connections = inject(Connections);
  protected readonly data = signal<{ devices: Device[]; stock: number; cloudflare: boolean } | null>(null);
  protected readonly dialog = signal<'add' | 'refill' | 'link' | null>(null);
  protected readonly handover = signal<Handover | null>(null);
  protected readonly ready = computed(() => this.data()?.devices.some((d) => d.id === this.handover()?.device.id && d.state === 'ready') ?? false);
  protected readonly kinds = computed(() => Object.entries(this.i18n.t().devices.kinds).map(([id, title]) => ({ id, title })));
  protected readonly kind = signal('');
  protected readonly name = signal('');
  protected named = false;
  protected readonly password = signal('');
  protected readonly token = signal('');
  protected readonly error = signal('');
  protected readonly busy = signal(false);
  private readonly api = inject(Api);
  private readonly toasts = inject(Toasts);
  private readonly confirm = inject(Confirm);

  constructor() {
    this.load().catch((err) => this.toasts.fail(err));
    if (!this.connections.now()) this.connections.load().catch(() => {});
    const timer = setInterval(() => {
      if (this.dialog() === 'link' && !this.ready() && !document.hidden) this.load().catch(() => {});
    }, 2500);
    inject(DestroyRef).onDestroy(() => clearInterval(timer));
  }

  protected day(d: string): Date {
    return new Date(d + 'T12:00');
  }

  private async load(): Promise<void> {
    this.data.set(await this.api.get('/devices'));
  }

  protected open(which: 'add' | 'refill'): void {
    for (const field of [this.password, this.token, this.error]) field.set('');
    this.named = false;
    this.pick({ ios: 'iphone', android: 'android', mac: 'mac', windows: 'windows', linux: 'linux', '': 'iphone' }[ownPlatform()]);
    this.dialog.set(which);
  }

  protected close(): void {
    this.dialog.set(null);
    this.handover.set(null);
    this.load().catch(() => {});
  }

  protected pick(kind: string): void {
    this.kind.set(kind);
    if (this.named) return;
    const std = this.i18n.t().devices.names[kind];
    const same = this.data()?.devices.filter((d) => d.name.startsWith(std)).length ?? 0;
    this.name.set(same ? `${std} ${same + 1}` : std);
  }

  protected async submit(box: Dialog): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.error.set('');
    try {
      if (this.dialog() === 'add') {
        this.handover.set(await this.api.post<Handover>('/devices', { name: this.name(), kind: this.kind(), password: this.password() }));
        await this.load();
        this.dialog.set('link');
      } else {
        await this.api.post('/cloudflare/certificates', { token: this.token() });
        const job = await this.connections.follow('', () => {});
        await this.load();
        if (job.state === 'failed') throw new Error(job.error);
        box.close();
      }
    } catch (err) {
      this.error.set(this.i18n.error(err));
    } finally {
      this.password.set('');
      this.token.set('');
      this.busy.set(false);
    }
  }

  protected async show(d: Device): Promise<void> {
    try {
      this.handover.set(await this.api.get<Handover>(`/devices/${d.id}/link`));
      this.dialog.set('link');
    } catch (err) {
      this.toasts.fail(err);
    }
  }

  protected async block(d: Device): Promise<void> {
    const t = this.i18n.t().devices;
    if (await this.confirm.ask({ title: t.blockTitle(d.name), text: t.blockText, action: t.block })) await this.act(() => this.api.post(`/devices/${d.id}/block`));
  }
  protected async drop(d: Device): Promise<void> {
    const t = this.i18n.t();
    if (await this.confirm.ask({ title: t.devices.removeTitle(d.name), text: t.devices.removeText, action: t.remove })) await this.act(() => this.api.delete(`/devices/${d.id}`));
  }
  private async act(what: () => Promise<void>): Promise<void> {
    try {
      await what();
      await this.load();
    } catch (err) {
      this.toasts.fail(err);
    }
  }
}

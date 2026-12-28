import { Component, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { Api } from '../core/api';
import { Connections } from '../core/connection';
import { I18n } from '../core/i18n';
import { Toasts } from '../core/toasts';
import { guarded } from '../core/wish';
import { Dialog } from '../ui/dialog';
import { WayState } from '../ui/way-state';
import { Info } from '../ui/info';

/** In the settings: how the server is reached, what exists at Cloudflare for it, and the limits. */
@Component({
  selector: 'py-connection-box',
  imports: [Dialog, FormsModule, Info, RouterLink, WayState],
  template: `
    @let t = i18n.t();
    @if (connections.now(); as c) {
      <section class="box">
        <header><div><h2>{{ t.connect.title }}<py-info tip="reach" /></h2><p class="soft">{{ t.welcome.ways[c.way][0] }}</p></div><a class="btn btn-outline" routerLink="/admin/welcome">{{ t.connect.change }}</a></header>
        <dl>
          @if (c.way !== 'home') {
            <div><dt>{{ t.connect.shares }}</dt><dd>@if (c.shareHost || c.state.host) {<span class="mono">{{ c.shareHost || c.state.host }}</span><br />}{{ t.welcome.sharings[c.sharing][0] }}</dd></div>
            <div><dt>{{ t.connect.admin }}</dt><dd>@if (c.adminHost) {<span class="mono">{{ c.adminHost }}</span><br />}{{ c.way === 'tailscale' ? t.welcome.onlyTailnet : t.welcome.guards[c.guard][0] }}@if (guarded()) {. <a routerLink="/admin/devices">{{ t.devices.title }}</a>}</dd></div>
          } @else {
            <div><dt>{{ t.connect.shares }}</dt><dd>{{ t.welcome.sharings[c.sharing][0] }}</dd></div>
          }
        </dl>
        @if (c.way !== 'home') {<div class="part"><py-way-state /></div>}
        @if (guarded() && !c.atHome) {
          <label class="part switch-row"><span><b>{{ t.connect.homeClosed }}</b><small>{{ t.connect.homeClosedText }}</small></span><input class="switch" type="checkbox" role="switch" [checked]="c.homeClosed" (click)="$event.preventDefault(); open('home')" /></label>
        }
        @if (c.made.length) {
          <div class="part">
            <b>{{ t.connect.left(c.zoneName) }}<py-info tip="made" /></b>
            <ul>@for (m of made(); track m.kind + m.note) {<li>{{ t.connect.kinds[m.kind] }}@if (m.count > 1) {, {{ m.count }}}@if (m.note) {: <span class="mono">{{ m.note }}</span>}</li>}</ul>
            <button type="button" class="btn btn-outline btn-sm" (click)="open('remove')">{{ t.connect.remove }}</button>
          </div>
        }
      </section>
      <section class="box">
        <header><div><h2>{{ t.connect.limits }}</h2><p class="soft">{{ t.connect.limitsText }}</p></div></header>
        <form class="limits" (ngSubmit)="limits()">
          <label class="field"><span class="label">{{ t.connect.reserve }}<py-info tip="reserve" /></span><input class="input" type="number" name="reserve" min="0.1" step="any" [disabled]="c.fixed.includes('reserve')" [ngModel]="reserve() ?? c.reserveGB" (ngModelChange)="reserve.set($event)" /></label>
          <label class="field"><span class="label">{{ t.connect.uploadDays }}<py-info tip="uploadDays" /></span><input class="input" type="number" name="days" min="1" max="365" step="any" [disabled]="c.fixed.includes('uploadDays')" [ngModel]="days() ?? c.uploadDays" (ngModelChange)="days.set($event)" /></label>
          <button class="btn btn-outline" [disabled]="busy() || (reserve() === null && days() === null)">{{ t.save }}</button>
        </form>
        @if (c.fixed.includes('reserve') || c.fixed.includes('uploadDays')) {<p class="hint fixed">{{ t.connect.fixed }}</p>}
      </section>
    }

    @if (dialog(); as which) {
      <py-dialog #box [heading]="which === 'home' ? t.connect.homeClosed : t.connect.remove" (closed)="dialog.set(null)">
        <form id="connection-form" (ngSubmit)="submit(box)">
          <p class="soft">{{ which === 'home' ? t.connect.homeClosedText : t.connect.removeText }}</p>
          @if (which === 'remove') {
            <label class="field"><span class="label">{{ t.welcome.token }}</span><input class="input mono" type="password" name="cf-token" autocomplete="off" required [(ngModel)]="token" /><span class="hint"><a [href]="connections.now()!.token.linkDevices" target="_blank" rel="noopener">{{ t.welcome.tokenOpen }}</a></span></label>
          }
          <input type="text" name="username" value="parcelyard" autocomplete="username" hidden />
          <label class="field"><span class="label">{{ t.welcome.password }}</span><input class="input" type="password" name="password" autocomplete="current-password" required [(ngModel)]="password" /></label>
          <div role="alert">@if (error()) {<p class="note" data-tone="error">{{ error() }}</p>}</div>
        </form>
        <ng-container actions>
          <button type="button" class="btn btn-ghost" (click)="box.close()">{{ t.cancel }}</button>
          <button form="connection-form" class="btn" [class.btn-danger]="which === 'remove'" [class.btn-primary]="which === 'home'" [disabled]="busy() || !password() || (which === 'remove' && !token())">{{ busy() && which === 'remove' ? t.connect.removing : which === 'home' ? t.save : t.remove }}</button>
        </ng-container>
      </py-dialog>
    }
  `,
  styles: `
    :host { display: block; }
    section { margin-bottom: 24px; }
    header { display: flex; align-items: center; justify-content: space-between; gap: 24px; padding: 20px 24px; p { max-width: 52ch; margin-top: 2px; font-size: 13.5px; } .btn { flex: none; } }
    dl > div { display: grid; grid-template-columns: 130px minmax(0, 1fr); gap: 4px 16px; padding: 14px 24px; border-top: 1px solid var(--rule); font-size: 13.5px; line-height: 1.5; } dt { color: var(--fg-2); } dd { overflow-wrap: anywhere; }
    .part { padding: 18px 24px; border-top: 1px solid var(--rule); font-size: 13.5px; b { font-weight: 550; } ul { display: grid; gap: 4px; margin: 8px 0 14px; color: var(--fg-2); overflow-wrap: anywhere; } }
    .switch-row { display: flex; align-items: center; gap: 18px; cursor: pointer; span { flex: 1; } small { display: block; margin-top: 2px; font-size: 12.5px; line-height: 1.5; color: var(--fg-2); } }
    .limits { display: grid; grid-template-columns: 1fr 1fr auto; align-items: end; gap: 14px; padding: 0 24px 22px; .field { margin: 0; } }
    .fixed { padding: 0 24px 18px; }
    form:not(.limits) { display: grid; gap: 16px; .field { margin: 0; } }
    @media (max-width: 600px) { header { flex-direction: column; align-items: stretch; gap: 14px; padding: 18px 16px; } dl > div { grid-template-columns: minmax(0, 1fr); padding-inline: 16px; } .part, .fixed { padding-inline: 16px; } .limits { grid-template-columns: 1fr 1fr; padding-inline: 16px; .btn { grid-column: 1 / -1; } } }
  `,
})
export class ConnectionBox {
  protected readonly i18n = inject(I18n);
  protected readonly connections = inject(Connections);
  protected readonly dialog = signal<'home' | 'remove' | null>(null);
  protected readonly reserve = signal<number | null>(null);
  protected readonly days = signal<number | null>(null);
  protected readonly token = signal('');
  protected readonly password = signal('');
  protected readonly error = signal('');
  protected readonly busy = signal(false);
  protected readonly guarded = computed(() => {
    const c = this.connections.now();
    return !!c && guarded(c);
  });
  /** Ten certificates are one line. */
  protected readonly made = computed(() => {
    const out: { kind: string; note: string; count: number }[] = [];
    for (const m of this.connections.now()?.made ?? []) {
      const note = m.kind === 'http3' || m.kind === 'certificate' ? '' : m.note;
      const same = out.find((x) => x.kind === m.kind && x.note === note);
      if (same) same.count++;
      else out.push({ kind: m.kind, note, count: 1 });
    }
    return out;
  });
  private readonly api = inject(Api);
  private readonly toasts = inject(Toasts);

  constructor() {
    this.connections.load().catch((err) => this.toasts.fail(err));
  }

  protected open(which: 'home' | 'remove'): void {
    for (const field of [this.token, this.password, this.error]) field.set('');
    this.dialog.set(which);
  }

  protected async limits(): Promise<void> {
    const c = this.connections.now()!;
    this.busy.set(true);
    try {
      await this.connections.change(() => this.api.put('/limits', { reserveGB: this.reserve() ?? c.reserveGB, uploadDays: this.days() ?? c.uploadDays }));
      this.reserve.set(null);
      this.days.set(null);
      this.toasts.show(this.i18n.t().saved);
    } catch (err) {
      this.toasts.fail(err);
    } finally {
      this.busy.set(false);
    }
  }

  protected async submit(box: Dialog): Promise<void> {
    const c = this.connections.now()!;
    this.busy.set(true);
    this.error.set('');
    try {
      if (this.dialog() === 'home') {
        await this.connections.change(() => this.api.put('/connection', { ...this.connections.same(c), homeClosed: !c.homeClosed, password: this.password() }));
        this.toasts.show(this.i18n.t().saved);
      } else {
        await this.connections.clean(this.token(), this.password());
        this.toasts.show(this.i18n.t().connect.removed);
      }
      box.close();
    } catch (err) {
      this.error.set(this.i18n.error(err));
    } finally {
      this.busy.set(false);
    }
  }
}

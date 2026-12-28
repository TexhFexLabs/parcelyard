import { Component, inject, output, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Api } from '../core/api';
import { Connections } from '../core/connection';
import { I18n } from '../core/i18n';
import { Toasts } from '../core/toasts';
import { Confirm } from '../ui/confirm';
import { Dialog } from '../ui/dialog';
import { Info } from '../ui/info';

/** Buttons in the settings that turn Cloudflare R2 on and off. */
@Component({
  selector: 'py-r2-access',
  imports: [Dialog, FormsModule, Info],
  template: `
    @let t = i18n.t();
    @if (connections.now(); as c) {
      @if (c.fixed.includes('r2')) {
        <p class="hint">{{ t.connect.fixed }}</p>
      } @else if (c.sharing === 'private' && !c.r2.set) {
        <p class="hint">{{ t.welcome.privateR2 }}</p>
      } @else {
        <span class="row">
          <button type="button" class="btn btn-outline btn-sm" [disabled]="busy()" (click)="open()">{{ c.r2.set ? t.connect.r2Change : t.connect.r2Setup }}</button>
          @if (c.r2.set) {<button type="button" class="btn btn-ghost btn-sm" [disabled]="busy()" (click)="off()">{{ t.connect.r2Off }}</button>}
        </span>
      }
    }
    @if (dialog()) {
      <py-dialog #box [heading]="t.connect.r2Setup" (closed)="dialog.set(false)">
        <form id="r2-form" (ngSubmit)="submit(box)">
          <p class="soft">{{ t.connect.r2Text }}</p>
          <p><a class="btn btn-outline btn-sm" href="https://dash.cloudflare.com/?to=/:account/r2/overview" target="_blank" rel="noopener">{{ t.connect.r2Open }}</a></p>
          <label class="field"><span class="label">{{ t.connect.endpoint }}<py-info tip="endpoint" /></span><input class="input mono" name="endpoint" autocomplete="off" spellcheck="false" required placeholder="https://….r2.cloudflarestorage.com" [(ngModel)]="endpoint" /></label>
          <label class="field"><span class="label">{{ t.connect.bucket }}</span><input class="input mono" name="bucket" autocomplete="off" autocapitalize="none" spellcheck="false" required [(ngModel)]="bucket" /></label>
          <label class="field"><span class="label">{{ t.connect.keyId }}</span><input class="input mono" name="r2-key" autocomplete="off" autocapitalize="none" spellcheck="false" required [(ngModel)]="keyId" /></label>
          <label class="field"><span class="label">{{ t.connect.secret }}</span><input class="input mono" type="password" name="r2-secret" autocomplete="off" [required]="!kept()" [(ngModel)]="secret" />@if (kept()) {<span class="hint">{{ t.connect.secretKeep }}</span>}</label>
          <div class="two">
            <label class="field"><span class="label">{{ t.connect.maxGB }}<py-info tip="maxGB" /></span><input class="input" type="number" name="max" min="0.1" step="any" required [(ngModel)]="maxGB" /></label>
            <label class="field"><span class="label">{{ t.connect.minMB }}<py-info tip="minMB" /></span><input class="input" type="number" name="min" min="1" step="any" required [(ngModel)]="minMB" /></label>
          </div>
          <div role="alert">@if (error()) {<p class="note" data-tone="error">{{ error() }}</p>}</div>
        </form>
        <ng-container actions>
          <button type="button" class="btn btn-ghost" (click)="box.close()">{{ t.cancel }}</button>
          <button form="r2-form" class="btn btn-primary" [disabled]="busy() || !endpoint() || !bucket() || !keyId() || (!secret() && !kept())">{{ t.save }}</button>
        </ng-container>
      </py-dialog>
    }
  `,
  styles: `:host { display: block; margin-top: 14px; } .row { display: flex; gap: 8px; } form { display: grid; gap: 16px; .field { margin: 0; } } .two { display: grid; grid-template-columns: 1fr 1fr; gap: 14px; align-items: end; }`,
})
export class R2Access {
  readonly changed = output<void>();
  protected readonly i18n = inject(I18n);
  protected readonly connections = inject(Connections);
  protected readonly dialog = signal(false);
  protected readonly kept = signal(false);
  protected readonly endpoint = signal('');
  protected readonly bucket = signal('');
  protected readonly keyId = signal('');
  protected readonly secret = signal('');
  protected readonly maxGB = signal(9);
  protected readonly minMB = signal(50);
  protected readonly error = signal('');
  protected readonly busy = signal(false);
  private readonly api = inject(Api);
  private readonly toasts = inject(Toasts);
  private readonly confirm = inject(Confirm);

  protected open(): void {
    const { r2 } = this.connections.now()!;
    this.kept.set(r2.set);
    this.endpoint.set(r2.endpoint);
    this.bucket.set(r2.bucket);
    this.keyId.set(r2.keyId);
    this.secret.set('');
    this.maxGB.set(r2.maxGB || 9);
    this.minMB.set(r2.set ? r2.minMB : r2.minMB || 50);
    this.error.set('');
    this.dialog.set(true);
  }

  protected async submit(box: Dialog): Promise<void> {
    this.busy.set(true);
    this.error.set('');
    try {
      await this.connections.change(() => this.api.put('/r2', { endpoint: this.endpoint(), bucket: this.bucket(), keyId: this.keyId(), secret: this.secret(), maxGB: this.maxGB(), minMB: this.minMB() }));
      this.toasts.show(this.i18n.t().saved);
      this.changed.emit();
      box.close();
    } catch (err) {
      this.error.set(this.i18n.error(err));
    } finally {
      this.busy.set(false);
    }
  }

  protected async off(): Promise<void> {
    const t = this.i18n.t().connect;
    if (!(await this.confirm.ask({ title: t.r2OffTitle, text: t.r2OffText, action: t.r2Off }))) return;
    this.busy.set(true);
    try {
      await this.connections.change(() => this.api.delete('/r2'));
      this.toasts.show(this.i18n.t().saved);
      this.changed.emit();
    } catch (err) {
      this.toasts.fail(err);
    } finally {
      this.busy.set(false);
    }
  }
}

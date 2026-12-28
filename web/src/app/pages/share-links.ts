import { Component, inject, input, output, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Api, Share, ShareLink } from '../core/api';
import { I18n } from '../core/i18n';
import { Toasts } from '../core/toasts';
import { Confirm } from '../ui/confirm';
import { Copy } from '../ui/copy';
import { Dialog } from '../ui/dialog';
import { Icon } from '../ui/icon';
import { LinkRules, RuleForm } from '../ui/link-rules';
import { Menu } from '../ui/menu';
import { QrDialog } from '../ui/qr-dialog';

/** All links of a share, each with its rules, its numbers and its QR code. */
@Component({
  selector: 'py-share-links',
  imports: [Copy, Dialog, FormsModule, Icon, LinkRules, Menu, QrDialog],
  template: `
    @let t = i18n.t();
    @let s = share();
    <header>
      <h2 id="h-links">{{ t.ways.title }}</h2>
      <button type="button" class="btn btn-outline btn-sm" (click)="edit(null)"><py-icon name="plus" [size]="14" />{{ t.ways.add }}</button>
    </header>
    <ul>
      @for (l of s.links; track l.id) {
        <li>
          <div class="top">
            <h3 class="cut">{{ nameOf(l) }}</h3>
            <span class="state" [attr.data-state]="l.status">{{ t.shares.status[l.status] }}</span>
            <py-menu [label]="t.ways.menu(nameOf(l))">
              <button type="button" role="menuitem" (click)="edit(l)">{{ t.ways.edit }}</button>
              <button type="button" role="menuitem" (click)="change(l, { locked: !l.locked })">{{ l.locked ? t.ways.unlock : t.ways.lock }}</button>
              @if (l.downloadCount) {
                <button type="button" role="menuitem" (click)="change(l, { resetDownloads: true })">{{ t.share.limitReset }}</button>
              }
              <button type="button" role="menuitem" (click)="renew(l)">{{ t.share.renewLink }}</button>
              @if (l.id !== s.id) {
                <button type="button" role="menuitem" class="danger" (click)="remove(l)">{{ t.ways.remove }}</button>
              }
            </py-menu>
          </div>
          <div class="code">
            <code>{{ l.url }}</code>
            <button type="button" class="btn btn-icon btn-ghost" [attr.aria-label]="t.ways.qrOf(nameOf(l))" [title]="t.ways.qr" (click)="showing.set(l)"><py-icon name="qr" /></button>
            <py-copy [text]="l.url" [label]="t.ways.copy(nameOf(l))" />
          </div>
          <p class="facts mono">
            <span>{{ s.kind === 'request' ? t.ways.received(l.received) : t.ways.downloads(l.downloadCount, l.maxDownloads) }}</span>
            @if (l.hasPassword) {
              <span><py-icon name="lock" [size]="12" />{{ t.shares.password }}</span>
            }
            @if (l.expiresAt) {
              <span><py-icon name="clock" [size]="12" />{{ t.shares.until(i18n.date(l.expiresAt)) }}</span>
            }
            @if (!l.hasPassword && !l.expiresAt && !l.maxDownloads) {
              <span>{{ t.ways.noRules }}</span>
            }
          </p>
        </li>
      }
    </ul>
    @if (s.links.length === 1) {
      <p class="hint pad">{{ t.ways.text }}</p>
    }
    @if (showing(); as l) {
      <py-qr-dialog [url]="l.url" [name]="s.name" (closed)="showing.set(null)" />
    }
    @if (editing(); as e) {
      <py-dialog #d [heading]="e.link ? t.ways.edit : t.ways.add" (closed)="editing.set(null)">
        <form id="link-form" (ngSubmit)="save(d)">
          <label class="field"><span class="label">{{ t.ways.name }} <small>{{ t.optional }}</small></span><input class="input" name="name" autocomplete="off" maxlength="200" [placeholder]="e.link?.id === s.id ? t.ways.first : ''" [(ngModel)]="name" /></label>
          <p class="hint below">{{ t.ways.nameHint }}</p>
          <py-link-rules [form]="form" [request]="s.kind === 'request'" />
        </form>
        <ng-container actions>
          <button type="button" class="btn btn-ghost" (click)="d.close()">{{ t.cancel }}</button>
          <button form="link-form" class="btn btn-primary" [disabled]="busy() || !form.valid()">{{ t.save }}</button>
        </ng-container>
      </py-dialog>
    }
  `,
  styles: `
    :host { display: block; }
    header { display: flex; align-items: center; justify-content: space-between; min-height: 60px; padding: 0 16px 0 24px; border-bottom: 1px solid var(--rule); }
    li { padding: 12px 16px 14px 24px; }
    li + li { border-top: 1px solid var(--rule); }
    .top { display: flex; align-items: center; gap: 12px; min-height: 32px; margin-bottom: 6px; }
    h3 { flex: 1; }
    .code { gap: 0; }
    .code code { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
    .facts { display: flex; flex-wrap: wrap; gap: 2px 18px; margin-top: 8px; font-size: 11.5px; color: var(--fg-2); }
    .facts span { display: inline-flex; align-items: center; gap: 5px; }
    .below { margin: 6px 0 8px; }
    .pad { padding: 0 24px 18px; }
    @media (max-width: 600px) { header, li { padding-left: 16px; padding-right: 8px; } .code, .facts { margin-right: 8px; } .pad { padding: 0 16px 16px; } }
  `,
})
export class ShareLinks {
  readonly share = input.required<Share>();
  readonly changed = output<Share>();
  protected readonly i18n = inject(I18n);
  protected readonly showing = signal<ShareLink | null>(null);
  protected readonly editing = signal<{ link: ShareLink | null } | null>(null);
  protected readonly form = new RuleForm();
  protected readonly name = signal('');
  protected readonly busy = signal(false);
  private readonly api = inject(Api);
  private readonly toasts = inject(Toasts);
  private readonly confirm = inject(Confirm);

  protected nameOf(l: ShareLink): string {
    const t = this.i18n.t().ways;
    return l.name || (l.id === this.share().id ? t.first : t.unnamed);
  }

  protected edit(link: ShareLink | null): void {
    this.name.set(link?.name ?? '');
    this.form.from(link ?? { hasPassword: false, expiresAt: null, maxDownloads: null });
    this.editing.set({ link });
  }

  protected async save(d: Dialog): Promise<void> {
    const link = this.editing()!.link;
    const rules = { name: this.name(), ...this.form.toInput(link ?? undefined) };
    if (await this.act(() => (link ? this.api.patch<Share>(this.path(link), rules) : this.api.post<Share>(`/shares/${this.share().id}/links`, rules)))) d.close();
  }

  protected change(l: ShareLink, rules: object): Promise<boolean> {
    return this.act(() => this.api.patch<Share>(this.path(l), rules));
  }

  protected async renew(l: ShareLink): Promise<void> {
    const t = this.i18n.t().share;
    if (await this.confirm.ask({ title: t.renewTitle, text: t.renewText, action: t.renewAction })) await this.act(() => this.api.post<Share>(this.path(l) + '/new-link'));
  }

  protected async remove(l: ShareLink): Promise<void> {
    const t = this.i18n.t();
    if (await this.confirm.ask({ title: t.ways.removeTitle(this.nameOf(l)), text: t.ways.removeText, action: t.delete })) await this.act(() => this.api.delete<Share>(this.path(l)));
  }

  private path(l: ShareLink): string {
    return `/shares/${this.share().id}/links/${l.id}`;
  }

  private async act(what: () => Promise<Share>): Promise<boolean> {
    this.busy.set(true);
    try {
      this.changed.emit(await what());
      this.toasts.show(this.i18n.t().saved);
      return true;
    } catch (err) {
      this.toasts.fail(err);
      return false;
    } finally {
      this.busy.set(false);
    }
  }
}

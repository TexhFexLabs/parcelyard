import { Component, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { Account, Api, ApiKey, Choice, Share, SystemData } from '../core/api';
import { I18n } from '../core/i18n';
import { Session, cancelled } from '../core/session';
import { Storage } from '../core/storage';
import { Toasts } from '../core/toasts';
import { Confirm } from '../ui/confirm';
import { Copy } from '../ui/copy';
import { Dialog } from '../ui/dialog';
import { Loading } from '../ui/loading';
import { OwnRoom } from '../ui/own-room';
import { StorageChoice } from '../ui/storage-choice';
import { ConnectionBox } from './connection-box';
import { R2Access } from './r2-access';
import { UpdateBox } from './update-box';
import { Wipe } from './wipe';
import { Info } from '../ui/info';

@Component({
  selector: 'py-settings',
  imports: [ConnectionBox, Copy, Dialog, FormsModule, Info, Loading, OwnRoom, R2Access, RouterLink, StorageChoice, UpdateBox, Wipe],
  templateUrl: './settings.html',
  styleUrl: './settings.scss',
})
export class Settings {
  protected readonly i18n = inject(I18n);
  protected readonly passkeysWork = Session.passkeysWork;
  protected readonly account = signal<Account | null>(null);
  protected readonly system = signal<SystemData | null>(null);
  protected readonly dialog = signal<'passkey' | 'password' | 'key' | null>(null);
  protected readonly name = signal('');
  protected readonly scope = signal<ApiKey['scope']>('upload');
  protected readonly shares = signal<Share[]>([]);
  protected readonly chosen = signal<readonly string[]>([]);
  /** null: no new share wanted. */
  protected readonly newShare = signal<string | null>(null);
  protected readonly complete = computed(() => {
    if (this.dialog() === 'password') return !!this.current() && this.next().length >= 14;
    if (!this.name().trim()) return false;
    if (this.dialog() === 'passkey' || this.scope() === 'full') return true;
    return this.newShare() === null ? this.chosen().length > 0 : !!this.newShare()!.trim();
  });
  protected readonly secret = signal('');
  protected readonly current = signal('');
  protected readonly next = signal('');
  protected readonly error = signal('');
  protected readonly busy = signal(false);
  private readonly api = inject(Api);
  private readonly storage = inject(Storage);
  protected readonly session = inject(Session);
  private readonly toasts = inject(Toasts);
  private readonly confirm = inject(Confirm);

  constructor() {
    void this.load();
  }

  private async load(): Promise<void> {
    try {
      const [account, system] = await Promise.all([this.api.get<Account>('/account'), this.storage.load()]);
      this.account.set(account);
      this.system.set(system);
    } catch (err) {
      this.toasts.fail(err);
    }
  }

  protected reload(): void {
    void this.load();
  }

  protected open(which: 'passkey' | 'password' | 'key'): void {
    for (const field of [this.name, this.secret, this.current, this.next, this.error]) field.set('');
    this.scope.set('upload');
    this.chosen.set([]);
    this.newShare.set(null);
    this.dialog.set(which);
    if (which === 'key') void this.loadShares();
  }

  private async loadShares(): Promise<void> {
    try {
      this.shares.set(await this.api.get<Share[]>('/shares'));
      if (!this.shares().length) this.newShare.set('');
    } catch (err) {
      this.toasts.fail(err);
    }
  }

  protected choose(id: string): void {
    this.chosen.update((l) => (l.includes(id) ? l.filter((x) => x !== id) : [...l, id]));
  }

  protected about(k: ApiKey): string {
    const t = this.i18n.t().settings;
    if (k.scope === 'full') return t.scopes.full;
    return k.shares.map((s) => s.name).join(', ') || t.keyNoShares;
  }

  protected async submit(d: Dialog): Promise<void> {
    this.busy.set(true);
    this.error.set('');
    try {
      switch (this.dialog()) {
        case 'passkey':
          await this.session.addPasskey(this.name());
          break;
        case 'password':
          await this.api.put('/password', { current: this.current(), password: this.next() });
          this.toasts.show(this.i18n.t().settings.changed);
          break;
        case 'key':
          this.secret.set((await this.api.post<{ secret: string }>('/keys', { name: this.name(), scope: this.scope(), ...(this.scope() === 'upload' ? { shares: this.chosen(), newShare: this.newShare() ?? '' } : {}) })).secret);
      }
      await this.load();
      if (!this.secret()) d.close();
    } catch (err) {
      if (!cancelled(err)) this.error.set(this.i18n.error(err));
    } finally {
      this.busy.set(false);
    }
  }

  protected async setDefault(choice: Choice): Promise<void> {
    try {
      await this.api.put('/storage', { storage: choice });
      await this.load();
      this.toasts.show(this.i18n.t().saved);
    } catch (err) {
      this.toasts.fail(err);
    }
  }

  protected async removePasskey(p: Account['passkeys'][number]): Promise<void> {
    const t = this.i18n.t();
    if (await this.confirm.ask({ title: t.settings.removePasskey(p.name), text: t.settings.removePasskeyText, action: t.delete })) await this.act('/passkeys/' + p.id);
  }
  protected async revoke(k: ApiKey): Promise<void> {
    const t = this.i18n.t().settings;
    if (await this.confirm.ask({ title: t.revokeTitle(k.name), text: t.revokeText, action: t.revoke })) await this.act('/keys/' + k.id);
  }
  protected async signOutOthers(): Promise<void> {
    if (await this.act('/sessions')) this.toasts.show(this.i18n.t().settings.signedOut);
  }

  private async act(path: string): Promise<boolean> {
    try {
      await this.api.delete(path);
      await this.load();
      return true;
    } catch (err) {
      this.toasts.fail(err);
      return false;
    }
  }

  protected used(at: number | null): string {
    const t = this.i18n.t().settings;
    return at ? t.lastUsed(this.i18n.date(at)) : t.neverUsed;
  }
}

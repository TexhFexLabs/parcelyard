import { Component, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Api, User } from '../core/api';
import { Given } from '../core/given';
import { I18n } from '../core/i18n';
import { Toasts } from '../core/toasts';
import { Copy } from '../ui/copy';
import { Dialog } from '../ui/dialog';
import { Loading } from '../ui/loading';
import { Menu } from '../ui/menu';
import { Info } from '../ui/info';

const GB = 1e9;
export const USER_NAME = /^[a-z0-9][a-z0-9._-]{1,31}$/;

/** Everybody besides the admin: who may in, with how much room, and since when they were not here. */
@Component({
  selector: 'py-users',
  imports: [Copy, Dialog, FormsModule, Info, Loading, Menu],
  templateUrl: './users.html',
  styleUrl: './users.scss',
})
export class Users {
  protected readonly i18n = inject(I18n);
  protected readonly list = signal<User[] | null>(null);
  protected readonly dialog = signal<{ kind: 'new' | 'edit' | 'lock' | 'delete' | 'link'; user: User | null } | null>(null);
  protected readonly name = signal('');
  protected readonly role = signal<User['role']>('member');
  /** Gigabytes, as typed. */
  protected readonly room = signal<number | null>(50);
  protected readonly shares = signal(false);
  protected readonly files = signal<'keep' | 'trash'>('keep');
  protected readonly link = signal<{ url: string; expiresAt: number } | null>(null);
  protected readonly error = signal('');
  protected readonly busy = signal(false);
  protected readonly complete = computed(() => (this.room() ?? 0) > 0 && (this.dialog()?.kind !== 'new' || USER_NAME.test(this.name().trim().toLowerCase())));
  private readonly api = inject(Api);
  private readonly given = inject(Given);
  private readonly toasts = inject(Toasts);

  constructor() {
    void this.load();
  }

  private async load(): Promise<void> {
    try {
      this.list.set(await this.api.get<User[]>('/users'));
    } catch (err) {
      this.toasts.fail(err);
    }
  }

  protected open(kind: 'new' | 'edit' | 'lock' | 'delete', user: User | null = null): void {
    this.name.set('');
    this.role.set(user?.role ?? 'member');
    this.room.set(user ? user.quota / GB : 50);
    this.shares.set(user?.sharesLocked ?? false);
    this.files.set('keep');
    this.link.set(null);
    this.error.set('');
    this.dialog.set({ kind, user });
  }

  /** open, locked and so on, as the dot in front of the word shows it. */
  protected state(u: User): { dot: string; text: string } {
    const t = this.i18n.t().users.states;
    if (u.locked) return { dot: 'locked', text: t.locked };
    const waiting = u.invited && u.invited * 1000 > Date.now();
    if (u.access) return { dot: 'open', text: waiting ? t.renewed(this.i18n.date(u.invited!)) : t.open };
    return waiting ? { dot: '', text: t.invited(this.i18n.date(u.invited!)) } : { dot: 'expired', text: t.none };
  }
  protected percent(u: User): number {
    return Math.min(100, u.used ? Math.max(1.5, (u.used / u.quota) * 100) : 0);
  }
  /** The day comes without a time, and without a zone it would become the day before in some places. */
  protected last(u: User): string {
    const t = this.i18n.t().users;
    return u.lastLogin ? t.last(this.i18n.day(new Date(u.lastLogin + 'T12:00:00'))) : t.never;
  }

  protected async submit(d: Dialog): Promise<void> {
    const { kind, user } = this.dialog()!;
    this.busy.set(true);
    this.error.set('');
    const quota = Math.round((this.room() ?? 0) * GB);
    try {
      switch (kind) {
        case 'new':
          this.link.set(await this.api.post('/users', { name: this.name(), role: this.role(), quota }));
          break;
        case 'edit':
          await this.api.patch('/users/' + user!.id, { role: this.role(), quota });
          break;
        case 'lock':
          await this.api.patch('/users/' + user!.id, { locked: true, sharesLocked: this.shares() });
          break;
        case 'delete':
          await this.api.delete(`/users/${user!.id}?files=${this.files()}`);
      }
      await this.load();
      void this.given.load(); // whether there is anybody to share with
      if (!this.link()) d.close();
    } catch (err) {
      this.error.set(this.i18n.error(err));
    } finally {
      this.busy.set(false);
    }
  }

  protected async invite(user: User): Promise<void> {
    try {
      const link = await this.api.post<{ url: string; expiresAt: number }>(`/users/${user.id}/invite`);
      this.open('edit', user);
      this.link.set(link);
      this.dialog.set({ kind: 'link', user });
      await this.load();
    } catch (err) {
      this.toasts.fail(err);
    }
  }
  protected withdraw(u: User): Promise<void> {
    return this.act(() => this.api.delete(`/users/${u.id}/invite`));
  }
  protected change(u: User, what: Partial<Pick<User, 'locked' | 'sharesLocked'>>): Promise<void> {
    return this.act(() => this.api.patch('/users/' + u.id, what));
  }

  private async act(what: () => Promise<unknown>): Promise<void> {
    try {
      await what();
      await this.load();
    } catch (err) {
      this.toasts.fail(err);
    }
  }
}

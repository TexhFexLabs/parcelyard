import { Component, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { Api, Choice, Platform, Share, ShareItem, ShareRules, ShareVersion, StatsData } from '../core/api';
import { I18n } from '../core/i18n';
import { Session } from '../core/session';
import { Storage } from '../core/storage';
import { Toasts } from '../core/toasts';
import { Chart } from '../ui/chart';
import { Confirm } from '../ui/confirm';
import { Dialog } from '../ui/dialog';
import { Icon } from '../ui/icon';
import { Loading } from '../ui/loading';
import { Menu } from '../ui/menu';
import { PlaceLabel } from '../ui/place';
import { Route } from '../ui/route';
import { StorageChoice } from '../ui/storage-choice';
import { SumList, countryName, namedSums } from '../ui/sum-list';
import { ShareDialog } from './share-dialog';
import { ShareFolder } from './share-folder';
import { ShareLinks } from './share-links';
import { ShareLook } from './share-look';
import { StorageDialog } from './storage-dialog';

@Component({
  selector: 'py-share-edit',
  imports: [Chart, Dialog, FormsModule, Icon, Loading, Menu, PlaceLabel, Route, RouterLink, ShareDialog, ShareFolder, ShareLinks, ShareLook, StorageChoice, StorageDialog, SumList],
  templateUrl: './share-edit.html',
  styleUrl: './share-edit.scss',
})
export class ShareEdit {
  readonly id = input.required<string>();
  protected readonly i18n = inject(I18n);
  protected readonly systems: Platform[] = ['', 'mac', 'windows', 'linux', 'android', 'ios'];
  protected readonly share = signal<Share | null>(null);
  protected readonly stats = signal<StatsData | null>(null);
  protected readonly adding = signal(false);
  protected readonly editing = signal<ShareVersion | null>(null);
  protected readonly label = signal('');
  protected readonly notes = signal('');
  protected readonly busy = signal(false);

  protected readonly bars = computed(() => this.stats()?.days.map((d) => ({ day: d.day, value: d.downloads })) ?? []);
  protected readonly sums = computed(() => ({
    views: this.stats()?.days.reduce((n, d) => n + d.views, 0) ?? 0,
    downloads: this.stats()?.days.reduce((n, d) => n + d.downloads, 0) ?? 0,
  }));
  /** Without any visits there is nothing to draw. */
  protected readonly some = computed(() => this.sums().views + this.sums().downloads > 0);
  protected readonly by = computed(() => (this.share()?.kind === 'request' ? 'views' : 'downloads'));
  protected readonly perLink = computed(() => {
    const t = this.i18n.t();
    const names = new Map(this.share()?.links.map((l) => [l.id, l.name || (l.id === this.share()!.id ? t.ways.first : t.ways.unnamed)]));
    return namedSums(this.stats()?.links.filter((r) => names.has(r.value)) ?? [], (id) => names.get(id)!, this.by(), t.more);
  });
  protected readonly perCountry = computed(() => namedSums(this.stats()?.countries ?? [], (c) => countryName(c, this.i18n.lang(), this.i18n.t().sums.unknown), this.by(), this.i18n.t().more));
  protected readonly perDevice = computed(() => namedSums(this.stats()?.devices ?? [], (d) => this.i18n.t().sums.device[d] ?? this.i18n.t().sums.unknown, this.by(), this.i18n.t().more));

  protected readonly store = inject(Storage);
  protected readonly session = inject(Session);
  protected readonly storing = signal<ShareItem | null>(null);
  private readonly items = computed(() => this.share()?.versions?.flatMap((v) => v.items) ?? []);
  protected readonly sizes = computed(() => this.items().map((i) => i.size));
  protected readonly travel = computed(() => Storage.travel(this.items().map((i) => ({ size: i.size, place: i.storage }))));
  /** Why files of this share stay on the server although a copy is wanted. */
  protected readonly problem = computed(() => {
    const p = this.items().map((i) => i.storage).find(Storage.unmet);
    return p ? this.store.describe(p) : '';
  });
  private readonly api = inject(Api);
  private readonly toasts = inject(Toasts);
  private readonly confirm = inject(Confirm);
  private readonly router = inject(Router);

  constructor() {
    effect((done) => {
      if (!this.items().some((i) => Storage.moving(i.storage))) return;
      const timer = setTimeout(() => void this.refresh(), 2000);
      done(() => clearTimeout(timer));
    });
    effect(() => {
      const id = this.id();
      untracked(() => void this.load(id));
    });
  }

  private async load(id: string): Promise<void> {
    try {
      this.take(await this.api.get<Share>('/shares/' + id));
      this.stats.set(await this.api.get<StatsData>('/stats?days=30&share=' + id));
    } catch (err) {
      this.toasts.fail(err);
      await this.router.navigateByUrl('/admin/shares');
    }
  }

  /** Shows the state from the server. The forms fill themselves from it. */
  protected take(s: Share): void {
    this.share.set(s);
  }

  protected async act(what: () => Promise<Share>, message = this.i18n.t().saved): Promise<boolean> {
    this.busy.set(true);
    try {
      this.take(await what());
      this.toasts.show(message);
      return true;
    } catch (err) {
      this.toasts.fail(err);
      return false;
    } finally {
      this.busy.set(false);
    }
  }

  private change(rules: ShareRules): Promise<boolean> {
    return this.act(() => this.api.patch<Share>('/shares/' + this.id(), rules));
  }

  protected setLocked(locked: boolean): Promise<boolean> {
    return this.change({ locked });
  }
  protected setStorage(storage: Choice): Promise<boolean> {
    return this.change({ storage });
  }

  /** Takes over the state of the copies. */
  protected async refresh(): Promise<void> {
    const s = await this.api.get<Share>('/shares/' + this.id()).catch(() => null);
    if (s && s.id === this.id()) this.share.set(s);
  }
  protected async remove(): Promise<void> {
    const t = this.i18n.t();
    if (!(await this.confirm.ask({ title: t.share.removeTitle, text: t.share.removeText, action: t.delete }))) return;
    try {
      await this.api.delete('/shares/' + this.id());
      await this.router.navigateByUrl('/admin/shares');
    } catch (err) {
      this.toasts.fail(err);
    }
  }

  // ─── Versions ───────────────────────────────────────────────────

  protected edit(v: ShareVersion): void {
    this.label.set(v.label);
    this.notes.set(v.notes);
    this.editing.set(v);
  }
  protected async saveVersion(d: Dialog): Promise<void> {
    if (await this.act(() => this.api.patch<Share>(`/shares/${this.id()}/versions/${this.editing()!.id}`, { label: this.label().trim(), notes: this.notes() }))) d.close();
  }
  protected async removeVersion(v: ShareVersion): Promise<void> {
    const t = this.i18n.t();
    if (await this.confirm.ask({ title: t.share.removeVersionTitle(v.label), text: t.share.removeVersionText, action: t.delete }))
      await this.act(() => this.api.delete<Share>(`/shares/${this.id()}/versions/${v.id}`));
  }
  protected setPlatform(item: string, platform: string): Promise<boolean> {
    return this.act(() => this.api.patch<Share>(`/shares/${this.id()}/items/${item}`, { platform }));
  }
  protected removeItem(item: string): Promise<boolean> {
    return this.act(() => this.api.delete<Share>(`/shares/${this.id()}/items/${item}`));
  }
}

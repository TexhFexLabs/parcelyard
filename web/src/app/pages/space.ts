import { Component, DestroyRef, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { Api } from '../core/api';
import { span } from '../core/forecast';
import { I18n } from '../core/i18n';
import { Disk, Health, Space, SpaceDay, sumUsed } from '../core/space';
import { Storage } from '../core/storage';
import { Toasts } from '../core/toasts';
import { SpaceChart } from '../ui/space-chart';
import { SpaceForecast } from './space-forecast';
import { SpaceSpeed } from './space-speed';
import { SpaceTransfers } from './space-transfers';
import { Info } from '../ui/info';

/** Where everything lies, how fast it is, what is on its way and how the disks are doing. */
@Component({
  selector: 'py-space',
  imports: [Info, RouterLink, SpaceChart, SpaceForecast, SpaceSpeed, SpaceTransfers],
  templateUrl: './space.html',
  styleUrl: './space.scss',
})
export class SpacePage {
  protected readonly i18n = inject(I18n);
  protected readonly sum = sumUsed;
  protected readonly data = signal<Space | null>(null);
  protected readonly error = signal('');
  protected readonly days = signal(90);
  protected readonly place = signal('');
  /** The places that have a history, the first one is shown at the start. */
  protected readonly places = computed(() => {
    const s = this.data();
    if (!s) return [];
    return [...s.disks.map((d) => ({ name: d.name, days: d.days })), ...(s.r2.enabled ? [{ name: 'R2', days: s.r2.days }] : [])];
  });
  protected readonly shown = computed(() => this.places().find((p) => p.name === this.place()) ?? this.places()[0]);
  protected readonly points = computed(() => {
    const from = new Date(Date.now() - (this.days() - 1) * 86_400_000).toISOString().slice(0, 10);
    return this.shown()?.days.filter((d) => d.day >= from) ?? [];
  });
  private readonly api = inject(Api);
  private readonly storage = inject(Storage);
  private readonly toasts = inject(Toasts);

  constructor() {
    void this.load();
    // New files and the age of the values show up without much asking.
    const timer = setInterval(() => document.visibilityState === 'visible' && void this.load(), 60_000);
    inject(DestroyRef).onDestroy(() => clearInterval(timer));
  }

  protected async load(): Promise<void> {
    try {
      this.data.set(await this.api.get<Space>('/storage'));
      this.error.set('');
    } catch (err) {
      this.error.set(this.i18n.error(err));
    }
  }

  protected async makeDefault(d: Disk): Promise<void> {
    try {
      await this.api.put('/volume', { volume: d.name });
      this.toasts.show(this.i18n.t().space.defaultSet(d.name));
      await Promise.all([this.load(), this.storage.load()]);
    } catch (err) {
      this.toasts.fail(err);
    }
  }

  protected share(part: number, all: number): number {
    return all > 0 ? Math.min(100, (part / all) * 100) : 0;
  }
  protected parts(d: Disk): { name: string; bytes: number; link?: string }[] {
    const t = this.i18n.t().space;
    return [
      { name: t.files, bytes: d.used.files },
      { name: t.trash, bytes: d.used.trash, link: '/admin/trash' },
      { name: t.earlier, bytes: d.used.earlier },
      { name: t.uploads, bytes: d.used.uploads },
    ].filter((p, i) => i === 0 || p.bytes > 0);
  }
  protected values(h: Health): { name: string; text: string }[] {
    const t = this.i18n.t().space;
    const number = (n: number) => n.toLocaleString(this.i18n.lang(), { maximumFractionDigits: 0 });
    const out: { name: string; text: string }[] = [];
    if (h.temperature !== null) out.push({ name: t.temperature, text: number(h.temperature) + ' °C' });
    if (h.wear !== null) out.push({ name: t.wear, text: number(h.wear) + ' %' });
    if (h.written !== null) out.push({ name: t.written, text: this.i18n.size(h.written) });
    if (h.errors !== null) out.push({ name: t.errors, text: number(h.errors) });
    if (h.hours !== null) out.push({ name: t.hours, text: t.days(Math.round(h.hours / 24)) });
    return out;
  }
  protected ago(at: number): string {
    return span(Math.max(60, Date.now() / 1000 - at));
  }
  protected change(points: SpaceDay[]): string {
    const [first, last] = [points[0], points[points.length - 1]];
    const delta = last.used - first.used;
    const days = Math.round((Date.parse(last.day) - Date.parse(first.day)) / 86_400_000);
    return this.i18n.t().space.change((delta < 0 ? '−' : '+') + this.i18n.size(Math.abs(delta)), days);
  }
}

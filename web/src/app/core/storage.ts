import { Injectable, computed, inject, signal } from '@angular/core';
import { Api, Choice, Place, SystemData } from './api';
import { I18n } from './i18n';

/** What the interface needs to know to explain where files are kept. */
@Injectable({ providedIn: 'root' })
export class Storage {
  private readonly api = inject(Api);
  private readonly i18n = inject(I18n);
  private readonly system = signal<SystemData | null>(null);

  readonly volumes = computed(() => this.system()?.volumes ?? []);
  readonly enabled = computed(() => this.system()?.r2.enabled ?? false);
  readonly fallback = computed<Choice>(() => this.system()?.storage ?? 'auto');
  readonly minBytes = computed(() => this.system()?.r2.minBytes ?? 50e6);
  /** Of the account, if it has a limit. */
  readonly quota = computed(() => this.system()?.quota ?? 0);
  readonly used = computed(() => this.system()?.used ?? 0);
  private readonly price = computed(() => this.system()?.r2.price || 0.0185);

  async load(): Promise<SystemData> {
    const s = await this.api.get<SystemData>('/system');
    this.system.set(s);
    return s;
  }

  /** What a copy of these files costs, as a phrase. */
  cost(sizes: number[], choice: Choice): string {
    const t = this.i18n.t().storage;
    if (choice === 'server') return t.free;
    const bytes = sizes.filter((n) => choice === 'r2' || n >= this.minBytes()).reduce((a, b) => a + b, 0);
    if (!sizes.length) return t.perGB(this.i18n.dollars(this.price()));
    if (!bytes) return t.free;
    const month = (bytes / 1e9) * this.price();
    return t.perMonth(month < 0.01 ? t.lessThan(this.i18n.dollars(0.01)) : t.about(this.i18n.dollars(month)));
  }

  /** The state in a few words, with the reason if the wish cannot be met. */
  describe(p: Place): string {
    const t = this.i18n.t().storage;
    const text = p.state === 'copying' ? t.copying(p.percent) : t.states[p.state];
    const reason = this.reason(p);
    return reason ? `${text}: ${reason}` : text;
  }

  /** Says in one sentence where a file is right now and why. [from] is where its choice comes from. */
  explain(p: Place, size: number, from: 'file' | 'share' | 'default'): string {
    const { where, why } = this.i18n.t().storage;
    const min = this.i18n.size(this.minBytes());
    const because = (key: string) => (why[key] ?? why['error'])(min);
    // The rule itself is the reason if it was followed. Otherwise somebody chose it.
    const wish = because(p.effective === 'auto' ? 'rule' : from);
    const reason = p.reason && because(p.reason === 'small' && !size ? 'empty' : p.reason);
    switch (p.state) {
      case 'copying':
        return where.copying(wish, p.percent);
      case 'waiting':
        return reason ? where.stuck(reason) : where.waiting(wish);
      case 'ready':
        return reason ? where.idle(reason) : where.ready(wish);
      default:
        return where[p.state](reason || because(from));
    }
  }

  /** Empty if nothing keeps the file from where it should be. */
  reason(p: Place): string {
    return p.reason ? this.i18n.t().storage.reasons[p.reason] : '';
  }

  /** True if someone asked for a copy and does not get it, or if copying is in trouble. */
  static unmet(p: Place): boolean {
    return (p.effective === 'r2' && p.state === 'server') || ['error', 'budget', 'reads'].includes(p.reason);
  }
  /** How much of these files lies in R2, by size, and whether something is on its way there or being removed. */
  static travel(files: { size: number; place: Place }[]): { level: number; flow: 'in' | 'out' | '' } {
    let all = 0;
    let there = 0;
    let flow: 'in' | 'out' | '' = '';
    for (const { size, place: p } of files) {
      const weight = Math.max(1, size);
      all += weight;
      there += p.state === 'ready' ? weight : p.state === 'copying' ? (weight * p.percent) / 100 : 0;
      if (p.state === 'copying' || (p.state === 'waiting' && !p.reason)) flow = 'in';
      else if (p.state === 'removing' && !flow) flow = 'out';
    }
    const level = all ? (there / all) * 100 : 0;
    return { level: level > 99.99 ? 100 : Math.floor(level), flow };
  }
  static moving(p: Place | undefined): boolean {
    return !!p && ['waiting', 'copying', 'removing'].includes(p.state);
  }
}

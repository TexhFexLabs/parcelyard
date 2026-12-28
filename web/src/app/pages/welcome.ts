import { Component, ElementRef, Injector, afterNextRender, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { Api, ApiError } from '../core/api';
import { CloudJob, Connections, Guard, Sharing, Way } from '../core/connection';
import { I18n } from '../core/i18n';
import { Session } from '../core/session';
import { PREFIXES, Page, Preset, guarded, hostsFor, notPrivate, notes, pages, settle, steps } from '../core/wish';
import { Choices, Option } from '../ui/choices';
import { ConfirmHost } from '../ui/confirm';
import { Icon } from '../ui/icon';
import { Mark } from '../ui/mark';
import { Prefs } from '../ui/prefs';
import { WayState } from '../ui/way-state';
import { WhoGetsIn } from '../ui/who-gets-in';
import { DeviceList } from './device-list';
import { Info } from '../ui/info';

interface Look {
  missing: string[];
  taken: string[];
  http3: boolean;
  others: number;
  full: boolean;
}

/** The assistant: a few questions, then everything is set up. It opens by itself after the first password and can be
 *  opened again from the settings. */
@Component({
  selector: 'py-welcome',
  imports: [Choices, ConfirmHost, DeviceList, FormsModule, Icon, Info, Mark, Prefs, RouterLink, WayState, WhoGetsIn],
  templateUrl: './welcome.html',
  styleUrl: './welcome.scss',
})
export class Welcome {
  protected readonly i18n = inject(I18n);
  private readonly connections = inject(Connections);
  protected readonly now = this.connections.now;
  protected readonly proxies: Option[] = [{ id: 'caddy', title: 'Caddy' }, { id: 'nginx', title: 'nginx' }, { id: 'traefik', title: 'Traefik' }];

  protected readonly page = signal<Page>('start');
  protected readonly preset = signal<Preset>('links');
  protected readonly way = signal<Way>('home');
  protected readonly guard = signal<Guard>('devices');
  protected readonly sharing = signal<Sharing>('link');
  protected readonly requests = signal(true);
  protected readonly proxyKind = signal('caddy');
  protected readonly shareHost = signal('');
  protected readonly adminHost = signal('');
  protected readonly token = signal('');
  protected readonly zones = signal<string[]>([]);
  protected readonly zone = signal('');
  protected readonly look = signal<Look | null>(null);
  protected readonly http3Off = signal(true);
  protected readonly password = signal('');
  protected readonly error = signal('');
  protected readonly failed = signal('');
  protected readonly left = signal(false);
  protected readonly busy = signal(false);
  protected readonly work = signal<{ what: string; n: number; of: number; done: boolean }[]>([]);

  protected readonly wish = computed(() => ({ way: this.way(), guard: this.guard(), sharing: this.sharing() }));
  protected readonly guarded = computed(() => guarded(this.wish()));
  protected readonly path = computed(() => pages(this.preset(), this.wish()));
  protected readonly at = computed(() => this.path().indexOf(this.page()));
  /** Cloudflare is set up already. Then only what needs no token can change. */
  protected readonly kept = computed(() => this.way() === 'cloudflare' && this.now()?.way === 'cloudflare' && !!this.now()?.made.length);
  /** Nothing is left to do for the owner, so the way on may stand out. */
  protected readonly settled = computed(() => this.way() === 'home' || this.page() === 'devices' || this.now()?.state.state === 'on');
  protected readonly rights = computed(() => this.now()?.token.rights.filter((r) => this.guard() === 'devices' || !r.devices).map((r) => r.name) ?? []);
  protected readonly tokenLink = computed(() => this.now()?.token[this.guard() === 'devices' ? 'linkDevices' : 'link'] ?? '');
  protected readonly todo = computed(() => steps(this.wish(), { share: this.shareHost(), admin: this.adminHost() }, this.http3Off() && !!this.look()?.http3).map(([k, host]) => this.i18n.t().welcome.todos[k](host)));
  protected readonly notes = computed(() => notes(this.wish(), this.way() !== 'cloudflare' && !!this.now()?.made.length));

  protected readonly presets = computed<Option[]>(() => this.options(this.i18n.t().welcome.presets, 'links'));
  protected readonly ways = computed<Option[]>(() => this.options(this.i18n.t().welcome.ways).map((o) => (o.id === 'cloudflare' && this.now() && !this.now()!.tunnel ? { ...o, off: this.i18n.t().welcome.noTunnel } : o)));
  protected readonly guards = computed<Option[]>(() => this.options(this.i18n.t().welcome.guards, 'devices').map((o) => (this.kept() && o.id !== this.guard() ? { ...o, off: this.i18n.t().welcome.keepCloud } : o)));
  protected readonly sharings = computed<Option[]>(() => {
    const t = this.i18n.t().welcome;
    const why = notPrivate(this.wish(), !!this.now()?.r2.set);
    return this.options(t.sharings, 'link').map((o) => (o.id === 'private' && why ? { ...o, off: t[why] } : o));
  });
  protected readonly rows = computed(() => {
    const t = this.i18n.t().welcome;
    const hosts = this.way() === 'proxy' || this.way() === 'cloudflare';
    const rows: { page: Page; text: string }[] = [{ page: 'reach', text: t.ways[this.way()][0] }];
    if (hosts) rows.push({ page: 'address', text: this.guarded() ? `${this.shareHost()}, ${this.adminHost()}` : this.shareHost() });
    rows.push({ page: 'admin', text: this.way() === 'home' ? t.onlyHome : this.way() === 'tailscale' ? t.onlyTailnet : t.guards[this.guard()][0] });
    rows.push({ page: 'share', text: t.sharings[this.sharing()][0] + (this.sharing() !== 'off' && this.requests() ? `, ${t.andRequests}` : '') });
    return rows;
  });
  protected readonly mayGo = computed(() => {
    if (this.page() === 'sum') return !this.now()?.done || !!this.password();
    if (this.page() !== 'address' || this.kept()) return true;
    if (this.way() === 'cloudflare' && !this.zones().length) return !!this.token().trim();
    if (this.way() === 'cloudflare' && !this.zone()) return false;
    return !!this.shareHost().trim() && (this.guard() !== 'devices' || !!this.adminHost().trim());
  });

  /** The steps at Cloudflare. A quick one is over before we ask, it still belongs in the list. */
  private get order(): string[] {
    return [...(this.guarded() ? ['rules', 'names', 'certificates'] : []), ...(this.guarded() && this.http3Off() && this.look()?.http3 ? ['http3'] : []), 'tunnel', 'dns'];
  }
  private readonly api = inject(Api);
  private readonly session = inject(Session);
  private readonly router = inject(Router);
  private readonly injector = inject(Injector);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);

  constructor() {
    this.connections.load().then(
      (c) => {
        if (!c.done) {
          this.way.set(c.tunnel ? 'cloudflare' : 'home');
          return;
        }
        this.preset.set('own');
        this.way.set(c.way);
        this.guard.set(c.guard);
        this.sharing.set(c.sharing);
        this.requests.set(!c.noRequests);
        this.shareHost.set(c.way === 'tailscale' ? '' : c.shareHost);
        this.adminHost.set(c.adminHost);
        this.proxyKind.set(c.proxyKind || 'caddy');
        this.page.set('reach');
      },
      (err) => this.error.set(this.i18n.error(err)),
    );
  }

  private options(from: Record<string, string[]>, best = ''): Option[] {
    return Object.entries(from).map(([id, [title, text]]) => ({ id, title, text, tip: id === best ? this.i18n.t().welcome.recommended : undefined }));
  }

  protected setPreset(p: Preset): void {
    this.preset.set(p);
    this.settle();
  }
  protected setWay(w: Way): void {
    this.way.set(w);
    this.look.set(null);
    this.settle();
  }
  protected setGuard(g: Guard): void {
    this.guard.set(g);
    this.look.set(null);
    this.settle();
  }
  private settle(): void {
    const w = settle(this.preset(), this.wish(), !!this.now()?.r2.set);
    if (this.kept()) w.guard = this.now()!.guard;
    this.guard.set(w.guard);
    this.sharing.set(w.sharing);
  }
  protected setToken(token: string): void {
    this.token.set(token);
    this.zone.set('');
    this.zones.set([]);
    this.look.set(null);
  }
  protected async chooseZone(zone: string): Promise<void> {
    this.busy.set(true);
    this.error.set('');
    try {
      await this.setZone(zone);
    } catch (err) {
      this.error.set(this.i18n.error(err));
    } finally {
      this.busy.set(false);
    }
  }
  /** Takes the first names that are still free there, and shows right away what the token lacks. */
  private async setZone(zone: string): Promise<void> {
    this.zone.set(zone);
    this.look.set(null);
    for (const prefix of PREFIXES) {
      const h = hostsFor(prefix, zone);
      this.shareHost.set(h.shareHost);
      this.adminHost.set(h.adminHost);
      const look = await this.api.post<Look>('/cloudflare/look', this.cloudWish());
      if (this.zone() !== zone) return; // another domain has been chosen in the meantime
      if (look.taken.length) continue;
      this.look.set(look);
      return;
    }
  }

  /** To a page, with a small shift in its direction where the browser can do it. */
  protected go(to: Page): void {
    const back = this.path().indexOf(to) < this.at();
    this.error.set('');
    const change = () =>
      new Promise<void>((resolve) => {
        this.page.set(to);
        afterNextRender(
          () => {
            this.host.nativeElement.querySelector<HTMLElement>('h1')?.focus({ preventScroll: true });
            scrollTo({ top: 0 });
            resolve();
          },
          { injector: this.injector },
        );
      });
    if (!document.startViewTransition) return void change();
    document.documentElement.dataset['way'] = back ? 'back' : 'on';
    const shift = document.startViewTransition(change);
    shift.ready.catch(() => {}); // a quick second click skips the first shift
  }

  protected edit(p: Page): void {
    if ((p === 'admin' || p === 'share') && this.preset() !== 'own') this.preset.set('own');
    this.go(this.path().includes(p) ? p : 'reach');
  }

  protected async submit(): Promise<void> {
    if (this.busy() || !this.mayGo()) return;
    if (this.page() === 'sum') return this.apply();
    if (this.page() === 'address' && this.way() === 'cloudflare' && !this.kept() && !(await this.check())) return;
    this.go(this.path()[this.at() + 1]);
  }

  /** Looks at Cloudflare whether everything is free. Nothing is made yet. */
  private async check(): Promise<boolean> {
    this.busy.set(true);
    this.error.set('');
    try {
      if (!this.zones().length) {
        const { zones } = await this.api.post<{ zones: string[] }>('/cloudflare/zones', { token: this.token() });
        this.zones.set(zones);
        this.zone.set('');
        // With several the owner chooses: a wrong one could belong to something else entirely.
        if (zones.length === 1) await this.setZone(zones[0]);
        else if (!zones.length) this.error.set(this.i18n.t().welcome.noZones);
        return false;
      }
      const look = await this.api.post<Look>('/cloudflare/look', this.cloudWish());
      this.look.set(look);
      return !look.missing.length && !look.taken.length && !look.full;
    } catch (err) {
      this.error.set(this.i18n.error(err));
      return false;
    } finally {
      this.busy.set(false);
    }
  }

  private cloudWish(): Record<string, unknown> {
    return { token: this.token(), zone: this.zone(), shareHost: this.shareHost(), adminHost: this.guard() === 'devices' ? this.adminHost() : '', guard: this.guard(), sharing: this.sharing(), noRequests: !this.requests(), http3Off: this.http3Off() && !!this.look()?.http3, password: this.password(), done: true };
  }

  private async apply(): Promise<void> {
    this.busy.set(true);
    this.error.set('');
    this.failed.set('');
    this.left.set(false);
    this.work.set([]);
    try {
      const { run } = this.now() ?? (await this.connections.load());
      if (this.way() === 'cloudflare' && !this.kept()) {
        await this.api.post('/cloudflare/apply', this.cloudWish());
        this.go('run');
        const job = await this.connections.follow(run, (j) => this.note(j));
        this.token.set('');
        this.zones.set([]);
        if (job.state === 'failed') {
          this.left.set(job.left);
          await this.connections.load();
          return this.failed.set(job.error);
        }
      } else {
        const domain = this.way() === 'proxy' || this.way() === 'cloudflare';
        await this.api.put('/connection', { way: this.way(), shareHost: domain ? this.shareHost() : '', adminHost: this.guarded() ? this.adminHost() : '', guard: this.guard(), sharing: this.sharing(), noRequests: !this.requests(), proxyKind: this.way() === 'proxy' ? this.proxyKind() : '', homeClosed: this.guarded() && !!this.now()?.homeClosed, password: this.password(), done: true });
        this.go('run');
        this.work.set([{ what: 'restart', n: 0, of: 0, done: false }]);
        await this.connections.back(run);
      }
      this.session.fresh.set(false);
    } catch (err) {
      if (this.page() === 'run' && err instanceof ApiError && err.code !== 'restart') this.failed.set(this.i18n.error(err));
      else this.error.set(this.i18n.error(err));
    } finally {
      this.password.set('');
      this.busy.set(false);
    }
  }

  /** The list of what has been done grows with every step the server reports. */
  private note(j: CloudJob): void {
    this.work.update((all) => {
      const last = all.at(-1);
      const order = this.order.slice(0, this.order.indexOf(j.step)).filter((what) => !all.some((w) => w.what === what));
      const list = !j.step || last?.what === j.step ? all : [...all, ...order.map((what) => ({ what, n: 0, of: 0 }))].map((w) => ({ ...w, done: true })).concat({ what: j.step, n: 0, of: 0, done: false });
      const out = list.map((w, i) => (i === list.length - 1 ? { ...w, n: j.n, of: j.of } : w));
      return j.state === 'done' ? [...out.map((w) => ({ ...w, done: true })), { what: 'restart', n: 0, of: 0, done: false }] : out;
    });
  }

  /** Leaves everything at home as it is. The settings lead back here. */
  protected async later(): Promise<void> {
    this.busy.set(true);
    try {
      const c = this.now() ?? (await this.connections.load());
      await this.connections.change(() => this.api.put('/connection', this.connections.same(c)));
      this.session.fresh.set(false);
      await this.router.navigateByUrl('/admin/files');
    } catch (err) {
      this.error.set(this.i18n.error(err));
    } finally {
      this.busy.set(false);
    }
  }
}

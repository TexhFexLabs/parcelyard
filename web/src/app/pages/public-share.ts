import { Component, ElementRef, computed, effect, inject, input, signal, untracked, viewChild } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Title } from '@angular/platform-browser';
import { Router, RouterLink } from '@angular/router';
import { Api, ApiError, PublicFile, PublicFolder, PublicShareData, PublicVersion } from '../core/api';
import { isForeignMedia } from '../core/clock';
import { I18n } from '../core/i18n';
import { PLATFORM_NAMES, ownPlatform } from '../core/platform';
import { Origin, Player, trackOf } from '../core/player';
import { Accent } from '../ui/accent';
import { Copy } from '../ui/copy';
import { Icon } from '../ui/icon';
import { Mark } from '../ui/mark';
import { PageText } from '../ui/page-text';
import { Prefs } from '../ui/prefs';
import { ShareFace } from '../ui/share-face';
import { Tech } from '../ui/tech';
import type { ViewItem } from '../ui/viewer/viewer';
import { Viewer } from '../ui/viewer/viewer';
import { PublicFiles } from './public-files';
import { PublicFolderView } from './public-folder';
import { PublicRequestView } from './public-request';

/** The page a friend sees. */
@Component({
  selector: 'py-public-share',
  imports: [Accent, Copy, FormsModule, Icon, Mark, PageText, Prefs, PublicFiles, PublicFolderView, PublicRequestView, RouterLink, ShareFace, Tech, Viewer],
  templateUrl: './public-share.html',
  styleUrl: './public-share.scss',
})
export class PublicShare {
  readonly slug = input.required<string>();
  /** The folder on show inside a shared one, from the address. */
  readonly at = input<string>();
  protected readonly i18n = inject(I18n);
  protected readonly names = PLATFORM_NAMES;
  protected readonly data = signal<PublicShareData | null>(null);
  protected readonly problem = signal('');
  protected readonly locked = signal(false);
  protected readonly password = signal('');
  protected readonly error = signal('');
  protected readonly busy = signal(false);
  protected readonly started = signal('');
  protected readonly viewing = signal<{ items: ViewItem[]; start: string; origin: Origin } | null>(null);

  private readonly isFolder = computed(() => !!this.data()?.folder);
  private readonly below = signal<PublicFolder | null>(null);
  protected readonly folder = computed(() => (this.at() ? (this.below() ?? this.data()?.folder) : this.data()?.folder));

  protected readonly latest = computed(() => this.data()?.versions[0]);
  protected readonly older = computed(() => this.data()?.versions.slice(1) ?? []);
  /** The one file most visitors want: the one for their system, or the only one there is. */
  protected readonly main = computed<PublicFile | undefined>(() => {
    const files = this.latest()?.files ?? [];
    return files.find((f) => f.platform && f.platform === this.own) ?? (files.length === 1 ? files[0] : undefined);
  });
  protected readonly others = computed(() => (this.latest()?.files ?? []).filter((f) => f.platform && f !== this.main()));
  protected readonly plain = computed(() => (this.latest()?.files ?? []).filter((f) => !f.platform));
  protected readonly pictures = computed(() => this.plain().filter((f) => f.thumb));
  /** Everything that is not offered as a button already. A single file only shows up here if it can be viewed. */
  protected readonly listed = computed(() => {
    const files = this.latest()?.files ?? [];
    return files.length === 1 ? files.filter((f) => f.preview) : this.plain().filter((f) => !(f.thumb && this.pictures().length > 1));
  });
  protected readonly shown = computed(() => (this.pictures().length > 1 ? [...this.pictures(), ...this.listed()] : this.listed()));
  /** Only then the viewer is worth loading. */
  protected readonly viewable = computed(() => [...(this.folder()?.files ?? []), ...(this.data()?.versions.flatMap((v) => v.files) ?? [])].some((f) => f.preview || isForeignMedia(f.name)));
  protected readonly base = computed(() => `/api/share/${encodeURIComponent(this.slug())}/files/`);
  protected readonly total = computed(() => (this.latest()?.files ?? []).reduce((n, f) => n + f.size, 0));

  private readonly secret = viewChild<ElementRef<HTMLInputElement>>('secret');
  private readonly own = ownPlatform();
  protected readonly onPhone = this.own === 'ios' || this.own === 'android';
  private readonly api = inject(Api);
  private readonly title = inject(Title);
  private readonly router = inject(Router);
  private readonly player = inject(Player);

  constructor() {
    effect(() => this.secret()?.nativeElement.focus());
    effect(() => {
      this.slug();
      untracked(() => void this.load());
    });
    effect(() => {
      const id = this.at();
      if (!id) this.below.set(null);
      else if (this.isFolder()) untracked(() => void this.open(id));
    });
  }

  private async open(id: string): Promise<void> {
    try {
      const folder = await this.api.call<PublicFolder>('GET', `/api/share/${encodeURIComponent(this.slug())}/folders/${encodeURIComponent(id)}`);
      if (id === this.at()) this.below.set(folder);
    } catch (err) {
      // Moved away meanwhile, or the link was locked: the start of the page knows.
      if (err instanceof ApiError && err.status === 404) await this.router.navigate([], { queryParams: { at: null }, replaceUrl: true });
      await this.load();
    }
  }

  private async load(): Promise<void> {
    try {
      const data = await this.api.call<PublicShareData>('GET', '/api/share/' + encodeURIComponent(this.slug()));
      this.title.setTitle(data.name);
      this.locked.set(false);
      this.data.set(data);
      this.problem.set(data.remaining === 0 ? 'exhausted' : data.versions.length || data.folder || data.request ? '' : 'empty');
    } catch (err) {
      const code = err instanceof ApiError ? err.code : '';
      this.locked.set(code === 'password');
      this.problem.set(code === 'password' ? '' : code in this.i18n.t().visit.gone ? code : 'error');
    }
  }

  protected async unlock(): Promise<void> {
    if (!this.password()) return;
    this.busy.set(true);
    this.error.set('');
    try {
      await this.api.call('POST', `/api/share/${encodeURIComponent(this.slug())}/unlock`, { password: this.password() });
      await this.load();
    } catch (err) {
      this.error.set(this.i18n.error(err));
    } finally {
      this.busy.set(false);
    }
  }

  protected reload(): void {
    location.reload();
  }

  protected start(f: PublicFile): void {
    this.begin(f.id);
  }
  protected begin(what: string): void {
    this.started.set(what);
    setTimeout(() => this.started.update((id) => (id === what ? '' : id)), 6000);
  }

  /** Opens a file in the viewer. Back and forth go through all files beside it that can be shown. */
  protected look(files: readonly PublicFile[], f: PublicFile): void {
    const own = this.data()!;
    const origin: Origin = { name: own.name, cover: own.cover ? `/api/share/${encodeURIComponent(this.slug())}/cover?v=${own.cover}` : '', accent: own.accent, guarded: !!own.protected, link: this.router.url };
    const items = files.filter((x) => x.preview || isForeignMedia(x.name)).map((x) => ({ ...trackOf(x, this.base(), x.url), kind: x.preview }));
    // Sound plays at the bottom of the page, and goes on while the visitor looks around.
    if (f.preview === 'audio') return this.player.play(items.filter((x) => x.kind === 'audio'), f.id, origin);
    this.viewing.set({ items, start: f.id, origin });
  }

  protected command(f: PublicFile): string {
    const windows = f.platform === 'windows' || (!f.platform && this.own === 'windows');
    return windows ? `certutil -hashfile "${f.name}" SHA256` : `${f.platform === 'linux' ? 'sha256sum' : 'shasum -a 256'} '${f.name.replaceAll("'", `'\\''`)}'`;
  }

  protected heading(v: PublicVersion): string {
    return v.label ? this.i18n.t().visit.version(v.label) : this.i18n.date(v.createdAt);
  }
}

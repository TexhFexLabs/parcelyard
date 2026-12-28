import { NgTemplateOutlet } from '@angular/common';
import { Component, ElementRef, computed, effect, inject, input, signal, untracked, viewChild } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { Api, Found, FoundFolder, Folder, Listing, ServerUpload, StoredFile } from '../core/api';
import { Filters, NO_FILTERS, Sort, SortBy, isSearch, sorted, toQuery } from '../core/filters';
import { Given } from '../core/given';
import { I18n } from '../core/i18n';
import { inLanes } from '../core/lanes';
import { recall, remember } from '../core/memory';
import { DRAG_TYPE, Load, Moves } from '../core/moves';
import { Origin, Player, trackOf } from '../core/player';
import { Screen } from '../core/screen';
import { Session } from '../core/session';
import { Selection } from '../core/selection';
import { Storage } from '../core/storage';
import { Tags } from '../core/tags';
import { Toasts } from '../core/toasts';
import { Tree } from '../core/tree';
import { Uploads } from '../core/uploads';
import { AddButton } from '../ui/add-button';
import { Confirm } from '../ui/confirm';
import { Dialog } from '../ui/dialog';
import { DropFolder } from '../ui/drop-folder';
import { Icon, IconName } from '../ui/icon';
import { Loading } from '../ui/loading';
import { Menu } from '../ui/menu';
import { Picker } from '../ui/picker';
import { PlaceLabel } from '../ui/place';
import { TagChip } from '../ui/tag-chip';
import { Thumb } from '../ui/thumb';
import { ViewItem, Viewer } from '../ui/viewer/viewer';
import { Windowed } from '../ui/window';
import { FileDetails } from './file-details';
import { FindBar } from './find-bar';
import { GiveDialog, GiveTarget } from './give-dialog';
import { HistoryDialog } from './history-dialog';
import { ShareDialog } from './share-dialog';
import { StorageDialog } from './storage-dialog';
import { TagsDialog } from './tags-dialog';
import { Info } from '../ui/info';

interface Dropped {
  file: File;
  path: string[];
}

@Component({
  selector: 'py-files',
  imports: [AddButton, Dialog, DropFolder, FileDetails, FindBar, FormsModule, GiveDialog, HistoryDialog, Icon, Info, Loading, Menu, NgTemplateOutlet, Picker, PlaceLabel, RouterLink, ShareDialog, StorageDialog, TagChip, TagsDialog, Thumb, Viewer],
  templateUrl: './files.html',
  styleUrl: './files.scss',
  host: {
    '(document:dragenter)': 'dragging($event, 1)',
    '(document:dragleave)': 'dragging($event, -1)',
    '(document:dragover)': 'over($event)',
    '(document:drop)': 'drop($event)',
  },
})
export class Files {
  readonly folder = input<string>();
  // The search as it stands in the address.
  readonly q = input<string>();
  readonly kind = input<string>();
  readonly size = input<string>();
  readonly from = input<string>();
  readonly until = input<string>();
  readonly disk = input<string>();
  readonly tag = input<string>();
  readonly within = input<string>();
  /** Id of a file to bring into view, after jumping here from a hit. */
  readonly reveal = input<string>();
  protected readonly past = signal<StoredFile | null>(null);
  /** Files whose name is taken, waiting for a decision. */
  protected readonly same = signal<{ taken: number; add: (replace: boolean) => void } | null>(null);
  protected readonly i18n = inject(I18n);
  protected readonly listing = signal<Listing | null>(null);
  protected readonly unfinished = signal<ServerUpload[]>([]);
  protected readonly filters = computed<Filters>(() => ({
    q: this.q() ?? '', kind: this.kind() ?? '', size: this.size() ?? '', from: this.from() ?? '', until: this.until() ?? '',
    disk: this.disk() ?? '', tag: this.tag() ?? '', within: this.within() ?? '',
  }));
  protected readonly searching = computed(() => isSearch(this.filters()));
  private readonly result = signal<Found | null>(null);
  protected readonly found = computed(() => (this.searching() ? this.result() : null));
  protected readonly busy = signal(false);

  protected readonly view = signal(recall('view', ['list', 'tiles'], 'list'));
  protected readonly sort = signal<Sort>({ by: recall('sort', ['name', 'size', 'date'], 'name'), desc: recall('sort_way', ['up', 'down'], 'up') === 'down' });
  protected readonly sorts: SortBy[] = ['name', 'size', 'date'];
  protected readonly depth = signal(0);

  protected readonly naming = signal<{ kind: 'folders' | 'files' | 'new'; id: string } | null>(null);
  protected readonly newName = signal('');
  protected readonly moving = signal<string[] | null>(null);
  protected readonly target = signal<string | null>(null);
  /** Id of the file in the large view. */
  protected readonly viewing = signal<string | null>(null);
  protected readonly tagging = signal<StoredFile[] | null>(null);
  protected readonly flash = signal('');
  protected readonly sharing = signal<string[] | null>(null);
  protected readonly giving = signal<GiveTarget | null>(null);
  protected readonly given = inject(Given);
  protected readonly isGiven = (id: string) => !this.searching() && !!this.listing()?.given?.includes(id);
  protected readonly sharingFolder = signal<{ kind: 'folder' | 'request'; id: string; name: string } | null>(null);
  protected readonly storing = signal<StoredFile[] | null>(null);
  /** Without R2 every file is on the server, there is nothing to tell. */
  protected readonly showPlaces = computed(() => this.storage.enabled() || this.storage.volumes().length > 1 || this.files().some((f) => Storage.unmet(f.storage)));

  protected readonly here = computed(() => this.listing()?.path.at(-1));
  /** Nothing to show yet, not even something old. */
  protected readonly waiting = computed(() => (this.searching() ? !this.found() : !this.listing()));
  protected readonly folders = computed<(Folder & Partial<FoundFolder>)[]>(() => (this.searching() ? (this.found()?.folders ?? []) : sorted(this.listing()?.folders ?? [], this.sort(), (f) => f.items)));
  protected readonly files = computed<StoredFile[]>(() => (this.searching() ? (this.found()?.files ?? []) : sorted(this.listing()?.files ?? [], this.sort(), (f) => f.size)));
  protected readonly entries = computed(() => [...this.folders().map((folder) => ({ id: folder.id, folder, file: null })), ...this.files().map((file) => ({ id: file.id, folder: null, file }))]);
  protected readonly byId = computed(() => new Map(this.files().map((f) => [f.id, f])));
  protected readonly more = computed(() => (this.found()?.total ?? 0) - (this.found()?.files.length ?? 0));
  protected readonly ids = computed(() => this.entries().map((x) => x.id));
  protected readonly selected = new Selection(this.ids);
  protected where(path: { name: string }[] | undefined): string {
    return path?.length ? path.map((s) => s.name).join(' / ') : this.i18n.t().files.title;
  }
  protected readonly selectedFiles = computed(() => this.files().filter((f) => this.selected.has(f.id)));
  /** Uploads left from an earlier visit. Those running here are shown in the dock. */
  protected readonly leftovers = computed(() => {
    const own = new Set(this.uploads.jobs().map((j) => j.id));
    return this.unfinished().filter((u) => !own.has(u.id));
  });

  protected readonly screen = inject(Screen);
  protected readonly session = inject(Session);
  /** Without the right to change anything there is nothing to select or to drag. */
  protected readonly drags = computed(() => this.session.mayChange() && !this.screen.narrow());
  protected readonly moves = inject(Moves);
  protected readonly tags = inject(Tags);
  private readonly tree = inject(Tree);
  private readonly router = inject(Router);
  private readonly storage = inject(Storage);
  private readonly api = inject(Api);
  private readonly toasts = inject(Toasts);
  private readonly confirm = inject(Confirm);
  private readonly uploads = inject(Uploads);
  private readonly fileInput = viewChild.required<ElementRef<HTMLInputElement>>('fileInput');
  private resuming: ServerUpload | null = null;

  protected unmet = Storage.unmet;
  /** With one disk there is nothing to tell. */
  /** How far a file is on its way to another disk or to R2. */
  protected going(f: StoredFile): { level: number } | null {
    if (f.move && !f.move.error) return { level: f.move.percent };
    const { level, flow } = Storage.travel([{ size: f.size, place: f.storage }]);
    return flow === 'in' ? { level } : null;
  }
  protected readonly disks = computed(() => this.storage.volumes().length > 1);

  // ─── What is drawn ──────────────────────────────────────────────

  private readonly rows = viewChild<ElementRef<HTMLElement>>('rows');
  private readonly grid = viewChild<ElementRef<HTMLElement>>('grid');
  protected readonly ghost = viewChild<ElementRef<HTMLElement>>('ghost');
  /** Heights and widths stand in the styles as well, there as --row and --tile. */
  protected readonly rowHeight = computed(() => (this.screen.narrow() ? 62 : 48));
  protected readonly tileHeight = computed(() => (this.screen.narrow() ? 186 : 206));
  private readonly gridWidth = signal(0);
  protected readonly columns = computed(() => Math.max(2, Math.floor((this.gridWidth() + 12) / ((this.screen.narrow() ? 140 : 168) + 12))));
  protected readonly list = new Windowed(this.rows, computed(() => this.entries().length), this.rowHeight);
  protected readonly tiles = new Windowed(this.grid, computed(() => Math.ceil(this.files().length / this.columns())), this.tileHeight);
  protected readonly shownRows = computed(() => this.entries().slice(this.list.from(), this.list.to()));
  protected readonly shownTiles = computed(() => this.files().slice(this.tiles.from() * this.columns(), this.tiles.to() * this.columns()));

  protected readonly viewItems = computed<ViewItem[]>(() =>
    this.files().map((f) => ({ ...trackOf(f, '/api/admin/files/', `/api/admin/files/${f.id}/download`), kind: f.preview })),
  );
  protected readonly origin = computed<Origin>(() => ({ name: this.here()?.name ?? this.i18n.t().files.title, cover: '', accent: '', guarded: true, link: this.router.url }));
  protected readonly player = inject(Player);
  protected opening(f: StoredFile): string {
    const t = this.i18n.t();
    return f.preview === 'audio' || f.preview === 'video' ? t.player.play : t.files.preview;
  }
  /** Sound plays at the bottom of the page, everything else opens in the large view. */
  protected show(f: StoredFile): void {
    if (f.preview === 'audio') this.player.play(this.viewItems().filter((x) => x.kind === 'audio'), f.id, this.origin());
    else this.viewing.set(f.id);
  }

  constructor() {
    effect((done) => {
      const el = this.grid()?.nativeElement;
      if (!el) return;
      const watch = new ResizeObserver(([e]) => this.gridWidth.set(e.contentRect.width));
      watch.observe(el);
      done(() => watch.disconnect());
    });
    // Brings the file into view that a hit has led to.
    effect(() => {
      const id = this.reveal();
      const at = this.ids().indexOf(id ?? '');
      if (!id || at < 0 || this.flash() === id) return;
      this.flash.set(id);
      untracked(() => {
        requestAnimationFrame(() => (this.view() === 'list' ? this.list.show(at) : this.tiles.show(Math.floor((at - this.folders().length) / this.columns()))));
      });
    });
    // Follows copies as long as one is moving.
    effect((done) => {
      if (!this.files().some((f) => Storage.moving(f.storage) || (f.move && !f.move.error))) return;
      const timer = setTimeout(() => void this.follow(), 2000);
      done(() => clearTimeout(timer));
    });
    effect(() => {
      this.folder();
      this.uploads.arrived();
      this.moves.changed();
      untracked(() => void this.load());
    });
    effect((done) => {
      const query = this.searching() ? toQuery(this.filters(), this.folder(), this.sort()) : '';
      this.moves.changed();
      if (!query) return this.result.set(null);
      // After a change, as many hits as were there before.
      const loaded = untracked(() => this.result()?.files.length ?? 0);
      let wanted = true;
      done(() => (wanted = false));
      this.busy.set(true);
      this.api
        .get<Found>(`/search?${query}${loaded > 200 ? '&limit=' + loaded : ''}`)
        .then(
          (r) => {
            if (!wanted) return;
            this.result.set(r);
            this.selected.keep();
          },
          (err) => {
            if (!wanted) return;
            this.result.set({ files: [], folders: [], total: 0 });
            this.toasts.fail(err);
          },
        )
        .finally(() => wanted && this.busy.set(false));
    });
  }

  protected change(part: Partial<Filters>): void {
    const next = { ...this.filters(), ...part };
    // An empty field leaves the address.
    const queryParams = Object.fromEntries(Object.keys(NO_FILTERS).map((k) => [k, next[k as keyof Filters] || null]));
    void this.router.navigate([], { queryParams, replaceUrl: this.searching() });
    this.selected.clear();
  }

  protected async loadMore(): Promise<void> {
    const before = this.result();
    if (!before || this.busy()) return;
    this.busy.set(true);
    try {
      const next = await this.api.get<Found>('/search?' + toQuery(this.filters(), this.folder(), this.sort(), before.files.length));
      const seen = new Set(before.files.map((f) => f.id));
      if (this.result() === before) this.result.set({ ...before, total: next.total, files: [...before.files, ...next.files.filter((f) => !seen.has(f.id))] });
    } catch (err) {
      this.toasts.fail(err);
    } finally {
      this.busy.set(false);
    }
  }

  protected look(view: 'list' | 'tiles'): void {
    this.view.set(view);
    remember('view', view);
  }
  protected order(by: SortBy, desc = this.sort().by === by && !this.sort().desc): void {
    this.sort.set({ by, desc });
    remember('sort', by);
    remember('sort_way', desc ? 'down' : 'up');
  }
  protected way(by: SortBy): 'ascending' | 'descending' | null {
    return this.sort().by !== by ? null : this.sort().desc ? 'descending' : 'ascending';
  }
  protected arrow(): IconName {
    return this.sort().desc ? 'down' : 'up';
  }

  protected async load(): Promise<void> {
    const id = this.folder();
    try {
      const [listing, open] = await Promise.all([this.api.get<Listing>('/browse' + (id ? '?folder=' + id : '')), this.session.mayChange() ? this.api.get<ServerUpload[]>('/uploads') : []]);
      if (id !== this.folder()) return;
      this.listing.set(listing);
      if (this.screen.wide()) void this.tree.reveal(listing.path.slice(0, -1).map((f) => f.id)).catch(() => undefined);
      this.unfinished.set(open);
      if (!this.searching()) this.selected.keep();
    } catch (err) {
      this.toasts.fail(err);
    }
  }

  // ─── Dragging inside Parcelyard ──────────────────────────────────────

  protected grab(e: DragEvent, id: string): void {
    const ids = this.selected.has(id) ? this.selected.list() : [id];
    this.moves.load.set(this.sortOut(ids));
    e.dataTransfer!.effectAllowed = 'move';
    e.dataTransfer!.setData(DRAG_TYPE, String(ids.length));
    const ghost = this.ghost()!.nativeElement;
    ghost.textContent = ids.length > 1 ? this.i18n.t().find.dragging(ids.length) : (this.entries().find((x) => x.id === id)?.file?.name ?? this.folders().find((f) => f.id === id)?.name ?? '');
    e.dataTransfer!.setDragImage(ghost, -10, -6);
  }
  private sortOut(ids: string[]): Load {
    const folders = new Set(this.folders().map((f) => f.id));
    return { folders: ids.filter((id) => folders.has(id)), files: ids.filter((id) => !folders.has(id)) };
  }

  // ─── Uploading ──────────────────────────────────────────────────

  protected choose(resume: ServerUpload | null = null): void {
    this.resuming = resume;
    const input = this.fileInput().nativeElement;
    input.multiple = !resume;
    input.value = '';
    input.click();
  }

  protected chosen(list: FileList | null): void {
    const files = Array.from(list ?? []);
    const resume = this.resuming;
    this.resuming = null;
    if (!files.length) return;
    if (resume) {
      const f = files[0];
      if (f.name.normalize('NFC') !== resume.name || f.size !== resume.size || f.lastModified !== resume.modified) return this.toasts.show(this.i18n.t().files.notSame, true);
      return this.uploads.add([{ file: f, folder: resume.folderId }]);
    }
    this.bring(files.map((file) => ({ file, folder: this.folder() ?? null })));
  }

  /** Asks first if some of the names are taken in this folder. In folders below, names simply get a number. */
  private bring(files: { file: File; folder: string | null }[]): void {
    const here = this.folder() ?? null;
    const names = new Set((this.listing()?.files ?? []).map((f) => f.name));
    const taken = files.filter((f) => f.folder === here && names.has(f.file.name.normalize('NFC'))).length;
    if (!taken) return this.uploads.add(files);
    this.same.set({ taken, add: (replace) => this.uploads.add(files.map((f) => ({ ...f, replace }))) });
  }

  protected percent(u: ServerUpload): number {
    return Math.min(99, Math.floor(((u.parts.length * u.chunkSize) / Math.max(1, u.size)) * 100));
  }

  protected async discard(u: ServerUpload): Promise<void> {
    await this.act(() => this.api.delete('/uploads/' + u.id));
  }

  /** Files from outside, not something dragged within Parcelyard. */
  private brings(e: DragEvent): boolean {
    return this.session.mayChange() && !!e.dataTransfer?.types.includes('Files') && !e.dataTransfer.types.includes(DRAG_TYPE);
  }
  protected dragging(e: DragEvent, by: number): void {
    if (this.brings(e)) this.depth.update((d) => Math.max(0, d + by));
  }
  protected over(e: DragEvent): void {
    if (this.brings(e)) e.preventDefault();
  }
  protected async drop(e: DragEvent): Promise<void> {
    if (!this.brings(e) || !e.dataTransfer) return;
    e.preventDefault();
    this.depth.set(0);
    // The entries are only valid during the event, so take them all before waiting for anything.
    const entries = Array.from(e.dataTransfer.items, (i) => i.webkitGetAsEntry()).filter((x) => x !== null);
    try {
      const dropped = (await Promise.all(entries.map((x) => this.walk(x, [])))).flat();
      const folders = new Map<string, string | null>([['', this.folder() ?? null]]);
      for (const d of dropped) {
        const key = d.path.join('/');
        if (!folders.has(key)) folders.set(key, (await this.api.post<{ id: string }>('/folders/ensure', { parent: this.folder() ?? null, path: d.path })).id);
      }
      this.bring(dropped.map((d) => ({ file: d.file, folder: folders.get(d.path.join('/')) ?? null })));
      if (folders.size > 1) await this.load();
    } catch (err) {
      this.toasts.fail(err);
    }
  }

  private async walk(entry: FileSystemEntry, path: string[]): Promise<Dropped[]> {
    if (entry.isFile) {
      if (entry.name === '.DS_Store') return [];
      return [{ path, file: await new Promise<File>((ok, no) => (entry as FileSystemFileEntry).file(ok, no)) }];
    }
    const reader = (entry as FileSystemDirectoryEntry).createReader();
    const out: Dropped[] = [];
    for (;;) {
      const some = await new Promise<FileSystemEntry[]>((ok, no) => reader.readEntries(ok, no));
      if (!some.length) return out;
      for (const x of some) out.push(...(await this.walk(x, [...path, entry.name])));
    }
  }

  // ─── Changing ───────────────────────────────────────────────────

  protected startNaming(kind: 'folders' | 'files' | 'new', id = '', name = ''): void {
    this.newName.set(name);
    this.naming.set({ kind, id });
  }

  protected async saveName(dialog: Dialog): Promise<void> {
    const n = this.naming()!;
    const name = this.newName().trim();
    const done = await this.act(() =>
      n.kind === 'new' ? this.api.post('/folders', { parent: this.folder() ?? null, name }) : this.api.patch(`/${n.kind}/${n.id}`, { name }),
    );
    if (done) dialog.close();
  }

  protected targetName = '';
  protected async move(dialog: Dialog): Promise<void> {
    if (await this.moves.to(this.target(), this.targetName || this.i18n.t().files.title, this.sortOut(this.moving()!))) dialog.close();
  }

  protected async remove(ids: string[]): Promise<void> {
    const t = this.i18n.t();
    const folders = new Set(this.folders().map((f: Folder) => f.id));
    let touched: { name: string; ends: boolean }[];
    try {
      touched = await this.api.post('/deletion', { files: ids.filter((id) => !folders.has(id)), folders: ids.filter((id) => folders.has(id)) });
    } catch (err) {
      return this.toasts.fail(err);
    }
    const names = (ends: boolean) => touched.filter((x) => x.ends === ends).map((x) => x.name);
    const extra = [names(true).length ? t.files.deleteEnds(names(true)) : '', names(false).length ? t.files.deleteLoses(names(false)) : ''].filter(Boolean).join(' ');
    if (!(await this.confirm.ask({ title: t.files.deleteTitle(ids.length), text: t.files.deleteText, action: names(true).length ? t.files.deleteBoth : t.delete, extra: extra || undefined }))) return;
    await this.act(() => inLanes(ids, (id) => this.api.delete(`/${folders.has(id) ? 'folders' : 'files'}/${id}?shares=1`)));
  }

  /** Reads everything again: this list, the hits, the tree and the disks. */
  protected refresh(): void {
    this.moves.changed.update((n) => n + 1);
  }
  /** Only this list, while something is being copied. */
  private async follow(): Promise<void> {
    const before = this.result();
    if (!this.searching() || !before) return this.load();
    const query = toQuery(this.filters(), this.folder(), this.sort()) + '&limit=' + Math.max(200, before.files.length);
    const fresh = await this.api.get<Found>('/search?' + query).catch(() => before);
    if (this.result() === before) this.result.set(fresh);
  }
  /** An earlier content was brought back, so the file has a new id. The large view stays with it. */
  protected async replaced(id: string): Promise<void> {
    await this.follow();
    this.viewing.set(this.byId().has(id) ? id : null);
    this.refresh();
  }

  private async act(what: () => Promise<unknown>): Promise<boolean> {
    try {
      await what();
      return true;
    } catch (err) {
      this.toasts.fail(err);
      return false;
    } finally {
      this.refresh();
    }
  }
}

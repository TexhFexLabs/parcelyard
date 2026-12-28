import { Component, OnDestroy, OnInit, computed, inject, input, output, signal } from '@angular/core';
import { Api, Choice, Place, StoredFile } from '../core/api';
import { I18n } from '../core/i18n';
import { Storage } from '../core/storage';
import { Toasts } from '../core/toasts';
import { Dialog } from '../ui/dialog';
import { PlaceLabel } from '../ui/place';
import { Route, Stop } from '../ui/route';
import { StorageChoice } from '../ui/storage-choice';

/** Where one or more files are kept. Between disks a click is enough, a copy at Cloudflare takes a second one. */
@Component({
  selector: 'py-storage-dialog',
  imports: [Dialog, PlaceLabel, Route, StorageChoice],
  template: `
    @let t = i18n.t();
    <py-dialog #d size="md" [light]="true" [heading]="t.storage.title" (closed)="closed.emit()">
      <p class="about"><b>{{ files().length === 1 ? files()[0].name : t.files.selected(files().length) }}</b><span class="mono">{{ i18n.size(total()) }}</span></p>
      @if (notable().length) {
      <div class="now" role="status" [attr.aria-label]="t.storage.now" [class.is-one]="files().length === 1">
        @for (p of notable(); track p.id) {
          <p>@if (files().length > 1) {<b class="cut">{{ p.name }}</b>}<py-place [place]="p.place" [sentence]="storage.explain(p.place, p.size, from(p.place))" /></p>
        }
      </div>
      }
      @if (storage.volumes().length > 1) {
        <h3>{{ t.storage.volume }}</h3>
        <div class="disks" role="radiogroup" [attr.aria-label]="t.storage.volume">
          @for (v of storage.volumes(); track v.name) {
            <label [class.is-on]="volume() === v.name"><input type="radio" name="volume" [checked]="volume() === v.name" [disabled]="v.error" (change)="moveTo(v.name)" /><span><b class="mono">{{ v.name }}</b><small>{{ t.storage.volumeText(i18n.size(v.free)) }}</small></span></label>
          }
        </div>
        @if (trip(); as x) {
          <div class="trip"><div><py-route [from]="x.from" [to]="x.to" [level]="x.level" [flow]="x.flow" [moves]="true" /></div></div>
          @if (x.level === 100) {
            <p class="move" role="status">{{ t.storage.volumeThere(x.to.name) }}</p>
          }
        }
        @for (m of moves(); track m.id) {
          <p class="move" role="status">@if (files().length > 1) {<b class="cut">{{ m.name }}</b>}{{ m.error ? t.storage.volumeErrors[m.error] : t.storage.volumeMoving(m.target, m.percent) }}</p>
        }
        <h3>{{ t.storage.copyTitle }}</h3>
      }
      @if (storage.enabled()) {
        <py-route class="cloud" [from]="{ name: t.storage.server, icon: 'disk' }" [to]="{ name: 'Cloudflare', icon: 'cloud' }" [level]="travel().level" [flow]="travel().flow" [ahead]="ahead(choice)" />
      }
      <py-storage-choice #choice [value]="value()" [sizes]="sizes()" [inherits]="parent()" [ofShare]="ofShare()" (chosen)="choose($event)" />
      <p class="hint original">{{ t.storage.original }}</p>
      <ng-container actions><button type="button" class="btn" [class]="choice.armed() ? 'btn-outline' : 'btn-primary'" (click)="d.close()">{{ t.close }}</button></ng-container>
    </py-dialog>
  `,
  styles: `
    .about { display: flex; flex-wrap: wrap; align-items: baseline; gap: 0 12px; font-size: 14px; b { font-weight: 600; overflow-wrap: anywhere; } span { font-size: 12px; color: var(--fg-2); } }
    h3 { margin: 18px 0 8px; font: 550 13px/1.4 var(--font-sans); letter-spacing: 0; }
    .disks { display: grid; grid-template-columns: repeat(auto-fit, minmax(150px, 1fr)); gap: 8px; }
    .disks label { display: flex; gap: 12px; padding: 11px 14px; border: 1px solid var(--rule-2); border-radius: var(--r-box); cursor: pointer; &:hover { background: var(--hover); } &.is-on { border-color: var(--fg); background: var(--fill); } }
    .disks input { margin-top: 3px; }
    .disks b { display: block; font-size: 13.5px; }
    .disks small { font-size: 12.5px; color: var(--fg-2); }
    .move { margin-top: 8px; font-size: 13px; color: var(--fg-2); }
    .trip { display: grid; grid-template-rows: 1fr; animation: unfold var(--dur-3) var(--ease-out); > div { min-height: 0; overflow: hidden; } py-route { padding: 16px 0 8px; } }
    .cloud { position: sticky; z-index: 1; top: 0; margin-bottom: 8px; padding-block: 8px; background: var(--bg-2); }
    @keyframes unfold { from { grid-template-rows: 0fr; opacity: 0; } }
    .now { margin: 10px 0 18px; padding: 8px 14px; border: 1px solid var(--rule); border-radius: var(--r-ui); background: var(--bg-3); font-size: 13.5px; line-height: 1.5; }
    .now.is-one { min-height: 66px; }
    .now p { padding: 3px 0; }
    .now p + p { border-top: 1px solid var(--rule); }
    .now b { display: block; font-size: 13px; font-weight: 550; }
    .original { margin-top: 12px; }
  `,
})
export class StorageDialog implements OnInit, OnDestroy {
  readonly files = input.required<(Pick<StoredFile, 'id' | 'name' | 'size' | 'storage'> & Partial<Pick<StoredFile, 'volume' | 'move'>>)[]>();
  /** Choice of the share the files are shown in. */
  readonly inherits = input<Choice>('');
  readonly closed = output<void>();
  protected readonly i18n = inject(I18n);
  protected readonly storage = inject(Storage);
  protected readonly value = signal<Choice>('');
  protected readonly places = signal<Record<string, Place>>({});
  protected readonly sizes = computed(() => this.files().map((f) => f.size));
  protected readonly total = computed(() => this.sizes().reduce((a, b) => a + b, 0));
  /** All files that are where nobody expects them, otherwise one for all. */
  protected readonly notable = computed(() => {
    const all = this.files().map((f) => ({ id: f.id, name: f.name, size: f.size, place: this.places()[f.id] ?? f.storage }));
    return all.length > 6 ? all.filter((x) => x.place.reason || Storage.moving(x.place)).slice(0, 6) : all;
  });
  /** What holds without a choice of its own. A share may have one, the server tells once the file has none. */
  protected readonly parent = computed<Choice>(() => {
    const all = new Set(this.files().map((f) => this.places()[f.id] ?? f.storage).map((p) => (p.choice ? '' : p.effective)));
    return (all.size === 1 && [...all][0]) || this.inherits() || this.storage.fallback();
  });
  protected readonly ofShare = computed(() => !!this.inherits() || this.parent() !== this.storage.fallback());
  protected from(p: Place): 'file' | 'share' | 'default' {
    return p.choice ? 'file' : this.ofShare() ? 'share' : 'default';
  }
  private readonly fresh = signal<Record<string, Pick<StoredFile, 'volume' | 'move'>>>({});
  private readonly disks = computed(() => this.files().map((f) => ({ id: f.id, name: f.name, ...(this.fresh()[f.id] ?? { volume: f.volume, move: f.move }) })));
  /** Where the files are, or are going. Empty if they are not together. */
  protected readonly volume = computed(() => {
    const all = new Set(this.disks().map((d) => (d.move && !d.move.error ? d.move.target : d.volume)));
    return all.size === 1 ? [...all][0] : '';
  });
  protected readonly moves = computed(() => this.disks().filter((d) => d.move).slice(0, 6).map((d) => ({ id: d.id, name: d.name, ...d.move! })));
  protected readonly travel = computed(() => Storage.travel(this.files().map((f) => ({ size: f.size, place: this.places()[f.id] ?? f.storage }))));
  /** What the picked choice would set in motion, as far as that is certain. */
  protected ahead(choice: StorageChoice): 'in' | 'out' | '' {
    if (!choice.armed()) return '';
    const { level } = this.travel();
    return choice.holds() === 'r2' && level < 100 ? 'in' : choice.holds() === 'server' && level > 0 ? 'out' : '';
  }
  /** The last way between two disks. It stays until the dialog closes, so that one can see it end. */
  private readonly way = signal<{ from: string; to: string } | null>(null);
  protected readonly trip = computed(() => {
    const way = this.way();
    if (!way || this.disks().some((d) => d.move?.error)) return null;
    let all = 0;
    let there = 0;
    for (const f of this.files()) {
      const d = this.disks().find((x) => x.id === f.id);
      const weight = Math.max(1, f.size);
      all += weight;
      there += d?.move ? (weight * d.move.percent) / 100 : weight;
    }
    const busy = this.disks().some((d) => d.move);
    const stop = (name: string): Stop => ({ name, icon: 'disk' });
    return { from: stop(way.from), to: stop(way.to), level: busy ? Math.min(99, Math.floor((there / all) * 100)) : 100, flow: busy ? ('in' as const) : ('' as const) };
  });
  private readonly api = inject(Api);
  private readonly toasts = inject(Toasts);
  private timer = 0;

  ngOnInit(): void {
    const own = new Set(this.files().map((f) => f.storage.choice));
    this.value.set(own.size === 1 ? [...own][0] : '');
    const going = this.files().find((f) => f.move && !f.move.error);
    if (going) this.way.set({ from: this.origin(going.move!.target), to: going.move!.target });
    void this.findDisks();
    this.watch();
  }
  /** The list of a share does not say on which disk its files are. */
  private async findDisks(): Promise<void> {
    for (const f of this.files().filter((x) => x.volume === undefined)) {
      const full = await this.api.get<StoredFile>('/files/' + f.id).catch(() => null);
      if (full) this.fresh.update((all) => ({ ...all, [f.id]: { volume: full.volume, move: full.move } }));
    }
  }
  ngOnDestroy(): void {
    clearTimeout(this.timer);
  }

  protected async choose(choice: Choice): Promise<void> {
    const before = this.value();
    this.value.set(choice);
    try {
      for (const f of this.files()) this.set(f.id, await this.api.put<Place>(`/files/${f.id}/storage`, { storage: choice }));
      this.watch(700);
    } catch (err) {
      this.value.set(before);
      this.toasts.fail(err);
    }
  }

  /** Where the files come from that go to this disk. */
  private origin(target: string): string {
    const all = [...new Set(this.disks().map((d) => d.volume).filter((v) => v && v !== target))];
    return all.length === 1 ? all[0]! : this.i18n.t().storage.several;
  }

  protected async moveTo(volume: string): Promise<void> {
    const way = { from: this.origin(volume), to: volume };
    try {
      for (const f of this.files()) await this.api.put(`/files/${f.id}/volume`, { volume });
      this.fresh.update((all) => ({ ...all, ...Object.fromEntries(this.disks().map((d) => [d.id, { volume: d.volume ?? '', move: { target: volume, percent: 0, error: '' as const } }])) }));
      this.way.set(way);
      this.watch(500);
    } catch (err) {
      this.toasts.fail(err);
    }
  }

  private set(id: string, place: Place): void {
    this.places.update((p) => ({ ...p, [id]: place }));
  }

  /** Follows a copy as long as something moves. */
  private watch(after = 1200): void {
    clearTimeout(this.timer);
    this.timer = window.setTimeout(async () => {
      const travelling = new Set(this.disks().filter((d) => d.move && !d.move.error).map((d) => d.id));
      const busy = [...new Set([...this.notable().filter((x) => Storage.moving(x.place)).map((x) => x.id), ...travelling])];
      try {
        for (const id of busy) {
          const f = await this.api.get<StoredFile>('/files/' + id);
          this.set(id, f.storage);
          this.fresh.update((all) => ({ ...all, [id]: { volume: f.volume, move: f.move } }));
        }
      } catch {
        /* the next round tries again */
      }
      if (busy.length) this.watch();
    }, after);
  }
}

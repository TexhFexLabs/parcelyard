import { Component, OnDestroy, computed, inject, input, linkedSignal } from '@angular/core';
import { StoredFile } from '../core/api';
import { Player } from '../core/player';
import { Positions } from '../core/positions';
import { fileIcon } from './file-icon';
import { Icon } from './icon';

/** The small picture of a file, or its icon and the ending of its name. */
@Component({
  selector: 'py-thumb',
  imports: [Icon],
  template: `
    @if (current()) {
      <span class="beat" [class.is-still]="!player.playing()" [class.is-large]="large()"><i></i><i></i><i></i></span>
    } @else {
      <py-icon [name]="icon()" [size]="large() ? 30 : 16" />
    }
    @if (large() && ending()) {
      <span class="mono">{{ ending() }}</span>
    }
    @if (file().thumb && tries() < 4) {
      <img [src]="src()" alt="" loading="lazy" decoding="async" draggable="false" [class.is-there]="there()" (load)="there.set(true)" (error)="again()" />
    }
    @if (heard(); as h) {
      <span class="heard"><span [style.width.%]="h"></span></span>
    }
  `,
  styles: `
    :host { position: relative; display: grid; place-content: center; justify-items: center; gap: 8px; overflow: hidden; color: var(--fg-3); }
    img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; opacity: 0; transition: opacity var(--dur-3); }
    img.is-there { opacity: 1; background: var(--bg-2); }
    .heard { position: absolute; left: 3px; right: 3px; bottom: 2px; height: 3px; border-radius: 2px; background: var(--fill); overflow: hidden; }
    .heard span { display: block; height: 100%; background: var(--accent); }
    .beat { display: flex; align-items: center; justify-content: center; gap: 2px; height: 16px; color: var(--accent-ink); }
    .beat i { width: 3px; height: 100%; border-radius: 1.5px; background: currentColor; animation: beat 1.1s ease-in-out infinite alternate; }
    .beat i:nth-child(2) { animation-duration: 0.8s; animation-delay: -0.5s; }
    .beat i:nth-child(3) { animation-duration: 1.3s; animation-delay: -0.9s; }
    .beat.is-still i { animation: none; scale: 1 0.3; }
    .beat.is-large { height: 30px; gap: 4px; i { width: 5px; } }
    @keyframes beat { from { scale: 1 0.25; } to { scale: 1 1; } }
    @media (prefers-reduced-motion: reduce) { .beat i { animation: none !important; scale: 1 0.6; } .beat i:nth-child(2) { scale: 1 1; } }
    .mono { font-size: 11px; font-weight: 550; letter-spacing: 0.04em; }
  `,
})
export class Thumb implements OnDestroy {
  readonly file = input.required<Pick<StoredFile, 'id' | 'name' | 'preview'> & { thumb?: boolean; sha256?: string }>();
  readonly large = input(false);
  /** Where the files are. The page of a share has its own way. */
  readonly base = input('/api/admin/files/');
  private readonly id = computed(() => this.file().id);
  protected readonly there = linkedSignal(() => !this.id());
  protected readonly tries = linkedSignal<string, number>({ source: this.id, computation: () => 0 });
  protected readonly icon = computed(() => fileIcon(this.file()));
  protected readonly src = computed(() => `${this.base()}${this.id()}/thumb${this.tries() ? '?n=' + this.tries() : ''}`);
  protected readonly ending = computed(() => /\.([a-z0-9]{1,8})$/i.exec(this.file().name)?.[1].toUpperCase() ?? '');
  protected readonly player = inject(Player);
  private readonly positions = inject(Positions);
  /** It is in the player right now. */
  protected readonly current = computed(() => this.file().preview === 'audio' && this.player.track()?.id === this.id());
  /** How much of it has been heard or seen here, in percent. */
  protected readonly heard = computed(() => {
    if (this.file().preview !== 'audio' && this.file().preview !== 'video') return 0;
    if (this.current() && this.player.length()) return (this.player.time() / this.player.length()) * 100;
    const spot = this.positions.of(this.file().sha256);
    return spot ? Math.max(6, (spot.at / spot.of) * 100) : 0;
  });
  private timer = 0;

  /** The server makes one picture at a time and may be busy, for strangers even more often. A picture that cannot be made fails at once every time. */
  protected again(): void {
    clearTimeout(this.timer);
    this.timer = window.setTimeout(() => this.tries.update((n) => n + 1), this.tries() ? 6000 : 1500);
  }
  ngOnDestroy(): void {
    clearTimeout(this.timer);
  }
}

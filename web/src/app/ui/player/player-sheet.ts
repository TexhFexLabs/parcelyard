import { AfterViewInit, Component, DestroyRef, ElementRef, inject, viewChild } from '@angular/core';
import { Router } from '@angular/router';
import { clock } from '../../core/clock';
import { I18n } from '../../core/i18n';
import { Player, Track, endingOf, titleOf } from '../../core/player';
import { Positions } from '../../core/positions';
import { Accent } from '../accent';
import { Icon } from '../icon';
import { Transport } from './transport';

const calm = () => matchMedia('(prefers-reduced-motion: reduce)').matches;

/** The large view of the player. On a phone it rises from below, and a finger pulls it down again. */
@Component({
  selector: 'py-player-sheet',
  imports: [Accent, Icon, Transport],
  template: `
    @let t = i18n.t();
    @let from = player.origin();
    <dialog #dialog aria-labelledby="player-title" [class.is-alone]="player.list().length < 2" [pyAccent]="from?.accent ?? ''" (close)="player.open.set(false)" (cancel)="leave($event)" (click)="outside($event)" (keydown)="key($event)">
      @if (player.track(); as track) {
        <header>
          <span class="grip" aria-hidden="true"></span>
          <button type="button" class="btn btn-icon btn-ghost" [attr.aria-label]="t.player.shrink" [title]="t.player.shrink + ' (Esc)'" (click)="leave()"><py-icon name="chevron" [size]="20" /></button>
          @if (from) {
            <a class="plain cut from mono" [href]="from.link" [attr.aria-label]="t.player.goTo(from.name)" (click)="back($event, from.link)">{{ from.name }}</a>
          }
          <a class="btn btn-icon btn-ghost" [href]="track.download" download [attr.data-name]="track.name" [attr.aria-label]="t.visit.downloadFile(track.name)" [title]="t.files.download"><py-icon name="download" [size]="18" /></a>
        </header>
        <div #body class="body" tabindex="-1" autofocus>
          <section class="one">
            @if (from?.cover) {
              <img [src]="from!.cover" alt="" draggable="false" />
            }
            <h2 id="player-title" aria-live="polite">{{ title(track.name) }}</h2>
            <p class="meta mono">{{ ending(track.name) }} · {{ i18n.size(track.size) }}@if (player.list().length > 1) { · {{ player.at() + 1 }} / {{ player.list().length }}}</p>
            <py-transport />
          </section>
          @if (player.list().length > 1) {
            <section class="all" aria-labelledby="player-list">
              <h3 id="player-list">{{ t.player.list }}</h3>
              <ol>
                @for (x of player.list(); track x.id; let i = $index) {
                  <li [class.is-on]="x.id === track.id">
                    <button type="button" [attr.aria-current]="x.id === track.id || null" [attr.aria-label]="(x.id === track.id && player.playing() ? t.player.pauseFile : t.player.playFile)(title(x.name))" (click)="player.pick(x.id)">
                      <span class="number mono">@if (x.id === track.id) {<py-icon [name]="player.playing() ? 'halt' : 'play'" [size]="13" [solid]="true" />} @else {{{ i + 1 }}}</span>
                      <span class="cut">{{ title(x.name) }}</span>
                      <small class="mono">{{ state(x) }}</small>
                    </button>
                  </li>
                }
              </ol>
            </section>
          }
        </div>
      }
    </dialog>
  `,
  styleUrl: './player-sheet.scss',
})
export class PlayerSheet implements AfterViewInit {
  protected readonly i18n = inject(I18n);
  protected readonly player = inject(Player);
  protected readonly title = titleOf;
  protected readonly ending = endingOf;
  private readonly positions = inject(Positions);
  private readonly router = inject(Router);
  private readonly dialog = viewChild.required<ElementRef<HTMLDialogElement>>('dialog');
  private readonly body = viewChild<ElementRef<HTMLElement>>('body');
  private leaving = false;

  constructor() {
    inject(DestroyRef).onDestroy(() => this.dialog().nativeElement.close());
  }

  ngAfterViewInit(): void {
    const dialog = this.dialog().nativeElement;
    dialog.showModal();
    dialog.querySelector('.is-on')?.scrollIntoView({ block: 'nearest' });
    this.body()?.nativeElement.scrollTo(0, 0);
    this.pull(dialog);
  }

  protected state(x: Track): string {
    const spot = this.positions.of(x.sha);
    return x.id === this.player.track()?.id && this.player.length() ? clock(this.player.length()) : spot ? this.i18n.t().player.left(clock(spot.of - spot.at)) : '';
  }

  /** Goes down before it closes. */
  protected leave(e?: Event): void {
    e?.preventDefault();
    if (this.leaving) return;
    this.leaving = true;
    const dialog = this.dialog().nativeElement;
    const low = innerWidth <= 720;
    const way = low ? [{ translate: '0 100%' }] : [{ opacity: 0, translate: '0 16px' }];
    dialog.classList.add('is-leaving');
    dialog.animate(way, { duration: calm() ? 0 : low ? 240 : 150, easing: 'cubic-bezier(0.4, 0, 0.7, 0.2)', fill: 'forwards' }).finished.then(() => dialog.close(), () => dialog.close());
  }
  protected outside(e: MouseEvent): void {
    if (e.target === this.dialog().nativeElement) this.leave();
  }
  protected back(e: MouseEvent, link: string): void {
    if (e.ctrlKey || e.metaKey || e.shiftKey) return;
    e.preventDefault();
    this.player.open.set(false);
    void this.router.navigateByUrl(link);
  }

  protected key(e: KeyboardEvent): void {
    if (e.ctrlKey || e.metaKey || e.altKey) return;
    const on = e.target as HTMLElement;
    const act = { ArrowLeft: () => this.player.skip(-15), ArrowRight: () => this.player.skip(30), n: () => this.player.step(1), p: () => this.player.step(-1), ' ': on.closest('button, a, input') ? undefined : () => this.player.toggle() }[e.key];
    if (!act) return;
    e.preventDefault();
    act();
  }

  /** Follows a finger that pulls down, unless it scrolls the list or moves over the waveform. */
  private pull(dialog: HTMLElement): void {
    let from: { x: number; y: number; at: number } | null = null;
    let held = false;
    let way = 0;
    dialog.addEventListener('touchstart', (e) => {
      const one = e.touches.length === 1 && innerWidth <= 720 && !(e.target as Element).closest('py-scrub, [popover]');
      from = one ? { x: e.touches[0].clientX, y: e.touches[0].clientY, at: e.timeStamp } : null;
      held = false;
      way = 0;
    }, { passive: true });
    dialog.addEventListener('touchmove', (e) => {
      if (!from) return;
      const x = e.touches[0].clientX - from.x;
      way = e.touches[0].clientY - from.y;
      if (!held) {
        if (Math.abs(x) < 6 && Math.abs(way) < 6) return;
        const top = (this.body()?.nativeElement.scrollTop ?? 0) <= 0 || !(e.target as Element).closest('.body');
        if (way <= 0 || Math.abs(x) > way || !top) return void (from = null);
        held = true;
      }
      if (e.cancelable) e.preventDefault();
      dialog.style.translate = `0 ${Math.max(0, way)}px`;
    }, { passive: false });
    const end = (e: TouchEvent) => {
      if (!held || !from) return;
      const fast = way / Math.max(1, e.timeStamp - from.at) > 0.5;
      held = false;
      if (e.type === 'touchend' && (way > dialog.offsetHeight * 0.25 || (fast && way > 40))) return this.leave();
      dialog.animate([{ translate: `0 ${Math.max(0, way)}px` }, { translate: '0 0' }], { duration: calm() ? 0 : 220, easing: 'cubic-bezier(0.2, 0.7, 0.2, 1)' });
      dialog.style.translate = '';
    };
    dialog.addEventListener('touchend', end);
    dialog.addEventListener('touchcancel', end);
  }
}

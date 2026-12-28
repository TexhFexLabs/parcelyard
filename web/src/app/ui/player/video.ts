import { AfterViewInit, Component, DestroyRef, ElementRef, computed, inject, input, output, signal, untracked, viewChild } from '@angular/core';
import { AppleMedia, Cast } from '../../core/cast';
import { clock } from '../../core/clock';
import { I18n } from '../../core/i18n';
import { NowPlaying } from '../../core/now-playing';
import { Origin, Player, RATES, loadedTo, titleOf } from '../../core/player';
import { Positions } from '../../core/positions';
import { Toasts } from '../../core/toasts';
import { Icon } from '../icon';
import { Choice } from './choice';
import { Scrub } from './scrub';

const JUMP = 10;
const REST = 3000; // so long the buttons stay without a movement
const TWICE = 320; // two taps within this time belong together

/** A film with buttons of our own. In full screen an iPhone shows Apple's player instead, it allows no other. */
@Component({
  selector: 'py-video',
  imports: [Choice, Icon, Scrub],
  // Over a picture only the dark colours can be read, whatever the page has.
  host: { 'data-theme': 'dark', '[class.is-idle]': 'idle()', '(pointermove)': 'stir($event)', '(pointerleave)': 'left($event)', '(focusin)': 'poke()', '(document:fullscreenchange)': 'turned()', '(document:webkitfullscreenchange)': 'turned()' },
  template: `
    @let t = i18n.t().player;
    <video #video [src]="address()" playsinline preload="metadata" x-webkit-airplay="allow" [attr.aria-label]="name()" (pointerdown)="down($event)" (pointerup)="up($event)" (dblclick)="twice()"
      (loadedmetadata)="known()" (durationchange)="known()" (timeupdate)="moved()" (seeked)="moved(); tell()" (progress)="moved()" (play)="began()" (playing)="waiting.set(false); poke()" (pause)="stopped()" (waiting)="waiting.set(true)" (canplay)="waiting.set(false)" (ratechange)="tell()" (ended)="poke()" (error)="failed.emit()"></video>
    @if (flash(); as f) {
      @for (n of [f.n]; track n) {
        <span class="flash mono" [class.is-ahead]="f.by > 0" aria-hidden="true"><py-icon [name]="f.by > 0 ? 'ahead' : 'back'" [size]="26" />{{ f.by > 0 ? '+' : '−' }}{{ f.sum }} s</span>
      }
    }
    @if (waiting()) {
      <span class="wait" role="status"><span class="sr">{{ t.loading }}</span></span>
    } @else if (!playing()) {
      <button type="button" class="start" tabindex="-1" aria-hidden="true" (click)="toggle()"><py-icon name="play" [size]="30" [solid]="true" /></button>
    }
    @if (blind()) {
      <p class="blind">{{ t.noPicture }}</p>
    }
    <div class="bar" (click)="poke()">
      <py-scrub [time]="time()" [length]="length()" [loaded]="loaded()" [label]="t.position" [of]="t.of" (sought)="seek($event)" />
      <div class="row">
        @if (before()) {
          <button type="button" class="btn btn-ghost" [attr.aria-label]="i18n.t().viewer.previous" [title]="i18n.t().viewer.previous" (click)="go.emit(-1)"><py-icon name="before" [size]="18" [solid]="true" /></button>
        }
        <button type="button" class="btn btn-ghost" [attr.aria-label]="playing() ? t.pause : t.play" (click)="toggle()"><py-icon [name]="playing() ? 'halt' : 'play'" [size]="22" [solid]="true" /></button>
        @if (after()) {
          <button type="button" class="btn btn-ghost" [attr.aria-label]="i18n.t().viewer.next" [title]="i18n.t().viewer.next" (click)="go.emit(1)"><py-icon name="after" [size]="18" [solid]="true" /></button>
        }
        <div class="loud">
          <button type="button" class="btn btn-ghost" [attr.aria-label]="muted() ? t.unmute : t.mute" [title]="(muted() ? t.unmute : t.mute) + ' (M)'" (click)="mute()"><py-icon [name]="muted() ? 'muted' : 'sound'" [size]="20" /></button>
          <input type="range" min="0" max="1" step="0.05" [value]="muted() ? 0 : volume()" [style.--at.%]="muted() ? 0 : volume() * 100" [attr.aria-label]="t.volume" (input)="loud(+$any($event.target).value)" (keydown)="$event.stopPropagation()" />
        </div>
        <span class="time mono">{{ clock(time()) }}<i> / {{ clock(length()) }}</i></span>
        <span class="gap"></span>
        <py-choice [label]="t.rate" [value]="rate()" [now]="speed(rate())" [options]="rates()" [lit]="rate() !== 1" (chosen)="setRate($event)">{{ speed(rate()) }}</py-choice>
        @if (cast()?.ready()) {
          <button type="button" class="btn btn-ghost" [class.is-set]="cast()!.on()" [attr.aria-label]="cast()!.kind === 'airplay' ? t.airplay : t.cast" [title]="cast()!.kind === 'airplay' ? t.airplay : t.cast" (click)="device()"><py-icon [name]="cast()!.kind" [size]="20" /></button>
        }
        @if (canFloat()) {
          <button type="button" class="btn btn-ghost" [attr.aria-label]="t.pip" [title]="t.pip" (click)="float()"><py-icon name="pip" [size]="20" /></button>
        }
        <button type="button" class="btn btn-ghost" [attr.aria-label]="large() ? t.fullEnd : t.full" [title]="(large() ? t.fullEnd : t.full) + ' (F)'" (click)="full()"><py-icon [name]="large() ? 'small' : 'large'" [size]="20" /></button>
      </div>
    </div>
  `,
  styleUrl: './video.scss',
})
export class Video implements AfterViewInit {
  readonly src = input.required<string>();
  readonly name = input.required<string>();
  readonly sha = input<string>();
  readonly origin = input<Origin>();
  /** Someone asked for this very film. */
  readonly autoplay = input(false);
  readonly before = input(false);
  readonly after = input(false);
  readonly go = output<number>();
  readonly failed = output<void>();
  readonly sized = output<{ seconds?: number; width?: number; height?: number }>();

  protected readonly i18n = inject(I18n);
  protected readonly clock = clock;
  protected readonly playing = signal(false);
  protected readonly waiting = signal(false);
  protected readonly time = signal(0);
  protected readonly length = signal(0);
  protected readonly loaded = signal(0);
  protected readonly rate = signal(1);
  protected readonly volume = signal(1);
  protected readonly muted = signal(false);
  protected readonly large = signal(false);
  protected readonly canFloat = signal(false);
  protected readonly cast = signal<Cast | null>(null);
  /** The sound plays, but the browser cannot decode the picture. */
  protected readonly blind = signal(false);
  protected readonly flash = signal<{ by: number; sum: number; n: number } | null>(null);
  private readonly resting = signal(false);
  readonly idle = computed(() => this.resting() && this.playing());
  protected readonly rates = computed(() => RATES.map((value) => ({ value, text: this.speed(value) })));
  /** It begins where it was left. Otherwise the smallest step into the film makes an iPhone show its first picture. */
  protected readonly address = computed(() => `${this.src()}#t=${Math.max(0.001, untracked(() => this.positions.of(this.sha()))?.at ?? 0)}`);

  private readonly positions = inject(Positions);
  private readonly player = inject(Player);
  private readonly now = inject(NowPlaying);
  private readonly toasts = inject(Toasts);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly video = viewChild.required<ElementRef<HTMLVideoElement>>('video');
  private timer = 0;
  private flashTimer = 0;
  private savedAt = 0;
  private touch: { x: number; y: number; at: number } | null = null;
  private tapped = { at: 0, side: 0 };
  private byMouse = false;

  constructor() {
    const leave = () => this.save();
    addEventListener('pagehide', leave);
    inject(DestroyRef).onDestroy(() => {
      removeEventListener('pagehide', leave);
      this.save();
      clearTimeout(this.timer);
      clearTimeout(this.flashTimer);
      const v = this.video().nativeElement;
      this.now.drop(v);
      // Without this the browser goes on loading a film that nobody sees any more.
      v.pause();
      v.removeAttribute('src');
      v.load();
    });
  }

  ngAfterViewInit(): void {
    const v = this.video().nativeElement;
    const apple = v as AppleMedia;
    this.canFloat.set((document.pictureInPictureEnabled && 'requestPictureInPicture' in v) || !!apple.webkitSupportsPresentationMode?.('picture-in-picture'));
    this.cast.set(new Cast(v));
    this.cast()!.watch();
    if (this.autoplay()) this.start();
  }

  // ─── What the film tells ────────────────────────────────────────

  protected known(): void {
    const v = this.video().nativeElement;
    if (Number.isFinite(v.duration)) this.length.set(v.duration);
    this.time.set(v.currentTime);
    this.blind.set(!v.videoWidth);
    this.sized.emit({ seconds: Number.isFinite(v.duration) ? v.duration : undefined, width: v.videoWidth || undefined, height: v.videoHeight || undefined });
  }
  protected moved(): void {
    const v = this.video().nativeElement;
    this.time.set(v.currentTime);
    this.loaded.set(loadedTo(v));
    if (!v.paused && Date.now() - this.savedAt > 5000) this.save();
  }
  protected began(): void {
    this.playing.set(true);
    this.player.hush();
    const v = this.video().nativeElement;
    this.now.take(v, titleOf(this.name()), this.origin()?.name ?? '', this.origin()?.cover ?? '', {
      play: () => this.start(),
      pause: () => v.pause(),
      seekbackward: (d) => this.skip(-(d.seekOffset ?? JUMP)),
      seekforward: (d) => this.skip(d.seekOffset ?? JUMP),
      seekto: (d) => d.seekTime !== undefined && this.seek(d.seekTime),
    });
    this.tell();
    this.poke();
  }
  protected stopped(): void {
    this.playing.set(false);
    this.waiting.set(false);
    this.tell();
    this.save();
  }
  protected tell(): void {
    this.now.tell(this.video().nativeElement);
  }
  private save(): void {
    const v = this.video().nativeElement;
    if (v.readyState < 1 || (!v.played.length && !v.currentTime)) return;
    this.savedAt = Date.now();
    this.positions.note(this.sha(), v.currentTime, v.duration);
  }

  // ─── What one can do ────────────────────────────────────────────

  private start(): void {
    const v = this.video().nativeElement;
    if (v.readyState < 3) this.waiting.set(true);
    v.play().catch(() => this.waiting.set(false)); // wants a finger first, or was stopped at once
  }
  toggle(): void {
    const v = this.video().nativeElement;
    if (v.paused) this.start();
    else v.pause();
  }
  protected seek(to: number): void {
    const v = this.video().nativeElement;
    v.currentTime = Math.max(0, Math.min(to, this.length() || to));
    this.time.set(v.currentTime);
    this.poke();
  }
  protected skip(by: number): void {
    const f = this.flash();
    this.seek(this.video().nativeElement.currentTime + by);
    this.flash.set({ by, sum: Math.abs(by) + (f && f.by === by ? f.sum : 0), n: (f?.n ?? 0) + 1 });
    clearTimeout(this.flashTimer);
    this.flashTimer = window.setTimeout(() => this.flash.set(null), 700);
  }
  protected setRate(rate: number): void {
    this.rate.set(rate);
    this.video().nativeElement.playbackRate = rate;
  }
  protected speed(n: number): string {
    return this.i18n.number(n) + '×';
  }
  protected mute(on = !this.muted()): void {
    this.muted.set(on);
    this.video().nativeElement.muted = on;
    if (!on && !this.volume()) this.loud(0.5);
  }
  protected loud(v: number): void {
    v = Math.max(0, Math.min(1, v));
    this.volume.set(v);
    this.video().nativeElement.volume = v;
    this.mute(!v);
  }
  protected device(): void {
    // The other device fetches the film by itself and has neither the password nor the sign-in.
    if (this.origin()?.guarded) this.toasts.show(this.i18n.t().player.castGuarded);
    else this.cast()!.pick();
  }
  protected float(): void {
    const v = this.video().nativeElement;
    const apple = v as AppleMedia;
    if (document.pictureInPictureElement) void document.exitPictureInPicture();
    else if (document.pictureInPictureEnabled && 'requestPictureInPicture' in v) v.requestPictureInPicture().catch(() => undefined);
    else apple.webkitSetPresentationMode?.(apple.webkitPresentationMode === 'picture-in-picture' ? 'inline' : 'picture-in-picture');
  }
  protected full(): void {
    if (document.fullscreenElement) void document.exitFullscreen();
    else if (document.fullscreenEnabled) this.host.requestFullscreen().catch(() => undefined);
    else (this.video().nativeElement as AppleMedia).webkitEnterFullscreen?.();
  }
  protected turned(): void {
    this.large.set(document.fullscreenElement === this.host);
  }

  /** Returns whether the key meant the film. */
  key(e: KeyboardEvent): boolean {
    const on = e.target as HTMLElement;
    const act = {
      ' ': on.closest('button, a') ? undefined : () => this.toggle(), k: () => this.toggle(), f: () => this.full(), m: () => this.mute(),
      ArrowLeft: () => this.skip(-JUMP), ArrowRight: () => this.skip(JUMP), ArrowUp: () => this.loud(this.volume() + 0.1), ArrowDown: () => this.loud(this.volume() - 0.1),
    }[e.key.length === 1 ? e.key.toLowerCase() : e.key];
    if (!act || e.shiftKey) return false;
    act();
    this.poke();
    return true;
  }

  // ─── Showing and hiding ─────────────────────────────────────────

  /** Shows the buttons, and lets them go again after a while if nobody needs them. */
  protected poke(): void {
    this.resting.set(false);
    clearTimeout(this.timer);
    this.timer = window.setTimeout(() => {
      if (this.host.querySelector('.bar :focus-visible, :popover-open')) this.poke();
      else this.resting.set(true);
    }, REST);
  }
  protected stir(e: PointerEvent): void {
    if (e.pointerType === 'mouse') this.poke();
  }
  protected left(e: PointerEvent): void {
    if (e.pointerType === 'mouse' && !this.host.querySelector(':popover-open')) this.resting.set(true);
  }

  /** Fingers that tap twice jump, see below. */
  protected twice(): void {
    if (this.byMouse) this.full();
  }
  protected down(e: PointerEvent): void {
    this.byMouse = e.pointerType === 'mouse';
    this.touch = e.isPrimary ? { x: e.clientX, y: e.clientY, at: e.timeStamp } : null;
  }
  /** A click stops or goes on. A finger shows or hides the buttons, and two taps at the side jump. Every further one jumps again. */
  protected up(e: PointerEvent): void {
    const from = this.touch;
    this.touch = null;
    if (!from || e.button !== 0) return;
    if (e.pointerType === 'mouse') return this.toggle();
    if (Math.hypot(e.clientX - from.x, e.clientY - from.y) > 12 || e.timeStamp - from.at > 500) return;
    const box = this.host.getBoundingClientRect();
    const at = (e.clientX - box.left) / box.width;
    const side = at < 0.38 ? -1 : at > 0.62 ? 1 : 0;
    const again = side !== 0 && side === this.tapped.side && e.timeStamp - this.tapped.at < (this.flash() ? 2 * TWICE : TWICE);
    this.tapped = { at: e.timeStamp, side };
    if (again) this.skip(side * JUMP);
    else if (this.idle()) this.poke();
    else if (this.playing()) this.resting.set(true);
  }
}

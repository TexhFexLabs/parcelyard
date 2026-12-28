import { Component, ElementRef, computed, effect, input, output, signal, viewChild } from '@angular/core';
import { clock, marks, thin } from '../../core/clock';

/**
 * Where a recording is, and the way to another place in it: the waveform, or a plain line without one. The finger moves
 * over the whole area. For the keyboard and for screen readers there is a real slider in it.
 */
@Component({
  selector: 'py-scrub',
  template: `
    <div #box class="strip" [class.has-wave]="shape()" (pointerdown)="down($event)" (pointermove)="move($event)" (pointerup)="up($event)" (pointercancel)="drop()" (pointerleave)="hover.set(null)">
      @if (shape(); as d) {
        <svg class="rest" [attr.viewBox]="frame()" preserveAspectRatio="none" aria-hidden="true"><path [attr.d]="d" [attr.stroke-width]="thick()" /></svg>
        <svg class="done" [attr.viewBox]="frame()" preserveAspectRatio="none" aria-hidden="true" [style.clip-path]="'inset(0 ' + (100 - percent()) + '% 0 0)'"><path [attr.d]="d" [attr.stroke-width]="thick()" /></svg>
        <span class="needle" [style.left.%]="percent()"></span>
      } @else {
        <div class="line"><div class="loaded" [style.width.%]="share(loaded())"></div><div class="done" [style.width.%]="percent()"></div></div>
        <span class="knob" [style.left.%]="percent()"></span>
      }
      @if (tip(); as x) {
        <span class="tip mono" [style.left.%]="x.at" aria-hidden="true">{{ x.text }}</span>
      }
      <input type="range" min="0" [max]="length() || 1" step="any" [value]="shown()" [disabled]="!length()" [attr.aria-label]="label()" [attr.aria-valuetext]="spoken()" (keydown)="key($event)" (input)="typed($event)" />
    </div>
    @if (ruler() && length()) {
      <div class="ruler mono" aria-hidden="true">
        @for (m of scale(); track m) {
          <span [style.left.%]="share(m)" [class.is-late]="share(m) > 90">{{ time(m) }}</span>
        }
      </div>
    }
  `,
  styles: `
    :host { display: block; min-width: 0; }
    .strip { position: relative; height: var(--scrub, 44px); cursor: pointer; touch-action: pan-y; -webkit-user-select: none; user-select: none; -webkit-touch-callout: none; }
    svg { position: absolute; inset: 0; width: 100%; height: 100%; overflow: visible; }
    path { fill: none; stroke: currentColor; stroke-linecap: round; }
    .rest { color: color-mix(in oklab, var(--fg) 30%, transparent); }
    svg.done { color: var(--accent); }
    .needle { position: absolute; top: 0; bottom: 0; width: 1.5px; margin-left: -0.75px; border-radius: 1px; background: var(--fg); }
    .line { position: absolute; top: 50%; left: 0; right: 0; height: 4px; margin-top: -2px; border-radius: 2px; background: color-mix(in oklab, var(--fg) 20%, transparent); overflow: hidden; div { position: absolute; inset: 0 auto 0 0; } }
    .loaded { background: color-mix(in oklab, var(--fg) 26%, transparent); }
    .line .done { background: var(--accent); }
    .knob { position: absolute; top: 50%; width: 14px; height: 14px; margin: -7px; border-radius: 50%; background: var(--accent); transition: scale var(--dur-1); }
    .strip:active .knob { scale: 1.3; }
    .tip { position: absolute; bottom: calc(100% + 4px); translate: -50% 0; padding: 4px 7px; border-radius: 5px; background: var(--fg); color: var(--bg); font-size: 11.5px; line-height: 1.2; pointer-events: none; }
    input { position: absolute; inset: 0; width: 100%; height: 100%; margin: 0; opacity: 0; pointer-events: none; }
    .strip:has(input:focus-visible) { outline: 2px solid var(--accent); outline-offset: 4px; border-radius: 3px; }
    .ruler { position: relative; height: 20px; margin-top: 8px; border-top: 1px solid var(--rule-2); font-size: 10.5px; line-height: 1; color: var(--fg-3); }
    .ruler span { position: absolute; top: 0; padding: 7px 0 0 5px; border-left: 1px solid var(--rule-2); }
    .ruler .is-late { padding: 0; height: 5px; font-size: 0; }
  `,
})
export class Scrub {
  readonly time$ = input.required<number>({ alias: 'time' });
  readonly length = input.required<number>();
  readonly loaded = input(0);
  readonly wave = input<Uint8Array | null>(null);
  readonly label = input.required<string>();
  readonly of = input.required<(at: string, all: string) => string>();
  readonly ruler = input(false);
  /** Pixels from one bar to the next. */
  readonly pitch = input(4);
  readonly sought = output<number>();

  protected readonly time = clock;
  protected readonly scale = computed(() => marks(this.length()));
  protected readonly hover = signal<number | null>(null);
  /** The place under the finger, until it lets go. */
  private readonly held = signal<number | null>(null);
  protected readonly shown = computed(() => this.held() ?? this.time$());
  protected readonly percent = computed(() => this.share(this.shown()));
  protected readonly spoken = computed(() => this.of()(clock(this.shown()), clock(this.length())));
  protected readonly tip = computed(() => {
    const at = this.held() ?? this.hover();
    return at === null || !this.length() ? null : { at: Math.max(4, Math.min(96, this.share(at))), text: clock(at) };
  });

  private aim = { seen: -1, to: 0 };

  private readonly box = viewChild.required<ElementRef<HTMLElement>>('box');
  private readonly room = signal({ w: 0, h: 0 });
  private readonly bars = computed(() => (this.wave() && this.room().w ? thin(this.wave()!, Math.floor(this.room().w / this.pitch())) : []));
  protected readonly frame = computed(() => `0 0 ${this.room().w || 1} ${this.room().h || 1}`);
  protected readonly thick = computed(() => Math.min(3, (this.room().w / Math.max(1, this.bars().length)) * 0.55));
  protected readonly shape = computed(() => {
    const { w, h } = this.room();
    const bars = this.bars();
    const round = (n: number) => n.toFixed(1);
    return bars.map((v, i) => {
      const x = round(((i + 0.5) * w) / bars.length);
      const half = Math.max(0.05, (v * (h - this.thick())) / 2);
      return `M${x} ${round(h / 2 - half)}V${round(h / 2 + half)}`;
    }).join('');
  });

  constructor() {
    effect((done) => {
      const box = this.box().nativeElement;
      const watch = new ResizeObserver(() => this.room.set({ w: box.clientWidth, h: box.clientHeight }));
      watch.observe(box);
      done(() => watch.disconnect());
    });
  }

  protected share(at: number): number {
    return this.length() ? Math.min(100, Math.max(0, (at / this.length()) * 100)) : 0;
  }

  private under(e: PointerEvent): number {
    const box = this.box().nativeElement.getBoundingClientRect();
    return Math.min(1, Math.max(0, (e.clientX - box.left) / box.width)) * this.length();
  }
  protected down(e: PointerEvent): void {
    if (!this.length() || e.button !== 0 || !e.isPrimary) return;
    this.box().nativeElement.setPointerCapture(e.pointerId);
    this.held.set(this.under(e));
  }
  protected move(e: PointerEvent): void {
    if (this.held() !== null) this.held.set(this.under(e));
    else if (e.pointerType === 'mouse') this.hover.set(this.under(e));
  }
  protected up(e: PointerEvent): void {
    if (this.held() === null) return;
    this.sought.emit(this.under(e));
    this.drop();
  }
  /** The finger wanted to scroll after all. */
  protected drop(): void {
    this.held.set(null);
    this.hover.set(null);
  }

  protected key(e: KeyboardEvent): void {
    // Keys can come faster than the new place gets back here.
    const at = this.aim.seen === this.shown() ? this.aim.to : this.shown();
    let to = { ArrowLeft: at - 5, ArrowDown: at - 5, ArrowRight: at + 5, ArrowUp: at + 5, PageDown: at - 60, PageUp: at + 60, Home: 0, End: this.length() - 1 }[e.key];
    if (to === undefined || e.ctrlKey || e.metaKey || e.altKey) return;
    e.preventDefault();
    e.stopPropagation();
    to = Math.max(0, Math.min(this.length(), to));
    this.aim = { seen: this.shown(), to };
    this.sought.emit(to);
  }
  /** Screen readers move the slider without any key. */
  protected typed(e: Event): void {
    this.sought.emit(Number((e.target as HTMLInputElement).value));
  }
}

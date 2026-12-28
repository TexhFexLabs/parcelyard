import { DestroyRef, ElementRef, Signal, computed, effect, inject, signal } from '@angular/core';

export interface Span {
  from: number;
  to: number;
}

/** The rows to draw, given how far the list has moved up out of the window. */
export function visible(above: number, height: number, row: number, rows: number, spare = 12): Span {
  if (rows <= 80) return { from: 0, to: rows };
  // Steps of a few rows, so that not every pixel of scrolling draws anew.
  const step = 6;
  const first = Math.floor(above / row / step) * step;
  const from = Math.max(0, Math.min(rows - 1, first - spare));
  return { from, to: Math.min(rows, first + Math.ceil(height / row) + step + spare) };
}

/** Draws only the rows of a long list that can be seen. All rows have the same height; the page itself scrolls. */
export class Windowed {
  private readonly span = signal<Span>({ from: 0, to: 80 }, { equal: (a, b) => a.from === b.from && a.to === b.to });
  readonly from = computed(() => Math.min(this.span().from, this.rows()));
  readonly to = computed(() => Math.min(this.span().to, this.rows()));
  readonly before = computed(() => this.from() * this.row());
  readonly after = computed(() => Math.max(0, this.rows() - this.to()) * this.row());

  constructor(
    private readonly host: Signal<ElementRef<HTMLElement> | undefined>,
    private readonly rows: Signal<number>,
    private readonly row: Signal<number>,
  ) {
    let frame = 0;
    const look = () => {
      frame ||= requestAnimationFrame(() => {
        frame = 0;
        this.look();
      });
    };
    addEventListener('scroll', look, { passive: true });
    addEventListener('resize', look, { passive: true });
    inject(DestroyRef).onDestroy(() => {
      cancelAnimationFrame(frame);
      removeEventListener('scroll', look);
      removeEventListener('resize', look);
    });
    effect(() => {
      this.rows();
      this.row();
      if (this.host()) look();
    });
  }

  private look(): void {
    const el = this.host()?.nativeElement;
    if (el) this.span.set(visible(-el.getBoundingClientRect().top, innerHeight, this.row(), this.rows()));
  }

  /** Brings a row into the middle of the window. */
  show(index: number): void {
    const el = this.host()?.nativeElement;
    if (el) scrollTo({ top: scrollY + el.getBoundingClientRect().top + index * this.row() - innerHeight / 2 });
  }
}

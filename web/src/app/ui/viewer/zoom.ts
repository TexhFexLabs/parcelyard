import { Component, ElementRef, inject, input, output, signal, viewChild } from '@angular/core';

/** A picture to look at closely: wheel, two fingers, double click, and dragging once it is larger than its place. A
    swipe across a picture that fits asks for the next one. */
@Component({
  selector: 'py-zoom',
  template: `<img #img [src]="src()" [alt]="alt()" draggable="false" [class.is-moving]="moving()" [class.is-there]="there()" [style.transform]="'translate(' + x() + 'px,' + y() + 'px) scale(' + scale() + ')'" (load)="arrived()" (error)="failed.emit()" />`,
  styles: `
    :host { display: grid; place-items: center; width: 100%; height: 100%; min-height: 0; overflow: hidden; touch-action: none; }
    :host(.is-large) { cursor: grab; }
    :host(.is-large:active) { cursor: grabbing; }
    img { max-width: 100%; max-height: 100%; object-fit: contain; opacity: 0; user-select: none; transition: transform var(--dur-2) var(--ease-out), opacity var(--dur-2); }
    img.is-there { opacity: 1; }
    img.is-moving { transition: none; }
  `,
  host: {
    '[class.is-large]': 'scale() > 1',
    '(wheel)': 'wheel($event)',
    '(dblclick)': 'toggle($event)',
    '(pointerdown)': 'down($event)',
    '(pointermove)': 'move($event)',
    '(pointerup)': 'up($event)',
    '(pointercancel)': 'up($event)',
  },
})
export class Zoom {
  readonly src = input.required<string>();
  readonly alt = input('');
  readonly swiped = output<1 | -1>();
  readonly failed = output<void>();
  readonly sized = output<{ width: number; height: number }>();
  /** Relative to the size at which the whole picture fits. */
  protected readonly scale = signal(1);
  protected readonly x = signal(0);
  protected readonly y = signal(0);
  protected readonly moving = signal(false);
  protected readonly there = signal(false);
  /** Percent of the real size. */
  readonly percent = signal(100);
  private readonly img = viewChild.required<ElementRef<HTMLImageElement>>('img');
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly fingers = new Map<number, { x: number; y: number }>();
  private start = { x: 0, y: 0, at: 0 };
  private pinched = false;

  protected arrived(): void {
    const { naturalWidth: width, naturalHeight: height } = this.img().nativeElement;
    this.there.set(true);
    this.sized.emit({ width, height });
    this.measure();
  }
  private measure(): void {
    const img = this.img().nativeElement;
    if (img.naturalWidth) this.percent.set(Math.round(((img.clientWidth * this.scale()) / img.naturalWidth) * 100));
  }

  fit(): void {
    this.scale.set(1);
    this.x.set(0);
    this.y.set(0);
    this.measure();
  }
  /** One pixel of the picture on one of the screen. */
  real(): void {
    const img = this.img().nativeElement;
    this.zoom(img.naturalWidth / img.clientWidth / this.scale());
  }

  /** Zooms so that the given point, measured from the centre, stays where it is. */
  zoom(by: number, cx = 0, cy = 0): void {
    const img = this.img().nativeElement;
    const most = Math.max(8, (4 * img.naturalWidth) / Math.max(1, img.clientWidth));
    const to = Math.min(most, Math.max(1, this.scale() * by));
    const k = to / this.scale();
    this.scale.set(to);
    this.place(cx - (cx - this.x()) * k, cy - (cy - this.y()) * k);
    this.measure();
  }
  private place(x: number, y: number): void {
    const img = this.img().nativeElement;
    const box = this.host.nativeElement;
    const mx = Math.max(0, (img.clientWidth * this.scale() - box.clientWidth) / 2);
    const my = Math.max(0, (img.clientHeight * this.scale() - box.clientHeight) / 2);
    this.x.set(Math.min(mx, Math.max(-mx, x)));
    this.y.set(Math.min(my, Math.max(-my, y)));
  }
  private fromCentre(p: { x: number; y: number }): [number, number] {
    const r = this.host.nativeElement.getBoundingClientRect();
    return [p.x - r.left - r.width / 2, p.y - r.top - r.height / 2];
  }

  protected wheel(e: WheelEvent): void {
    e.preventDefault();
    this.moving.set(true);
    this.zoom(Math.exp(-e.deltaY * (e.ctrlKey ? 0.01 : 0.0022)), ...this.fromCentre(e));
  }
  protected toggle(e: MouseEvent): void {
    this.moving.set(false);
    if (this.scale() > 1) this.fit();
    else this.zoom(2.5, ...this.fromCentre(e));
  }

  protected down(e: PointerEvent): void {
    if (e.button) return;
    this.host.nativeElement.setPointerCapture(e.pointerId);
    this.fingers.set(e.pointerId, { x: e.clientX, y: e.clientY });
    if (this.fingers.size === 1) {
      this.start = { x: e.clientX, y: e.clientY, at: e.timeStamp };
      this.pinched = false;
    } else this.pinched = true;
    this.moving.set(true);
  }
  protected move(e: PointerEvent): void {
    const was = this.fingers.get(e.pointerId);
    if (!was) return;
    const is = { x: e.clientX, y: e.clientY };
    if (this.fingers.size === 2) {
      const other = [...this.fingers].find(([id]) => id !== e.pointerId)![1];
      const far = (a: typeof is) => Math.hypot(a.x - other.x, a.y - other.y);
      this.zoom(far(is) / Math.max(1, far(was)), ...this.fromCentre({ x: (is.x + other.x) / 2, y: (is.y + other.y) / 2 }));
    } else if (this.scale() > 1) this.place(this.x() + is.x - was.x, this.y() + is.y - was.y);
    else if (e.pointerType !== 'mouse') this.x.set(is.x - this.start.x);
    this.fingers.set(e.pointerId, is);
  }
  protected up(e: PointerEvent): void {
    if (!this.fingers.delete(e.pointerId) || this.fingers.size) return;
    this.moving.set(false);
    if (this.scale() > 1) return;
    const way = e.clientX - this.start.x;
    const fast = Math.abs(way) / Math.max(1, e.timeStamp - this.start.at) > 0.4;
    this.x.set(0);
    if (e.type === 'pointerup' && e.pointerType !== 'mouse' && !this.pinched && Math.abs(way) > (fast ? 30 : 80) && Math.abs(way) > Math.abs(e.clientY - this.start.y)) this.swiped.emit(way < 0 ? 1 : -1);
  }
}

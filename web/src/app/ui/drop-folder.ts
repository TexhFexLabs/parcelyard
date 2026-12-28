import { Directive, inject, input, output, signal } from '@angular/core';
import { Moves } from '../core/moves';

/** Lets dragged files be dropped on something that stands for a folder. null is the top level. */
@Directive({
  selector: '[pyDropFolder]',
  host: {
    '[class.is-target]': 'over()',
    '(dragenter)': 'enter($event)',
    '(dragover)': 'allow($event)',
    '(dragleave)': 'leave($event)',
    '(drop)': 'drop($event)',
  },
})
export class DropFolder {
  readonly pyDropFolder = input.required<string | null>();
  readonly dropName = input.required<string>();
  /** The drag has stayed here for a moment. */
  readonly lingered = output<void>();
  protected readonly over = signal(false);
  private readonly moves = inject(Moves);
  private timer = 0;

  protected enter(e: DragEvent): void {
    if (!this.moves.fits(this.pyDropFolder(), e) || this.over()) return;
    e.preventDefault();
    this.over.set(true);
    this.timer = window.setTimeout(() => this.lingered.emit(), 700);
  }
  protected allow(e: DragEvent): void {
    if (!this.moves.fits(this.pyDropFolder(), e)) return;
    e.preventDefault();
    e.dataTransfer!.dropEffect = 'move';
  }
  protected leave(e: DragEvent): void {
    if ((e.currentTarget as Node).contains(e.relatedTarget as Node | null)) return;
    this.over.set(false);
    clearTimeout(this.timer);
  }
  protected drop(e: DragEvent): void {
    this.over.set(false);
    clearTimeout(this.timer);
    if (!this.moves.fits(this.pyDropFolder(), e)) return;
    e.preventDefault();
    e.stopPropagation();
    void this.moves.to(this.pyDropFolder(), this.dropName());
  }
}

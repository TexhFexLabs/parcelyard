import { AfterViewInit, Component, ElementRef, inject, input, output, viewChild } from '@angular/core';
import { I18n } from '../core/i18n';
import { Icon } from './icon';

let next = 0;

/** A native modal dialog. It opens when it is created; put it under an @if and remove it on (closed). */
@Component({
  selector: 'py-dialog',
  imports: [Icon],
  template: `
    <dialog #dialog [class]="size()" [attr.aria-labelledby]="id" (close)="closed.emit()" (pointerdown)="outside($event)">
      <header>
        <h2 [id]="id">{{ heading() }}</h2>
        <button type="button" class="btn btn-icon btn-ghost" [attr.aria-label]="i18n.t().close" (click)="close()"><py-icon name="close" /></button>
      </header>
      <div class="body"><ng-content /></div>
      <footer><ng-content select="[actions]" /></footer>
    </dialog>
  `,
  styleUrl: './dialog.scss',
})
export class Dialog implements AfterViewInit {
  readonly heading = input.required<string>();
  readonly size = input<'sm' | 'md' | 'xl'>('sm');
  /** A click beside the dialog closes it. Leave it off for forms, so no input is lost. */
  readonly light = input(false);
  readonly closed = output<void>();
  protected readonly i18n = inject(I18n);
  protected readonly id = `dialog-${next++}`;
  private readonly dialog = viewChild.required<ElementRef<HTMLDialogElement>>('dialog');

  ngAfterViewInit(): void {
    this.dialog().nativeElement.showModal();
  }
  close(): void {
    this.dialog().nativeElement.close();
  }
  protected outside(e: PointerEvent): void {
    if (this.light() && e.target === this.dialog().nativeElement) this.close();
  }
}

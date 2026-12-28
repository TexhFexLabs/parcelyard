import { Component, ElementRef, input, output, signal, viewChild } from '@angular/core';
import { Icon } from './icon';

/** A place to choose files or to drop them. Folders are left out, their files would lose their place. */
@Component({
  selector: 'py-drop-zone',
  imports: [Icon],
  template: `
    <div class="zone" [class.is-over]="over()" (dragenter)="enter($event)" (dragover)="enter($event)" (dragleave)="leave($event)" (drop)="drop($event)">
      <py-icon name="upload" [size]="22" />
      <button type="button" class="btn" [class.btn-primary]="strong()" [class.btn-outline]="!strong()" (click)="input.click()">{{ action() }}</button>
      <p class="hint">{{ over() ? dropText() : hint() }}</p>
    </div>
    <input #input type="file" multiple hidden (change)="take(input.files); input.value = ''" />
  `,
  styles: `
    :host { display: block; container-type: inline-size; }
    .zone { display: grid; justify-items: center; gap: 12px; padding: 28px 20px; border: 1px dashed var(--rule-2); border-radius: var(--r-box); text-align: center; transition: border-color var(--dur-1), background-color var(--dur-1); }
    .zone > py-icon { color: var(--fg-3); transition: color var(--dur-1), translate var(--dur-2) var(--ease-out); }
    .is-over { border-color: var(--accent); background: var(--accent-glow); }
    .is-over > py-icon { color: var(--accent); translate: 0 -3px; }
    .hint { max-width: 40ch; text-wrap: pretty; }
    @container (min-width: 620px) {
      .zone { grid-template-columns: auto 1fr auto; align-items: center; justify-items: start; gap: 16px; padding: 16px 18px; text-align: left; }
      .btn { order: 3; }
      .hint { max-width: none; font-size: 13.5px; }
    }
  `,
})
export class DropZone {
  readonly action = input.required<string>();
  readonly hint = input('');
  readonly dropText = input('');
  readonly strong = input(false);
  readonly files = output<File[]>();
  protected readonly over = signal(false);
  private readonly picker = viewChild.required<ElementRef<HTMLInputElement>>('input');

  choose(): void {
    this.picker().nativeElement.click();
  }
  protected enter(e: DragEvent): void {
    if (!e.dataTransfer?.types.includes('Files')) return;
    e.preventDefault();
    this.over.set(true);
  }
  protected leave(e: DragEvent): void {
    if (!(e.currentTarget as Node).contains(e.relatedTarget as Node | null)) this.over.set(false);
  }
  protected drop(e: DragEvent): void {
    e.preventDefault();
    this.over.set(false);
    const files = Array.from(e.dataTransfer?.items ?? [])
      .filter((i) => i.kind === 'file' && !i.webkitGetAsEntry()?.isDirectory)
      .map((i) => i.getAsFile())
      .filter((f) => f !== null);
    if (files.length) this.files.emit(files);
  }
  protected take(list: FileList | null): void {
    if (list?.length) this.files.emit(Array.from(list));
  }
}

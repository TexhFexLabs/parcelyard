import { Component, computed, inject, input, output } from '@angular/core';
import { I18n } from '../core/i18n';
import { qrPath } from '../core/qr';
import { Copy } from './copy';
import { Dialog } from './dialog';
import { Icon } from './icon';
import { Qr } from './qr';

/** Shows a link as a QR code and saves it as a picture. */
@Component({
  selector: 'py-qr-dialog',
  imports: [Copy, Dialog, Icon, Qr],
  template: `
    @let t = i18n.t();
    <py-dialog #d [light]="true" [heading]="t.ways.qr" (closed)="closed.emit()">
      <py-qr [text]="url()" [label]="t.ways.qrOf(name())" />
      <div class="code"><code>{{ url() }}</code><py-copy [text]="url()" /></div>
      <p class="hint">{{ t.ways.qrText }}</p>
      <ng-container actions><button type="button" class="btn btn-primary" (click)="save()"><py-icon name="download" />{{ t.ways.qrSave }}</button></ng-container>
    </py-dialog>
  `,
  styles: `
    py-qr { width: min(100%, 288px); margin: 4px auto 20px; }
    .hint { margin-top: 10px; }
  `,
})
export class QrDialog {
  readonly url = input.required<string>();
  readonly name = input.required<string>();
  readonly closed = output<void>();
  protected readonly i18n = inject(I18n);
  protected readonly code = computed(() => qrPath(this.url()));

  protected save(): void {
    const { path, size } = this.code();
    const scale = Math.ceil(1024 / size);
    const canvas = document.createElement('canvas');
    canvas.width = canvas.height = size * scale;
    const c = canvas.getContext('2d')!;
    c.fillStyle = '#fff';
    c.fillRect(0, 0, canvas.width, canvas.height);
    c.scale(scale, scale);
    c.fillStyle = '#101113';
    c.fill(new Path2D(path));
    canvas.toBlob((blob) => {
      if (!blob) return;
      const a = document.createElement('a');
      a.href = URL.createObjectURL(blob);
      a.download = `${this.name()}.png`;
      a.click();
      setTimeout(() => URL.revokeObjectURL(a.href), 10_000);
    });
  }
}

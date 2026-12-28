import { Component, OnInit, inject, input, output, signal } from '@angular/core';
import { Api, Earlier, StoredFile } from '../core/api';
import { I18n } from '../core/i18n';
import { Toasts } from '../core/toasts';
import { Dialog } from '../ui/dialog';

/** Earlier contents of a file. Bringing one back keeps the current one as well. */
@Component({
  selector: 'py-history-dialog',
  imports: [Dialog],
  template: `
    @let t = i18n.t();
    <py-dialog #d size="md" [light]="true" [heading]="t.files.history" (closed)="closed.emit()">
      <p class="soft about">{{ file().name }}, {{ i18n.size(file().size) }}</p>
      @if (list(); as l) {
        <ul>
          @for (e of l; track e.id) {
            <li>
              <div><b>{{ i18n.date(e.createdAt) }}</b><small class="mono">{{ i18n.size(e.size) }} · {{ e.sha256.slice(0, 12) }} · {{ t.files.historyUntil(i18n.date(e.replacedAt)) }}</small></div>
              <button type="button" class="btn btn-outline btn-sm" (click)="back(e, d)">{{ t.files.historyBack }}</button>
            </li>
          } @empty {
            <li class="soft">{{ t.files.historyNone }}</li>
          }
        </ul>
      }
    </py-dialog>
  `,
  styles: `
    .about { margin-bottom: 12px; font-size: 13.5px; }
    li { display: flex; align-items: center; justify-content: space-between; gap: 12px; min-height: 54px; border-top: 1px solid var(--rule); }
    b { display: block; font-size: 13.5px; font-weight: 550; }
    small { font-size: 11.5px; color: var(--fg-2); }
  `,
})
export class HistoryDialog implements OnInit {
  readonly file = input.required<StoredFile>();
  readonly closed = output<void>();
  protected readonly i18n = inject(I18n);
  protected readonly list = signal<Earlier[] | null>(null);
  private readonly api = inject(Api);
  private readonly toasts = inject(Toasts);

  ngOnInit(): void {
    this.api.get<Earlier[]>(`/files/${this.file().id}/history`).then((l) => this.list.set(l), (err) => this.toasts.fail(err));
  }

  protected async back(e: Earlier, dialog: Dialog): Promise<void> {
    try {
      await this.api.post(`/files/${this.file().id}/history/${e.id}`);
      dialog.close();
    } catch (err) {
      this.toasts.fail(err);
    }
  }
}

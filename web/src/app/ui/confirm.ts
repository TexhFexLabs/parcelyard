import { Component, Injectable, inject, signal } from '@angular/core';
import { I18n } from '../core/i18n';
import { Dialog } from './dialog';

interface Question {
  title: string;
  text: string;
  action: string;
  extra?: string;
  answer: (yes: boolean) => void;
}

/** Asks before anything that cannot be taken back. */
@Injectable({ providedIn: 'root' })
export class Confirm {
  readonly question = signal<Question | null>(null);

  ask(q: Omit<Question, 'answer'>): Promise<boolean> {
    return new Promise((resolve) => this.question.set({ ...q, answer: resolve }));
  }
}

@Component({
  selector: 'py-confirm',
  imports: [Dialog],
  template: `
    @if (confirm.question(); as q) {
      <py-dialog #d [heading]="q.title" (closed)="settle(q)">
        <p class="soft">{{ q.text }}</p>
        @if (q.extra) {
          <p class="note" data-tone="warn">{{ q.extra }}</p>
        }
        <ng-container actions>
          <button type="button" class="btn btn-ghost" autofocus (click)="d.close()">{{ i18n.t().cancel }}</button>
          <button type="button" class="btn btn-danger" (click)="yes = true; d.close()">{{ q.action }}</button>
        </ng-container>
      </py-dialog>
    }
  `,
  styles: `.note { margin-top: 14px; }`,
})
export class ConfirmHost {
  protected readonly confirm = inject(Confirm);
  protected readonly i18n = inject(I18n);
  protected yes = false;

  protected settle(q: Question): void {
    this.confirm.question.set(null);
    q.answer(this.yes);
    this.yes = false;
  }
}

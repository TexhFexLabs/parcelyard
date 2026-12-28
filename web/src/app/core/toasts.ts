import { Injectable, inject, signal } from '@angular/core';
import { ApiError } from './api';
import { I18n } from './i18n';

@Injectable({ providedIn: 'root' })
export class Toasts {
  private readonly i18n = inject(I18n);
  private next = 0;
  readonly list = signal<{ id: number; text: string; error: boolean }[]>([]);

  show(text: string, error = false): void {
    const id = this.next++;
    this.list.update((l) => [...l.slice(-2), { id, text, error }]);
    setTimeout(() => this.list.update((l) => l.filter((t) => t.id !== id)), error ? 8000 : 3500);
  }

  fail(err: unknown): void {
    this.show(this.i18n.error(err), true);
    if (!(err instanceof ApiError)) console.error(err);
  }

  async copy(text: string): Promise<boolean> {
    try {
      // Without https, so at home, browsers only offer the old way.
      if (navigator.clipboard) await navigator.clipboard.writeText(text);
      else if (!copyByHand(text)) throw new Error('refused');
      this.show(this.i18n.t().copied);
      return true;
    } catch {
      this.show(this.i18n.t().copyFailed, true);
      return false;
    }
  }
}

function copyByHand(text: string): boolean {
  const before = document.activeElement as HTMLElement | null;
  const field = document.createElement('textarea');
  field.value = text;
  field.readOnly = true;
  field.style.cssText = 'position: fixed; opacity: 0';
  // Everything outside an open dialog cannot take the focus.
  (before?.closest('dialog') ?? document.body).append(field);
  field.select();
  try {
    return document.execCommand('copy');
  } finally {
    field.remove();
    before?.focus();
  }
}

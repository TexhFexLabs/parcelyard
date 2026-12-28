import { Injectable, inject, signal } from '@angular/core';
import { Api } from './api';
import { I18n } from './i18n';
import { inLanes } from './lanes';
import { Toasts } from './toasts';

/** Marks what is dragged as our own, files from the desktop do not have it. */
export const DRAG_TYPE = 'application/x-parcelyard';

export interface Load {
  files: string[];
  folders: string[];
}

/** Moving files and folders, by dragging or through the menu. */
@Injectable({ providedIn: 'root' })
export class Moves {
  /** What is being dragged right now. */
  readonly load = signal<Load | null>(null);
  /** Goes up after every change, so lists and the tree know when to read again. */
  readonly changed = signal(0);
  private readonly api = inject(Api);
  private readonly i18n = inject(I18n);
  private readonly toasts = inject(Toasts);

  /** A folder cannot go into itself. The server also refuses folders further down. */
  fits(target: string | null, e: DragEvent): boolean {
    const load = this.load();
    return !!load && !!e.dataTransfer?.types.includes(DRAG_TYPE) && (target === null || !load.folders.includes(target));
  }

  async to(target: string | null, name: string, load = this.load()): Promise<boolean> {
    this.load.set(null);
    if (!load) return false;
    try {
      await inLanes(load.folders, (id) => this.api.patch('/folders/' + id, { move: true, folder: target }));
      await inLanes(load.files, (id) => this.api.patch('/files/' + id, { move: true, folder: target }));
      this.toasts.show(this.i18n.t().find.moved(load.files.length + load.folders.length, name));
      return true;
    } catch (err) {
      this.toasts.fail(err);
      return false;
    } finally {
      this.changed.update((n) => n + 1);
    }
  }
}

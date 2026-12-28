import { Injectable, computed, inject, signal } from '@angular/core';
import { Api, PreviewKind } from './api';
import { recallNumber, remember } from './memory';

/** A file or folder that somebody else on this server lets us look at. */
export interface GivenItem {
  id: string;
  kind: 'file' | 'folder';
  name: string;
  size: number;
  sha256?: string;
  items: number;
  /** Name of the account, empty for the owner of the server. */
  from: string;
  createdAt: number;
  preview: PreviewKind;
  thumb: boolean;
  url?: string;
}

/** What others have shared inside of this server. Knows as well how much of it is new since the last look. */
@Injectable({ providedIn: 'root' })
export class Given {
  readonly items = signal<GivenItem[] | null>(null);
  /** There is somebody to share with. */
  readonly others = signal(false);
  private readonly seen = signal(recallNumber('given_seen'));
  readonly fresh = computed(() => this.items()?.filter((x) => x.createdAt > this.seen()).length ?? 0);
  private readonly api = inject(Api);

  async load(): Promise<void> {
    const { items, others } = await this.api.get<{ items: GivenItem[]; others: boolean }>('/given');
    this.items.set(items);
    this.others.set(others);
  }
  isNew(x: GivenItem): boolean {
    return x.createdAt > this.seen();
  }
  /** Called when the page is left, so what is new stays marked while it is on show. */
  looked(): void {
    const last = Math.max(0, ...(this.items() ?? []).map((x) => x.createdAt));
    if (last <= this.seen()) return;
    this.seen.set(last);
    remember('given_seen', String(last));
  }
}

import { Injectable, computed, inject, signal } from '@angular/core';
import { Api, Tag, TagColor } from './api';

export const TAG_COLORS: TagColor[] = ['grey', 'red', 'amber', 'green', 'teal', 'blue', 'violet', 'pink'];

@Injectable({ providedIn: 'root' })
export class Tags {
  readonly list = signal<Tag[]>([]);
  private readonly by = computed(() => new Map(this.list().map((t) => [t.id, t])));
  private readonly api = inject(Api);

  async load(): Promise<void> {
    this.list.set(await this.api.get<Tag[]>('/tags'));
  }

  of(ids: string[] | undefined): Tag[] {
    return (ids ?? []).map((id) => this.by().get(id)).filter((t) => t !== undefined);
  }
}

import { Injectable, computed, inject, signal } from '@angular/core';
import { Api, Branch } from './api';

export interface Node extends Branch {
  level: number;
  open: boolean;
  /** Place among its siblings, for screen readers. */
  at: number;
  of: number;
}

/** The folders beside the files. A level is loaded when it is opened for the first time. */
@Injectable({ providedIn: 'root' })
export class Tree {
  private readonly api = inject(Api);
  private readonly levels = signal<ReadonlyMap<string, Branch[]>>(new Map());
  private readonly open = signal<ReadonlySet<string>>(new Set());
  readonly loaded = computed(() => this.levels().has(''));

  /** What is visible, from top to bottom. */
  readonly nodes = computed<Node[]>(() => {
    const out: Node[] = [];
    const walk = (parent: string, level: number) => {
      const list = this.levels().get(parent) ?? [];
      list.forEach((b, i) => {
        const open = b.folders > 0 && this.open().has(b.id);
        out.push({ ...b, level, open, at: i + 1, of: list.length });
        if (open && level < 100) walk(b.id, level + 1);
      });
    };
    walk('', 1);
    return out;
  });

  private async fetch(parent: string): Promise<[string, Branch[]]> {
    return [parent, await this.api.get<Branch[]>('/folders' + (parent ? '?parent=' + parent : ''))];
  }

  async expand(id: string): Promise<void> {
    if (!this.levels().has(id)) {
      const [, list] = await this.fetch(id);
      this.levels.update((l) => new Map(l).set(id, list));
    }
    this.open.update((o) => new Set(o).add(id));
  }
  collapse(id: string): void {
    this.open.update((o) => new Set([...o].filter((x) => x !== id)));
  }

  /** Opens everything above a folder. */
  async reveal(above: string[]): Promise<void> {
    for (const id of above) if (!this.open().has(id)) await this.expand(id);
  }

  /** Reads what is open again after something has changed. */
  async reload(): Promise<void> {
    const fresh = await Promise.all(['', ...[...this.open()].filter((id) => this.levels().has(id))].map((id) => this.fetch(id)));
    this.levels.set(new Map(fresh));
    const there = new Set(fresh.flatMap(([, list]) => list.map((b) => b.id)));
    this.open.update((o) => new Set([...o].filter((id) => there.has(id))));
  }
}

import { Signal, computed, signal } from '@angular/core';

/** What is ticked in a list. With the Shift key everything from the last tick to this one follows. */
export class Selection {
  readonly set = signal<ReadonlySet<string>>(new Set());
  readonly size = computed(() => this.set().size);
  readonly all = computed(() => this.size() > 0 && this.size() === this.ids().length);
  readonly some = computed(() => this.size() > 0 && !this.all());
  private anchor = '';

  constructor(private readonly ids: Signal<string[]>) {}

  has(id: string): boolean {
    return this.set().has(id);
  }
  list(): string[] {
    return this.ids().filter((id) => this.has(id));
  }
  toggle(id: string, range = false): void {
    const ids = this.ids();
    const from = ids.indexOf(this.anchor);
    const to = ids.indexOf(id);
    const next = new Set(this.set());
    const on = !next.has(id);
    // All of the range takes on what the last one gets.
    const some = range && from >= 0 ? ids.slice(Math.min(from, to), Math.max(from, to) + 1) : [id];
    for (const x of some) on ? next.add(x) : next.delete(x);
    this.set.set(next);
    this.anchor = id;
  }
  toggleAll(): void {
    this.set.set(this.all() ? new Set() : new Set(this.ids()));
  }
  clear(): void {
    this.set.set(new Set());
  }
  /** Forgets what is not in the list any more. */
  keep(): void {
    const there = new Set(this.ids());
    if ([...this.set()].some((id) => !there.has(id))) this.set.update((s) => new Set([...s].filter((id) => there.has(id))));
  }

  /** Clicks beside the name: with Shift or Ctrl they select. */
  pick(e: MouseEvent, id: string): void {
    if ((e.target as Element).closest('a, button, input, label, [popover]') || !(e.shiftKey || e.metaKey || e.ctrlKey)) return;
    this.toggle(id, e.shiftKey);
  }
  /** Otherwise the browser marks the text in between. */
  calm(e: MouseEvent): void {
    if (e.shiftKey) e.preventDefault();
  }
}

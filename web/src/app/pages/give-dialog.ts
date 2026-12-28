import { Component, OnInit, computed, inject, input, output, signal, viewChild } from '@angular/core';
import { Api } from '../core/api';
import { I18n } from '../core/i18n';
import { Toasts } from '../core/toasts';
import { Choices, Option } from '../ui/choices';
import { Dialog } from '../ui/dialog';
import { Loading } from '../ui/loading';

export interface GiveTarget {
  kind: 'file' | 'folder';
  id: string;
  name: string;
}
interface Person {
  id: string;
  name: string;
  role: 'admin' | 'member' | 'reader';
}

/** Lets others with an account on this server look at a file or folder, without a link. */
@Component({
  selector: 'py-give-dialog',
  imports: [Choices, Dialog, Loading],
  template: `
    @let t = i18n.t();
    <py-dialog #d [heading]="t.given.title" (closed)="closed.emit()">
      <p class="soft">{{ target().kind === 'folder' ? t.given.folderText(target().name) : t.given.fileText(target().name) }}</p>
      @if (people(); as all) {
        <py-choices [label]="t.given.title" [options]="options()" [value]="who()" (valueChange)="who.set($any($event))" />
        @if (who() === 'some') {
          <ul class="box">
            @for (p of all; track p.id) {
              <li><label><input type="checkbox" [checked]="chosen().includes(p.id)" (change)="toggle(p.id)" /><b class="cut">{{ p.name || t.given.owner }}</b><small>{{ p.role === 'admin' ? t.given.ownerRole : t.users.roles[p.role] }}</small></label></li>
            }
          </ul>
        }
      } @else {
        <py-loading />
      }
      <ng-container actions>
        <button type="button" class="btn btn-ghost" (click)="d.close()">{{ t.cancel }}</button>
        <button type="button" class="btn btn-primary" [disabled]="busy() || !people() || (who() === 'some' && !chosen().length)" (click)="save()">{{ t.save }}</button>
      </ng-container>
    </py-dialog>
  `,
  styles: `
    py-choices { margin-top: 18px; }
    ul { margin-top: 12px; max-height: 240px; overflow-y: auto; }
    li + li { border-top: 1px solid var(--rule); }
    label { display: flex; align-items: center; gap: 12px; min-height: 44px; padding: 0 16px; font-size: 13.5px; cursor: pointer; &:hover { background: var(--hover); } b { flex: 1; font-weight: 550; } small { font-size: 12px; color: var(--fg-2); } }
  `,
})
export class GiveDialog implements OnInit {
  readonly target = input.required<GiveTarget>();
  readonly closed = output<void>();
  readonly saved = output<void>();
  protected readonly i18n = inject(I18n);
  protected readonly people = signal<Person[] | null>(null);
  protected readonly who = signal<'none' | 'all' | 'some'>('none');
  protected readonly chosen = signal<string[]>([]);
  protected readonly busy = signal(false);
  protected readonly options = computed<Option[]>(() => {
    const t = this.i18n.t().given;
    return [
      { id: 'none', title: t.none, text: t.noneText },
      { id: 'all', title: t.all, text: t.allText },
      { id: 'some', title: t.some, text: t.someText, off: this.people()?.length ? undefined : t.nobody },
    ];
  });
  private readonly dialog = viewChild.required(Dialog);
  private readonly api = inject(Api);
  private readonly toasts = inject(Toasts);

  async ngOnInit(): Promise<void> {
    try {
      const [people, now] = await Promise.all([this.api.get<Person[]>('/people'), this.api.get<{ to: string[] }>(this.path())]);
      this.who.set(!now.to.length ? 'none' : now.to[0] === 'all' ? 'all' : 'some');
      // Somebody who is locked at the moment is not in the list, but keeps the place.
      this.chosen.set(now.to.filter((id) => id !== 'all'));
      this.people.set(people);
    } catch (err) {
      this.toasts.fail(err);
      this.closed.emit();
    }
  }

  protected toggle(id: string): void {
    this.chosen.update((l) => (l.includes(id) ? l.filter((x) => x !== id) : [...l, id]));
  }

  protected async save(): Promise<void> {
    this.busy.set(true);
    try {
      await this.api.put(this.path(), { to: this.who() === 'all' ? ['all'] : this.who() === 'some' ? this.chosen() : [] });
      this.toasts.show(this.i18n.t().saved);
      this.saved.emit();
      this.dialog().close();
    } catch (err) {
      this.toasts.fail(err);
    } finally {
      this.busy.set(false);
    }
  }

  private path(): string {
    return `/${this.target().kind}s/${this.target().id}/given`;
  }
}

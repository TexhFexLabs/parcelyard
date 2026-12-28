import { Component, computed, inject, input, output, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Api, StoredFile, Tag, TagColor } from '../core/api';
import { I18n } from '../core/i18n';
import { Moves } from '../core/moves';
import { TAG_COLORS, Tags } from '../core/tags';
import { Toasts } from '../core/toasts';
import { Confirm } from '../ui/confirm';
import { Dialog } from '../ui/dialog';
import { Icon } from '../ui/icon';
import { TagChip } from '../ui/tag-chip';

/** Puts tags on files, and makes, changes and removes the tags themselves. Without files only the latter. */
@Component({
  selector: 'py-tags-dialog',
  imports: [Dialog, FormsModule, Icon, TagChip],
  template: `
    @let t = i18n.t();
    <py-dialog #d [heading]="t.tags.title" [light]="true" (closed)="closed.emit()">
      @if (files().length) {
        <p class="soft about cut">{{ files().length === 1 ? files()[0].name : t.tags.about(files().length) }}</p>
      }
      @if (tags.list().length) {
        <ul>
          @for (tag of tags.list(); track tag.id) {
            <li>
              @if (editing() === tag.id) {
                <form (ngSubmit)="save(tag)">
                  <input class="input" name="name" autocomplete="off" autofocus required maxlength="40" [attr.aria-label]="t.shares.name" [(ngModel)]="name" (keydown.escape)="$event.preventDefault(); editing.set('')" />
                  <div class="colors" role="radiogroup" [attr.aria-label]="t.tags.color">
                    @for (c of colors; track c) {
                      <label [title]="t.tags.colors[c]"><input type="radio" name="color" class="sr" [value]="c" [checked]="c === color()" (change)="color.set(c)" /><i [attr.data-tag]="c"></i><span class="sr">{{ t.tags.colors[c] }}</span></label>
                    }
                  </div>
                  <div class="end">
                    <button type="button" class="btn btn-ghost btn-sm danger" (click)="remove(tag)">{{ t.delete }}</button>
                    <span></span>
                    <button type="button" class="btn btn-ghost btn-sm" (click)="editing.set('')">{{ t.cancel }}</button>
                    <button class="btn btn-outline btn-sm" [disabled]="!name().trim()">{{ t.save }}</button>
                  </div>
                </form>
              } @else {
                @if (files().length) {
                  <label class="line"><input type="checkbox" [checked]="has(tag) === files().length" [indeterminate]="has(tag) > 0 && has(tag) < files().length" (change)="put(tag, $any($event.target).checked)" /><py-tag [tag]="tag" /></label>
                } @else {
                  <span class="line"><py-tag [tag]="tag" /><small class="mono">{{ t.tags.files(tag.files) }}</small></span>
                }
                <button type="button" class="btn btn-icon btn-ghost" [attr.aria-label]="t.tags.edit(tag.name)" (click)="edit(tag)"><py-icon name="edit" [size]="14" /></button>
              }
            </li>
          }
        </ul>
      } @else {
        <p class="soft none">{{ t.tags.none }}</p>
      }
      <form class="with-button" (ngSubmit)="create()">
        <input class="input" name="fresh" autocomplete="off" maxlength="40" [placeholder]="t.tags.name" [attr.aria-label]="t.tags.name" [(ngModel)]="fresh" />
        <button class="btn btn-outline" [disabled]="!fresh().trim()">{{ t.tags.add }}</button>
      </form>
    </py-dialog>
  `,
  styles: `
    .about { margin-bottom: 10px; font-size: 13px; }
    .none { font-size: 13.5px; }
    ul { max-height: 46dvh; margin: 0 -8px; padding: 0 8px; overflow-y: auto; }
    li { display: flex; align-items: center; min-height: 42px; & + li { border-top: 1px solid var(--rule); } }
    li form { flex: 1; min-width: 0; padding: 12px 0; }
    .line { display: flex; flex: 1; align-items: center; gap: 12px; min-width: 0; min-height: 42px; py-tag { flex: 1; max-width: none; font-size: 13px; color: var(--fg); } small { font-size: 11.5px; color: var(--fg-3); } }
    label.line { cursor: pointer; }
    .colors { display: flex; gap: 4px; margin: 10px 0 8px -4px; }
    .colors label { display: grid; place-items: center; width: 30px; height: 30px; border-radius: 50%; cursor: pointer; }
    .colors i { width: 18px; height: 18px; border-radius: 6px; background: var(--tag); transition: scale var(--dur-1); }
    .colors label:hover i { scale: 1.12; }
    .colors :checked + i { box-shadow: 0 0 0 2px var(--bg-2), 0 0 0 4px var(--fg); }
    .colors :focus-visible + i { outline: 2px solid var(--accent); outline-offset: 5px; }
    .end { display: flex; gap: 6px; span { flex: 1; } }
    .danger { margin-left: -10px; color: var(--error); }
    .with-button { margin-top: 18px; }
  `,
})
export class TagsDialog {
  readonly files = input<StoredFile[]>([]);
  readonly closed = output<void>();
  protected readonly i18n = inject(I18n);
  protected readonly tags = inject(Tags);
  protected readonly colors = TAG_COLORS;
  protected readonly editing = signal('');
  protected readonly name = signal('');
  protected readonly color = signal<TagColor>('grey');
  protected readonly fresh = signal('');
  /** What was changed here, on top of what the files came with. */
  private readonly now = signal<Record<string, boolean>>({});
  private readonly before = computed(() => {
    const count = new Map<string, number>();
    for (const f of this.files()) for (const id of f.tags ?? []) count.set(id, (count.get(id) ?? 0) + 1);
    return count;
  });
  private readonly api = inject(Api);
  private readonly toasts = inject(Toasts);
  private readonly confirm = inject(Confirm);
  private readonly moves = inject(Moves);

  constructor() {
    this.tags.load().catch((err) => this.toasts.fail(err));
  }

  protected has(tag: Tag): number {
    const now = this.now()[tag.id];
    return now === undefined ? (this.before().get(tag.id) ?? 0) : now ? this.files().length : 0;
  }

  private async act(what: () => Promise<unknown>): Promise<boolean> {
    try {
      await what();
      await this.tags.load();
      this.moves.changed.update((n) => n + 1);
      return true;
    } catch (err) {
      this.toasts.fail(err);
      return false;
    }
  }

  protected async put(tag: Tag, on: boolean): Promise<void> {
    const was = this.now();
    this.now.set({ ...was, [tag.id]: on });
    const files = this.files().map((f) => f.id);
    if (!(await this.act(() => this.api.post('/files/tags', { files, [on ? 'add' : 'remove']: [tag.id] })))) this.now.set(was);
  }

  protected async create(): Promise<void> {
    const name = this.fresh().trim();
    // The next colour in line, so that new tags differ without choosing.
    const color = TAG_COLORS[(this.tags.list().length + 1) % TAG_COLORS.length];
    let made: Tag | undefined;
    if (!name || !(await this.act(async () => (made = await this.api.post<Tag>('/tags', { name, color }))))) return;
    this.fresh.set('');
    if (this.files().length) await this.put(made!, true);
  }

  protected edit(tag: Tag): void {
    this.name.set(tag.name);
    this.color.set(tag.color);
    this.editing.set(tag.id);
  }
  protected async save(tag: Tag): Promise<void> {
    if (await this.act(() => this.api.put('/tags/' + tag.id, { name: this.name().trim(), color: this.color() }))) this.editing.set('');
  }
  protected async remove(tag: Tag): Promise<void> {
    const t = this.i18n.t();
    if (await this.confirm.ask({ title: t.tags.removeTitle(tag.name), text: t.tags.removeText(tag.files), action: t.delete })) await this.act(() => this.api.delete('/tags/' + tag.id));
  }
}

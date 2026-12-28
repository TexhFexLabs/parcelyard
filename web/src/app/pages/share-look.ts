import { Component, computed, effect, inject, input, output, signal, untracked } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Api, Share } from '../core/api';
import { I18n } from '../core/i18n';
import { shrink } from '../core/picture';
import { Theme } from '../core/theme';
import { Toasts } from '../core/toasts';
import { Accent } from '../ui/accent';
import { Icon } from '../ui/icon';
import { Mark } from '../ui/mark';
import { PageText } from '../ui/page-text';
import { ShareFace } from '../ui/share-face';

/** Name, words, picture and colour of the page, with a preview of what is not saved yet. */
@Component({
  selector: 'py-share-look',
  imports: [Accent, FormsModule, Icon, Mark, PageText, ShareFace],
  template: `
    @let t = i18n.t();
    @let s = share();
    <header><h2 id="h-page">{{ t.share.page }}</h2></header>
    <form class="pad" (ngSubmit)="save()">
      <div class="field">
        <span class="label">{{ t.share.cover }} <small>{{ t.optional }}</small></span>
        <div class="cover">
          @if (s.cover) {
            <img [src]="cover()" [alt]="t.share.coverAlt" />
          }
          <div>
            <button type="button" class="btn btn-outline btn-sm" (click)="file.click()">{{ s.cover ? t.share.coverReplace : t.share.coverChoose }}</button>
            @if (s.cover) {
              <button type="button" class="btn btn-ghost btn-sm" (click)="removeCover()">{{ t.remove }}</button>
            }
            <p class="hint">{{ t.share.coverText }}</p>
          </div>
          <input #file type="file" accept="image/jpeg,image/png,image/webp" hidden (change)="setCover(file)" />
        </div>
      </div>
      <label class="field"><span class="label">{{ t.share.name }}</span><input class="input" name="name" autocomplete="off" required maxlength="200" [(ngModel)]="name" /></label>
      <label class="field"><span class="label">{{ t.share.description }} <small>{{ t.optional }}</small></span><textarea class="input" name="description" maxlength="10000" [(ngModel)]="description"></textarea></label>
      <label class="field"><span class="label">{{ t.look.text }} <small>{{ t.optional }}</small></span><textarea class="input mono text" name="text" maxlength="10000" spellcheck="true" [(ngModel)]="text"></textarea><span class="hint">{{ t.look.textHint }}</span></label>
      <fieldset class="field">
        <legend class="label">{{ t.look.accent }}</legend>
        <div class="colours">
          @for (c of colours; track c) {
            <button type="button" class="dot" [pyAccent]="c || '#ff5a36'" [class.is-on]="accent() === c" [attr.aria-pressed]="accent() === c" [attr.aria-label]="c || t.look.accentNone" [title]="c || t.look.accentNone" (click)="accent.set(c)"></button>
          }
          <label class="own" [class.is-on]="!colours.includes(accent())"><input type="color" name="accent" [attr.aria-label]="t.look.accentOwn" [value]="accent() || '#ff5a36'" (input)="accent.set($any($event.target).value)" /><span>{{ t.look.accentOwn }}</span></label>
        </div>
        <p class="hint">{{ t.look.accentText }}</p>
      </fieldset>
      <div class="save"><button class="btn btn-primary" [disabled]="busy() || !changed() || !name().trim()">{{ t.save }}</button></div>
    </form>
    <section class="view" [attr.aria-label]="t.look.preview">
      <div class="bar">
        <h3>{{ t.look.preview }}</h3>
        <div class="modes" role="group" [attr.aria-label]="t.look.preview">
          <button type="button" [class.is-on]="dark()" [attr.aria-pressed]="dark()" (click)="dark.set(true)">{{ t.look.previewDark }}</button>
          <button type="button" [class.is-on]="!dark()" [attr.aria-pressed]="!dark()" (click)="dark.set(false)">{{ t.look.previewLight }}</button>
        </div>
      </div>
      <div class="paper" [attr.data-theme]="dark() ? 'dark' : 'light'" [pyAccent]="accent()" [dark]="dark()">
        <py-share-face [name]="name() || s.name" [description]="description()" [cover]="cover()" [tight]="true">
          <div get class="box get">
            <span class="btn btn-primary btn-block big" [class.tinted]="accent()"><py-mark [size]="20" />{{ s.kind === 'request' ? t.guest.choose : s.kind === 'folder' ? t.guest.zip : t.visit.download }}</span>
            @if (s.kind !== 'request') {
              <p class="mono"><py-icon name="file" [size]="12" />{{ t.kinds.count(count()) }}, {{ i18n.size(s.totalSize) }}</p>
            }
          </div>
          <div more class="more">
            @if (text().trim()) {
              <py-page-text [text]="text()" />
            }
          </div>
        </py-share-face>
      </div>
      <p class="hint">{{ t.look.previewText }}</p>
    </section>
  `,
  styles: `
    :host { display: block; }
    header { display: flex; align-items: center; min-height: 60px; padding: 0 24px; border-bottom: 1px solid var(--rule); }
    .pad { padding: 22px 24px; }
    .pad > .field { max-width: 720px; }
    .cover { display: flex; align-items: center; gap: 18px; }
    .cover img { width: 176px; aspect-ratio: 16 / 9; object-fit: cover; border-radius: var(--r-ui); outline: 1px solid var(--image-edge); outline-offset: -1px; }
    .cover .hint { margin-top: 6px; }
    .text { min-height: 120px; font-size: 13px; }
    fieldset { border: 0; min-width: 0; }
    legend { padding: 0; margin-bottom: 8px; }
    .colours { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; }
    .dot { width: 28px; height: 28px; border-radius: 50%; background: var(--accent); box-shadow: 0 0 0 1px var(--image-edge) inset; }
    .dot.is-on { box-shadow: 0 0 0 3px var(--bg-2), 0 0 0 5px var(--fg); }
    .own { display: inline-flex; align-items: center; gap: 8px; min-height: 28px; margin-left: 6px; font-size: 13px; color: var(--fg-2); cursor: pointer; }
    .own.is-on { color: var(--fg); }
    .own input { width: 28px; height: 28px; padding: 0; border: 0; border-radius: 50%; overflow: hidden; background: none; cursor: pointer; }
    .own input::-webkit-color-swatch-wrapper { padding: 0; }
    .own input::-webkit-color-swatch { border: 1px solid var(--rule-2); border-radius: 50%; }
    .save { display: flex; justify-content: flex-end; margin-top: 20px; }
    .view { padding: 16px 24px 22px; border-top: 1px solid var(--rule); }
    .bar { display: flex; align-items: center; justify-content: space-between; margin-bottom: 12px; }
    .modes { display: flex; padding: 2px; border: 1px solid var(--rule-2); border-radius: var(--r-ui); }
    .modes button { min-height: 26px; padding: 0 10px; border-radius: 4px; font: 600 11.5px/1 var(--font-mono); color: var(--fg-2); }
    .modes .is-on { background: var(--fg); color: var(--bg); }
    .paper { max-height: 620px; padding: 28px 28px 0; border: 1px solid var(--rule-2); border-radius: var(--r-box); background: var(--bg); color: var(--fg); overflow: auto; }
    .view > .hint { margin-top: 10px; }
    .get { grid-column: 2; grid-row: 1 / 3; align-self: start; padding: 18px; }
    .get p { display: flex; align-items: center; gap: 6px; margin-top: 12px; font-size: 11.5px; color: var(--fg-2); }
    .big { min-height: 48px; gap: 12px; }
    .big.tinted { background: var(--accent); color: var(--on-accent); }
    .big.tinted py-mark { --accent: var(--on-accent); }
    .more { margin-top: 32px; }
    @container (max-width: 812px) { .get { grid-column: 1; grid-row: auto; margin-top: 24px; } }
    @media (max-width: 600px) { header, .pad, .view { padding-left: 16px; padding-right: 16px; } .paper { padding: 16px 16px 0; } .cover { flex-direction: column; align-items: flex-start; } .cover img { width: 100%; } }
    @media (max-width: 720px), (pointer: coarse) { .modes { padding: 0; } .modes button { min-height: 40px; min-width: 56px; } .dot, .own input { width: 40px; height: 40px; } .own { min-height: 40px; } .colours { gap: 8px; } .own { margin-left: 0; } }
  `,
})
export class ShareLook {
  readonly share = input.required<Share>();
  readonly changedShare = output<Share>();
  protected readonly i18n = inject(I18n);
  protected readonly colours = ['', '#e0a100', '#3fa34d', '#1fa3a3', '#3b82f6', '#8b5cf6', '#e0488b'];
  protected readonly name = signal('');
  protected readonly description = signal('');
  protected readonly text = signal('');
  protected readonly accent = signal('');
  protected readonly dark = signal(inject(Theme).dark());
  protected readonly busy = signal(false);
  protected readonly cover = computed(() => (this.share().cover ? `/api/admin/shares/${this.share().id}/cover?v=${this.share().cover}` : ''));
  protected readonly count = computed(() => (this.share().kind === 'files' ? (this.share().versions?.[0]?.items.length ?? 0) : this.share().fileCount));
  protected readonly changed = computed(() => {
    const s = this.share();
    return this.name().trim() !== s.name || this.description().trim() !== s.description || this.text().trim() !== s.text || this.accent() !== s.accent;
  });
  /** What the fields were filled from. Other changes to the share leave them alone. */
  private readonly source = computed(() => ({ id: this.share().id, name: this.share().name, description: this.share().description, text: this.share().text, accent: this.share().accent }), { equal: (a, b) => JSON.stringify(a) === JSON.stringify(b) });
  private readonly api = inject(Api);
  private readonly toasts = inject(Toasts);

  constructor() {
    effect(() => {
      const s = this.source();
      untracked(() => {
        this.name.set(s.name);
        this.description.set(s.description);
        this.text.set(s.text);
        this.accent.set(s.accent);
      });
    });
  }

  protected save(): Promise<void> {
    return this.act(() => this.api.patch<Share>('/shares/' + this.share().id, { name: this.name(), description: this.description(), text: this.text(), accent: this.accent() }));
  }
  protected async setCover(input: HTMLInputElement): Promise<void> {
    const file = input.files?.[0];
    input.value = '';
    if (file) await this.act(async () => this.api.put<Share>(`/shares/${this.share().id}/cover`, await shrink(file)));
  }
  protected removeCover(): Promise<void> {
    return this.act(() => this.api.delete<Share>(`/shares/${this.share().id}/cover`));
  }

  private async act(what: () => Promise<Share>): Promise<void> {
    this.busy.set(true);
    try {
      this.changedShare.emit(await what());
      this.toasts.show(this.i18n.t().saved);
    } catch (err) {
      this.toasts.fail(err);
    } finally {
      this.busy.set(false);
    }
  }
}

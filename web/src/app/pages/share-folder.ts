import { Component, computed, effect, inject, input, output, signal, untracked } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { Api, Share, ShareRules } from '../core/api';
import { I18n } from '../core/i18n';
import { Toasts } from '../core/toasts';
import { Dialog } from '../ui/dialog';
import { Icon } from '../ui/icon';
import { Picker } from '../ui/picker';

const GB = 1e9;

/** The folder behind a share or a request, and what a request may take. */
@Component({
  selector: 'py-share-folder',
  imports: [Dialog, FormsModule, Icon, Picker, RouterLink],
  template: `
    @let t = i18n.t();
    @let s = share();
    <header><h2 id="h-folder">{{ s.kind === 'request' ? t.kinds.target : t.kinds.folder }}</h2></header>
    <div class="pad">
      @if (s.folderId) {
        <p class="where mono"><py-icon name="folder" /><span>{{ s.folderPath?.join(' / ') }}</span></p>
        @if (s.kind === 'folder') {
          <p class="soft">{{ t.kinds.count(s.fileCount) }}, {{ i18n.size(s.totalSize) }}. {{ t.kinds.texts.folder }}</p>
        }
      } @else {
        <p class="note" data-tone="warn">{{ t.kinds.gone }}</p>
      }
      <div class="act">
        @if (s.folderId) {
          <a class="btn btn-outline btn-sm" [routerLink]="['/admin/files', s.folderId]">{{ t.kinds.openFolder }}</a>
        }
        <button type="button" class="btn btn-ghost btn-sm" (click)="target.set(null); picking.set(true)">{{ t.kinds.change }}</button>
      </div>
      @if (s.received; as r) {
        <div class="got">
          <h3>{{ t.kinds.received }}</h3>
          <div class="track" role="progressbar" [attr.aria-label]="t.kinds.received" aria-valuemin="0" aria-valuemax="100" [attr.aria-valuenow]="filled()"><div [style.width.%]="filled()"></div></div>
          <p class="mono">{{ t.kinds.receivedOf(r.files, s.maxFiles, i18n.size(r.bytes), i18n.size(s.maxTotal)) }}</p>
          @if (r.open) {
            <p class="mono">{{ t.kinds.receivedOpen(r.open) }}</p>
          }
          @if (r.files > r.open) {
            <button type="button" class="btn btn-ghost btn-sm reset" (click)="change({ resetReceived: true })">{{ t.kinds.receivedReset }}</button>
          }
        </div>
        <form (ngSubmit)="saveLimits()">
          <h3>{{ t.kinds.limits }}</h3>
          <div class="limits">
            <label class="field"><span class="label">{{ t.kinds.maxFile }}</span><input class="input mono" type="number" name="maxFile" min="0.001" step="any" inputmode="decimal" [(ngModel)]="maxFile" /></label>
            <label class="field"><span class="label">{{ t.kinds.maxTotal }}</span><input class="input mono" type="number" name="maxTotal" min="0.001" step="any" inputmode="decimal" [(ngModel)]="maxTotal" /></label>
            <label class="field"><span class="label">{{ t.kinds.maxFiles }}</span><input class="input mono" type="number" name="maxFiles" min="1" step="1" inputmode="numeric" [(ngModel)]="maxFiles" /></label>
          </div>
          <p class="hint">{{ t.kinds.limitsText }}</p>
          <div class="save"><button class="btn btn-outline" [disabled]="busy() || !limitsChanged()">{{ t.save }}</button></div>
        </form>
      }
    </div>
    @if (picking()) {
      <py-dialog #d size="md" [heading]="t.kinds.change" (closed)="picking.set(false)">
        <p class="hint above">{{ t.kinds.chooseFolder }}</p>
        <py-picker [foldersOnly]="true" (folder)="target.set($event)" />
        <ng-container actions>
          <button type="button" class="btn btn-ghost" (click)="d.close()">{{ t.cancel }}</button>
          <button type="button" class="btn btn-primary" [disabled]="!target() || busy()" (click)="move(d)">{{ t.save }}</button>
        </ng-container>
      </py-dialog>
    }
  `,
  styles: `
    :host { display: block; }
    header { display: flex; align-items: center; min-height: 60px; padding: 0 24px; border-bottom: 1px solid var(--rule); }
    .pad { padding: 20px 24px 22px; }
    .where { display: flex; align-items: center; gap: 10px; margin-bottom: 6px; font-size: 14px; font-weight: 600; overflow-wrap: anywhere; }
    .where py-icon { color: var(--accent); }
    .soft { max-width: 62ch; font-size: 13.5px; }
    .act { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 14px; }
    h3 { margin-bottom: 10px; }
    .got, form { margin-top: 22px; padding-top: 18px; border-top: 1px solid var(--rule); }
    .got p { margin-top: 8px; font-size: 12px; color: var(--fg-2); }
    .reset { margin: 6px 0 -6px -10px; }
    .limits { max-width: 720px; display: grid; grid-template-columns: repeat(3, 1fr); gap: 12px; }
    .field { margin: 0 !important; }
    .hint { margin-top: 8px; }
    .above { margin: 0 0 10px; }
    .save { display: flex; justify-content: flex-end; margin-top: 14px; }
    @media (max-width: 600px) { header, .pad { padding-left: 16px; padding-right: 16px; } .limits { grid-template-columns: 1fr 1fr; } }
  `,
})
export class ShareFolder {
  readonly share = input.required<Share>();
  readonly changed = output<Share>();
  protected readonly i18n = inject(I18n);
  protected readonly picking = signal(false);
  protected readonly target = signal<string | null>(null);
  protected readonly busy = signal(false);
  protected readonly maxFile = signal<number | null>(null);
  protected readonly maxTotal = signal<number | null>(null);
  protected readonly maxFiles = signal<number | null>(null);
  protected readonly filled = computed(() => {
    const s = this.share();
    const r = s.received;
    return r ? Math.min(100, Math.round(Math.max(r.files / s.maxFiles, r.bytes / s.maxTotal) * 100)) : 0;
  });
  protected readonly limitsChanged = computed(() => {
    const s = this.share();
    const now = [this.maxFile(), this.maxTotal(), this.maxFiles()];
    return now.every((n) => n && n > 0) && (now[0]! * GB !== s.maxFile || now[1]! * GB !== s.maxTotal || now[2] !== s.maxFiles);
  });
  private readonly api = inject(Api);
  private readonly toasts = inject(Toasts);

  constructor() {
    effect(() => {
      const { maxFile, maxTotal, maxFiles } = this.share();
      untracked(() => {
        this.maxFile.set(maxFile / GB);
        this.maxTotal.set(maxTotal / GB);
        this.maxFiles.set(maxFiles);
      });
    });
  }

  protected saveLimits(): Promise<boolean> {
    return this.change({ maxFile: Math.round(this.maxFile()! * GB), maxTotal: Math.round(this.maxTotal()! * GB), maxFiles: Math.round(this.maxFiles()!) });
  }
  protected async move(d: Dialog): Promise<void> {
    if (await this.change({ folder: this.target()! })) d.close();
  }
  protected async change(rules: ShareRules): Promise<boolean> {
    this.busy.set(true);
    try {
      this.changed.emit(await this.api.patch<Share>('/shares/' + this.share().id, rules));
      this.toasts.show(this.i18n.t().saved);
      return true;
    } catch (err) {
      this.toasts.fail(err);
      return false;
    } finally {
      this.busy.set(false);
    }
  }
}

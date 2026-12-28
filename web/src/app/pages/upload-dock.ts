import { Component, computed, inject, signal } from '@angular/core';
import { I18n } from '../core/i18n';
import { Choice } from '../core/api';
import { Storage } from '../core/storage';
import { Toasts } from '../core/toasts';
import { UploadJob, Uploads } from '../core/uploads';
import { Icon } from '../ui/icon';
import { StorageChoice } from '../ui/storage-choice';
import { UploadDetails } from '../ui/upload-details';
import { ShareDialog } from './share-dialog';

/** Running uploads. Stays in place while the pages behind it change. */
@Component({
  selector: 'py-upload-dock',
  imports: [Icon, ShareDialog, StorageChoice, UploadDetails],
  template: `
    @let t = i18n.t();
    @if (uploads.jobs().length) {
      <section class="dock" [class.is-small]="small()" aria-labelledby="dock-title" animate.leave="leave">
        <header>
          <h2 id="dock-title" aria-live="polite">{{ uploads.active().length ? t.uploads.title(uploads.active().length) : t.uploads.done(uploads.finished().length) }}</h2>
          <button type="button" class="btn btn-icon btn-ghost fold" [attr.aria-expanded]="!small()" [attr.aria-label]="small() ? t.uploads.expand : t.uploads.collapse" (click)="small.set(!small())"><py-icon name="chevron" /></button>
          @if (!uploads.active().length) {
            <button type="button" class="btn btn-icon btn-ghost" [attr.aria-label]="t.close" (click)="close()"><py-icon name="close" /></button>
          }
        </header>
        @if (!small()) {
          <ul>
            @for (job of uploads.jobs(); track job.key) {
              <li>
                <div class="line">
                  <span class="name cut" [title]="job.file.name">{{ job.file.name }}</span>
                  @switch (job.state()) {
                    @case ('running') {
                      <button type="button" class="btn btn-icon btn-ghost" [attr.aria-label]="t.uploads.pause(job.file.name)" (click)="uploads.pause(job)"><py-icon name="pause" [size]="14" /></button>
                    }
                    @case ('paused') {
                      <button type="button" class="btn btn-icon btn-ghost" [attr.aria-label]="t.uploads.resume(job.file.name)" (click)="uploads.resume(job)"><py-icon name="play" [size]="14" /></button>
                    }
                    @case ('error') {
                      <button type="button" class="btn btn-ghost btn-sm" (click)="uploads.resume(job)">{{ t.retry }}</button>
                    }
                    @case ('done') {
                      <span class="done"><py-icon name="check" /></span>
                    }
                  }
                  @if (job.state() !== 'done' && job.state() !== 'checking') {
                    <button type="button" class="btn btn-icon btn-ghost" [attr.aria-label]="t.uploads.cancel(job.file.name)" (click)="uploads.cancel(job)"><py-icon name="close" [size]="14" /></button>
                  }
                </div>
                @if (job.state() !== 'done') {
                  <div class="track" role="progressbar" [attr.aria-label]="job.file.name" aria-valuemin="0" aria-valuemax="100" [attr.aria-valuenow]="job.percent()"><div [style.width.%]="job.percent()" [class.is-still]="job.state() !== 'running'" [class.is-checking]="job.state() === 'checking'"></div></div>
                }
                @if (job.error()) {
                  <p class="problem" role="alert">{{ job.error() }}</p>
                } @else {
                  <p class="facts mono"><span>{{ facts(job) }}</span><span>{{ side(job) }}</span></p>
                }
                @if (job.parts().length) {
                  <button type="button" class="more" [attr.aria-expanded]="open().has(job.key)" (click)="toggle(job.key)"><py-icon name="right" [size]="12" />{{ t.uploads.details }}</button>
                  @if (open().has(job.key)) {
                    <py-upload-details [job]="job" />
                  }
                }
              </li>
            }
          </ul>
          @if (storage.enabled()) {
            <div class="keep">
              <h3>{{ t.storage.title }}</h3>
              <py-storage-choice [compact]="true" [value]="uploads.storage()" [sizes]="sizes()" [inherits]="storage.fallback()" (chosen)="keep($event)" />
            </div>
          }
          @if (!uploads.active().length && uploads.finished().length) {
            <footer><button type="button" class="btn btn-primary btn-block" (click)="share()">{{ t.uploads.share }}</button></footer>
          }
        }
      </section>
    }
    @if (sharing(); as files) {
      <py-share-dialog [fileIds]="files" (closed)="sharing.set(null)" />
    }
  `,
  styleUrl: './upload-dock.scss',
})
export class UploadDock {
  protected readonly i18n = inject(I18n);
  protected readonly uploads = inject(Uploads);
  protected readonly storage = inject(Storage);
  protected readonly sizes = computed(() => this.uploads.jobs().map((j) => j.file.size));
  protected readonly small = signal(false);
  private readonly toasts = inject(Toasts);
  protected readonly sharing = signal<string[] | null>(null);

  protected readonly open = signal<ReadonlySet<number>>(new Set());
  protected toggle(key: number): void {
    this.open.update((s) => {
      const next = new Set(s);
      if (!next.delete(key)) next.add(key);
      return next;
    });
  }

  protected facts(job: UploadJob): string {
    const t = this.i18n.t().uploads;
    switch (job.state()) {
      case 'waiting':
        return t.waiting;
      case 'checking':
        return t.checking;
      case 'done':
        return this.i18n.size(job.file.size);
      default:
        return t.of(this.i18n.size(job.sent()), this.i18n.size(job.file.size));
    }
  }

  protected side(job: UploadJob): string {
    const t = this.i18n.t().uploads;
    if (job.state() === 'paused') return t.paused;
    if (job.state() === 'running' && job.offline()) return t.offline;
    if (job.state() === 'done') return t.finished;
    if (job.state() !== 'running' || !job.speed()) return '';
    return `${this.i18n.size(job.speed())}/s, ${t.left(this.i18n.duration(job.secondsLeft()))}`;
  }

  protected keep(choice: Choice): void {
    this.uploads.keep(choice).catch((err) => this.toasts.fail(err));
  }

  protected share(): void {
    this.sharing.set(this.uploads.finished().map((j) => j.id));
    this.uploads.clear();
  }

  protected close(): void {
    for (const job of this.uploads.jobs()) if (job.state() === 'paused' || job.state() === 'error') return void this.small.set(true);
    this.uploads.clear();
  }
}

import { Component, computed, inject, input, signal } from '@angular/core';
import { I18n } from '../core/i18n';
import { UploadJob, Uploads } from '../core/uploads';
import { Icon } from './icon';
import { UploadDetails } from './upload-details';

/** One running upload with its controls. */
@Component({
  selector: 'py-upload-row',
  imports: [Icon, UploadDetails],
  template: `
    @let t = i18n.t();
    @let j = job();
    <div class="line">
      <span class="name cut" [title]="j.file.name">{{ j.file.name }}</span>
      @switch (j.state()) {
        @case ('running') {
          <button type="button" class="btn btn-icon btn-ghost" [attr.aria-label]="t.uploads.pause(j.file.name)" (click)="uploads().pause(j)"><py-icon name="pause" [size]="14" /></button>
        }
        @case ('paused') {
          <button type="button" class="btn btn-icon btn-ghost" [attr.aria-label]="t.uploads.resume(j.file.name)" (click)="uploads().resume(j)"><py-icon name="play" [size]="14" /></button>
        }
        @case ('error') {
          <button type="button" class="btn btn-ghost btn-sm" (click)="uploads().resume(j)">{{ t.retry }}</button>
        }
        @case ('done') {
          <span class="done"><py-icon name="check" /></span>
        }
      }
      @if (j.state() !== 'done' && j.state() !== 'checking') {
        <button type="button" class="btn btn-icon btn-ghost" [attr.aria-label]="t.uploads.cancel(j.file.name)" (click)="uploads().cancel(j)"><py-icon name="close" [size]="14" /></button>
      }
    </div>
    @if (j.state() !== 'done') {
      <div class="track" role="progressbar" [attr.aria-label]="j.file.name" aria-valuemin="0" aria-valuemax="100" [attr.aria-valuenow]="j.percent()"><div [style.width.%]="j.percent()" [class.is-still]="j.state() !== 'running'" [class.is-checking]="j.state() === 'checking'"></div></div>
    }
    @if (j.error()) {
      <p class="problem" role="alert">{{ j.error() }}</p>
    } @else {
      <p class="facts mono"><span>{{ facts() }}</span><span>{{ side() }}</span></p>
    }
    @if (j.parts().length) {
      <button type="button" class="more" [attr.aria-expanded]="open()" (click)="open.set(!open())"><py-icon name="right" [size]="12" />{{ t.uploads.details }}</button>
      @if (open()) {
        <py-upload-details [job]="j" />
      }
    }
  `,
  styles: `
    :host { display: block; padding: 8px 0 12px; }
    .line { display: flex; align-items: center; min-height: 32px; margin-right: -8px; }
    .name { flex: 1; font-size: 13.5px; font-weight: 500; }
    .done { display: grid; place-items: center; width: 32px; color: var(--good); }
    .track { margin: 4px 0 8px; }
    .is-still { background: var(--fg-3); }
    .is-checking { animation: pulse 1.6s ease-in-out infinite; }
    .facts { display: flex; justify-content: space-between; gap: 12px; font-size: 11.5px; line-height: 1.4; color: var(--fg-2); }
    .problem { font-size: 12.5px; line-height: 1.45; color: var(--error); }
    .more { display: inline-flex; align-items: center; gap: 4px; min-height: 24px; margin-top: 4px; font-size: 12px; color: var(--fg-3); }
    .more:hover { color: var(--fg); }
    .more py-icon { transition: rotate var(--dur-1); }
    .more[aria-expanded='true'] py-icon { rotate: 90deg; }
    @media (max-width: 720px), (pointer: coarse) { .more { min-height: 40px; margin: 0 0 -10px; padding-right: 12px; } .done { width: 40px; } }
  `,
})
export class UploadRow {
  readonly job = input.required<UploadJob>();
  readonly uploads = input.required<Uploads>();
  protected readonly i18n = inject(I18n);
  protected readonly open = signal(false);

  protected readonly facts = computed(() => {
    const t = this.i18n.t().uploads;
    const j = this.job();
    if (j.state() === 'waiting') return t.waiting;
    if (j.state() === 'checking') return t.checking;
    if (j.state() === 'done') return this.i18n.size(j.file.size);
    return t.of(this.i18n.size(j.sent()), this.i18n.size(j.file.size));
  });
  protected readonly side = computed(() => {
    const t = this.i18n.t().uploads;
    const j = this.job();
    if (j.state() === 'paused') return t.paused;
    if (j.state() === 'done') return t.finished;
    if (j.state() === 'running' && j.offline()) return t.offline;
    if (j.state() !== 'running' || !j.speed()) return '';
    return `${this.i18n.size(j.speed())}/s, ${t.left(this.i18n.duration(j.secondsLeft()))}`;
  });
}

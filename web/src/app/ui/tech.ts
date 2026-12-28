import { Component, computed, inject, input } from '@angular/core';
import { I18n } from '../core/i18n';
import { Copy } from './copy';

/** What a line of 50 Mbit/s carries, as long as the server has not measured its own. */
const USUAL = 50e6 / 8;

/** Size, time and checksum of a download, in small print for those who want to know. */
@Component({
  selector: 'py-tech',
  imports: [Copy],
  template: `
    @let t = i18n.t().guest;
    <dl class="mono">
      <div><dt>{{ t.size }}</dt><dd>{{ t.bytes(i18n.number(size())) }}</dd></div>
      @if (size() > 1e6) {
        <div><dt>{{ t.time }}</dt><dd>{{ time() }}</dd></div>
      }
      @if (sha(); as s) {
        <div><dt>{{ t.checksum }}</dt><dd class="sum"><span [title]="s">{{ s.slice(0, 8) }}…{{ s.slice(-8) }}</span><py-copy [text]="s" [label]="i18n.t().visit.checksumCopy" /></dd></div>
      }
    </dl>
  `,
  styles: `
    :host { display: block; margin-top: 16px; padding-top: 12px; border-top: 1px solid var(--rule); }
    dl { display: grid; gap: 2px; font-size: 11.5px; line-height: 1.5; color: var(--fg-2); }
    dl > div { display: flex; align-items: center; justify-content: space-between; gap: 12px; min-height: 22px; }
    dt { flex: none; color: var(--fg-3); }
    dd { text-align: right; }
    .sum { display: flex; align-items: center; margin: -5px -9px -5px 0; }
  `,
})
export class Tech {
  readonly size = input.required<number>();
  readonly sha = input('');
  /** Bytes per second, 0 if the server cannot tell. */
  readonly pace = input(0);
  protected readonly i18n = inject(I18n);
  protected readonly time = computed(() => {
    const speed = this.pace() || USUAL;
    return this.i18n.t().guest.timeAt(this.i18n.duration(this.size() / speed), `${this.i18n.number(Math.max(1, Math.round((speed * 8) / 1e6)))} Mbit/s`);
  });
}

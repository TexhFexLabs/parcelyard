import { Component, computed, inject, input } from '@angular/core';
import { I18n } from '../core/i18n';
import { UploadJob } from '../core/uploads';

const CELLS = 120;

/** The inside of one upload: every part, the pace, and the checksums the server has confirmed. */
@Component({
  selector: 'py-upload-details',
  template: `
    @let t = i18n.t().uploads;
    @let j = job();
    <svg viewBox="0 0 120 28" preserveAspectRatio="none" aria-hidden="true"><path class="fill" [attr.d]="line() + ' V28 H0 Z'" /><path class="line" [attr.d]="line()" /></svg>
    <div class="cells" role="img" [attr.aria-label]="t.partMap(done(), j.parts().length)">
      @for (c of cells(); track $index) {
        <i [attr.data-s]="c"></i>
      }
    </div>
    <dl class="mono">
      <div><dt>{{ t.parts }}</dt><dd>{{ done() }}/{{ j.parts().length }}</dd></div>
      <div><dt>{{ t.partSize }}</dt><dd>{{ i18n.size(j.chunk()) }}</dd></div>
      <div><dt>{{ t.lanes }}</dt><dd>{{ j.lanes() }}</dd></div>
      <div><dt>{{ t.repeats }}</dt><dd>{{ j.repeats() }}</dd></div>
    </dl>
    @if (j.sha()) {
      <p class="sha mono"><span>{{ t.checksum }}</span>{{ j.sha() }}</p>
    } @else if (j.notes().length) {
      <ol class="mono" [attr.aria-label]="t.latest">
        @for (n of j.notes().slice(0, 4); track n.index) {
          <li><span>#{{ n.index + 1 }}</span><span class="hash">{{ n.sha.slice(0, 16) }}</span><span>{{ i18n.size((n.bytes / n.ms) * 1000) }}/s</span></li>
        }
      </ol>
    }
  `,
  styles: `
    :host { display: block; margin-top: 10px; padding: 10px 12px 12px; border: 1px solid var(--rule); border-radius: var(--r-ui); background: var(--bg-3); }
    svg { display: block; width: 100%; height: 32px; margin-bottom: 8px; overflow: visible; }
    .line { fill: none; stroke: var(--accent); stroke-width: 1.5; vector-effect: non-scaling-stroke; }
    .fill { fill: var(--accent-glow); }
    .cells { display: grid; grid-template-columns: repeat(auto-fill, minmax(6px, 1fr)); gap: 2px; }
    i { height: 6px; border-radius: 1px; background: var(--rule-2); transition: background-color var(--dur-2); }
    i[data-s='1'] { background: var(--accent); animation: pulse 1.2s ease-in-out infinite; }
    i[data-s='2'] { background: var(--good); }
    dl { display: grid; grid-template-columns: repeat(4, auto); justify-content: space-between; gap: 8px; margin-top: 10px; }
    dt { font-size: 10.5px; line-height: 1.4; color: var(--fg-3); }
    dd { font-size: 12px; }
    ol { margin-top: 8px; padding-top: 6px; border-top: 1px solid var(--rule); font-size: 11px; color: var(--fg-2); }
    li { display: grid; grid-template-columns: 5ch 1fr auto; gap: 8px; }
    .hash { color: var(--fg-3); }
    .sha { margin-top: 8px; font-size: 11px; line-height: 1.5; overflow-wrap: anywhere; color: var(--fg-2); span { display: block; color: var(--good); } }
  `,
})
export class UploadDetails {
  readonly job = input.required<UploadJob>();
  protected readonly i18n = inject(I18n);
  protected readonly done = computed(() => this.job().parts().filter((p) => p === 2).length);
  /** Large files have more parts than cells. A cell then stands for several and is only green once all of them are there. */
  protected readonly cells = computed(() => {
    const parts = this.job().parts();
    if (parts.length <= CELLS) return parts;
    return Array.from({ length: CELLS }, (_, i) => {
      const some = parts.slice(Math.floor((i * parts.length) / CELLS), Math.floor(((i + 1) * parts.length) / CELLS));
      return some.every((p) => p === 2) ? 2 : some.some((p) => p > 0) ? 1 : 0;
    });
  });
  protected readonly line = computed(() => {
    const v = this.job().speeds();
    if (v.length < 2) return 'M0 28 H120';
    const top = Math.max(...v) * 1.1;
    return 'M' + v.map((s, i) => `${((i / (v.length - 1)) * 120).toFixed(1)} ${(28 - (s / top) * 26).toFixed(1)}`).join(' L');
  });
}

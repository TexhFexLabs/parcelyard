import { Component, computed, inject } from '@angular/core';
import { clock } from '../../core/clock';
import { I18n } from '../../core/i18n';
import { AHEAD, BACK, Player, RATES, Sleep } from '../../core/player';
import { Icon } from '../icon';
import { Choice } from './choice';
import { Scrub } from './scrub';

/** All that moves a recording: waveform, buttons, speed, timer, devices. For the large view and the file viewer. */
@Component({
  selector: 'py-transport',
  imports: [Choice, Icon, Scrub],
  template: `
    @let t = i18n.t().player;
    <py-scrub [time]="player.time()" [length]="player.length()" [loaded]="player.loaded()" [wave]="player.wave()" [ruler]="true" [label]="t.position" [of]="t.of" (sought)="player.seek($event)" />
    <p class="times mono"><span>{{ time(player.time()) }}</span><span>−{{ time(player.length() - player.time()) }}</span></p>
    @if (player.failed()) {
      <p class="note" data-tone="error" role="alert">{{ t.failed }}</p>
    }
    <div class="main">
      <button type="button" class="btn btn-ghost side" [attr.aria-label]="t.previous" (click)="player.step(-1)"><py-icon name="before" [size]="22" [solid]="true" /></button>
      <button type="button" class="btn btn-ghost side jump" [attr.aria-label]="t.back(back)" (click)="player.skip(-back)"><py-icon name="back" [size]="34" /><b aria-hidden="true">{{ back }}</b></button>
      <button type="button" class="go" [class.is-waiting]="player.waiting()" [attr.aria-label]="player.playing() ? t.pause : t.play" (click)="player.toggle()"><py-icon [name]="player.playing() ? 'halt' : 'play'" [size]="28" [solid]="true" /></button>
      <button type="button" class="btn btn-ghost side jump" [attr.aria-label]="t.ahead(ahead)" (click)="player.skip(ahead)"><py-icon name="ahead" [size]="34" /><b aria-hidden="true">{{ ahead }}</b></button>
      <button type="button" class="btn btn-ghost side" [attr.aria-label]="t.next" [disabled]="!player.hasNext()" (click)="player.step(1)"><py-icon name="after" [size]="22" [solid]="true" /></button>
    </div>
    <div class="tools">
      <py-choice [label]="t.rate" [value]="player.rate()" [now]="rate(player.rate())" [options]="rates()" [lit]="player.rate() !== 1" (chosen)="player.setRate($event)">{{ rate(player.rate()) }}</py-choice>
      <py-choice [label]="t.sleep" [value]="player.sleep() ?? 0" [now]="sleepNow()" [options]="sleeps()" [lit]="player.sleep() !== null" (chosen)="player.setSleep($event || null)"><py-icon name="moon" />{{ player.sleep() === null ? t.sleepShort : player.sleep() === 'end' ? t.sleepEndShort : time(player.sleepLeft()) }}</py-choice>
      @if (player.cast.ready()) {
        <button type="button" class="btn btn-ghost device" [class.is-set]="player.cast.on()" [attr.aria-pressed]="player.cast.on()" [attr.aria-label]="player.cast.kind === 'airplay' ? t.airplay : t.cast" [title]="player.cast.kind === 'airplay' ? t.airplay : t.cast" (click)="player.device()"><py-icon [name]="player.cast.kind" [size]="18" /></button>
      }
      <label class="loud"><py-icon [name]="player.volume() ? 'sound' : 'muted'" /><input type="range" min="0" max="1" step="0.05" [value]="player.volume()" [style.--at.%]="player.volume() * 100" [attr.aria-label]="t.volume" (input)="player.setVolume(+$any($event.target).value)" (keydown)="$event.stopPropagation()" /></label>
    </div>
  `,
  styles: `
    :host { display: block; min-width: 0; --scrub: 104px; }
    .times { display: flex; justify-content: space-between; margin-top: 6px; font-size: 13px; color: var(--fg-2); span:first-child { color: var(--fg); } }
    .note { margin-top: 14px; }
    .main { display: flex; align-items: center; justify-content: space-between; max-width: 360px; margin: var(--above, 18px) auto 0; }
    .side { position: relative; width: 52px; height: 52px; padding: 0; border-radius: 50%; color: var(--fg); }
    .jump b { position: absolute; inset: 0; display: grid; place-items: center; padding-top: 5px; font: 700 10.5px/1 var(--font-mono); letter-spacing: -0.04em; }
    .go { position: relative; display: grid; place-items: center; width: 68px; height: 68px; border-radius: 50%; background: var(--fg); color: var(--bg); transition: background-color var(--dur-1), color var(--dur-1), scale var(--dur-1); &:hover { background: var(--accent); color: var(--on-accent); } &:active { scale: 0.95; } }
    .go.is-waiting::after { content: ''; position: absolute; inset: -5px; border: 2px solid transparent; border-top-color: var(--accent); border-radius: 50%; animation: turn 0.9s linear infinite; }
    @keyframes turn { to { rotate: 1turn; } }
    .tools { display: flex; flex-wrap: wrap; align-items: center; justify-content: center; gap: 2px 8px; margin-top: calc(var(--above, 18px) - 2px); }
    .device { width: 44px; min-height: 44px; padding: 0; }
    .is-set { color: var(--accent-ink); }
    .loud { display: flex; align-items: center; gap: 8px; padding: 0 10px; color: var(--fg-2); }
    .loud input { width: 84px; }
    /* A phone has buttons for this, and iOS does not let a page do it at all. */
    @media (hover: none) { .loud { display: none; } }
  `,
})
export class Transport {
  protected readonly i18n = inject(I18n);
  protected readonly player = inject(Player);
  protected readonly time = clock;
  protected readonly back = BACK;
  protected readonly ahead = AHEAD;
  protected readonly rates = computed(() => RATES.map((value) => ({ value, text: this.rate(value) })));
  protected readonly sleeps = computed<{ value: Sleep | 0; text: string }[]>(() => {
    const t = this.i18n.t().player;
    return [{ value: 0, text: t.sleepOff }, ...([15, 30, 60] as const).map((value) => ({ value, text: t.sleepMinutes(value) })), { value: 'end', text: t.sleepEnd }];
  });
  protected readonly sleepNow = computed(() => this.sleeps().find((s) => s.value === (this.player.sleep() ?? 0))!.text);

  protected rate(n: number): string {
    return this.i18n.number(n) + '×';
  }
}

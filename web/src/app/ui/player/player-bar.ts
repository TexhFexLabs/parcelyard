import { Component, ElementRef, computed, inject } from '@angular/core';
import { clock } from '../../core/clock';
import { I18n } from '../../core/i18n';
import { AHEAD, BACK, Player, endingOf, titleOf } from '../../core/player';
import { Screen } from '../../core/screen';
import { Accent } from '../accent';
import { Icon } from '../icon';
import { PlayerSheet } from './player-sheet';
import { Scrub } from './scrub';

/** What is playing, at the bottom of every page. How others make room for it is in styles.scss. */
@Component({
  selector: 'py-player-bar',
  imports: [Accent, Icon, PlayerSheet, Scrub],
  template: `
    @let t = i18n.t().player;
    @if (player.track(); as track) {
      <section class="player-bar" [pyAccent]="player.origin()?.accent ?? ''" [attr.aria-label]="t.title" animate.leave="leave">
        @if (screen.narrow()) {
          <div class="hair" aria-hidden="true"><div [style.width.%]="percent()"></div></div>
        }
        <button type="button" class="go" [class.is-waiting]="player.waiting()" [attr.aria-label]="player.playing() ? t.pause : t.play" (click)="player.toggle()"><py-icon [name]="player.playing() ? 'halt' : 'play'" [size]="19" [solid]="true" /></button>
        <button type="button" class="what" [attr.aria-label]="t.enlarge + ': ' + title(track.name)" (click)="player.open.set(true)">
          <b class="cut">{{ title(track.name) }}</b>
          <small class="cut" [class.is-bad]="player.failed()">{{ player.failed() ? t.failed : under() }}</small>
        </button>
        @if (!screen.narrow()) {
          <button type="button" class="btn btn-icon btn-ghost" [attr.aria-label]="t.back(back)" [title]="t.back(back)" (click)="player.skip(-back)"><py-icon name="back" [size]="20" /></button>
          <button type="button" class="btn btn-icon btn-ghost" [attr.aria-label]="t.ahead(ahead)" [title]="t.ahead(ahead)" (click)="player.skip(ahead)"><py-icon name="ahead" [size]="20" /></button>
          <span class="time mono">{{ time(player.time()) }}</span>
          <py-scrub [time]="player.time()" [length]="player.length()" [loaded]="player.loaded()" [wave]="player.wave()" [label]="t.position" [of]="t.of" (sought)="player.seek($event)" />
          <span class="time mono">{{ time(player.length()) }}</span>
        }
        @if (player.sleep() !== null && !screen.narrow()) {
          <span class="sleep mono" [title]="t.sleep"><py-icon name="moon" [size]="14" />{{ player.sleep() === 'end' ? t.sleepEndShort : time(player.sleepLeft()) }}</span>
        }
        @if (player.cast.ready()) {
          <button type="button" class="btn btn-icon btn-ghost" [class.is-set]="player.cast.on()" [attr.aria-label]="player.cast.kind === 'airplay' ? t.airplay : t.cast" (click)="player.device()"><py-icon [name]="player.cast.kind" [size]="18" /></button>
        }
        @if (!screen.narrow() && player.hasNext()) {
          <button type="button" class="btn btn-icon btn-ghost" [attr.aria-label]="t.next" [title]="t.next" (click)="player.step(1)"><py-icon name="after" [solid]="true" /></button>
        }
        <button type="button" class="btn btn-icon btn-ghost" [attr.aria-label]="t.end" [title]="t.end" (click)="player.close()"><py-icon name="close" /></button>
      </section>
      @defer (when player.open(); prefetch on idle) {
        @if (player.open()) {
          <py-player-sheet />
        }
      }
    }
  `,
  styles: `
    .player-bar {
      position: fixed; z-index: 19; inset: auto 0 0; display: flex; align-items: center; gap: 4px; height: calc(var(--bar) + env(safe-area-inset-bottom)); padding: 0 calc(16px + env(safe-area-inset-right)) env(safe-area-inset-bottom) calc(16px + env(safe-area-inset-left));
      border-top: 1px solid var(--rule); background: color-mix(in oklab, var(--bg-float) 92%, transparent); backdrop-filter: blur(14px); animation: rise var(--dur-3) var(--ease-out); --scrub: 34px;
    }
    .go { position: relative; display: grid; flex: none; place-items: center; width: 44px; height: 44px; border-radius: 50%; background: var(--fg); color: var(--bg); transition: background-color var(--dur-1), color var(--dur-1), scale var(--dur-1); &:hover { background: var(--accent); color: var(--on-accent); } &:active { scale: 0.94; } }
    .go.is-waiting::after { content: ''; position: absolute; inset: -4px; border: 2px solid transparent; border-top-color: var(--accent); border-radius: 50%; animation: turn 0.9s linear infinite; }
    @keyframes turn { to { rotate: 1turn; } }
    .what { flex: 0 1 260px; min-width: 120px; height: 100%; padding: 0 12px; line-height: 1.35; b, small { display: block; } b { font-size: 13.5px; font-weight: 600; } small { font-size: 12px; color: var(--fg-3); } .is-bad { color: var(--error); } &:hover b { text-decoration: underline; text-decoration-color: var(--accent); text-underline-offset: 3px; } &:focus-visible { outline-offset: -3px; } }
    py-scrub { flex: 1; min-width: 80px; }
    .time { flex: none; min-width: 46px; padding: 0 10px; font-size: 12px; color: var(--fg-2); }
    .sleep { display: inline-flex; flex: none; align-items: center; gap: 6px; padding: 0 8px; font-size: 12px; color: var(--accent-ink); }
    .btn { min-height: 40px; width: 40px; }
    .is-set { color: var(--accent-ink); }
    .leave { translate: 0 100%; transition: opacity var(--dur-1), translate var(--dur-2); }
    @media (pointer: coarse) { .player-bar { --scrub: 44px; } .btn { width: 44px; min-height: 44px; } }
    @media (max-width: 720px) {
      .player-bar { inset: auto 8px calc(8px + env(safe-area-inset-bottom)); gap: 0; height: 60px; padding: 0 4px 0 8px; border: var(--box-border); border-radius: 14px; background: var(--bg-float); backdrop-filter: none; box-shadow: var(--shadow-lg); overflow: hidden; }
      .hair { position: absolute; inset: 0 0 auto; height: 2px; background: var(--fill); div { height: 100%; background: var(--accent); } }
      .go.is-waiting::after { inset: -2px; }
      .what { flex: 1; min-width: 0; b { font-size: 14px; } }
      .btn { width: 44px; min-height: 44px; }
    }
  `,
})
export class PlayerBar {
  protected readonly i18n = inject(I18n);
  protected readonly player = inject(Player);
  protected readonly screen = inject(Screen);
  protected readonly title = titleOf;
  protected readonly time = clock;
  protected readonly back = BACK;
  protected readonly ahead = AHEAD;
  protected readonly percent = computed(() => (this.player.length() ? Math.min(100, (this.player.time() / this.player.length()) * 100) : 0));
  /** A phone has no room for the clock beside it, so it stands below the name. */
  protected readonly under = computed(() => {
    const from = this.player.origin()?.name || endingOf(this.player.track()?.name ?? '');
    if (!this.screen.narrow() || !this.player.length()) return from;
    return `${this.i18n.t().player.left(clock(this.player.length() - this.player.time()))} · ${from}`;
  });

  constructor() {
    inject<ElementRef<HTMLElement>>(ElementRef).nativeElement.append(this.player.audio);
  }
}

import { Component, computed, inject, input, signal } from '@angular/core';
import { Guard, Sharing, Way } from '../core/connection';
import { I18n } from '../core/i18n';
import { Icon, IconName } from './icon';

export type Who = 'stranger' | 'guest' | 'away' | 'home';
export interface Wish {
  way: Way;
  guard: Guard;
  sharing: Sharing;
}
type Gate = 'pass' | 'ask' | 'stop';
export type Passage = [Gate, IconName, string];

/** How far somebody gets. The words to it are in the texts under the same key. */
export function passage(target: 'share' | 'admin', who: Who, w: Wish): Passage {
  const mine = who === 'away' || who === 'home';
  if (target === 'admin') {
    if (who === 'home') return ['ask', 'lock', 'adminHome'];
    if (w.way === 'home') return who === 'away' ? ['ask', 'lock', 'vpn'] : ['stop', 'close', 'nothingOutside'];
    if (w.way === 'tailscale') return who === 'away' ? ['ask', 'lock', 'tailnet'] : ['stop', 'close', 'noAdmin'];
    if (w.guard === 'inside') return who === 'away' ? ['ask', 'lock', 'vpn'] : ['stop', 'close', 'noAdmin'];
    if (w.guard === 'devices') return who === 'away' ? ['ask', 'key', 'device'] : ['stop', 'key', 'noDevice'];
    return who === 'away' ? ['ask', 'lock', 'signIn'] : ['stop', 'lock', 'seesSignIn'];
  }
  if (w.sharing === 'off') return ['stop', 'close', 'noShares'];
  if (w.way === 'home' && who !== 'home') return who === 'away' ? ['ask', 'lock', 'vpnShare'] : ['stop', 'close', 'nothingOutside'];
  if (who === 'stranger') return ['stop', 'close', 'noLink'];
  if (w.sharing === 'private') {
    if (who === 'guest') return ['stop', w.way === 'tailscale' ? 'lock' : 'key', w.way === 'tailscale' ? 'guestTailnet' : 'guestDevice'];
    if (who === 'home') return ['pass', 'check', 'open'];
    return w.way === 'tailscale' ? ['ask', 'lock', 'tailnetShare'] : ['ask', 'key', 'deviceShare'];
  }
  if (w.sharing === 'password' && !mine) return ['ask', 'lock', 'password'];
  return ['pass', 'check', mine ? 'open' : 'link'];
}

/** Shows the effect of the choices: who gets to the shares and to the management, and what stands in the way. */
@Component({
  selector: 'py-who-gets-in',
  imports: [Icon],
  template: `
    @let t = i18n.t().welcome;
    <h2>{{ t.whoTitle }}</h2>
    <div class="who" role="radiogroup" [attr.aria-label]="t.whoTitle">
      @for (w of all; track w) {
        <label><input type="radio" name="who" [value]="w" [checked]="w === who()" (change)="who.set(w)" />{{ t.who[w] }}</label>
      }
    </div>
    <div aria-live="polite">
      @for (r of rows(); track r.key) {
        <div [class]="'way is-' + r.gate">
          <div class="row" aria-hidden="true">
            <span class="stop"><py-icon name="people" [size]="20" /></span><span class="lane before"><span><i></i></span></span>
            <span class="gate"><py-icon [name]="r.icon" [size]="17" /></span>
            <span class="lane after"><span><i></i></span></span><span class="stop"><py-icon [name]="r.target === 'share' ? 'download' : 'gear'" [size]="20" /></span>
          </div>
          <p><b>{{ t.targets[r.target] }}: {{ t.passages[r.text][0] }}</b>&ngsp;<span>{{ t.passages[r.text][1] }}</span></p>
        </div>
      }
    </div>
  `,
  styleUrl: './who-gets-in.scss',
})
export class WhoGetsIn {
  readonly wish = input.required<Wish>();
  protected readonly i18n = inject(I18n);
  protected readonly all: Who[] = ['stranger', 'guest', 'away', 'home'];
  protected readonly who = signal<Who>('guest');
  protected readonly rows = computed(() =>
    (['share', 'admin'] as const).map((target) => {
      const [gate, icon, text] = passage(target, this.who(), this.wish());
      // The key starts the blocks anew only when something really changes.
      return { target, gate, icon, text, key: target + gate + icon };
    }),
  );
}

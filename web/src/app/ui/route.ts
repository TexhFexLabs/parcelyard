import { Component, computed, input } from '@angular/core';
import { Icon, IconName } from './icon';

export interface Stop {
  name: string;
  icon: IconName;
}

/**
 * The way of a file from one place to another: two boxes that show by their level how much lies in them, and blocks that
 * travel between them. It shows what really happens: a copy leaves the first box full, a move empties it, and what is
 * removed sinks where it is. The words beside it say the same, so this is only for the eye.
 */
@Component({
  selector: 'py-route',
  imports: [Icon],
  template: `
    <div class="stop" [class.is-empty]="moves() && level() === 100">
      <span class="box"><i class="level" [style.scale]="'1 ' + (moves() ? 100 - level() : 100) / 100"></i><py-icon [name]="from().icon" [size]="18" /></span>
      <span class="name cut mono">{{ from().name }}</span>
    </div>
    <div class="lane" [class.is-running]="flow() === 'in'" [class.is-ready]="ahead() === 'in' && !flow()" [class.is-there]="level() === 100 && !flow()">
      @for (n of blocks; track n) {
        <span [style.--n]="n"><i></i></span>
      }
    </div>
    <div class="stop" [class.is-ahead]="ahead() === 'in'" [class.is-leaving]="ahead() === 'out' || flow() === 'out'" [class.is-empty]="!level() && !flow()">
      <span class="box"><i class="level" [style.scale]="'1 ' + level() / 100"></i><py-icon [name]="to().icon" [size]="18" />@if (level() === 100 && !flow()) {<b class="tick" animate.leave="gone"><py-icon name="check" [size]="10" /></b>}</span>
      <span class="name cut mono">{{ to().name }}</span>
    </div>
  `,
  styleUrl: './route.scss',
  host: { 'aria-hidden': 'true' },
})
export class Route {
  readonly from = input.required<Stop>();
  readonly to = input.required<Stop>();
  /** How much of it has arrived, 0 to 100. */
  readonly level = input(0);
  /** What is going on: something arrives, something is removed, or nothing. */
  readonly flow = input<'in' | 'out' | ''>('');
  /** What would happen if the choice were confirmed. */
  readonly ahead = input<'in' | 'out' | ''>('');
  /** The original goes along instead of staying. */
  readonly moves = input(false);
  protected readonly blocks = [0, 1, 2, 3];
}

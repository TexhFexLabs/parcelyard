import { Directive, computed, inject, input } from '@angular/core';
import { accentColours } from '../core/accent';
import { Theme } from '../core/theme';

/** Gives everything inside the accent colour of a share, adjusted so that it can be read. Empty: the usual one. */
@Directive({
  selector: '[pyAccent]',
  host: { '[style.--accent]': 'colours()?.accent', '[style.--accent-ink]': 'colours()?.ink', '[style.--accent-glow]': 'colours()?.glow', '[style.--on-accent]': 'colours()?.on', '[class.is-tinted]': '!!colours()' },
})
export class Accent {
  readonly pyAccent = input.required<string>();
  /** For a preview that does not follow the page around it. */
  readonly dark = input<boolean>();
  private readonly theme = inject(Theme);
  protected readonly colours = computed(() => accentColours(this.pyAccent(), (this.dark() ?? this.theme.dark()) ? 'dark' : 'light'));
}

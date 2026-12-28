import { Injectable, signal } from '@angular/core';

function watch(query: string) {
  const list = matchMedia(query);
  const now = signal(list.matches);
  list.addEventListener('change', () => now.set(list.matches));
  return now.asReadonly();
}

/** The two widths at which the management changes its shape. The same numbers stand in the styles. */
@Injectable({ providedIn: 'root' })
export class Screen {
  readonly narrow = watch('(max-width: 720px)');
  readonly wide = watch('(min-width: 1000px)');
}

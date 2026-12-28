import { Injectable, signal } from '@angular/core';

@Injectable({ providedIn: 'root' })
export class Theme {
  readonly dark = signal(document.documentElement.dataset['theme'] === 'dark');

  toggle(): void {
    const theme = this.dark() ? 'light' : 'dark';
    this.dark.set(theme === 'dark');
    document.documentElement.dataset['theme'] = theme;
    document.querySelector<HTMLMetaElement>('meta[name="theme-color"]')!.content = theme === 'light' ? '#f2eee5' : '#101113';
    try {
      localStorage.setItem('parcelyard_theme', theme);
    } catch {
      /* private mode */
    }
  }
}

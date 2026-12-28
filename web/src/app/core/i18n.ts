import { inGerman } from './server-messages';
import { Injectable, computed, effect, signal } from '@angular/core';
import { ApiError } from './api';
import { de, en } from './texts';

type Lang = 'de' | 'en';

function firstLang(): Lang {
  try {
    const stored = localStorage.getItem('parcelyard_lang');
    if (stored === 'de' || stored === 'en') return stored;
  } catch {
    /* private mode */
  }
  return navigator.language.toLowerCase().startsWith('de') ? 'de' : 'en';
}

/** Texts, numbers and dates in the chosen language. */
@Injectable({ providedIn: 'root' })
export class I18n {
  readonly lang = signal<Lang>(firstLang());
  readonly t = computed(() => (this.lang() === 'de' ? de : en));

  constructor() {
    effect(() => (document.documentElement.lang = this.lang()));
  }

  toggle(): void {
    this.lang.update((l) => (l === 'de' ? 'en' : 'de'));
    try {
      localStorage.setItem('parcelyard_lang', this.lang());
    } catch {
      /* private mode */
    }
  }

  error(err: unknown): string {
    const t = this.t();
    if (!(err instanceof ApiError)) return t.errors['internal'];
    if (err.code === 'cloud_rights') return t.connect.lacks(err.message); // names them, they are the same in every language
    const text = t.errors[err.code] ?? (this.lang() === 'de' ? inGerman(err.message) : err.message);
    return err.retryAfter ? `${text} ${t.retryIn(err.retryAfter)}` : text;
  }

  /** Sizes in decimal units, like Finder and Cloudflare. */
  size(bytes: number): string {
    const units = ['byte', 'kilobyte', 'megabyte', 'gigabyte', 'terabyte'];
    let i = 0;
    while (bytes >= 999.5 && i < units.length - 1) {
      bytes /= 1000;
      i++;
    }
    const digits = i < 2 || bytes >= 100 ? 0 : 1;
    return new Intl.NumberFormat(this.lang(), { style: 'unit', unit: units[i], unitDisplay: i ? 'short' : 'long', maximumFractionDigits: digits }).format(bytes);
  }

  number(n: number): string {
    return n.toLocaleString(this.lang());
  }

  /** An estimate in US dollars, always with cents. */
  dollars(n: number): string {
    return n.toLocaleString(this.lang(), { style: 'currency', currency: 'USD' });
  }

  date(seconds: number): string {
    return this.day(new Date(seconds * 1000));
  }
  day(d: Date): string {
    return d.toLocaleDateString(this.lang() === 'de' ? 'de-DE' : 'en-GB', { day: 'numeric', month: 'short', year: 'numeric' });
  }

  /** Day and time. */
  moment(seconds: number): string {
    return new Date(seconds * 1000).toLocaleString(this.lang() === 'de' ? 'de-DE' : 'en-GB', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' });
  }
  duration(seconds: number): string {
    const [value, unit] = seconds < 60 ? [seconds, 'second'] : seconds < 5400 ? [seconds / 60, 'minute'] : [seconds / 3600, 'hour'];
    return new Intl.NumberFormat(this.lang(), { style: 'unit', unit, unitDisplay: 'short', maximumFractionDigits: 0 }).format(Math.max(1, Math.round(value)));
  }
}

import { Injectable, computed, effect, inject, signal, untracked } from '@angular/core';
import { NavigationEnd, NavigationStart, Router } from '@angular/router';
import { Cast } from './cast';
import { I18n } from './i18n';
import { recall, remember } from './memory';
import { NowPlaying } from './now-playing';
import { Positions } from './positions';
import { Toasts } from './toasts';

export interface Track {
  id: string;
  name: string;
  size: number;
  /** Where the sound comes from. This is the preview, so playing never counts as a download. */
  src: string;
  /** Where its waveform is, if the server can make one. */
  wave?: string;
  download: string;
  sha?: string;
}
/** Where the list comes from. */
export interface Origin {
  name: string;
  cover: string;
  accent: string;
  /** A password or a sign-in stands before the files, so another device cannot fetch them. */
  guarded: boolean;
  /** The page to go back to. */
  link: string;
}

export const RATES = [0.75, 1, 1.25, 1.5, 1.75, 2];
export const BACK = 15;
export const AHEAD = 30;
/** Minutes, or the end of this recording. */
export type Sleep = 15 | 30 | 60 | 'end';

export function trackOf(f: { id: string; name: string; size: number; sha256?: string }, base: string, download: string): Track {
  return { id: f.id, name: f.name, size: f.size, sha: f.sha256, download, src: `${base}${f.id}/preview`, wave: /\.(mp3|wav)$/i.test(f.name) ? `${base}${f.id}/wave` : undefined };
}
/** A name without its ending. */
export const titleOf = (name: string): string => name.replace(/(.)\.[a-z0-9]{1,5}$/i, '$1');
export const endingOf = (name: string): string => /.\.([a-z0-9]{1,5})$/i.exec(name)?.[1].toUpperCase() ?? '';

const SAVE_EVERY = 5000;
const FADE = 8; // seconds in which the sleep timer lets the sound go

/**
 * Plays sound, one recording after the other. There is a single <audio> element, made here and placed by the app, so it
 * goes on while the pages change. A phone also lets an element that has played once start the next recording by itself.
 */
@Injectable({ providedIn: 'root' })
export class Player {
  readonly audio = document.createElement('audio');
  readonly cast = new Cast(this.audio);

  readonly list = signal<readonly Track[]>([]);
  readonly origin = signal<Origin | null>(null);
  private readonly id = signal('');
  readonly at = computed(() => this.list().findIndex((t) => t.id === this.id()));
  readonly track = computed<Track | undefined>(() => this.list()[this.at()]);
  readonly hasNext = computed(() => this.at() >= 0 && this.at() < this.list().length - 1);

  readonly playing = signal(false);
  readonly waiting = signal(false);
  readonly failed = signal(false);
  readonly time = signal(0);
  readonly length = signal(0);
  /** Up to where it has been loaded. */
  readonly loaded = signal(0);
  readonly wave = signal<Uint8Array | null>(null);
  readonly rate = signal(Number(recall('rate', RATES.map(String), '1')));
  readonly volume = signal(1);
  readonly sleep = signal<Sleep | null>(null);
  /** Seconds until the timer ends, if it counts minutes. */
  readonly sleepLeft = signal(0);
  /** The large view. */
  readonly open = signal(false);

  private readonly positions = inject(Positions);
  private readonly now = inject(NowPlaying);
  private readonly router = inject(Router);
  private readonly i18n = inject(I18n);
  private readonly toasts = inject(Toasts);
  private readonly waves = new Map<string, Uint8Array | null>();
  private pending = 0; // where to go once the length is known
  private wanted = false;
  private tries = 0;
  private savedAt = 0;
  private sleepEnd = 0;
  private sleepTimer = 0;
  private retry = 0;

  constructor() {
    const a = this.audio;
    a.preload = 'metadata';
    a.setAttribute('x-webkit-airplay', 'allow');
    (a as { preservesPitch?: boolean }).preservesPitch = true;
    const on = (names: string, act: () => void) => names.split(' ').forEach((n) => a.addEventListener(n, () => this.track() && act()));
    on('loadedmetadata', () => {
      if (this.pending && this.pending < a.duration) a.currentTime = this.pending;
      this.pending = 0;
    });
    on('loadedmetadata durationchange', () => {
      if (Number.isFinite(a.duration)) this.length.set(a.duration);
      this.now.tell(a);
    });
    on('play', () => this.playing.set(true));
    on('playing canplay', () => this.waiting.set(false));
    on('playing', () => {
      this.failed.set(false);
      this.cast.watch();
    });
    on('waiting', () => this.waiting.set(true));
    on('pause', () => {
      this.playing.set(false);
      if (!a.error) this.waiting.set(false);
      this.save();
    });
    on('play pause seeked ratechange', () => this.now.tell(a));
    on('timeupdate seeked', () => this.moved());
    on('progress timeupdate', () => this.loaded.set(loadedTo(a)));
    on('ended', () => this.ended());
    on('error', () => this.broke());

    addEventListener('pagehide', () => this.save());
    document.addEventListener('visibilitychange', () => document.hidden && this.save());
    this.router.events.subscribe((e) => {
      if (e instanceof NavigationStart) this.open.set(false);
      // Whoever signs out leaves nothing playing behind.
      if (e instanceof NavigationEnd && e.urlAfterRedirects.startsWith('/admin/sign-in') && this.origin()?.link.startsWith('/admin')) this.close();
    });

    effect((done) => {
      const track = this.track();
      const known = track && this.waves.get(track.id);
      untracked(() => this.wave.set(known ?? null));
      if (!track?.wave || known !== undefined) return;
      const stop = new AbortController();
      done(() => stop.abort());
      void this.draw(track.id, track.wave, stop.signal);
    });
  }

  /** Plays one of these. If it is the current one already, it stops or goes on. */
  play(list: readonly Track[], id: string, origin: Origin): void {
    const same = this.track()?.id === id;
    this.list.set(list);
    this.origin.set(origin);
    if (same) return this.toggle();
    this.load(list.find((t) => t.id === id));
  }

  toggle(): void {
    if (!this.audio.paused) {
      this.wanted = false;
      this.audio.pause();
    } else if (this.failed()) {
      this.tries = 0;
      this.again();
    } else this.start();
  }

  seek(to: number): void {
    const end = this.length() || Infinity;
    const at = Math.max(0, Math.min(to, end));
    this.time.set(at);
    if (this.audio.readyState < 1) this.pending = at;
    else this.audio.currentTime = at;
  }
  skip(by: number): void {
    this.seek(this.time() + by);
  }

  /** The next one, or the one before. Going back begins this one anew first, like everywhere. */
  step(by: 1 | -1): void {
    if (by < 0 && (this.time() > 5 || this.at() === 0)) return this.seek(0);
    const to = this.list()[this.at() + by];
    if (to) this.load(to);
  }
  pick(id: string): void {
    if (this.track()?.id === id) this.toggle();
    else this.load(this.list().find((t) => t.id === id));
  }

  setRate(rate: number): void {
    this.rate.set(rate);
    this.audio.defaultPlaybackRate = this.audio.playbackRate = rate;
    remember('rate', String(rate));
  }
  setVolume(v: number): void {
    this.volume.set(v);
    this.audio.volume = v;
  }

  setSleep(what: Sleep | null): void {
    clearInterval(this.sleepTimer);
    this.audio.volume = this.volume();
    this.sleep.set(what);
    this.sleepLeft.set(typeof what === 'number' ? what * 60 : 0);
    if (typeof what !== 'number') return;
    this.sleepEnd = Date.now() + what * 60_000;
    // While the phone is locked only the events of the sound still come in time, so both look at the clock.
    this.sleepTimer = window.setInterval(() => this.drowse(), 1000);
  }

  /** A Chromecast fetches the file by itself and has neither password nor sign-in. With AirPlay this device sends the sound. */
  device(): void {
    if (this.cast.kind === 'cast' && this.origin()?.guarded) this.toasts.show(this.i18n.t().player.castGuarded);
    else this.cast.pick();
  }

  /** Something else wants to be heard. */
  hush(): void {
    this.wanted = false;
    this.audio.pause();
  }

  close(): void {
    this.hush();
    this.save();
    clearTimeout(this.retry);
    this.setSleep(null);
    this.open.set(false);
    this.list.set([]);
    this.id.set('');
    this.audio.removeAttribute('src');
    this.audio.load();
    this.playing.set(false);
    this.waiting.set(false);
    this.now.drop(this.audio);
  }

  // ─── Inside ─────────────────────────────────────────────────────

  private load(track: Track | undefined): void {
    if (!track) return;
    this.save();
    clearTimeout(this.retry);
    this.id.set(track.id);
    this.tries = 0;
    const spot = this.positions.of(track.sha);
    this.time.set(spot?.at ?? 0);
    this.length.set(spot?.of ?? 0);
    this.loaded.set(0);
    this.failed.set(false);
    this.again();
    this.now.take(this.audio, titleOf(track.name), this.origin()?.name ?? '', this.origin()?.cover ?? '', {
      play: () => this.start(),
      pause: () => this.hush(),
      stop: () => this.hush(),
      seekbackward: (d) => this.skip(-(d.seekOffset ?? BACK)),
      seekforward: (d) => this.skip(d.seekOffset ?? AHEAD),
      seekto: (d) => d.seekTime !== undefined && this.seek(d.seekTime),
      // Without a list the lock screen has room for the buttons that jump.
      ...(this.list().length > 1 && { previoustrack: () => this.step(-1), ...(this.hasNext() && { nexttrack: () => this.step(1) }) }),
    });
  }

  /** Loads the current one from the place that is shown, and plays it. */
  private again(): void {
    const a = this.audio;
    this.failed.set(false);
    this.pending = this.time();
    a.src = this.track()!.src;
    a.defaultPlaybackRate = a.playbackRate = this.rate();
    this.start();
  }

  private start(): void {
    this.wanted = true;
    if (this.audio.readyState < 3) this.waiting.set(true);
    this.audio.play().catch((err) => {
      // Another one was chosen meanwhile, or the browser wants a finger first. Real trouble comes as an event.
      if ((err as DOMException).name === 'NotAllowedError') this.waiting.set(false);
    });
  }

  private moved(): void {
    if (this.pending || this.audio.readyState < 1) return;
    this.time.set(this.audio.currentTime);
    if (!this.audio.paused && Date.now() - this.savedAt > SAVE_EVERY) this.save();
    if (typeof this.sleep() === 'number') this.drowse();
  }

  private save(): void {
    const track = this.track();
    if (!track || this.pending || this.audio.readyState < 1) return;
    this.savedAt = Date.now();
    this.positions.note(track.sha, this.audio.currentTime, this.audio.duration);
  }

  private ended(): void {
    this.save();
    if (this.sleep() === 'end') {
      this.wanted = false;
      return this.setSleep(null);
    }
    if (this.hasNext()) this.step(1);
    else this.wanted = false;
  }

  private drowse(): void {
    const left = (this.sleepEnd - Date.now()) / 1000;
    this.sleepLeft.set(Math.max(0, Math.ceil(left)));
    if (left <= 0) {
      this.hush();
      this.setSleep(null);
    } else if (left < FADE) this.audio.volume = this.volume() * (left / FADE);
  }

  /** A break in the line, or a server with too many visitors, often heals by itself. A format the browser does not know never does. */
  private broke(): void {
    if (!this.audio.hasAttribute('src')) return;
    const most = this.audio.error?.code === MediaError.MEDIA_ERR_SRC_NOT_SUPPORTED ? 1 : 3; // also what comes for a refused request
    if (this.wanted && this.tries++ < most) {
      this.waiting.set(true);
      this.retry = window.setTimeout(() => this.again(), 1200 * this.tries);
      return;
    }
    this.waiting.set(false);
    this.playing.set(false);
    this.failed.set(true);
  }

  private async draw(id: string, from: string, signal: AbortSignal): Promise<void> {
    for (let i = 0; i < 4; i++) {
      try {
        const res = await fetch(from, { signal });
        if (res.status === 503) {
          await new Promise((r) => setTimeout(r, 4000)); // the server makes one at a time
          if (signal.aborted) return;
          continue;
        }
        const wave = res.ok ? new Uint8Array(await res.arrayBuffer()) : null;
        if (signal.aborted) return;
        this.waves.set(id, wave);
        this.wave.set(wave);
        return;
      } catch {
        return; // then without
      }
    }
  }
}

export function loadedTo(m: HTMLMediaElement): number {
  for (let i = 0; i < m.buffered.length; i++) if (m.buffered.start(i) <= m.currentTime + 0.5 && m.buffered.end(i) >= m.currentTime) return m.buffered.end(i);
  return 0;
}

import { Injectable } from '@angular/core';

type Actions = Partial<Record<MediaSessionAction, (d: MediaSessionActionDetails) => void>>;
const ALL: MediaSessionAction[] = ['play', 'pause', 'stop', 'previoustrack', 'nexttrack', 'seekbackward', 'seekforward', 'seekto'];

/** Tells the system what is playing, for the lock screen, the media keys and headphones. Whoever began last owns it. */
@Injectable({ providedIn: 'root' })
export class NowPlaying {
  private owner: HTMLMediaElement | null = null;
  private readonly session = 'mediaSession' in navigator ? navigator.mediaSession : null;
  private mark = '';

  take(media: HTMLMediaElement, title: string, artist: string, cover: string, actions: Actions): void {
    if (!this.session) return;
    this.owner = media;
    const artwork = cover ? [{ src: new URL(cover, location.href).href }] : this.picture();
    this.session.metadata = new MediaMetadata({ title, artist, album: 'Parcelyard', artwork });
    for (const name of ALL) {
      try {
        this.session.setActionHandler(name, actions[name] ?? null);
      } catch {
        /* this browser does not know this one */
      }
    }
  }

  /** Where it is. Every change of speed, place or length has to say so, in between the system reckons by itself. */
  tell(media: HTMLMediaElement): void {
    if (!this.session || this.owner !== media) return;
    this.session.playbackState = media.paused ? 'paused' : 'playing';
    const { duration, currentTime, playbackRate } = media;
    if (!Number.isFinite(duration) || duration <= 0) return;
    try {
      this.session.setPositionState?.({ duration, playbackRate, position: Math.min(currentTime, duration) });
    } catch {
      /* refused, then without */
    }
  }

  drop(media: HTMLMediaElement): void {
    if (!this.session || this.owner !== media) return;
    this.owner = null;
    this.session.metadata = null;
    this.session.playbackState = 'none';
    for (const name of ALL) {
      try {
        this.session.setActionHandler(name, null);
      } catch {
        /* see above */
      }
    }
  }

  /** The mark of Parcelyard, for shares without a picture. Lock screens want pixels, so it is drawn here. */
  private picture(): MediaImage[] {
    if (!this.mark) {
      const c = document.createElement('canvas');
      c.width = c.height = 512;
      const g = c.getContext('2d');
      if (!g) return [];
      const style = getComputedStyle(document.documentElement);
      const paint = (colour: string, shape: string, at = 0) => {
        g.fillStyle = style.getPropertyValue(colour);
        g.setTransform(9, 0, 0, 9, 112, 112 + at);
        g.fill(new Path2D(shape));
      };
      g.fillStyle = style.getPropertyValue('--bg-2');
      g.fillRect(0, 0, 512, 512);
      paint('--fg', 'M3 11h4v14h18V11h4v18H3z');
      paint('--accent', 'M11 5h10v10H11z');
      this.mark = c.toDataURL('image/png');
    }
    return [{ src: this.mark, sizes: '512x512', type: 'image/png' }];
  }
}

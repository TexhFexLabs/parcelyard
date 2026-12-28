import { signal } from '@angular/core';

/** What Safari knows beyond the standard. */
export interface AppleMedia {
  webkitShowPlaybackTargetPicker?(): void;
  webkitCurrentPlaybackTargetIsWireless?: boolean;
  webkitEnterFullscreen?(): void;
  webkitSupportsPresentationMode?(mode: string): boolean;
  webkitSetPresentationMode?(mode: string): void;
  webkitPresentationMode?: string;
}

/**
 * Playing on another device: AirPlay in Safari, otherwise the Remote Playback API, behind which Chrome has Chromecast.
 * Nothing foreign is loaded for it. ready is only true while the browser says that there is a device.
 */
export class Cast {
  readonly ready = signal(false);
  readonly on = signal(false);
  readonly kind: 'airplay' | 'cast';
  private watching = false;
  private readonly apple: AppleMedia;

  constructor(private readonly media: HTMLMediaElement) {
    this.apple = media as AppleMedia;
    this.kind = typeof this.apple.webkitShowPlaybackTargetPicker === 'function' ? 'airplay' : 'cast';
  }

  /** Looking for devices costs power, so it begins with the first thing that is played. */
  watch(): void {
    if (this.watching) return;
    this.watching = true;
    if (this.kind === 'airplay') {
      this.media.addEventListener('webkitplaybacktargetavailabilitychanged', (e) => this.ready.set((e as Event & { availability?: string }).availability === 'available'));
      this.media.addEventListener('webkitcurrentplaybacktargetiswirelesschanged', () => this.on.set(!!this.apple.webkitCurrentPlaybackTargetIsWireless));
      return;
    }
    const remote = this.media.remote as RemotePlayback | undefined;
    if (!remote) return;
    remote.watchAvailability((there) => this.ready.set(there)).catch(() => undefined); // not in this browser
    const tell = () => this.on.set(remote.state !== 'disconnected');
    for (const e of ['connecting', 'connect', 'disconnect']) remote.addEventListener(e, tell);
  }

  /** The browser shows its own list of devices. */
  pick(): void {
    if (this.kind === 'airplay') this.apple.webkitShowPlaybackTargetPicker!();
    else this.media.remote.prompt().catch(() => undefined); // closed without choosing
  }
}

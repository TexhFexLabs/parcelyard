import { Platform } from './api';

export const PLATFORM_NAMES: Record<Platform, string> = { '': '', mac: 'Mac', windows: 'Windows', linux: 'Linux', android: 'Android', ios: 'iPhone' };

/** The operating system of the visitor, or '' if it is not clear. */
export function detectPlatform(ua: string, touchPoints: number): Platform {
  if (/Android/.test(ua)) return 'android';
  // An iPad calls itself a Mac, but no Mac has a touch screen.
  if (/iPhone|iPad|iPod/.test(ua) || (/Macintosh/.test(ua) && touchPoints > 1)) return 'ios';
  if (/Macintosh/.test(ua)) return 'mac';
  if (/Windows/.test(ua)) return 'windows';
  if (/Linux|X11/.test(ua)) return 'linux';
  return '';
}

export const ownPlatform = (): Platform => detectPlatform(navigator.userAgent, navigator.maxTouchPoints);

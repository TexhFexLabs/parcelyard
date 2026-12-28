/** Turns a colour someone picked into one that can be read on our two grounds. */
type Rgb = [number, number, number];

// --bg, --bg-2 and --bg-3 of styles.scss: the accent has to stand out from each of them.
const GROUNDS: Record<'dark' | 'light', Rgb[]> = {
  dark: [[0x10, 0x11, 0x13], [0x17, 0x18, 0x1b], [0x0a, 0x0b, 0x0c]],
  light: [[0xf2, 0xee, 0xe5], [0xfa, 0xf7, 0xf0], [0xe9, 0xe4, 0xd8]],
};
const INK = '#101113';
const PAPER = '#ffffff';

export const parseHex = (hex: string): Rgb | null => (/^#[0-9a-f]{6}$/i.test(hex) ? [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16)) as Rgb : null);
const toHex = (c: Rgb) => '#' + c.map((v) => Math.round(v).toString(16).padStart(2, '0')).join('');

function luminance(c: Rgb): number {
  const [r, g, b] = c.map((v) => ((v /= 255) <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

export function contrast(a: Rgb, b: Rgb): number {
  const [x, y] = [luminance(a), luminance(b)].sort((m, n) => n - m);
  return (x + 0.05) / (y + 0.05);
}

/** Moves the colour towards white or black, just as far as needed. */
function reach(c: Rgb, grounds: Rgb[], wanted: number, towards: number): Rgb {
  for (let step = 0; step <= 100; step++) {
    const mixed = c.map((v) => v + (towards - v) * (step / 100)) as Rgb;
    const shown = parseHex(toHex(mixed))!;
    if (grounds.every((g) => contrast(shown, g) >= wanted)) return shown;
  }
  return [towards, towards, towards];
}

export interface AccentColours {
  accent: string;
  ink: string;
  glow: string;
  on: string;
}

/** accent: for shapes, 3 to 1. ink: for words, 4.5 to 1. on: for words on the accent. */
export function accentColours(hex: string, mode: 'dark' | 'light'): AccentColours | null {
  const picked = parseHex(hex);
  if (!picked) return null;
  const towards = mode === 'dark' ? 255 : 0;
  const accent = reach(picked, GROUNDS[mode], 3, towards);
  const ink = reach(picked, GROUNDS[mode], 4.5, towards);
  const on = contrast(accent, parseHex(INK)!) >= contrast(accent, parseHex(PAPER)!) ? INK : PAPER;
  return { accent: toHex(accent), ink: toHex(ink), glow: `rgba(${accent.join(', ')}, ${mode === 'dark' ? 0.14 : 0.12})`, on };
}

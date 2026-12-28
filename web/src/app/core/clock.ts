/** 75 becomes 1:15, 3675 becomes 1:01:15. */
export function clock(seconds: number): string {
  const s = Math.max(0, Math.floor(Number.isFinite(seconds) ? seconds : 0));
  const pad = (n: number) => String(n).padStart(2, '0');
  const m = Math.floor(s / 60);
  return m < 60 ? `${m}:${pad(s % 60)}` : `${Math.floor(m / 60)}:${pad(m % 60)}:${pad(s % 60)}`;
}

/** Marks for a ruler over this length: a round distance, five to seven of them at most. */
export function marks(length: number): number[] {
  const step = [5, 10, 15, 30, 60, 120, 300, 600, 900, 1800, 3600, 7200, 14400].find((x) => length / x <= 6) ?? length;
  return length > 0 ? Array.from({ length: Math.ceil(length / step) }, (_, i) => i * step) : [];
}

/** As many bars as there is room for, each as high as the highest value it stands for. */
export function thin(wave: ArrayLike<number>, bars: number): number[] {
  const n = Math.max(1, Math.min(bars, wave.length));
  return Array.from({ length: n }, (_, i) => {
    let most = 0;
    for (let k = Math.floor((i * wave.length) / n); k < Math.floor(((i + 1) * wave.length) / n); k++) most = Math.max(most, wave[k]);
    return most / 255;
  });
}

const FOREIGN = /\.(mkv|avi|wmv|flv|mpe?g|m2ts|vob|ogv|3gp|divx|rmvb|wma|aiff?|ape|midi?|amr|dts|ac3|dsf)$/i;
/** Sound or film that browsers do not know. */
export const isForeignMedia = (name: string): boolean => FOREIGN.test(name);

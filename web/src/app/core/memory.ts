/** Small choices that this browser remembers. */
export function recall<T extends string>(key: string, allowed: readonly T[], otherwise: T): T {
  try {
    const v = localStorage.getItem('parcelyard_' + key) as T;
    return allowed.includes(v) ? v : otherwise;
  } catch {
    return otherwise; // private mode
  }
}
export function remember(key: string, value: string): void {
  try {
    localStorage.setItem('parcelyard_' + key, value);
  } catch {
    /* private mode */
  }
}

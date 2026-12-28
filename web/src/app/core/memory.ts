/** Small choices that this browser remembers. */
export function recall<T extends string>(key: string, allowed: readonly T[], otherwise: T): T {
  try {
    const v = localStorage.getItem('parcelyard_' + key) as T;
    return allowed.includes(v) ? v : otherwise;
  } catch {
    return otherwise; // private mode
  }
}
/** A number, 0 if there is none. */
export function recallNumber(key: string): number {
  try {
    return Number(localStorage.getItem('parcelyard_' + key)) || 0;
  } catch {
    return 0;
  }
}
export function recallText(key: string): string {
  try {
    return localStorage.getItem('parcelyard_' + key) ?? '';
  } catch {
    return '';
  }
}
export function remember(key: string, value: string): void {
  try {
    localStorage.setItem('parcelyard_' + key, value);
  } catch {
    /* private mode */
  }
}

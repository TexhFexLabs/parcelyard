// Without letters and digits that look alike.
const SIGNS = 'abcdefghijkmnpqrstuvwxyz23456789';

export const MIN_SHARE_PASSWORD = 10;

/** Three groups of five signs, 75 random bits: easy to read out, impossible to guess. The server knows this form (see
    auth.LooksGenerated) and needs no limit for it. */
export function makePassword(): string {
  const raw = crypto.getRandomValues(new Uint8Array(15));
  const signs = Array.from(raw, (b) => SIGNS[b % SIGNS.length]).join('');
  return [signs.slice(0, 5), signs.slice(5, 10), signs.slice(10)].join('-');
}

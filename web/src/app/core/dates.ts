const pad = (n: number) => String(n).padStart(2, '0');
const iso = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;

export const today = (): string => iso(new Date());
/** The day a number of days from now, as the value of a date field. */
export const inDays = (n: number): string => {
  const d = new Date();
  d.setDate(d.getDate() + n);
  return iso(d);
};
/** The last second of a day in local time, as Unix seconds. */
export const endOfDay = (day: string): number => Math.floor(new Date(day + 'T23:59:59').getTime() / 1000);
export const dayOf = (seconds: number): string => iso(new Date(seconds * 1000));

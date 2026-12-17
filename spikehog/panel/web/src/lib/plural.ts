/** Ukrainian plural form: one (1, 21), few (2–4, 22–24), many (0, 5–20, 25…). */
export function plural(n: number, one: string, few: string, many: string): string {
  const mod10 = n % 10;
  const mod100 = n % 100;
  if (mod10 === 1 && mod100 !== 11) {
    return one;
  }
  if (mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14)) {
    return few;
  }

  return many;
}

/** 0:07, 4:32, 12:00 */
export function clock(seconds: number): string {
  const s = Math.max(0, Math.ceil(seconds));

  return `${String(Math.floor(s / 60))}:${String(s % 60).padStart(2, '0')}`;
}

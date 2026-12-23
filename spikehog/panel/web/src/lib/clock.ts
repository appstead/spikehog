/** 0:07, 4:32, 12:00 */
export function clock(seconds: number): string {
  const s = Math.max(0, Math.ceil(seconds));

  return `${String(Math.floor(s / 60))}:${String(s % 60).padStart(2, '0')}`;
}

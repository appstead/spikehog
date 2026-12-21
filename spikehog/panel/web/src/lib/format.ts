import { plural } from './plural';

const integer = new Intl.NumberFormat('uk-UA', { maximumFractionDigits: 0 });

/** 31 905 */
export function num(n: number): string {
  return integer.format(n);
}

/** Short counts for tight places: 950, 1,3 тис., 2,4 млн. */
export function compact(n: number): string {
  if (n < 1000) {
    return integer.format(n);
  }
  const [value, unit] = n < 1_000_000 ? [n / 1000, 'тис.'] : [n / 1_000_000, 'млн'];

  return `${new Intl.NumberFormat('uk-UA', { maximumFractionDigits: value < 10 ? 1 : 0 }).format(value)} ${unit}`;
}

/** part of total in percent: 13,7% (one decimal below 10%), 0% for an empty total. */
export function percent(part: number, total: number): string {
  if (total <= 0) {
    return '0%';
  }
  const p = (part / total) * 100;

  return `${new Intl.NumberFormat('uk-UA', { maximumFractionDigits: p < 10 ? 1 : 0 }).format(p)}%`;
}

const pad = (n: number) => String(n).padStart(2, '0');

/** 21:42:09, local time. */
export function timeOfDay(ms: number): string {
  const d = new Date(ms);

  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

const weekday = new Intl.DateTimeFormat('uk-UA', { weekday: 'short' });

/** 07:00 today, local time; "пт 07:00" on another day. */
export function clockTime(ms: number, now: number): string {
  const d = new Date(ms);
  const time = `${pad(d.getHours())}:${pad(d.getMinutes())}`;

  return d.toDateString() === new Date(now).toDateString() ? time : `${weekday.format(d)} ${time}`;
}

const dateTime = new Intl.DateTimeFormat('uk-UA', { dateStyle: 'medium', timeStyle: 'medium' });

export interface EventTime {
  /** For a row: 21:42:09 today, вчора 23:50 yesterday, 14 груд. 23:50 before that; local time. */
  readonly short: string;
  /** The whole local date and time: 18 груд. 2026 р., 23:50:12. */
  readonly full: string;
}

/** When an event happened, short enough for a row; the day shows unless it is today (local days). */
export function eventTime(ms: number, now: number): EventTime {
  const d = new Date(ms);
  const today = new Date(now);
  const todayStart = new Date(today.getFullYear(), today.getMonth(), today.getDate()).getTime();
  const yesterdayStart = new Date(today.getFullYear(), today.getMonth(), today.getDate() - 1).getTime();
  const hm = `${pad(d.getHours())}:${pad(d.getMinutes())}`;

  let short: string;
  if (ms >= todayStart) {
    short = timeOfDay(ms);
  } else if (ms >= yesterdayStart) {
    short = `вчора ${hm}`;
  } else {
    short = `${shortDate(ms)} ${hm}`;
  }

  return { short, full: dateTime.format(ms) };
}

/** 21:00, local time. */
export function hourLabel(ms: number): string {
  return `${pad(new Date(ms).getHours())}:00`;
}

const dayMonth = new Intl.DateTimeFormat('uk-UA', { day: 'numeric', month: 'short' });

/** 14 груд. */
export function shortDate(ms: number): string {
  return dayMonth.format(ms);
}

/** How long ago, for "last seen": щойно, 5 хв тому, 2 год тому, вчора, 12 груд. */
export function ago(ms: number, now: number): string {
  const minutes = Math.floor((now - ms) / 60_000);
  if (minutes < 1) {
    return 'щойно';
  }
  if (minutes < 60) {
    return `${String(minutes)} хв тому`;
  }
  const hours = Math.floor(minutes / 60);
  if (hours < 24) {
    return `${String(hours)} год тому`;
  }

  return hours < 48 ? 'вчора' : shortDate(ms);
}

/** A duration in whole minutes or hours for hints: 1 хвилину, 15 хвилин, 6 годин. */
export function durationWords(sec: number): string {
  const minutes = Math.max(1, Math.round(sec / 60));
  if (minutes < 60 || minutes % 60 !== 0) {
    return `${String(minutes)} ${plural(minutes, 'хвилину', 'хвилини', 'хвилин')}`;
  }
  const hours = minutes / 60;

  return `${String(hours)} ${plural(hours, 'годину', 'години', 'годин')}`;
}

/** A file size: 820 КБ, 41 МБ, 1,2 ГБ. */
export function fileSize(bytes: number): string {
  const units = ['Б', 'КБ', 'МБ', 'ГБ'] as const;
  let value = bytes;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit++;
  }

  return `${new Intl.NumberFormat('uk-UA', { maximumFractionDigits: value < 10 && unit > 0 ? 1 : 0 }).format(value)} ${units[unit] ?? ''}`;
}

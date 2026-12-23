import { locale, t } from '../i18n';

const numberFormats = new Map<string, Intl.NumberFormat>();

/** The current language's number format with up to digits decimals; made once per language. */
function numbers(digits: number): Intl.NumberFormat {
  const key = `${locale()}|${String(digits)}`;
  let f = numberFormats.get(key);
  if (f === undefined) {
    f = new Intl.NumberFormat(locale(), { maximumFractionDigits: digits });
    numberFormats.set(key, f);
  }

  return f;
}

/** 31 905 */
export function num(n: number): string {
  return numbers(0).format(n);
}

/** Short counts for tight places: 950, 1,3 тис., 2,4 млн. */
export function compact(n: number): string {
  if (n < 1000) {
    return num(n);
  }
  const [value, key] = n < 1_000_000 ? [n / 1000, 'format.thousands' as const] : [n / 1_000_000, 'format.millions' as const];

  return t(key, { n: numbers(value < 10 ? 1 : 0).format(value) });
}

/** part of total in percent: 13,7% (one decimal below 10%), 0% for an empty total. */
export function percent(part: number, total: number): string {
  if (total <= 0) {
    return '0%';
  }
  const p = (part / total) * 100;

  return `${numbers(p < 10 ? 1 : 0).format(p)}%`;
}

const pad = (n: number) => String(n).padStart(2, '0');

/** 21:42:09, local time. */
export function timeOfDay(ms: number): string {
  const d = new Date(ms);

  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

/** 07:00 today, local time; "пт 07:00" on another day. */
export function clockTime(ms: number, now: number): string {
  const d = new Date(ms);
  const time = `${pad(d.getHours())}:${pad(d.getMinutes())}`;

  return d.toDateString() === new Date(now).toDateString()
    ? time
    : `${new Intl.DateTimeFormat(locale(), { weekday: 'short' }).format(d)} ${time}`;
}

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
    short = t('format.yesterdayAt', { time: hm });
  } else {
    short = `${shortDate(ms)} ${hm}`;
  }

  return { short, full: new Intl.DateTimeFormat(locale(), { dateStyle: 'medium', timeStyle: 'medium' }).format(ms) };
}

/** 21:00, local time. */
export function hourLabel(ms: number): string {
  return `${pad(new Date(ms).getHours())}:00`;
}

/** 14 груд. */
export function shortDate(ms: number): string {
  return new Intl.DateTimeFormat(locale(), { day: 'numeric', month: 'short' }).format(ms);
}

/** How long ago, for "last seen": щойно, 5 хв тому, 2 год тому, вчора, 12 груд. */
export function ago(ms: number, now: number): string {
  const minutes = Math.floor((now - ms) / 60_000);
  if (minutes < 1) {
    return t('format.justNow');
  }
  if (minutes < 60) {
    return t('format.minutesAgo', { n: minutes });
  }
  const hours = Math.floor(minutes / 60);
  if (hours < 24) {
    return t('format.hoursAgo', { n: hours });
  }

  return hours < 48 ? t('format.yesterday') : shortDate(ms);
}

/** A duration in whole minutes or hours for hints: 1 хвилину, 15 хвилин, 6 годин. */
export function durationWords(sec: number): string {
  const minutes = Math.max(1, Math.round(sec / 60));
  if (minutes < 60 || minutes % 60 !== 0) {
    return t('duration.minutes', { count: minutes });
  }
  const hours = minutes / 60;

  return t('duration.hours', { count: hours });
}

/** A file size: 820 КБ, 41 МБ, 1,2 ГБ. */
export function fileSize(bytes: number): string {
  const units = [t('format.bytes'), t('format.kilobytes'), t('format.megabytes'), t('format.gigabytes')];
  let value = bytes;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit++;
  }

  return `${numbers(value < 10 && unit > 0 ? 1 : 0).format(value)} ${units[unit] ?? ''}`;
}

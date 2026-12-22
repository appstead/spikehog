import { afterEach, describe, expect, it } from 'vitest';

import { setLang } from '../i18n';

import { ago, clockTime, compact, durationWords, eventTime, fileSize, percent } from './format';

const space = (s: string) => s.replace(/\s/g, ' ');

describe('format', () => {
  it('writes file sizes in binary units', () => {
    expect(fileSize(0)).toBe('0 Б');
    expect(space(fileSize(1023))).toBe('1 023 Б');
    expect(space(fileSize(839_680))).toBe('820 КБ');
    expect(space(fileSize(43_000_000))).toBe('41 МБ');
    expect(space(fileSize(1.25 * 1024 ** 3))).toBe('1,3 ГБ');
  });

  it('names the day of a time that is not today', () => {
    const now = new Date(2026, 11, 21, 21, 40).getTime();
    expect(clockTime(new Date(2026, 11, 21, 22, 5).getTime(), now)).toBe('22:05');
    expect(clockTime(new Date(2026, 11, 22, 7, 0).getTime(), now)).toBe('вт 07:00');
  });

  it('shows a share with one decimal below 10%', () => {
    expect(percent(4382, 31905)).toBe('14%');
    expect(percent(37, 1000)).toBe('3,7%');
    expect(percent(5, 0)).toBe('0%');
  });

  it('shortens big counts', () => {
    expect(compact(950)).toBe('950');
    expect(space(compact(1330))).toBe('1,3 тис.');
    expect(space(compact(2_400_000))).toBe('2,4 млн');
  });

  it('says how long ago in words', () => {
    const now = Date.UTC(2026, 11, 17, 12);
    expect(ago(now - 20_000, now)).toBe('щойно');
    expect(ago(now - 20 * 60_000, now)).toBe('20 хв тому');
    expect(ago(now - 2 * 3_600_000, now)).toBe('2 год тому');
    expect(ago(now - 30 * 3_600_000, now)).toBe('вчора');
  });

  it('names cache times in minutes or whole hours', () => {
    expect(durationWords(60)).toBe('1 хвилину');
    expect(durationWords(900)).toBe('15 хвилин');
    expect(durationWords(120)).toBe('2 хвилини');
    expect(durationWords(6 * 3600)).toBe('6 годин');
  });

  describe('eventTime', () => {
    // local wall-clock times, so the expectations hold in any time zone (December: no DST change)
    const now = new Date(2026, 11, 18, 10, 15, 0).getTime();

    it('shows only the time for a row from today', () => {
      expect(eventTime(new Date(2026, 11, 18, 0, 0, 0).getTime(), now).short).toBe('00:00:00');
      expect(eventTime(new Date(2026, 11, 18, 9, 5, 7).getTime(), now).short).toBe('09:05:07');
    });

    it('marks a row from yesterday', () => {
      expect(eventTime(new Date(2026, 11, 17, 23, 50, 12).getTime(), now).short).toBe('вчора 23:50');
      expect(eventTime(new Date(2026, 11, 17, 0, 0, 0).getTime(), now).short).toBe('вчора 00:00');
    });

    it('dates a row from before yesterday', () => {
      expect(space(eventTime(new Date(2026, 11, 16, 23, 59, 59).getTime(), now).short)).toBe('16 груд. 23:59');
      expect(space(eventTime(new Date(2026, 11, 12, 8, 30, 0).getTime(), now).short)).toBe('12 груд. 08:30');
    });

    it('counts yesterday across a month boundary', () => {
      const firstOfJanuary = new Date(2027, 0, 1, 8, 0, 0).getTime();

      expect(eventTime(new Date(2026, 11, 31, 22, 0, 0).getTime(), firstOfJanuary).short).toBe('вчора 22:00');
    });

    it('gives the whole local date and time', () => {
      expect(space(eventTime(new Date(2026, 11, 17, 23, 50, 12).getTime(), now).full)).toBe('17 груд. 2026 р., 23:50:12');
    });
  });
});

describe('format in English', () => {
  afterEach(() => {
    setLang('uk');
  });

  it('writes numbers, sizes, days and times the English way', () => {
    setLang('en');
    const now = new Date(2026, 11, 21, 21, 40).getTime();

    expect(compact(1300)).toBe('1.3k');
    expect(compact(2_400_000)).toBe('2.4M');
    expect(percent(137, 1000)).toBe('14%');
    expect(fileSize(1.25 * 1024 ** 3)).toBe('1.3 GB');
    expect(clockTime(new Date(2026, 11, 22, 7, 0).getTime(), now)).toBe('Tue 07:00');
    expect(ago(now - 5 * 60_000, now)).toBe('5 min ago');
    expect(eventTime(new Date(2026, 11, 20, 23, 50).getTime(), now).short).toBe('yesterday 23:50');
    expect(durationWords(60)).toBe('1 minute');
    expect(durationWords(6 * 3600)).toBe('6 hours');
  });
});

import { describe, expect, it } from 'vitest';

import { ago, compact, durationWords, fileSize, percent } from './format';

const space = (s: string) => s.replace(/\s/g, ' ');

describe('format', () => {
  it('writes file sizes in binary units', () => {
    expect(fileSize(0)).toBe('0 Б');
    expect(space(fileSize(1023))).toBe('1 023 Б');
    expect(space(fileSize(839_680))).toBe('820 КБ');
    expect(space(fileSize(43_000_000))).toBe('41 МБ');
    expect(space(fileSize(1.25 * 1024 ** 3))).toBe('1,3 ГБ');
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
});

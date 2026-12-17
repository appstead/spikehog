import { describe, expect, it } from 'vitest';

import { lastDay, niceMax } from './ActivityChart';

const hour = 3_600_000;

describe('ActivityChart', () => {
  it('always shows 24 hours ending with the current one, zeros where Blocky has none', () => {
    const now = Date.UTC(2026, 11, 17, 21, 42);
    const current = Date.UTC(2026, 11, 17, 21);
    const day = lastDay([{ hour: current - hour, queries: 10, blocked: 2 }], now);

    expect(day).toHaveLength(24);
    expect(day[23]).toEqual({ hour: current, queries: 0, blocked: 0 });
    expect(day[22]).toEqual({ hour: current - hour, queries: 10, blocked: 2 });
    expect(day[0]?.hour).toBe(current - 23 * hour);
  });

  it('rounds the axis top up to three round steps', () => {
    expect(niceMax(0)).toBe(3);
    expect(niceMax(1882)).toBe(2400);
    expect(niceMax(2400)).toBe(2400);
    expect(niceMax(2500)).toBe(3000);
    expect(niceMax(40)).toBe(60);
  });
});

import { describe, expect, it } from 'vitest';

import { clock, plural } from './plural';

describe('plural', () => {
  it.each([
    [1, 'спроба'],
    [2, 'спроби'],
    [4, 'спроби'],
    [5, 'спроб'],
    [11, 'спроб'],
    [12, 'спроб'],
    [21, 'спроба'],
    [22, 'спроби'],
    [0, 'спроб'],
  ])('%i → %s', (n, want) => {
    expect(plural(n, 'спроба', 'спроби', 'спроб')).toBe(want);
  });
});

describe('clock', () => {
  it('rounds up and pads seconds', () => {
    expect(clock(59.2)).toBe('1:00');
    expect(clock(272)).toBe('4:32');
    expect(clock(-3)).toBe('0:00');
  });
});

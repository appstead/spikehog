import { describe, expect, it } from 'vitest';

import { clock } from './clock';

describe('clock', () => {
  it('rounds up and pads seconds', () => {
    expect(clock(59.2)).toBe('1:00');
    expect(clock(272)).toBe('4:32');
    expect(clock(-3)).toBe('0:00');
  });
});

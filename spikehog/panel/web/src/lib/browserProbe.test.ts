import { describe, expect, it } from 'vitest';

import { newProbeToken } from './browserProbe';

describe('newProbeToken', () => {
  it('makes a token the panel accepts, a new one each time', () => {
    const a = newProbeToken();

    expect(a).toMatch(/^[0-9a-f]{16}$/);
    expect(newProbeToken()).not.toBe(a);
  });
});

import { describe, expect, it } from 'vitest';

import { routeFromPath } from './router';

describe('routeFromPath', () => {
  it('maps the panel’s paths and sends unknown ones to the overview', () => {
    expect(routeFromPath('/')).toBe('overview');
    expect(routeFromPath('/journal')).toBe('journal');
    expect(routeFromPath('/devices/')).toBe('devices');
    expect(routeFromPath('/nope')).toBe('overview');
  });
});

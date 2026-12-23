import { describe, expect, it } from 'vitest';

import { deviceTitle } from './DeviceIcon';

describe('deviceTitle', () => {
  const none = { name: null, hostname: null, vendor: null };

  it('prefers the name the user gave, then the router’s, then the brand', () => {
    expect(deviceTitle({ name: 'Телевізор', hostname: 'lgwebostv', vendor: 'LG' })).toBe('Телевізор');
    expect(deviceTitle({ ...none, hostname: 'lgwebostv', vendor: 'LG' })).toBe('lgwebostv');
    expect(deviceTitle({ ...none, vendor: 'LG' })).toBe('Пристрій LG');
  });

  it('says it does not know rather than guessing', () => {
    expect(deviceTitle(none)).toBe('Невідомий пристрій');
  });
});

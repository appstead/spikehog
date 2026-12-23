import { afterEach, describe, expect, it, vi } from 'vitest';

import { rememberDevicesView, storedDevicesView } from './devicesView';

afterEach(() => {
  vi.unstubAllGlobals();
  localStorage.clear();
});

describe('the devices view', () => {
  it('is four in a row until one is picked, and then the picked one', () => {
    expect(storedDevicesView()).toBe('four');
    rememberDevicesView('list');
    expect(storedDevicesView()).toBe('list');
    rememberDevicesView('two');
    expect(storedDevicesView()).toBe('two');
  });

  it('falls back to four in a row for a value it does not know or a browser that stores nothing', () => {
    localStorage.setItem('spikehog.devicesView', 'nine');
    expect(storedDevicesView()).toBe('four');

    const blocked = () => {
      throw new Error('denied');
    };
    vi.stubGlobal('localStorage', { getItem: blocked, setItem: blocked });
    expect(storedDevicesView()).toBe('four');
    expect(() => {
      rememberDevicesView('list');
    }).not.toThrow();
  });
});

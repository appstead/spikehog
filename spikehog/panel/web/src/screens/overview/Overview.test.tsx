import { cleanup, render, screen } from '@testing-library/preact';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { fakeApi } from '../../test/fakeApi';
import { fail, overviewRoutes } from '../../test/fixtures';
import { Overview } from './Overview';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe('Overview', () => {
  it('sums up the last day', async () => {
    fakeApi(overviewRoutes());
    render(<Overview />);

    expect(await screen.findByText('31 905')).toBeTruthy();
    expect(screen.getByText('14%')).toBeTruthy();
    expect(await screen.findByText(/41% з кешу/)).toBeTruthy();
    expect(await screen.findByText('27')).toBeTruthy();
    expect(screen.getByText('googleads.g.doubleclick.net')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Дозволити app-measurement.com' })).toBeTruthy();
    expect(await screen.findByText('1 новий за добу')).toBeTruthy();
  });

  it('explains missing statistics instead of failing', async () => {
    fakeApi({ ...overviewRoutes(), 'GET /api/stats': fail(503, 'stats_disabled') });
    render(<Overview />);

    expect(await screen.findByText(/Статистику вимкнено в config\.yml/)).toBeTruthy();
    expect(screen.queryByText('Активність мережі')).toBeNull();
  });
});

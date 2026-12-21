import { cleanup, fireEvent, render, screen } from '@testing-library/preact';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { fakeApi } from '../../test/fakeApi';
import { anomaliesBody, dgaFinding, fail, ok, overviewRoutes } from '../../test/fixtures';
import { Toasts } from '../../ui/toast';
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

  it('shows a device that behaved unusually, and nothing when none did', async () => {
    fakeApi({ ...overviewRoutes(), 'GET /api/anomalies': ok(anomaliesBody([dgaFinding])) });
    render(<Overview />);

    expect(await screen.findByText('Підозріла активність')).toBeTruthy();
    expect(screen.getByText('Планшет · Шукає сайти, яких не існує')).toBeTruthy();

    cleanup();
    fakeApi(overviewRoutes());
    render(<Overview />);

    expect(await screen.findByText('31 905')).toBeTruthy();
    expect(screen.queryByText('Підозріла активність')).toBeNull();
  });

  it('explains missing statistics instead of failing', async () => {
    fakeApi({ ...overviewRoutes(), 'GET /api/stats': fail(503, 'stats_disabled') });
    render(<Overview />);

    expect(await screen.findByText(/Статистику вимкнено в config\.yml/)).toBeTruthy();
    expect(screen.queryByText('Активність мережі')).toBeNull();
  });

  it('allows a top blocked domain once however fast it is clicked', async () => {
    const calls = fakeApi({
      ...overviewRoutes(),
      'POST /api/rules': ok({ rule: { domain: 'app-measurement.com', action: 'allow', source: 'panel' }, applied: true }),
    });
    render(
      <>
        <Overview />
        <Toasts />
      </>,
    );

    const allow = await screen.findByRole('button', { name: 'Дозволити app-measurement.com' });
    fireEvent.click(allow);
    fireEvent.click(allow);

    expect(await screen.findByText('Розблоковано на всіх пристроях.')).toBeTruthy();
    expect(calls.filter((c) => c.key === 'POST /api/rules')).toHaveLength(1);
    expect(screen.getAllByRole('button', { name: 'Скасувати' })).toHaveLength(1);
  });
});

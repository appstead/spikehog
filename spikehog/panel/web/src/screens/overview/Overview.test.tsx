import { cleanup, fireEvent, render, screen } from '@testing-library/preact';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { fakeApi } from '../../test/fakeApi';
import { anomaliesBody, dgaFinding, fail, listsBody, ok, overviewRoutes, standbyPrimary } from '../../test/fixtures';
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

  it('names a slow DNS server and leads to the choice of another, and says nothing while none is slow', async () => {
    fakeApi({
      ...overviewRoutes(),
      'GET /api/dns/speed': ok({ slow: [{ upstream: 'tcp+udp:9.9.9.9', p95Ms: 1240, queries: 310 }], checked: '2026-12-22T10:00:00Z' }),
    });
    render(<Overview />);

    expect(await screen.findByText(/відповідає повільно: 1 240 мс на 5% найдовших запитів/)).toBeTruthy();
    expect(screen.getByText('tcp+udp:9.9.9.9')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Вибрати інший DNS-сервер' }));
    expect(location.pathname).toBe('/settings');
    history.replaceState(null, '', '/');

    cleanup();
    fakeApi(overviewRoutes());
    render(<Overview />);

    expect(await screen.findByText('31 905')).toBeTruthy();
    expect(screen.queryByText(/відповідає повільно/)).toBeNull();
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

  it('offers to show muted findings again when nothing else was found', async () => {
    const calls = fakeApi({
      ...overviewRoutes(),
      'GET /api/anomalies': ok(anomaliesBody([], 1)),
      'DELETE /api/anomalies/mutes': { status: 204 },
    });
    render(<Overview />);

    fireEvent.click(await screen.findByRole('button', { name: 'Показувати знову' }));

    await vi.waitFor(() => {
      expect(calls.some((c) => c.key === 'DELETE /api/anomalies/mutes')).toBe(true);
    });
  });

  it('follows its standbys while it stays open', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    fakeApi({
      ...overviewRoutes(),
      'GET /api/standby': () => ok(standbyPrimary({ lastSync: new Date(Date.now()).toISOString() })),
    });
    render(<Overview />);
    expect(await screen.findByText(/Синхронізовано/)).toBeTruthy();

    await vi.advanceTimersByTimeAsync(20 * 60_000);

    expect(screen.queryByText(/давно не звертався/)).toBeNull();
    vi.useRealTimers();
  });

  it('says that a list no device uses is not in use', async () => {
    fakeApi({
      ...overviewRoutes(),
      'GET /api/lists': ok({ ...listsBody, groups: [{ name: 'adult', sources: ['https://example.com/nsfw.txt'], everyone: false, kids: false }] }),
    });
    render(<Overview />);

    expect(await screen.findByText('Не використовується')).toBeTruthy();
    expect(screen.queryByText('Лише дитячі пристрої')).toBeNull();
  });
});

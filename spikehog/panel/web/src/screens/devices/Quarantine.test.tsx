import { cleanup, fireEvent, render, screen, within } from '@testing-library/preact';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { fakeApi } from '../../test/fakeApi';
import { devicesBody, fail, ok, stranger, tablet } from '../../test/fixtures';
import { Toasts } from '../../ui/toast';
import { Devices } from './Devices';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const page = () =>
  render(
    <>
      <Devices />
      <Toasts />
    </>,
  );

const quarantined = { ...stranger, quarantined: true };

describe('Quarantine', () => {
  it('switches quarantine on for new devices', async () => {
    let mode = '';
    const calls = fakeApi({
      'GET /api/devices': () => ok(devicesBody({ quarantine: mode })),
      'PUT /api/devices/quarantine': (body) => {
        mode = (body as { mode: string }).mode;

        return ok({ mode, applied: true });
      },
    });
    page();

    const bar = within(await screen.findByRole('region', { name: 'Карантин для нових пристроїв' }));
    expect(bar.getByRole('button', { name: 'Пускати' }).getAttribute('aria-pressed')).toBe('true');

    fireEvent.click(bar.getByRole('button', { name: 'Карантин: без інтернету' }));

    expect(await screen.findByText('Карантин увімкнено.')).toBeTruthy();
    expect(calls.find((c) => c.key === 'PUT /api/devices/quarantine')?.body).toEqual({ mode: 'block' });
    expect(await screen.findByText(/не отримує інтернету, поки ви його не дозволите/)).toBeTruthy();
  });

  it('lets a quarantined device out from the banner', async () => {
    const calls = fakeApi({
      'GET /api/devices': ok(devicesBody({ quarantine: 'filter', devices: [quarantined, tablet] })),
      'PUT /api/devices': ok({ id: stranger.id, profile: 'standard', applied: true }),
    });
    page();

    const banner = (await screen.findByText('Новий пристрій у карантині')).closest('form');
    if (banner === null) {
      throw new Error('no banner');
    }
    fireEvent.click(within(banner).getByRole('button', { name: 'Дозволити' }));

    expect(await screen.findByText('«android-5f1c» дозволено.')).toBeTruthy();
    expect(calls.find((c) => c.key === 'PUT /api/devices')?.body).toEqual({ id: stranger.id, approve: true });
  });

  it('marks a quarantined device on its card, and keeps it there when approving fails', async () => {
    const calls = fakeApi({
      'GET /api/devices': ok(devicesBody({ quarantine: 'filter', devices: [quarantined, tablet] })),
      'PUT /api/devices': fail(404, 'device_not_found'),
    });
    page();

    expect(await screen.findByText('Карантин')).toBeTruthy();
    expect(screen.getAllByText('Карантин')).toHaveLength(1); // the tablet was there before quarantine
    fireEvent.click(screen.getByRole('button', { name: `Дозволити «android-5f1c» (${stranger.ip})` }));

    await vi.waitFor(() => {
      expect(calls.find((c) => c.key === 'PUT /api/devices')?.body).toEqual({ id: stranger.id, approve: true });
    });
    // a failed approval reloads nothing and leaves the button ready for another try
    await vi.waitFor(() => {
      expect(screen.getByRole<HTMLButtonElement>('button', { name: `Дозволити «android-5f1c» (${stranger.ip})` }).disabled).toBe(false);
    });
    expect(calls.filter((c) => c.key === 'GET /api/devices')).toHaveLength(1);
    expect(screen.getByText('Карантин')).toBeTruthy();
  });
});

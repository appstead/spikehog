import { cleanup, fireEvent, render, screen, within } from '@testing-library/preact';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { fakeApi } from '../../test/fakeApi';
import { devicesBody, ok, tablet } from '../../test/fixtures';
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

const categoriesOf = async () => screen.findByRole('group', { name: 'Також блокувати на «Планшет» (192.168.0.131)' });

describe('Device categories', () => {
  it('are offered on kids devices only', async () => {
    fakeApi({ 'GET /api/devices': ok(devicesBody()) });
    page();

    await screen.findByText('Планшет');
    expect(screen.queryByRole('group', { name: /^Також блокувати/ })).toBeNull();
  });

  it('turns a category on and says the DNS server restarts', async () => {
    const calls = fakeApi({
      'GET /api/devices': ok(devicesBody({ devices: [{ ...tablet, profile: 'kids', categories: ['video'] }] })),
      'PUT /api/devices': ok({ id: tablet.id, applied: true, restarting: true }),
    });
    page();

    const group = await categoriesOf();
    expect(within(group).getByRole('button', { name: 'Відео' }).getAttribute('aria-pressed')).toBe('true');
    fireEvent.click(within(group).getByRole('button', { name: 'Соцмережі' }));

    expect(await screen.findByText(/^«Планшет»: соцмережі блокуються\. DNS-сервер перезапускається/)).toBeTruthy();
    expect(calls.find((c) => c.key === 'PUT /api/devices')?.body).toEqual({
      id: tablet.id, categories: ['social', 'video'],
    });
  });

  it('turns a category off', async () => {
    const calls = fakeApi({
      'GET /api/devices': ok(devicesBody({ devices: [{ ...tablet, profile: 'kids', categories: ['gaming', 'video'] }] })),
      'PUT /api/devices': ok({ id: tablet.id, applied: true, restarting: false }),
    });
    page();

    fireEvent.click(within(await categoriesOf()).getByRole('button', { name: 'Ігри' }));

    expect(await screen.findByText('«Планшет»: ігри дозволено.')).toBeTruthy();
    expect(calls.find((c) => c.key === 'PUT /api/devices')?.body).toEqual({ id: tablet.id, categories: ['video'] });
  });
});

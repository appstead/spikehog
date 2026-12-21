import { cleanup, fireEvent, render, screen } from '@testing-library/preact';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { fakeApi } from '../test/fakeApi';
import { ok, standbyPaired, standbyPrimary } from '../test/fixtures';
import { Shell } from './Shell';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe('Shell', () => {
  it('says a logout failed, then leaves the panel anyway', async () => {
    const onLoggedOut = vi.fn();
    vi.stubGlobal('fetch', (input: string) =>
      input === '/api/status'
        ? Promise.resolve(new Response(JSON.stringify({ enabled: true }), { status: 200 }))
        : Promise.reject(new TypeError('offline')),
    );
    render(
      <Shell route="overview" onLoggedOut={onLoggedOut}>
        <p>screen</p>
      </Shell>,
    );

    fireEvent.click(screen.getByRole('button', { name: 'Вийти' }));

    expect(await screen.findByText(/Немає зв’язку з spikehog/)).toBeTruthy();
    expect(onLoggedOut).toHaveBeenCalledOnce();
  });

  it('says on a standby that its settings are managed on the primary', async () => {
    fakeApi({ 'GET /api/status': ok({ enabled: true }), 'GET /api/standby': ok(standbyPaired()) });
    render(
      <Shell route="overview" onLoggedOut={vi.fn()}>
        <p>screen</p>
      </Shell>,
    );

    expect(await screen.findByText(/Налаштування керуються з основного spikehog \(192.168.0.42:8443\)/)).toBeTruthy();
  });

  it('shows no banner on a primary', async () => {
    const calls = fakeApi({ 'GET /api/status': ok({ enabled: true }), 'GET /api/standby': ok(standbyPrimary()) });
    render(
      <Shell route="overview" onLoggedOut={vi.fn()}>
        <p>screen</p>
      </Shell>,
    );

    await vi.waitFor(() => {
      expect(calls.some((c) => c.key === 'GET /api/standby')).toBe(true);
    });
    expect(screen.queryByText(/керуються з основного/)).toBeNull();
  });

  it('leaves the panel after a logout', async () => {
    const onLoggedOut = vi.fn();
    const calls = fakeApi({ 'GET /api/status': ok({ enabled: true }), 'POST /api/logout': { status: 204 } });
    render(
      <Shell route="overview" onLoggedOut={onLoggedOut}>
        <p>screen</p>
      </Shell>,
    );

    fireEvent.click(screen.getByRole('button', { name: 'Вийти' }));

    await vi.waitFor(() => {
      expect(onLoggedOut).toHaveBeenCalledOnce();
    });
    expect(calls.some((c) => c.key === 'POST /api/logout')).toBe(true);
  });
});

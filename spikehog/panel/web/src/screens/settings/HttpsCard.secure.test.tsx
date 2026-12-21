// @vitest-environment-options { "url": "https://nas.local:8443/settings" }
import { cleanup, fireEvent, render, screen } from '@testing-library/preact';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { fakeApi, session } from '../../test/fakeApi';
import { ok } from '../../test/fixtures';
import { Toasts } from '../../ui/toast';
import { HttpsCard } from './HttpsCard';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe('HttpsCard on HTTPS', () => {
  it('turns "HTTPS only" on from a page this browser opened over HTTPS, and HSTS after it', async () => {
    let saved = { hideAddresses: true, httpsOnly: false, hsts: false, updateCheckOff: false };
    const calls = fakeApi({
      'GET /api/session': session({ authenticated: true, https: { port: 8443, fingerprint: 'AB:CD' } }),
      'GET /api/preferences': () => ok(saved),
      'PUT /api/preferences': (body) => {
        saved = body as typeof saved;

        return ok(saved);
      },
    });
    render(
      <>
        <HttpsCard />
        <Toasts />
      </>,
    );

    expect(await screen.findByText('Ця сторінка відкрита через HTTPS.')).toBeTruthy();
    expect(screen.queryByRole('link', { name: 'Відкрити через HTTPS' })).toBeNull();
    expect(screen.getByRole<HTMLButtonElement>('switch', { name: 'HSTS' }).disabled).toBe(true);

    fireEvent.click(screen.getByRole('switch', { name: 'Лише HTTPS' }));

    expect(await screen.findByText('Тепер лише HTTPS.')).toBeTruthy();
    expect(calls.find((c) => c.key === 'PUT /api/preferences')?.body).toEqual({ hideAddresses: true, httpsOnly: true, hsts: false, updateCheckOff: false });
    expect(screen.getByRole<HTMLButtonElement>('switch', { name: 'HSTS' }).disabled).toBe(false);
  });
});

import { cleanup, fireEvent, render, screen } from '@testing-library/preact';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { changePreferences } from '../../api/preferences';
import { fakeApi, session } from '../../test/fakeApi';
import { fail, ok } from '../../test/fixtures';
import { HttpsCard } from './HttpsCard';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const fingerprint = 'AB:CD:EF:01';
const prefs = { hideAddresses: false, httpsOnly: false, hsts: false, updateCheckOff: false };

describe('HttpsCard on plain HTTP', () => {
  it('offers the certificate and the HTTPS address, and keeps "HTTPS only" for a page on HTTPS', async () => {
    fakeApi({
      'GET /api/session': session({ authenticated: true, https: { port: 8443, fingerprint } }),
      'GET /api/preferences': ok(prefs),
    });
    render(<HttpsCard />);

    expect(await screen.findByText(fingerprint)).toBeTruthy();
    expect(screen.getByText(/пароль іде мережею відкрито/)).toBeTruthy();
    expect(screen.getByRole('link', { name: /Завантажити сертифікат/ }).getAttribute('href')).toBe('/api/tls/ca.crt');
    expect(screen.getByRole('link', { name: 'Відкрити через HTTPS' }).getAttribute('href')).toMatch(/^https:\/\/localhost:8443\//);

    const only = screen.getByRole<HTMLButtonElement>('switch', { name: 'Лише HTTPS' });
    expect(only.disabled).toBe(true);
    expect(screen.getByText(/Увімкнути можна зі сторінки, відкритої через HTTPS/)).toBeTruthy();
    expect(screen.getByRole<HTMLButtonElement>('switch', { name: 'HSTS' }).disabled).toBe(true);
    expect(screen.getByText('docker exec spikehog-panel /app/spikehog-panel allow-http')).toBeTruthy();
  });

  it('says when HTTPS is off on the server', async () => {
    fakeApi({ 'GET /api/session': session({ authenticated: true }), 'GET /api/preferences': ok(prefs) });
    render(<HttpsCard />);

    expect(await screen.findByText(/HTTPS вимкнено на сервері/)).toBeTruthy();
  });

  it('says that it could not load, and loads again on request', async () => {
    let broken = true;
    fakeApi({
      'GET /api/session': session({ authenticated: true, https: { port: 8443, fingerprint } }),
      'GET /api/preferences': () => (broken ? fail(500, 'internal') : ok(prefs)),
    });
    render(<HttpsCard />);

    expect(await screen.findByRole('alert')).toBeTruthy();
    broken = false;
    fireEvent.click(screen.getByRole('button', { name: /ще раз|Повторити/ }));

    expect(await screen.findByText(fingerprint)).toBeTruthy();
  });
});

describe('changePreferences', () => {
  it('keeps what another card changed since this one loaded', async () => {
    const calls = fakeApi({
      'GET /api/preferences': ok({ ...prefs, httpsOnly: true }),
      'PUT /api/preferences': (body) => ok(body),
    });

    await changePreferences({ hideAddresses: true });

    expect(calls.find((c) => c.key === 'PUT /api/preferences')?.body).toEqual({ hideAddresses: true, httpsOnly: true, hsts: false, updateCheckOff: false });
  });
});

import { cleanup, render, screen } from '@testing-library/preact';
import axe from 'axe-core';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { App } from '../app';
import { fakeApi, session } from './fakeApi';
import { blockedEntry, checkBody, devicesBody, dhcpServing, listsBody, notificationsBody, ok, overviewRoutes, settingsBody, standbyPaired, standbyPrimary, systemBody, updateBody } from './fixtures';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  history.replaceState(null, '', '/');
});

const routes = () => ({
  ...overviewRoutes(),
  'GET /api/session': session({ authenticated: true }),
  'GET /api/queries': ok({ items: [blockedEntry], nextCursor: null }),
  'GET /api/queries/counts': ok({ all: 1, blocked: 1, threats: 0, allowed: 0 }),
  'GET /api/devices': ok(devicesBody()),
  'GET /api/lists': ok(listsBody),
  'GET /api/rules': ok({ rules: [{ domain: 'ads.example', action: 'block', source: 'panel', addedAt: '2026-12-14T10:00:00Z' }], applying: false }),
  'GET /api/settings': ok(settingsBody()),
  'GET /api/backup/nightly': ok({ backups: [{ name: 'spikehog-backup-2026-12-21.json', created: '2026-12-21T01:00:00Z', size: 2048 }] }),
  'GET /api/system': ok(systemBody),
  'GET /api/update': ok(updateBody()),
  'GET /api/dhcp': ok(dhcpServing()),
  'GET /api/standby': ok(standbyPrimary()),
  'GET /api/check': ok(checkBody()),
  'GET /api/preferences': ok({ hideAddresses: false, httpsOnly: false, hsts: false, updateCheckOff: false }),
  'GET /api/notifications': ok(notificationsBody({ ntfy: { server: 'ntfy.sh' } })),
  'GET /api/tokens': ok({ tokens: [{ id: 't1', name: 'Claude Code', scope: 'read', createdAt: '2026-12-14T10:00:00Z' }] }),
  'GET /api/passkeys': ok({
    items: [{ id: 'k1', name: 'iPhone', host: 'nas.local', createdAt: '2026-12-14T10:00:00Z' }],
    here: { host: 'localhost', available: true },
  }),
});

/** axe's rules that need a layout jsdom lacks (contrast is checked on the tokens instead). */
const needsLayout = ['color-contrast', 'scrollable-region-focusable'];

async function violations(): Promise<string[]> {
  const result = await axe.run(document.body, {
    rules: Object.fromEntries(needsLayout.map((id) => [id, { enabled: false }])),
  });

  return result.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`);
}

describe('accessibility (axe)', () => {
  for (const [path, heading] of [
    ['/', 'Огляд'],
    ['/journal', 'Журнал'],
    ['/lists', 'Списки'],
    ['/devices', 'Пристрої'],
    ['/settings', 'Налаштування'],
  ] as const) {
    it(`finds nothing on ${path}`, async () => {
      history.replaceState(null, '', path);
      fakeApi(routes());
      render(<App />);

      expect(await screen.findByRole('heading', { level: 1, name: heading })).toBeTruthy();
      await new Promise((r) => setTimeout(r, 50));
      expect(screen.queryByText(/Спробувати ще раз|Панель відповіла неочікувано/)).toBeNull();
      expect(await violations()).toEqual([]);
    });
  }

  it('finds nothing on a standby: its banner and its card', async () => {
    history.replaceState(null, '', '/settings');
    fakeApi({ ...routes(), 'GET /api/standby': ok(standbyPaired({ error: 'primary_unreachable', clockSkewSec: 300 })) });
    render(<App />);

    expect(await screen.findByText(/Копіює з 192.168.0.42:8443/)).toBeTruthy();
    expect(await violations()).toEqual([]);
  });

  it('finds nothing on the login screen', async () => {
    fakeApi({ 'GET /api/session': session() });
    render(<App />);

    expect(await screen.findByText('Вхід до spikehog')).toBeTruthy();
    expect(await violations()).toEqual([]);
  });

  it('finds nothing on the first-run screens', async () => {
    fakeApi({ 'GET /api/session': session({ setupRequired: true }) });
    render(<App />);

    expect(await screen.findByText('Вітаємо! Захистимо вашу мережу за 3 кроки')).toBeTruthy();
    expect(await violations()).toEqual([]);

    cleanup();
    history.replaceState(null, '', '/welcome');
    fakeApi(routes());
    render(<App />);

    expect(await screen.findByRole('heading', { name: 'Вкажіть spikehog як DNS у роутері' })).toBeTruthy();
    expect(await violations()).toEqual([]);
  });
});

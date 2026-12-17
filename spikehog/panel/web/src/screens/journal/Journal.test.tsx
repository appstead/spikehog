import { cleanup, fireEvent, render, screen, within } from '@testing-library/preact';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { fakeApi } from '../../test/fakeApi';
import { allowedEntry, blockedEntry, devicesBody, fail, ok } from '../../test/fixtures';
import { Toasts } from '../../ui/toast';
import { Journal } from './Journal';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  history.replaceState(null, '', '/');
});

const routes = () => ({
  'GET /api/queries': ok({ items: [blockedEntry, allowedEntry], nextCursor: '41' }),
  'GET /api/queries/counts': ok({ all: 120, blocked: 30, threats: 2, allowed: 90 }),
  'GET /api/devices': ok(devicesBody()),
  'GET /api/preferences': ok({ hideAddresses: false }),
});

const page = () =>
  render(
    <>
      <Journal />
      <Toasts />
    </>,
  );

describe('Journal', () => {
  it('lists queries with their device and outcome', async () => {
    fakeApi(routes());
    page();

    expect(await screen.findByText('googleads.g.doubleclick.net')).toBeTruthy();
    expect(screen.getByText('Заблоковано · Реклама')).toBeTruthy();
    expect(screen.getByText('З кешу')).toBeTruthy();
    // the device list names the address the log has only as an IP
    expect(within(screen.getByRole('table')).getByText('android-5f1c')).toBeTruthy();
    expect(screen.getByText(/Показано 2 найновіших із 120/)).toBeTruthy();
  });

  it('shows device names without addresses when the preference hides them', async () => {
    fakeApi({
      ...routes(),
      'GET /api/devices': ok(devicesBody({ devices: [] })),
      'GET /api/queries': ok({ items: [blockedEntry, { ...allowedEntry, clientName: allowedEntry.clientIp }], nextCursor: null }),
      'GET /api/preferences': ok({ hideAddresses: true }),
    });
    page();

    const table = await screen.findByRole('table');
    expect(within(table).getByText('Планшет')).toBeTruthy();
    expect(within(table).getByText('Пристрій без назви')).toBeTruthy();
    expect(document.body.innerHTML).not.toContain(allowedEntry.clientIp);
    expect(document.body.innerHTML).not.toContain(blockedEntry.clientIp);

    fireEvent.click(screen.getByRole('button', { name: allowedEntry.domain }));
    expect(screen.getByText(/Запит від «Пристрій без назви» пройшов/)).toBeTruthy();
  });

  it('explains a block and allows the domain for every device', async () => {
    const calls = fakeApi({
      ...routes(),
      'POST /api/rules': ok({ rule: { domain: blockedEntry.domain, action: 'allow', source: 'panel' }, applied: true, devicesMayCacheSec: 60 }),
    });
    page();

    fireEvent.click(await screen.findByRole('button', { name: 'googleads.g.doubleclick.net' }));
    expect(screen.getByText('*.doubleclick.net')).toBeTruthy();
    expect(screen.getByText(/список «Реклама і трекери»/)).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: 'Дозволити для всіх пристроїв' }));

    expect(await screen.findByText(/Розблоковано\. На пристроях запрацює протягом 1 хвилину/)).toBeTruthy();
    expect(calls.find((c) => c.key === 'POST /api/rules')?.body).toEqual({ domain: blockedEntry.domain, action: 'allow' });
    expect(screen.getByRole('button', { name: 'Скасувати' })).toBeTruthy();
  });

  it('holds the list still while a row is open', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const calls = fakeApi(routes());
    page();

    fireEvent.click(await screen.findByRole('button', { name: 'googleads.g.doubleclick.net' }));
    expect(screen.getByText('Чекає, поки рядок відкрито')).toBeTruthy();
    const before = calls.length;
    await vi.advanceTimersByTimeAsync(12_000);
    expect(calls.length).toBe(before);

    fireEvent.click(screen.getByRole('button', { name: 'googleads.g.doubleclick.net' }));
    await vi.advanceTimersByTimeAsync(6000);
    expect(calls.length).toBeGreaterThan(before);
    vi.useRealTimers();
  });

  it('takes its filters from the URL and keeps them there', async () => {
    history.replaceState(null, '', '/journal?client=192.168.0.131&status=threats');
    const calls = fakeApi(routes());
    page();

    await screen.findByText('googleads.g.doubleclick.net');
    const list = calls.find((c) => c.key.startsWith('GET /api/queries?'));
    expect(list?.key).toContain('client=192.168.0.131');
    expect(list?.key).toContain('status=threats');
    expect(screen.getByRole('button', { name: /Загрози/ }).getAttribute('aria-pressed')).toBe('true');

    fireEvent.click(screen.getByRole('button', { name: /Заблоковані/ }));
    expect(location.search).toContain('status=blocked');
  });

  it('says so when the log cannot be read', async () => {
    fakeApi({ ...routes(), 'GET /api/queries': fail(503, 'querylog_unavailable') });
    page();

    expect(await screen.findByText(/Журнал зараз не читається/)).toBeTruthy();
  });
});

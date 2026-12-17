import { cleanup, fireEvent, render, screen, within } from '@testing-library/preact';
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';

import { fakeApi, session } from '../../test/fakeApi';
import type { FakeReply } from '../../test/fakeApi';
import { fail, ok, settingsBody, systemBody } from '../../test/fixtures';
import { Toasts } from '../../ui/toast';
import { Settings } from './Settings';

// jsdom has <dialog> but not its modal methods
beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function showModal(this: HTMLDialogElement) {
    this.setAttribute('open', '');
  };
  HTMLDialogElement.prototype.close = function close(this: HTMLDialogElement) {
    this.removeAttribute('open');
  };
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

const page = () =>
  render(
    <>
      <Settings />
      <Toasts />
    </>,
  );

const routes = () => ({
  'GET /api/settings': ok(settingsBody()),
  'GET /api/system': ok(systemBody),
  'GET /api/session': session({ authenticated: true }),
  'GET /api/preferences': ok({ hideAddresses: false }),
});

describe('Settings', () => {
  it('clears the journal only once it is confirmed', async () => {
    const calls = fakeApi({ ...routes(), 'DELETE /api/queries': ok({ deleted: 1234 }) });
    page();

    fireEvent.click(await screen.findByRole('button', { name: 'Очистити' }));
    let dialog = screen.getByRole('dialog', { name: 'Очистити журнал?' });
    expect(within(dialog).getByText(/всі записи за 7 днів/)).toBeTruthy();
    fireEvent.click(within(dialog).getByRole('button', { name: 'Скасувати' }));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(calls.some((c) => c.key === 'DELETE /api/queries')).toBe(false);

    fireEvent.click(screen.getByRole('button', { name: 'Очистити' }));
    dialog = screen.getByRole('dialog', { name: 'Очистити журнал?' });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Очистити журнал' }));

    expect(await screen.findByText(/Журнал очищено: видалено 1\s234 записи/)).toBeTruthy();
    expect(calls.find((c) => c.key === 'DELETE /api/queries')?.body).toEqual({});
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('hides device addresses in the journal without touching the DNS server', async () => {
    const calls = fakeApi({ ...routes(), 'PUT /api/preferences': ok({ hideAddresses: true }) });
    page();

    const toggle = await screen.findByRole('switch', { name: 'Приховувати адреси пристроїв' });
    await vi.waitFor(() => {
      expect((toggle as HTMLButtonElement).disabled).toBe(false);
    });
    expect(toggle.getAttribute('aria-checked')).toBe('false');

    fireEvent.click(toggle);

    await vi.waitFor(() => {
      expect(toggle.getAttribute('aria-checked')).toBe('true');
    });
    expect(calls.find((c) => c.key === 'PUT /api/preferences')?.body).toEqual({ hideAddresses: true });
    expect(calls.some((c) => c.key === 'PUT /api/settings')).toBe(false);
  });

  it('shows what the DNS server runs with', async () => {
    fakeApi(routes());
    page();

    const provider = await screen.findByRole('radio', { name: /Quad9 \+ Cloudflare Security/ });
    expect((provider as HTMLInputElement).checked).toBe(true);
    expect(screen.getByRole('button', { name: '0.0.0.0' }).getAttribute('aria-pressed')).toBe('true');
    expect(screen.getByRole('button', { name: 'Кожні 6 год' }).getAttribute('aria-pressed')).toBe('true');
    expect(screen.getByRole('switch', { name: 'Захист від DNS rebinding' }).getAttribute('aria-checked')).toBe('true');
    expect(screen.getByRole('button', { name: '7 днів' }).getAttribute('aria-pressed')).toBe('true');
    expect(screen.getByText('Зараз 41 МБ на диску')).toBeTruthy();
    expect(await screen.findByText('192.168.0.42')).toBeTruthy();
    expect(screen.getByText('Версія 0.1.0')).toBeTruthy();
  });

  it('saves a change and follows the restart until it applies', async () => {
    let saved: Record<string, unknown> = {};
    const calls = fakeApi({
      ...routes(),
      'GET /api/settings': () => ok(settingsBody(saved)),
      'PUT /api/settings': () => ok(settingsBody({ blockType: 'nxDomain', apply: 'pending' })),
    });
    page();

    fireEvent.click(await screen.findByRole('button', { name: 'NXDOMAIN' }));

    saved = { blockType: 'nxDomain', apply: 'pending' };
    expect(await screen.findByText(/DNS-сервер перезапускається/)).toBeTruthy();
    expect(calls.find((c) => c.key === 'PUT /api/settings')?.body).toEqual({ blockType: 'nxDomain' });
    expect(screen.getByRole('button', { name: 'NXDOMAIN' }).getAttribute('aria-pressed')).toBe('true');

    saved = { blockType: 'nxDomain', apply: 'applied' };
    expect(await screen.findByText('Налаштування застосовано', {}, { timeout: 4000 })).toBeTruthy();
    expect(screen.queryByText(/DNS-сервер перезапускається/)).toBeNull();
  });

  it('says when the DNS server could not run with the settings', async () => {
    fakeApi({ ...routes(), 'GET /api/settings': ok(settingsBody({ apply: 'rejected' })) });
    page();

    expect(await screen.findByText(/не запустився з цими налаштуваннями/)).toBeTruthy();
  });

  it('switches to a provider at once and to own servers after they are typed', async () => {
    const calls = fakeApi({
      ...routes(),
      'PUT /api/settings': (body) =>
        (body as { provider?: string }).provider === 'custom'
          ? fail(422, 'bad_upstream')
          : ok(settingsBody({ provider: 'google', servers: ['https://dns.google/dns-query'], apply: 'pending' })),
    });
    page();

    fireEvent.click(await screen.findByRole('radio', { name: /Google Public DNS/ }));
    await vi.waitFor(() => {
      expect(calls.filter((c) => c.key === 'PUT /api/settings').map((c) => c.body)).toEqual([{ provider: 'google' }]);
    });

    fireEvent.click(screen.getByRole('radio', { name: /Свій сервер/ }));
    const servers = screen.getByLabelText<HTMLTextAreaElement>(/Адреси серверів/);
    fireEvent.input(servers, { target: { value: ' 1.1.1.1 \n\nhttps://' } });
    const saveServers = screen.getByRole<HTMLButtonElement>('button', { name: 'Зберегти сервери' });
    await vi.waitFor(() => {
      expect(saveServers.disabled).toBe(false); // the provider change has finished
    });
    fireEvent.click(saveServers);

    expect(await screen.findByText(/Не вдалося прочитати адресу сервера/)).toBeTruthy();
    expect(calls.at(-1)?.body).toEqual({ provider: 'custom', servers: ['1.1.1.1', 'https://'] });
  });

  it('changes the password and explains a wrong current one', async () => {
    let answer: FakeReply = { status: 401, body: { error: 'wrong_password', message: 'wrong', attemptsLeft: 4 } };
    const calls = fakeApi({
      ...routes(),
      'POST /api/password': () => answer,
    });
    page();

    const form = (await screen.findByRole('button', { name: 'Змінити пароль' })).closest('form');
    if (form === null) {
      throw new Error('no password form');
    }
    const current = within(form).getByLabelText('Поточний пароль');
    const next = within(form).getByLabelText('Новий пароль');

    fireEvent.input(current, { target: { value: 'old password!' } });
    fireEvent.input(next, { target: { value: 'short' } });
    fireEvent.click(within(form).getByRole('button', { name: 'Змінити пароль' }));
    expect(await screen.findByText('Новий пароль — щонайменше 10 символів.')).toBeTruthy();
    expect(calls.some((c) => c.key === 'POST /api/password')).toBe(false);

    fireEvent.input(next, { target: { value: 'a much longer password' } });
    fireEvent.click(within(form).getByRole('button', { name: 'Змінити пароль' }));
    expect(await screen.findByText(/Поточний пароль неправильний. Ще 4 спроби/)).toBeTruthy();

    answer = { status: 429, body: { error: 'locked', message: 'locked', retryAfterSec: 60 } };
    fireEvent.click(within(form).getByRole('button', { name: 'Змінити пароль' }));
    expect(await screen.findByText('Забагато неправильних спроб. Спробуйте через 60 с.')).toBeTruthy();

    answer = ok({ authenticated: true, minPasswordLength: 10 });
    fireEvent.click(within(form).getByRole('button', { name: 'Змінити пароль' }));
    expect(await screen.findByText('Пароль змінено. Інші сесії завершено.')).toBeTruthy();
    expect(calls.at(-1)?.body).toEqual({ current: 'old password!', next: 'a much longer password' });
  });
});

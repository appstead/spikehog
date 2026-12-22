import { cleanup, fireEvent, render, screen, within } from '@testing-library/preact';
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';

import { setLang } from '../../i18n';
import { fakeApi, session } from '../../test/fakeApi';
import type { FakeReply } from '../../test/fakeApi';
import { fail, notificationsBody, ok, settingsBody, systemBody, updateBody } from '../../test/fixtures';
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
  setLang('uk');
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
  'GET /api/update': ok(updateBody()),
  'GET /api/session': session({ authenticated: true }),
  'GET /api/preferences': ok({ hideAddresses: false, httpsOnly: false, hsts: false, updateCheckOff: false }),
  'GET /api/tokens': ok({ tokens: [] }),
  'GET /api/notifications': ok(notificationsBody()),
  'GET /api/passkeys': ok({ items: [], here: { host: 'localhost', available: true } }),
  'GET /api/backup/nightly': ok({ backups: [] }),
});

const nightly = 'spikehog-backup-2026-12-21.json';
const nightlyRoutes = () => ({
  ...routes(),
  'GET /api/backup/nightly': ok({ backups: [{ name: nightly, created: '2026-12-21T01:00:00Z', size: 2048 }] }),
});

const backup = {
  format: 'spikehog-backup',
  version: 1,
  rules: [{ domain: 'ads.example', action: 'block' }, { domain: 'bank.example', action: 'allow' }],
  devices: [{ mac: '3c:28:6d:11:22:b0', name: 'Планшет', profile: 'kids' }],
  settings: { provider: 'google' },
  preferences: { hideAddresses: true },
};

const chooseFile = (content: string) => {
  const input = document.querySelector<HTMLInputElement>('input[type=file]');
  if (input === null) {
    throw new Error('no file input');
  }
  fireEvent.change(input, { target: { files: [new File([content], 'spikehog-backup.json', { type: 'application/json' })] } });
};

describe('Settings', () => {
  it('exports a backup as a download', async () => {
    fakeApi(routes());
    page();

    const link = await screen.findByRole('link', { name: 'Експорт' });
    expect(link.getAttribute('href')).toBe('/api/backup');
    expect(link.hasAttribute('download')).toBe(true);
  });

  it('restores a backup once it is confirmed, then shows what it restored', async () => {
    const calls = fakeApi({ ...routes(), 'POST /api/backup': ok({ rules: 2, devices: 1, settings: true }) });
    page();
    await screen.findByRole('button', { name: 'Імпорт' });

    chooseFile(JSON.stringify(backup));

    const dialog = await screen.findByRole('dialog', { name: 'Відновити з копії?' });
    expect(within(dialog).getByText(/правилами з копії \(2\), назви й профілі 1 пристрою/)).toBeTruthy();
    const settingsLoads = calls.filter((c) => c.key === 'GET /api/settings').length;

    fireEvent.click(within(dialog).getByRole('button', { name: 'Відновити' }));

    expect(await screen.findByText(/Відновлено з копії: 2 правила, 1 пристрій\. DNS-сервер перезапускається/)).toBeTruthy();
    expect(calls.find((c) => c.key === 'POST /api/backup')?.body).toEqual(backup);
    expect(screen.queryByRole('dialog')).toBeNull();
    // every card loads again: the restore changed what they show
    await vi.waitFor(() => {
      expect(calls.filter((c) => c.key === 'GET /api/settings').length).toBeGreaterThan(settingsLoads);
    });
  });

  it('keeps what is typed in a card that a restore does not change', async () => {
    fakeApi({ ...routes(), 'POST /api/backup': ok({ rules: 9, devices: 9, settings: false }) });
    page();
    await screen.findByRole('button', { name: 'Імпорт' });
    fireEvent.input(screen.getByLabelText('Новий пароль'), { target: { value: 'half typed' } });
    fireEvent.input(await screen.findByLabelText('Токен бота'), { target: { value: '123:abc' } });

    chooseFile(JSON.stringify(backup));
    fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Відновити' }));

    await vi.waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    expect(screen.getByLabelText<HTMLInputElement>('Новий пароль').value).toBe('half typed');
    expect(screen.getByLabelText<HTMLInputElement>('Токен бота').value).toBe('123:abc');
  });

  it('speaks English, the restore question and its outcome included', async () => {
    setLang('en');
    fakeApi({ ...routes(), 'POST /api/backup': ok({ rules: 2, devices: 1, settings: true }) });
    page();

    expect(await screen.findByRole('heading', { name: 'DNS provider' })).toBeTruthy();
    expect(screen.getByText('Recommended')).toBeTruthy();
    expect(screen.getByRole('heading', { name: 'Notifications' })).toBeTruthy();
    expect(screen.getByRole('heading', { name: 'Access for AI assistants' })).toBeTruthy();

    chooseFile(JSON.stringify(backup));
    const dialog = await screen.findByRole('dialog', { name: 'Restore from the backup?' });
    expect(within(dialog).getByText(/names and profiles of 1 device and the DNS server settings restored/)).toBeTruthy();
    fireEvent.click(within(dialog).getByRole('button', { name: 'Restore' }));

    expect(await screen.findByText(/Restored from the backup: 2 rules, 1 device\. The DNS server restarts/)).toBeTruthy();
  });

  it('restores a nightly backup after the same question as a chosen file', async () => {
    const calls = fakeApi({
      ...nightlyRoutes(),
      [`GET /api/backup/nightly/file?name=${nightly}`]: ok(backup),
      'POST /api/backup': ok({ rules: 2, devices: 1, settings: true }),
    });
    page();

    const list = await screen.findByRole('list', { name: 'Нічні копії' });
    expect(within(list).getByText('2 КБ')).toBeTruthy();
    const download = within(list).getByRole('link', { name: /Завантажити копію за/ });
    expect(download.getAttribute('href')).toBe(`/api/backup/nightly/file?name=${nightly}`);

    fireEvent.click(within(list).getByRole('button', { name: /Відновити копію за/ }));
    const dialog = await screen.findByRole('dialog', { name: 'Відновити з копії?' });
    expect(calls.some((c) => c.key === 'POST /api/backup')).toBe(false);

    fireEvent.click(within(dialog).getByRole('button', { name: 'Відновити' }));
    expect(await screen.findByText(/Відновлено з копії: 2 правила, 1 пристрій/)).toBeTruthy();
    expect(calls.find((c) => c.key === 'POST /api/backup')?.body).toEqual(backup);
  });

  it('says when a nightly backup is gone', async () => {
    fakeApi({ ...nightlyRoutes(), [`GET /api/backup/nightly/file?name=${nightly}`]: fail(404, 'no_backup') });
    page();

    fireEvent.click(await screen.findByRole('button', { name: /Відновити копію за/ }));

    expect(await screen.findByText('Цієї копії вже немає: spikehog тримає лише останні 7.')).toBeTruthy();
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('says when the first nightly backup comes', async () => {
    fakeApi(routes());
    page();

    expect(await screen.findByText('Перша нічна копія з’явиться після 03:00.')).toBeTruthy();
  });

  it('leaves devices out of the question when the backup has none', async () => {
    fakeApi(routes());
    page();
    await screen.findByRole('button', { name: 'Імпорт' });

    chooseFile(JSON.stringify({ ...backup, devices: [] }));

    const dialog = await screen.findByRole('dialog', { name: 'Відновити з копії?' });
    expect(within(dialog).getByText('Ваші правила буде замінено правилами з копії (2), налаштування DNS-сервера — відновлено. Цю дію не можна скасувати.')).toBeTruthy();
  });

  it('refuses a file that is not a backup without sending it', async () => {
    const calls = fakeApi(routes());
    page();
    await screen.findByRole('button', { name: 'Імпорт' });

    chooseFile('{"rules": []}');

    expect(await screen.findByText(/Це не резервна копія spikehog/)).toBeTruthy();
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(calls.some((c) => c.key === 'POST /api/backup')).toBe(false);
  });

  it('says why the panel refused a backup', async () => {
    fakeApi({ ...routes(), 'POST /api/backup': fail(422, 'bad_backup') });
    page();
    await screen.findByRole('button', { name: 'Імпорт' });

    chooseFile(JSON.stringify(backup));
    fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Відновити' }));

    expect(await screen.findByText(/Цей файл не вдалося відновити/)).toBeTruthy();
    expect(screen.getByRole('dialog')).toBeTruthy();
  });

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
    const calls = fakeApi({ ...routes(), 'PUT /api/preferences': ok({ hideAddresses: true, httpsOnly: false, hsts: false, updateCheckOff: false }) });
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
    expect(calls.find((c) => c.key === 'PUT /api/preferences')?.body).toEqual({ hideAddresses: true, httpsOnly: false, hsts: false, updateCheckOff: false });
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

  it('blocks DNS bypass for every device when switched on', async () => {
    const calls = fakeApi({
      ...routes(),
      'PUT /api/settings': ok(settingsBody({ blockBypass: true })),
      'GET /api/settings': () => ok(settingsBody({ blockBypass: calls.some((c) => c.key === 'PUT /api/settings') })),
    });
    page();

    const toggle = await screen.findByRole('switch', { name: 'Блокувати обхід DNS для всіх' });
    expect(toggle.getAttribute('aria-checked')).toBe('false');

    fireEvent.click(toggle);

    await vi.waitFor(() => {
      expect(toggle.getAttribute('aria-checked')).toBe('true');
    });
    expect(calls.find((c) => c.key === 'PUT /api/settings')?.body).toEqual({ blockBypass: true });
  });

  it('blocks newly registered domains at the chosen level', async () => {
    const calls = fakeApi({
      ...routes(),
      'PUT /api/settings': ok(settingsBody({ nrd: 'generated' })),
      'GET /api/settings': () =>
        ok(settingsBody({ nrd: calls.some((c) => c.key === 'PUT /api/settings') ? 'generated' : 'off' })),
    });
    page();

    const off = await screen.findByRole('button', { name: 'Ні' });
    expect(off.getAttribute('aria-pressed')).toBe('true');

    fireEvent.click(screen.getByRole('button', { name: 'Підозрілі' }));

    await vi.waitFor(() => {
      expect(screen.getByRole('button', { name: 'Підозрілі' }).getAttribute('aria-pressed')).toBe('true');
    });
    expect(calls.find((c) => c.key === 'PUT /api/settings')?.body).toEqual({ nrd: 'generated' });
  });

  it('says when config.yml sets the newly registered domains list itself', async () => {
    fakeApi({ ...routes(), 'GET /api/settings': ok(settingsBody({ nrd: 'custom' })) });
    page();

    expect(await screen.findByText(/задано у вашому config.yml/)).toBeTruthy();
    for (const name of ['Ні', 'Підозрілі', 'Усі']) {
      expect(screen.getByRole('button', { name }).getAttribute('aria-pressed')).toBe('false');
    }
  });

  it('cannot switch DNS bypass blocking on with a config.yml that has no doh list', async () => {
    fakeApi({ ...routes(), 'GET /api/settings': ok(settingsBody({ bypassAvailable: false })) });
    page();

    const toggle = await screen.findByRole('switch', { name: 'Блокувати обхід DNS для всіх' });

    expect((toggle as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByText(/немає списку doh/)).toBeTruthy();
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
    const saved = calls.filter((c) => c.key === 'PUT /api/settings'); // the cards' polls go on meanwhile
    expect(saved.at(-1)?.body).toEqual({ provider: 'custom', servers: ['1.1.1.1', 'https://'] });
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

    answer = ok({ authenticated: true, minPasswordLength: 10, platform: 'docker' });
    fireEvent.click(within(form).getByRole('button', { name: 'Змінити пароль' }));
    expect(await screen.findByText('Пароль змінено. Інші сесії завершено.')).toBeTruthy();
    expect(calls.at(-1)?.body).toEqual({ current: 'old password!', next: 'a much longer password' });
  });

  it('refuses a new password over 72 bytes before sending it', async () => {
    const calls = fakeApi({ ...routes(), 'POST /api/password': ok({ authenticated: true, minPasswordLength: 10, platform: 'docker' }) });
    page();

    const form = (await screen.findByRole('button', { name: 'Змінити пароль' })).closest('form');
    if (form === null) {
      throw new Error('no password form');
    }
    // 40 Cyrillic letters: long enough in characters, 80 bytes in UTF-8
    fireEvent.input(within(form).getByLabelText('Поточний пароль'), { target: { value: 'old password!' } });
    fireEvent.input(within(form).getByLabelText('Новий пароль'), { target: { value: 'ж'.repeat(40) } });
    fireEvent.click(within(form).getByRole('button', { name: 'Змінити пароль' }));

    expect(await screen.findByText(/Новий пароль задовгий: до 72 байтів/)).toBeTruthy();
    expect(calls.some((c) => c.key === 'POST /api/password')).toBe(false);
  });

  it('counts a new password in characters, not UTF-16 units', async () => {
    const calls = fakeApi({ ...routes(), 'POST /api/password': ok({ authenticated: true, minPasswordLength: 10, platform: 'docker' }) });
    page();

    const form = (await screen.findByRole('button', { name: 'Змінити пароль' })).closest('form');
    if (form === null) {
      throw new Error('no password form');
    }
    // 5 emoji are 10 UTF-16 units but 5 characters, as the panel counts them
    fireEvent.input(within(form).getByLabelText('Поточний пароль'), { target: { value: 'old password!' } });
    fireEvent.input(within(form).getByLabelText('Новий пароль'), { target: { value: '🔒🔒🔒🔒🔒' } });
    fireEvent.click(within(form).getByRole('button', { name: 'Змінити пароль' }));

    expect(await screen.findByText('Новий пароль — щонайменше 10 символів.')).toBeTruthy();
    expect(calls.some((c) => c.key === 'POST /api/password')).toBe(false);
  });
});


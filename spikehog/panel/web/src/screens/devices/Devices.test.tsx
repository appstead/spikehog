import { cleanup, fireEvent, render, screen, within } from '@testing-library/preact';
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';

import { setLang } from '../../i18n';
import { fakeApi } from '../../test/fakeApi';
import { anomaliesBody, devicesBody, dgaFinding, fail, ok, stranger, tablet } from '../../test/fixtures';
import { Toasts } from '../../ui/toast';
import { Devices } from './Devices';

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
  history.replaceState(null, '', '/');
  localStorage.clear();
  setLang('uk');
});

const page = () =>
  render(
    <>
      <Devices />
      <Toasts />
    </>,
  );

describe('Devices', () => {
  it('shows each device with its numbers', async () => {
    fakeApi({ 'GET /api/devices': ok(devicesBody()) });
    page();

    expect(await screen.findByText('Планшет')).toBeTruthy();
    expect(screen.getByText('2 пристрої у мережі · 2 зараз онлайн')).toBeTruthy();
    expect(screen.getByText('192.168.0.131 · d0:c5:d3:…:17')).toBeTruthy();
    expect(screen.getByText('24%')).toBeTruthy();
  });

  it('speaks English: counts, brands, profiles and the device types', async () => {
    setLang('en');
    fakeApi({
      'GET /api/devices': ok(devicesBody({
        devices: [{ ...stranger, hostname: undefined, vendor: 'Apple' }, { ...tablet, mac: 'da:a1:19:00:00:01', privateMac: true }],
      })),
    });
    page();

    expect(await screen.findByText('2 devices in the network · 2 online now')).toBeTruthy();
    expect(screen.getByText('Apple device', { selector: 'strong' })).toBeTruthy();
    expect(screen.getByText('192.168.0.131 · da:a1:19:…:01 · private address')).toBeTruthy();
    expect(screen.getAllByRole('option', { name: 'Profile: Kids' }).length).toBeGreaterThan(0);
  });

  it('names a device the router does not name by its brand, and marks a made-up MAC address', async () => {
    fakeApi({
      'GET /api/devices': ok(devicesBody({
        devices: [{ ...stranger, hostname: undefined, vendor: 'Apple' }, { ...tablet, mac: 'da:a1:19:00:00:01', privateMac: true }],
      })),
    });
    page();

    expect(await screen.findByText(/^Пристрій Apple · 192\.168\.0\.143 · підключився/)).toBeTruthy();
    expect(screen.getByText('Пристрій Apple', { selector: 'strong' })).toBeTruthy();
    expect(screen.getByText('192.168.0.131 · da:a1:19:…:01 · приватна адреса')).toBeTruthy();
  });

  it('asks to name a new device and saves the name', async () => {
    const calls = fakeApi({
      'GET /api/devices': ok(devicesBody()),
      'PUT /api/devices': ok({ id: 'ffeeddccbbaa', name: 'Телефон гостя', profile: 'standard', applied: true }),
    });
    page();

    expect(await screen.findByText('У мережі новий пристрій')).toBeTruthy();
    fireEvent.input(screen.getByLabelText('Назва пристрою'), { target: { value: 'Телефон гостя' } });
    fireEvent.click(screen.getByRole('button', { name: 'Зберегти' }));

    expect(await screen.findByText('Збережено: «Телефон гостя».')).toBeTruthy();
    expect(calls.find((c) => c.key === 'PUT /api/devices')?.body).toEqual({
      id: 'ffeeddccbbaa', name: 'Телефон гостя',
    });
  });

  it('starts the banner empty for the next new device', async () => {
    let named = false;
    fakeApi({
      'GET /api/devices': () => ok(devicesBody(named ? { devices: [{ ...stranger, name: 'Телефон гостя', new: false }, { ...tablet, new: true }] } : {})),
      'PUT /api/devices': () => {
        named = true;

        return ok({ id: stranger.id, name: 'Телефон гостя', profile: 'standard', applied: true });
      },
    });
    page();

    fireEvent.input(await screen.findByLabelText('Назва пристрою'), { target: { value: 'Телефон гостя' } });
    fireEvent.click(screen.getByRole('button', { name: 'Зберегти' }));

    expect(await screen.findByText(/192\.168\.0\.131 · підключився/)).toBeTruthy();
    expect(screen.getByLabelText<HTMLInputElement>('Назва пристрою').value).toBe('');
  });

  it('puts a device on the kids profile and says what it does', async () => {
    const calls = fakeApi({
      'GET /api/devices': ok(devicesBody()),
      'PUT /api/devices': ok({ id: tablet.id, name: 'Планшет', kind: 'tablet', profile: 'kids', applied: true }),
    });
    page();

    fireEvent.change(await screen.findByLabelText('Профіль для «Планшет» (192.168.0.131)'), { target: { value: 'kids' } });

    expect(await screen.findByText(/Дитячий: блокує вміст 18\+/)).toBeTruthy();
    expect(calls.find((c) => c.key === 'PUT /api/devices')?.body).toEqual({
      id: tablet.id, profile: 'kids',
    });
  });

  it('warns when config.yml has no group for kids devices', async () => {
    fakeApi({ 'GET /api/devices': ok(devicesBody({ kidsGroups: null, devices: [{ ...tablet, profile: 'kids' }] })) });
    page();

    expect(await screen.findByText(/немає групи для дитячих пристроїв/)).toBeTruthy();
  });

  it('switches between tiles and a list, and opens the next time as it was left', async () => {
    fakeApi({ 'GET /api/devices': ok(devicesBody()) });
    page();

    const list = async () => (await screen.findByText('Планшет')).closest('ul');
    expect((await list())?.className).toBe('device-grid');

    fireEvent.click(screen.getByRole('button', { name: 'Плитками, до 2 в ряд' }));
    expect((await list())?.className).toBe('device-grid device-grid-two');

    fireEvent.click(screen.getByRole('button', { name: 'Списком' }));
    expect((await list())?.className).toBe('device-list');
    expect(screen.getByRole('button', { name: 'Списком' }).getAttribute('aria-pressed')).toBe('true');

    cleanup();
    page();
    expect((await list())?.className).toBe('device-list');
  });

  it('offers tiles or a list on a phone, where one tile fills the width', async () => {
    vi.stubGlobal('matchMedia', (query: string) => ({
      matches: query === '(max-width: 560px)', addEventListener: () => undefined, removeEventListener: () => undefined,
    }));
    localStorage.setItem('spikehog.devicesView', 'two');
    fakeApi({ 'GET /api/devices': ok(devicesBody()) });
    page();

    const views = within(await screen.findByRole('group', { name: 'Вигляд' })).getAllByRole('button');
    expect(views.map((b) => [b.getAttribute('aria-label'), b.getAttribute('aria-pressed')])).toEqual([['Плитками', 'true'], ['Списком', 'false']]);
  });

  it('opens the journal of a device', async () => {
    fakeApi({ 'GET /api/devices': ok(devicesBody()) });
    page();

    const card = (await screen.findByText('Планшет')).closest('li');
    if (card === null) {
      throw new Error('no card');
    }
    fireEvent.click(within(card).getByRole('button', { name: 'Журнал' }));

    expect(location.pathname).toBe('/journal');
    expect(location.search).toBe('?device=a1b2c3d4e5f6');
  });

  it('sends only the new name on a rename, so a profile set elsewhere stays', async () => {
    const calls = fakeApi({
      'GET /api/devices': ok(devicesBody()),
      'PUT /api/devices': ok({ id: tablet.id, applied: true }),
    });
    page();

    fireEvent.click(await screen.findByRole('button', { name: 'Перейменувати «Планшет» (192.168.0.131)' }));
    const form = screen.getByLabelText('Назва').closest('form');
    if (form === null) {
      throw new Error('no edit form');
    }
    fireEvent.input(within(form).getByLabelText('Назва'), { target: { value: 'Планшет доньки' } });
    fireEvent.click(within(form).getByRole('button', { name: 'Зберегти' }));

    expect(await screen.findByText('Збережено: «Планшет доньки».')).toBeTruthy();
    const body = calls.find((c) => c.key === 'PUT /api/devices')?.body;
    expect(body).toEqual({ id: tablet.id, name: 'Планшет доньки' });
    expect(body).not.toHaveProperty('profile');
  });

  it('sends only the kind when only the kind changed', async () => {
    const calls = fakeApi({
      'GET /api/devices': ok(devicesBody()),
      'PUT /api/devices': ok({ id: tablet.id, applied: true }),
    });
    page();

    fireEvent.click(await screen.findByRole('button', { name: 'Перейменувати «Планшет» (192.168.0.131)' }));
    const form = screen.getByLabelText('Тип').closest('form');
    if (form === null) {
      throw new Error('no edit form');
    }
    fireEvent.change(within(form).getByLabelText('Тип'), { target: { value: '' } });
    fireEvent.click(within(form).getByRole('button', { name: 'Зберегти' }));

    expect(await screen.findByText('Збережено: «Планшет».')).toBeTruthy();
    expect(calls.find((c) => c.key === 'PUT /api/devices')?.body).toEqual({ id: tablet.id, kind: '' });
  });

  it('sends nothing when the edit changed nothing', async () => {
    const calls = fakeApi({ 'GET /api/devices': ok(devicesBody()) });
    page();

    fireEvent.click(await screen.findByRole('button', { name: 'Перейменувати «Планшет» (192.168.0.131)' }));
    fireEvent.click(within(screen.getByLabelText('Назва').closest('form') ?? document.body).getByRole('button', { name: 'Зберегти' }));

    expect(screen.queryByLabelText('Тип')).toBeNull();
    expect(calls.some((c) => c.key === 'PUT /api/devices')).toBe(false);
  });
  describe('export and import', () => {
    const devicesFile = {
      format: 'spikehog-devices',
      version: 1,
      devices: [
        { mac: '3c:28:6d:11:22:b0', name: 'Планшет', profile: 'kids' },
        { mac: '54:dd:4f:00:00:36', name: 'Galaxy S25+' },
        { addresses: { '192.168.0.167': '2026-12-19T20:00:00Z' }, name: 'Samsung AU8000' },
      ],
    };

    const chooseFile = (content: string) => {
      const input = document.querySelector<HTMLInputElement>('input[type=file]');
      if (input === null) {
        throw new Error('no file input');
      }
      fireEvent.change(input, { target: { files: [new File([content], 'devices.json', { type: 'application/json' })] } });
    };

    it('exports the devices as a download', async () => {
      fakeApi({ 'GET /api/devices': ok(devicesBody()) });
      page();

      const link = await screen.findByRole('link', { name: 'Експорт' });
      expect(link.getAttribute('href')).toBe('/api/devices/export');
      expect(link.hasAttribute('download')).toBe(true);
    });

    it('imports a devices file once it is confirmed, says what changed and shows the new names', async () => {
      const calls = fakeApi({
        'GET /api/devices': ok(devicesBody()),
        'POST /api/devices/import': ok({ added: 1, updated: 2 }),
      });
      page();
      await screen.findByRole('button', { name: 'Імпорт' });

      chooseFile(JSON.stringify(devicesFile));

      const dialog = await screen.findByRole('dialog', { name: 'Імпортувати пристрої?' });
      expect(within(dialog).getByText(/У файлі 3 пристрої/)).toBeTruthy();
      expect(within(dialog).getByText(/Правила й налаштування не зміняться/)).toBeTruthy();
      fireEvent.click(within(dialog).getByRole('button', { name: 'Імпортувати' }));

      expect(await screen.findByText('Пристрої імпортовано: оновлено 2, додано 1.')).toBeTruthy();
      expect(calls.find((c) => c.key === 'POST /api/devices/import')?.body).toEqual(devicesFile);
      expect(calls.filter((c) => c.key === 'GET /api/devices').length).toBeGreaterThan(1);
      expect(screen.queryByRole('dialog')).toBeNull();
    });

    it('takes a full backup too, sending it for its devices', async () => {
      const calls = fakeApi({
        'GET /api/devices': ok(devicesBody()),
        'POST /api/devices/import': ok({ added: 0, updated: 1 }),
      });
      page();
      await screen.findByRole('button', { name: 'Імпорт' });

      const backup = {
        format: 'spikehog-backup',
        version: 1,
        rules: [{ domain: 'ads.example', action: 'block' }],
        devices: [devicesFile.devices[0]],
      };
      chooseFile(JSON.stringify(backup));

      const dialog = await screen.findByRole('dialog', { name: 'Імпортувати пристрої?' });
      expect(within(dialog).getByText(/У файлі 1 пристрій/)).toBeTruthy();
      fireEvent.click(within(dialog).getByRole('button', { name: 'Імпортувати' }));

      expect(await screen.findByText('Пристрої імпортовано: оновлено 1, додано 0.')).toBeTruthy();
      expect(calls.some((c) => c.key === 'POST /api/backup')).toBe(false);
    });

    it('refuses a file that is no devices file, or one without devices, without sending it', async () => {
      const calls = fakeApi({ 'GET /api/devices': ok(devicesBody()) });
      page();
      await screen.findByRole('button', { name: 'Імпорт' });

      chooseFile('{"devices": []}');
      expect(await screen.findByText(/Це не файл пристроїв spikehog/)).toBeTruthy();

      chooseFile(JSON.stringify({ ...devicesFile, devices: [] }));
      expect(await screen.findByText('У цьому файлі немає пристроїв.')).toBeTruthy();

      expect(screen.queryByRole('dialog')).toBeNull();
      expect(calls.some((c) => c.key === 'POST /api/devices/import')).toBe(false);
    });

    it('says why the panel refused the file and keeps the question open', async () => {
      fakeApi({ 'GET /api/devices': ok(devicesBody()), 'POST /api/devices/import': fail(422, 'bad_devices') });
      page();
      await screen.findByRole('button', { name: 'Імпорт' });

      chooseFile(JSON.stringify(devicesFile));
      fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Імпортувати' }));

      expect(await screen.findByText(/Цей файл не вдалося імпортувати/)).toBeTruthy();
      expect(screen.getByRole('dialog')).toBeTruthy();
    });
  });
});

describe('Devices: unusual behaviour', () => {
  it('shows a finding on the card of its device only', async () => {
    fakeApi({
      'GET /api/devices': ok(devicesBody()),
      'GET /api/anomalies': ok(anomaliesBody([dgaFinding])),
    });
    render(<Devices />);

    const card = (await screen.findByText('Шукає сайти, яких не існує')).closest('li.device-card');
    expect(card?.textContent).toContain('Планшет');
    expect(screen.getAllByText('Шукає сайти, яких не існує')).toHaveLength(1);
  });

  it('gives a device a fixed address once spikehog hands out addresses', async () => {
    const calls = fakeApi({
      'GET /api/devices': ok(devicesBody({ dhcp: true })),
      'PUT /api/devices': ok({ id: tablet.id, name: 'Планшет', profile: 'standard', applied: true, fixedIp: '192.168.0.60' }),
    });
    page();

    fireEvent.click(await screen.findByRole('button', { name: 'Перейменувати «Планшет» (192.168.0.131)' }));
    const field = screen.getByLabelText('Постійна адреса');
    fireEvent.input(field, { target: { value: '192.168.0.60' } });
    fireEvent.submit(field.closest('form') ?? field);

    expect(await screen.findByText('Збережено: «Планшет».')).toBeTruthy();
    expect(calls.find((c) => c.key === 'PUT /api/devices')?.body).toEqual({ id: tablet.id, fixedIp: '192.168.0.60' });
  });

  it('offers no fixed address while DHCP is not set up', async () => {
    fakeApi({ 'GET /api/devices': ok(devicesBody({ devices: [{ ...tablet, fixedIp: '192.168.0.60' }] })) });
    page();

    expect(await screen.findByText(/192\.168\.0\.131 · d0:c5:d3:…:17 · постійна адреса/)).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Перейменувати «Планшет» (192.168.0.131)' }));
    expect(screen.queryByLabelText('Постійна адреса')).toBeNull();
  });

  it('says why a fixed address was refused', async () => {
    fakeApi({ 'GET /api/devices': ok(devicesBody({ dhcp: true })), 'PUT /api/devices': fail(409, 'fixed_ip_taken') });
    page();

    fireEvent.click(await screen.findByRole('button', { name: 'Перейменувати «Планшет» (192.168.0.131)' }));
    const field = screen.getByLabelText('Постійна адреса');
    fireEvent.input(field, { target: { value: '192.168.0.60' } });
    fireEvent.submit(field.closest('form') ?? field);

    expect(await screen.findByText('Цю адресу вже закріплено за іншим пристроєм.')).toBeTruthy();
  });

  it('sends only what the form changed, whatever was changed elsewhere meanwhile', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    let name = 'Планшет';
    const calls = fakeApi({
      'GET /api/devices': () => ok(devicesBody({ devices: [{ ...tablet, name }] })),
      'PUT /api/devices': ok({ id: tablet.id, applied: true }),
    });
    render(<Devices />);
    fireEvent.click(await screen.findByRole('button', { name: /Перейменувати/ }));
    name = 'Планшет Марка';
    await vi.advanceTimersByTimeAsync(31_000);

    fireEvent.change(screen.getByLabelText('Тип'), { target: { value: 'laptop' } });
    fireEvent.click(screen.getByRole('button', { name: 'Зберегти' }));

    await vi.waitFor(() => {
      expect(calls.find((c) => c.key === 'PUT /api/devices')?.body).toEqual({ id: tablet.id, kind: 'laptop' });
    });
    vi.useRealTimers();
  });

  it('keeps the typed name of a new device when the order of the list changes', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const other = { ...stranger, id: '001122334455', ip: '192.168.0.150', addresses: ['192.168.0.150'], hostname: 'other' };
    let list = [stranger, other];
    fakeApi({ 'GET /api/devices': () => ok(devicesBody({ devices: list })) });
    render(<Devices />);
    const input = await screen.findByLabelText<HTMLInputElement>('Назва пристрою');
    fireEvent.input(input, { target: { value: 'Ноутбук гостя' } });

    list = [other, stranger];
    await vi.advanceTimersByTimeAsync(31_000);

    expect(screen.getByLabelText<HTMLInputElement>('Назва пристрою').value).toBe('Ноутбук гостя');
    vi.useRealTimers();
  });

  it('says that another device has the fixed address', async () => {
    fakeApi({ 'GET /api/devices': ok(devicesBody({ devices: [{ ...tablet, fixedIp: '192.168.0.20', fixedIpBusy: true }], dhcp: true })) });
    render(<Devices />);

    expect(await screen.findByText(/Постійну адресу 192\.168\.0\.20 зараз займає інший пристрій/)).toBeTruthy();
  });
});

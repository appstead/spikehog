import { cleanup, fireEvent, render, screen } from '@testing-library/preact';
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';

import { fakeApi } from '../../test/fakeApi';
import { dhcpBody, dhcpNet, dhcpServing, fail, ok } from '../../test/fixtures';
import { Toasts } from '../../ui/toast';
import { DhcpCard } from './DhcpCard';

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
});

const card = () =>
  render(
    <>
      <DhcpCard />
      <Toasts />
    </>,
  );

const probe = (servers: string[], error?: string) =>
  ok({ id: 'p1', interface: 'eth0', at: new Date().toISOString(), servers, ...(error === undefined ? {} : { error }) });

describe('DhcpCard', () => {
  it('is not shown where spikehog has no DHCP server (macOS)', async () => {
    const calls = fakeApi({ 'GET /api/dhcp': ok({ supported: false, config: null, proposal: null, running: false, status: null, probe: null, leases: 0 }) });
    const { container } = card();

    await vi.waitFor(() => {
      expect(calls.length).toBe(1);
    });
    await vi.waitFor(() => {
      expect(container.querySelector('#dhcp-title')).toBeNull();
    });
  });

  it('refuses to go on while the router still hands out addresses', async () => {
    fakeApi({ 'GET /api/dhcp': ok(dhcpBody()), 'POST /api/dhcp/probe': probe(['192.168.0.1']) });
    card();

    fireEvent.click(await screen.findByRole('button', { name: 'Налаштувати DHCP' }));
    fireEvent.click(screen.getByRole('button', { name: 'Перевірити мережу' }));

    expect((await screen.findByRole('alert')).textContent).toContain('У мережі вже працює DHCP-сервер (192.168.0.1)');
    expect(screen.queryByRole('button', { name: 'Увімкнути DHCP' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Продовжити' })).toBeNull();
  });

  it('turns DHCP on with the values read from the network after a clean check', async () => {
    const calls = fakeApi({
      'GET /api/dhcp': ok(dhcpBody()),
      'POST /api/dhcp/probe': probe([]),
      'PUT /api/dhcp': ok(dhcpServing()),
    });
    card();

    fireEvent.click(await screen.findByRole('button', { name: 'Налаштувати DHCP' }));
    fireEvent.click(screen.getByRole('button', { name: 'Перевірити мережу' }));

    expect((await screen.findByLabelText<HTMLInputElement>('Діапазон: від')).value).toBe('192.168.0.100');
    fireEvent.input(screen.getByLabelText('Оренда, годин'), { target: { value: '24' } });
    fireEvent.click(screen.getByRole('button', { name: 'Увімкнути DHCP' }));

    expect(await screen.findByText(/Роздає адреси 192\.168\.0\.100 – 192\.168\.0\.199/)).toBeTruthy();
    expect(calls.find((c) => c.key === 'POST /api/dhcp/probe')?.body).toEqual({ interface: 'eth0' });
    expect(calls.find((c) => c.key === 'PUT /api/dhcp')?.body).toMatchObject({
      enabled: true,
      interface: 'eth0',
      rangeStart: '192.168.0.100',
      leaseSeconds: 24 * 3600,
      override: false,
    });
  });

  it('goes on after a failed check only when the user says the router no longer serves', async () => {
    const calls = fakeApi({
      'GET /api/dhcp': ok(dhcpBody()),
      'POST /api/dhcp/probe': probe([], 'port_busy'),
      'PUT /api/dhcp': ok(dhcpServing()),
    });
    card();

    fireEvent.click(await screen.findByRole('button', { name: 'Налаштувати DHCP' }));
    fireEvent.click(screen.getByRole('button', { name: 'Перевірити мережу' }));

    expect(await screen.findByText(/Перевірка не вдалася: Порт DHCP \(67\) зайнятий/)).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Продовжити' })).toBeNull();

    fireEvent.click(screen.getByRole('switch', { name: 'DHCP на роутері вимкнено' }));
    fireEvent.click(screen.getByRole('button', { name: 'Продовжити' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Увімкнути DHCP' }));

    await screen.findByText(/Роздає адреси/);
    expect(calls.find((c) => c.key === 'PUT /api/dhcp')?.body).toMatchObject({ override: true });
  });

  it('marks the setting the panel refused', async () => {
    fakeApi({
      'GET /api/dhcp': ok(dhcpBody()),
      'POST /api/dhcp/probe': probe([]),
      'PUT /api/dhcp': { status: 422, body: { error: 'bad_dhcp', message: 'x', field: 'router' } },
    });
    card();

    fireEvent.click(await screen.findByRole('button', { name: 'Налаштувати DHCP' }));
    fireEvent.click(screen.getByRole('button', { name: 'Перевірити мережу' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Увімкнути DHCP' }));

    expect((await screen.findByRole('alert')).textContent).toContain('Адреса роутера в мережі');
    expect(screen.getByLabelText('Роутер (шлюз)').getAttribute('aria-invalid')).toBe('true');
  });

  it('marks an address the panel could not read', async () => {
    fakeApi({
      'GET /api/dhcp': ok(dhcpBody()),
      'POST /api/dhcp/probe': probe([]),
      'PUT /api/dhcp': { status: 422, body: { error: 'bad_dhcp', message: 'x', field: 'rangeStart' } },
    });
    card();

    fireEvent.click(await screen.findByRole('button', { name: 'Налаштувати DHCP' }));
    fireEvent.click(screen.getByRole('button', { name: 'Перевірити мережу' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Увімкнути DHCP' }));

    expect((await screen.findByRole('alert')).textContent).toContain('Діапазон у межах мережі');
    expect(screen.getByLabelText('Діапазон: від').getAttribute('aria-invalid')).toBe('true');
  });

  it('says when another DHCP server appears while spikehog serves', async () => {
    fakeApi({
      'GET /api/dhcp': ok(
        dhcpServing({ status: { at: new Date().toISOString(), serving: true, conflict: { server: '192.168.0.1', at: new Date().toISOString() } } }),
      ),
    });
    card();

    expect((await screen.findByRole('alert')).textContent).toContain('ще один DHCP-сервер (192.168.0.1)');
  });

  it('says when the DHCP service stopped reporting', async () => {
    fakeApi({ 'GET /api/dhcp': ok(dhcpServing({ running: false })) });
    card();

    expect((await screen.findByRole('alert')).textContent).toContain('Служба DHCP не відповідає');
  });

  it('asks the user to turn the router back on before turning DHCP off', async () => {
    const calls = fakeApi({
      'GET /api/dhcp': ok(dhcpServing()),
      'PUT /api/dhcp': ok(dhcpBody({ config: { ...dhcpNet, enabled: false } })),
    });
    card();

    fireEvent.click(await screen.findByRole('button', { name: 'Вимкнути' }));
    const dialog = await screen.findByRole('dialog');
    expect(dialog.textContent).toContain('Спершу ввімкніть DHCP на роутері');

    const buttons = dialog.querySelectorAll('button');
    fireEvent.click([...buttons].find((b) => b.textContent === 'Вимкнути') ?? dialog);

    expect(await screen.findByRole('button', { name: 'Налаштувати DHCP' })).toBeTruthy();
    expect(calls.find((c) => c.key === 'PUT /api/dhcp')?.body).toMatchObject({ enabled: false, override: false });
  });

  it('says the DHCP service did not answer the check', async () => {
    fakeApi({ 'GET /api/dhcp': ok(dhcpBody()), 'POST /api/dhcp/probe': fail(503, 'dhcp_not_running') });
    card();

    fireEvent.click(await screen.findByRole('button', { name: 'Налаштувати DHCP' }));
    fireEvent.click(screen.getByRole('button', { name: 'Перевірити мережу' }));

    expect((await screen.findByRole('alert')).textContent).toContain('Служба DHCP spikehog не відповіла');
  });

  it('says DHCP is starting until it serves, right after it was turned on', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    let serving = false;
    const status = () => ({ at: new Date().toISOString(), serving });
    const calls = fakeApi({
      'GET /api/dhcp': () => ok(calls.some((c) => c.key === 'PUT /api/dhcp') ? dhcpServing({ status: status() }) : dhcpBody()),
      'POST /api/dhcp/probe': probe([]),
      'PUT /api/dhcp': () => ok(dhcpServing({ status: status() })),
    });
    card();
    fireEvent.click(await screen.findByRole('button', { name: 'Налаштувати DHCP' }));
    fireEvent.click(screen.getByRole('button', { name: 'Перевірити мережу' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Увімкнути DHCP' }));

    expect(await screen.findByText('DHCP-сервер запускається…')).toBeTruthy();
    expect(screen.queryByRole('alert')).toBeNull();

    serving = true;
    await vi.advanceTimersByTimeAsync(2100);
    expect(await screen.findByText(/Роздає адреси/)).toBeTruthy();
    vi.useRealTimers();
  });

  it('says why DHCP does not serve', async () => {
    fakeApi({ 'GET /api/dhcp': ok(dhcpServing({ status: { at: new Date().toISOString(), serving: false, error: 'port_busy' } })) });
    card();

    expect((await screen.findByRole('alert')).textContent).toContain('Порт DHCP (67) зайнятий');
  });
});

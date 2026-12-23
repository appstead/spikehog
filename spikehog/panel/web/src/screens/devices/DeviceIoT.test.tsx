import { cleanup, fireEvent, render, screen, within } from '@testing-library/preact';
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';

import { fakeApi } from '../../test/fakeApi';
import { devicesBody, fail, ok, tablet } from '../../test/fixtures';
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
});

const page = () =>
  render(
    <>
      <Devices />
      <Toasts />
    </>,
  );

const tv = (over: Record<string, unknown>) => ({ ...tablet, name: 'Телевізор', kind: 'tv', profile: 'iot', ...over });

const card = async () => {
  const name = await screen.findByText('Телевізор');
  const li = name.closest('li');
  if (li === null) {
    throw new Error('no card');
  }

  return within(li);
};

describe('IoT profile', () => {
  it('starts learning when a device gets the iot profile', async () => {
    const calls = fakeApi({
      'GET /api/devices': ok(devicesBody({ devices: [tv({ profile: 'standard' })] })),
      'PUT /api/devices': ok({ id: tablet.id, profile: 'iot', applied: true }),
    });
    page();

    const c = await card();
    fireEvent.change(c.getByLabelText(`Профіль для «Телевізор» (${tablet.ip})`), { target: { value: 'iot' } });

    expect(await screen.findByText(/тиждень spikehog записує, куди ходить пристрій/)).toBeTruthy();
    expect(calls.find((x) => x.key === 'PUT /api/devices')?.body).toEqual({ id: tablet.id, profile: 'iot' });
  });

  it('reviews the learned list, edits it and applies it', async () => {
    const since = Date.now() - 7 * 86_400_000;
    const calls = fakeApi({
      'GET /api/devices': ok(devicesBody({ devices: [tv({ learnSince: new Date(since).toISOString() })] })),
      'GET /api/iot/learned': ok({
        since: new Date(since).toISOString(), until: new Date().toISOString(),
        domains: [{ domain: 'api.samsung.com', queries: 90 }, { domain: 'log.samsung.com', queries: 40 }],
        proposal: ['api.samsung.com', 'log.samsung.com'],
      }),
      'PUT /api/devices': ok({ id: tablet.id, profile: 'iot', applied: true }),
    });
    page();

    const c = await card();
    expect(c.getByText(/Навчання з/)).toBeTruthy();
    fireEvent.click(c.getByRole('button', { name: 'Переглянути список' }));

    const list = await screen.findByLabelText('Список');
    await vi.waitFor(() => {
      expect((list as HTMLTextAreaElement).value).toBe('api.samsung.com\nlog.samsung.com');
    });
    expect(screen.getByText(/звертався до 2 адрес/)).toBeTruthy();

    fireEvent.input(list, { target: { value: 'api.samsung.com\n\n *.netflix.com ' } });
    fireEvent.click(screen.getByRole('button', { name: 'Зберегти й обмежити' }));

    expect(await screen.findByText('«Телевізор»: тепер лише дозволені домени.')).toBeTruthy();
    expect(calls.find((x) => x.key.startsWith('GET /api/iot/learned'))?.key).toBe(`GET /api/iot/learned?id=${tablet.id}`);
    expect(calls.find((x) => x.key === 'PUT /api/devices')?.body).toEqual({
      id: tablet.id, iotAllow: ['api.samsung.com', '*.netflix.com'],
    });
  });

  it('shows the list size and learns again', async () => {
    const calls = fakeApi({
      'GET /api/devices': ok(devicesBody({ devices: [tv({ iotAllow: ['api.samsung.com', '*.netflix.com'] })] })),
      'PUT /api/devices': ok({ id: tablet.id, profile: 'iot', applied: true }),
    });
    page();

    const c = await card();
    expect(c.getByText('Дозволено 2 домени.')).toBeTruthy();
    fireEvent.click(c.getByRole('button', { name: 'Навчити знову' }));

    expect(await screen.findByText('«Телевізор»: навчання почалося.')).toBeTruthy();
    expect(calls.find((x) => x.key === 'PUT /api/devices')?.body).toEqual({ id: tablet.id, learn: true });
  });

  it('keeps the edited list while the devices are polled', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const calls = fakeApi({
      'GET /api/devices': () => ok(devicesBody({ devices: [tv({ iotAllow: ['api.samsung.com', 'ads.samsung.com'] })] })),
      'GET /api/iot/learned': ok({
        since: new Date().toISOString(), until: new Date().toISOString(), domains: [], proposal: ['api.samsung.com', 'ads.samsung.com'],
      }),
    });
    page();
    fireEvent.click((await card()).getByRole('button', { name: 'Змінити список' }));
    const list = await screen.findByLabelText<HTMLTextAreaElement>('Список');
    await vi.waitFor(() => {
      expect(list.disabled).toBe(false);
    });

    fireEvent.input(list, { target: { value: 'api.samsung.com' } });
    await vi.advanceTimersByTimeAsync(31_000);

    expect(calls.filter((c) => c.key === 'GET /api/devices').length).toBeGreaterThan(1);
    expect(list.value).toBe('api.samsung.com');
    vi.useRealTimers();
  });

  it('says inside the dialog why the list was refused', async () => {
    fakeApi({
      'GET /api/devices': ok(devicesBody({ devices: [tv({ iotAllow: ['api.samsung.com'] })] })),
      'GET /api/iot/learned': fail(503, 'querylog_unavailable'),
      'PUT /api/devices': fail(422, 'bad_iot_allow'),
    });
    page();
    fireEvent.click((await card()).getByRole('button', { name: 'Змінити список' }));
    const dialog = await screen.findByRole('dialog');
    const save = within(dialog).getByRole<HTMLButtonElement>('button', { name: 'Зберегти й обмежити' });
    await vi.waitFor(() => {
      expect(save.disabled).toBe(false);
    });
    fireEvent.click(save);

    await vi.waitFor(() => {
      expect(dialog.querySelector('.toast-error')).not.toBeNull();
    });
    expect(document.querySelectorAll('.toast-error')).toHaveLength(1);
  });
});

import { cleanup, fireEvent, render, screen, within } from '@testing-library/preact';
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';

import { setLang } from '../../i18n';
import { fakeApi } from '../../test/fakeApi';
import { devicesBody, ok, stranger, tablet } from '../../test/fixtures';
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
  setLang('uk');
});

const page = () =>
  render(
    <>
      <Devices />
      <Toasts />
    </>,
  );

const phone = { ...stranger, id: 'phone1', name: 'Телефон Олі', kind: 'phone', new: false };
const router = { ...stranger, id: 'router1', ip: '192.168.0.1', addresses: ['192.168.0.1'], name: 'Роутер', kind: 'phone', role: 'router', new: false };

async function card(name: string): Promise<HTMLElement> {
  const li = (await screen.findByText(name)).closest('li');
  if (li === null) {
    throw new Error(`no card ${name}`);
  }

  return li;
}

describe('Device pause', () => {
  it('pauses a standard device with one click and resumes it', async () => {
    const until = new Date();
    until.setHours(23, 15, 0, 0);
    const answers = [
      ok(devicesBody({ devices: [tablet] })),
      ok(devicesBody({ devices: [{ ...tablet, override: { mode: 'blocked', until: until.toISOString() } }] })),
    ];
    const calls = fakeApi({
      'GET /api/devices': () => answers.shift() ?? ok(devicesBody({ devices: [tablet] })),
      'PUT /api/devices': ok({ id: tablet.id, applied: true }),
    });
    page();

    const pause = within(await card('Планшет')).getByRole('group', { name: 'Пауза для Планшет (192.168.0.131)' });
    fireEvent.click(within(pause).getByRole('button', { name: '1 год' }));

    expect(await screen.findByText('«Планшет» на паузі на 1 год.')).toBeTruthy();
    expect(calls.find((c) => c.key === 'PUT /api/devices')?.body).toEqual({ id: tablet.id, override: { mode: 'blocked', minutes: 60 } });

    expect(await within(await card('Планшет')).findByText('На паузі до 23:15')).toBeTruthy();
    fireEvent.click(within(await card('Планшет')).getByRole('button', { name: 'Відновити' }));

    expect(await screen.findByText('«Планшет» знову в мережі.')).toBeTruthy();
    expect(calls.filter((c) => c.key === 'PUT /api/devices')[1]?.body).toEqual({ id: tablet.id, override: { mode: '', minutes: 0 } });
  });

  it('asks twice before pausing the router, and a cancel sends nothing', async () => {
    const calls = fakeApi({
      'GET /api/devices': ok(devicesBody({ devices: [router] })),
      'PUT /api/devices': ok({ id: router.id, applied: true }),
    });
    page();

    const c = await card('Роутер');
    expect(within(c).getByText(/· роутер/)).toBeTruthy();
    fireEvent.click(within(c).getByRole('button', { name: '15 хв' }));

    const dialog = await screen.findByRole('dialog', { name: 'Поставити «Роутер» на паузу на 15 хв?' });
    expect(within(dialog).getByText(/без інтернету залишиться вся мережа/)).toBeTruthy();
    fireEvent.click(within(dialog).getByRole('button', { name: 'Скасувати' }));
    expect(calls.some((x) => x.key === 'PUT /api/devices')).toBe(false);

    fireEvent.click(within(c).getByRole('button', { name: '15 хв' }));
    fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Так, на паузу' }));

    expect(await screen.findByText('«Роутер» на паузі на 15 хв.')).toBeTruthy();
    expect(calls.find((x) => x.key === 'PUT /api/devices')?.body).toEqual({ id: router.id, override: { mode: 'blocked', minutes: 15 } });
  });

  it('warns before pausing the device the panel is open on', async () => {
    fakeApi({ 'GET /api/devices': ok(devicesBody({ devices: [tablet], you: tablet.id })) });
    page();

    const c = await card('Планшет');
    expect(within(c).getByText(/· цей пристрій/)).toBeTruthy();
    fireEvent.click(within(c).getByRole('button', { name: '30 хв' }));

    const dialog = await screen.findByRole('dialog');
    expect(within(dialog).getByText(/Панель і далі відкриватиметься за IP-адресою spikehog/)).toBeTruthy();
  });

  it('pauses the phones but the router as a group', async () => {
    const calls = fakeApi({
      'GET /api/devices': ok(devicesBody({ devices: [phone, router, tablet], you: phone.id })),
      'POST /api/devices/pause': ok({ devices: 1, applied: true }),
    });
    page();

    fireEvent.click(await screen.findByRole('button', { name: 'Пауза групи' }));
    const dialog = await screen.findByRole('dialog', { name: 'Пауза для групи пристроїв' });
    fireEvent.change(within(dialog).getByRole('combobox', { name: 'Тип' }), { target: { value: 'phone' } });

    expect(within(dialog).getByText('На паузу: 1 пристрій — Телефон Олі.')).toBeTruthy();
    expect(within(dialog).getByText(/1 пристрій цього типу — роутер або сервер spikehog/)).toBeTruthy();
    expect(within(dialog).getByText(/пристрій, з якого ви зараз працюєте/)).toBeTruthy();

    fireEvent.click(within(within(dialog).getByRole('group', { name: 'Тривалість паузи' })).getByRole('button', { name: '2 год' }));

    expect(await screen.findByText('1 пристрій на паузі на 2 год.')).toBeTruthy();
    expect(calls.find((c) => c.key === 'POST /api/devices/pause')?.body).toEqual({ kind: 'phone', minutes: 120 });
  });

  it('resumes a paused group', async () => {
    const paused = { mode: 'blocked', until: new Date(Date.now() + 3_600_000).toISOString() };
    const calls = fakeApi({
      'GET /api/devices': ok(devicesBody({ devices: [{ ...phone, override: paused }] })),
      'POST /api/devices/pause': ok({ devices: 1, applied: true }),
    });
    page();

    fireEvent.click(await screen.findByRole('button', { name: 'Пауза групи' }));
    fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Відновити 1 пристрій' }));

    expect(await screen.findByText('1 пристрій знову в мережі.')).toBeTruthy();
    expect(calls.find((c) => c.key === 'POST /api/devices/pause')?.body).toEqual({ kind: 'phone', minutes: 0 });
  });

  it('speaks English', async () => {
    setLang('en');
    fakeApi({ 'GET /api/devices': ok(devicesBody({ devices: [router] })) });
    page();

    fireEvent.click(within(await card('Роутер')).getByRole('button', { name: '2 h' }));

    expect(await screen.findByRole('dialog', { name: 'Pause “Роутер” for 2 h?' })).toBeTruthy();
    expect(screen.getByText(/the whole network loses the internet/)).toBeTruthy();
  });
});

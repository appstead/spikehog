import { cleanup, fireEvent, render, screen, within } from '@testing-library/preact';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { fakeApi } from '../../test/fakeApi';
import { devicesBody, fail, ok, tablet } from '../../test/fixtures';
import { Toasts } from '../../ui/toast';
import { Devices } from './Devices';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const inAnHour = () => new Date(Date.now() + 3_600_000).toISOString();

const bedtime = { blocked: [{ days: ['mon', 'tue'], from: '22:00', to: '07:00' }], allow: ['school.example'] };

const kidsTablet = (over: Record<string, unknown> = {}) => ({ ...tablet, profile: 'kids', ...over });

const page = () =>
  render(
    <>
      <Devices />
      <Toasts />
    </>,
  );

async function card(): Promise<HTMLElement> {
  const li = (await screen.findByText('Планшет')).closest('li');
  if (li === null) {
    throw new Error('no card');
  }

  return li;
}

describe('Device schedule', () => {
  it('shows only on kids devices', async () => {
    fakeApi({ 'GET /api/devices': ok(devicesBody()) });
    page();

    expect(within(await card()).queryByText('Розклад')).toBeNull();
  });

  it('gives a blocked device more time', async () => {
    const calls = fakeApi({
      'GET /api/devices': ok(devicesBody({ devices: [kidsTablet({ schedule: bedtime, mode: 'blocked', modeUntil: inAnHour() })] })),
      'PUT /api/devices': ok({ id: tablet.id, applied: true }),
    });
    page();

    const c = await card();
    expect(within(c).getByText(/Без інтернету за розкладом до (\S+ )?\d\d:\d\d/)).toBeTruthy();
    fireEvent.click(within(c).getByRole('button', { name: 'Ще 30 хв' }));

    expect(await screen.findByText('«Планшет»: ще 30 хв.')).toBeTruthy();
    expect(calls.find((x) => x.key === 'PUT /api/devices')?.body).toEqual({
      id: tablet.id, override: { mode: 'kids', minutes: 30 },
    });
  });

  it('pauses a kids device, and ends the pause', async () => {
    let paused = false;
    const calls = fakeApi({
      'GET /api/devices': () =>
        ok(devicesBody({
          devices: [kidsTablet(paused ? { mode: 'blocked', override: { mode: 'blocked', until: inAnHour() }, modeUntil: inAnHour() } : {})],
        })),
      'PUT /api/devices': () => {
        paused = !paused;

        return ok({ id: tablet.id, applied: true });
      },
    });
    page();

    expect(within(await card()).getByText('Розкладу немає')).toBeTruthy();
    fireEvent.click(within(await card()).getByRole('button', { name: 'Пауза 30 хв' }));
    expect(await screen.findByText(/^Пауза до/)).toBeTruthy();

    fireEvent.click(within(await card()).getByRole('button', { name: 'Скасувати' }));
    expect(await screen.findByText('«Планшет»: знову за розкладом.')).toBeTruthy();

    const puts = calls.filter((x) => x.key === 'PUT /api/devices').map((x) => x.body);
    expect(puts).toEqual([
      { id: tablet.id, override: { mode: 'blocked', minutes: 30 } },
      { id: tablet.id, override: { mode: '', minutes: 0 } },
    ]);
  });

  it('edits the windows and the domains reachable in them', async () => {
    const calls = fakeApi({
      'GET /api/devices': ok(devicesBody({ devices: [kidsTablet({ schedule: bedtime, mode: 'kids', modeUntil: inAnHour() })] })),
      'PUT /api/devices': ok({ id: tablet.id, applied: true }),
    });
    page();

    fireEvent.click(within(await card()).getByRole('button', { name: 'Розклад для «Планшет» (192.168.0.131)' }));
    expect(screen.getByText('Час сервера: 21:40 EET')).toBeTruthy();

    fireEvent.click(within(screen.getByRole('group', { name: 'Дні проміжку 1' })).getByRole('button', { name: 'Нд' }));
    fireEvent.click(screen.getByRole('button', { name: 'Додати проміжок' }));
    fireEvent.input(screen.getByLabelText('Початок проміжку 2'), { target: { value: '13:00' } });
    fireEvent.input(screen.getByLabelText('Кінець проміжку 2'), { target: { value: '15:00' } });
    fireEvent.input(screen.getByLabelText('Доступні й у цей час'), { target: { value: 'school.example\n *.lib.example, ' } });
    fireEvent.click(screen.getByRole('button', { name: 'Зберегти' }));

    expect(await screen.findByText('«Планшет»: розклад збережено.')).toBeTruthy();
    expect(calls.find((x) => x.key === 'PUT /api/devices')?.body).toEqual({
      id: tablet.id,
      schedule: {
        blocked: [
          { days: ['mon', 'tue', 'sun'], from: '22:00', to: '07:00' },
          { days: ['mon', 'tue', 'wed', 'thu', 'sun'], from: '13:00', to: '15:00' },
        ],
        allow: ['school.example', '*.lib.example'],
      },
    });
  });

  it('cannot save a window without days', async () => {
    fakeApi({ 'GET /api/devices': ok(devicesBody({ devices: [kidsTablet({ schedule: bedtime, mode: 'kids' })] })) });
    page();

    fireEvent.click(within(await card()).getByRole('button', { name: /^Розклад для/ }));
    const days = screen.getByRole('group', { name: 'Дні проміжку 1' });
    fireEvent.click(within(days).getByRole('button', { name: 'Пн' }));
    fireEvent.click(within(days).getByRole('button', { name: 'Вт' }));

    expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Зберегти' }).disabled).toBe(true);
  });

  it('says what is wrong with a refused schedule', async () => {
    fakeApi({
      'GET /api/devices': ok(devicesBody({ devices: [kidsTablet()] })),
      'PUT /api/devices': fail(422, 'bad_schedule'),
    });
    page();

    fireEvent.click(within(await card()).getByRole('button', { name: /^Розклад для/ }));
    fireEvent.input(screen.getByLabelText('Доступні й у цей час'), { target: { value: 'com' } });
    fireEvent.click(screen.getByRole('button', { name: 'Зберегти' }));

    expect(await screen.findByText(/Розклад не збережено/)).toBeTruthy();
    expect(screen.getByLabelText('Доступні й у цей час')).toBeTruthy();
  });
});

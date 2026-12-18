import { cleanup, fireEvent, render, screen, within } from '@testing-library/preact';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { fakeApi } from '../../test/fakeApi';
import { devicesBody, ok, stranger, tablet } from '../../test/fixtures';
import { Toasts } from '../../ui/toast';
import { Devices } from './Devices';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  history.replaceState(null, '', '/');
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

  it('opens the journal of a device', async () => {
    fakeApi({ 'GET /api/devices': ok(devicesBody()) });
    page();

    const card = (await screen.findByText('Планшет')).closest('li');
    if (card === null) {
      throw new Error('no card');
    }
    fireEvent.click(within(card).getByRole('button', { name: 'Журнал' }));

    expect(location.pathname).toBe('/journal');
    expect(location.search).toBe('?client=192.168.0.131');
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
});


import { cleanup, fireEvent, render, screen } from '@testing-library/preact';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { fakeApi } from '../../test/fakeApi';
import { checkBody, devicesBody, ok, systemBody } from '../../test/fixtures';
import { Toasts } from '../../ui/toast';
import { Welcome } from './Welcome';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const page = (onDone = () => undefined) =>
  render(
    <>
      <Welcome onDone={onDone} />
      <Toasts />
    </>,
  );

describe('Welcome', () => {
  it('shows the DNS address and the steps for the chosen router', async () => {
    fakeApi({ 'GET /api/system': ok(systemBody) });
    page();

    expect(await screen.findByText('192.168.0.42', { selector: 'code' })).toBeTruthy();
    expect(screen.getByText('tplinkwifi.net')).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: 'ASUS' }));
    expect(screen.getByText('router.asus.com')).toBeTruthy();
    expect(screen.queryByText('tplinkwifi.net')).toBeNull();
    expect(screen.getByText(/Raspberry Pi 4/)).toBeTruthy();
  });

  it('selects the address for copying where the browser does not allow it', async () => {
    fakeApi({ 'GET /api/system': ok(systemBody) });
    page();

    fireEvent.click(await screen.findByRole('button', { name: 'Копіювати' }));

    expect(await screen.findByText(/Адресу виділено/)).toBeTruthy();
    expect(getSelection()?.toString()).toBe('192.168.0.42');
  });

  it('offers the steps for one device instead of the router', async () => {
    fakeApi({ 'GET /api/system': ok(systemBody) });
    page();

    fireEvent.click(await screen.findByRole('button', { name: 'Налаштую лише цей пристрій' }));
    expect(screen.getByRole('heading', { name: 'Вкажіть spikehog як DNS на цьому пристрої' })).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: 'iPhone' }));
    expect(screen.getByText(/Налаштувати DNS/)).toBeTruthy();
  });

  it('checks that spikehog works and lists the devices already using it', async () => {
    const onDone = vi.fn();
    fakeApi({ 'GET /api/system': ok(systemBody), 'GET /api/check': ok(checkBody()), 'GET /api/devices': ok(devicesBody()) });
    page(onDone);

    fireEvent.click(await screen.findByRole('button', { name: /Готово, перевірити/ }));

    expect(await screen.findByText('spikehog відповідає на DNS-запити')).toBeTruthy();
    expect(screen.getByText('за 3 мс')).toBeTruthy();
    expect(screen.getByText(/^1\s068\s531 домен$/)).toBeTruthy();
    expect(screen.getByText('Цей пристрій захищено')).toBeTruthy();
    expect(await screen.findByText('2 з 2 уже підключились')).toBeTruthy();
    expect(screen.getByText('Планшет')).toBeTruthy();
    expect(screen.getByText('android-5f1c')).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: /Перейти до огляду/ }));
    expect(onDone).toHaveBeenCalled();
  });

  it('says what is still missing', async () => {
    fakeApi({
      'GET /api/system': ok(systemBody),
      'GET /api/check': ok(
        checkBody({ dns: { ok: false, ms: 0 }, lists: { ok: false, entries: 0 }, thisDevice: { ip: '192.168.0.9', seen: false } }),
      ),
      'GET /api/devices': ok(devicesBody()),
    });
    page();

    fireEvent.click(await screen.findByRole('button', { name: /Готово, перевірити/ }));

    expect(await screen.findByText('spikehog не відповідає на DNS-запити')).toBeTruthy();
    expect(screen.getByText('Завантажуємо списки блокування…')).toBeTruthy();
    expect(screen.getByText(/від 192.168.0.9 ще не було запитів/)).toBeTruthy();
  });
});

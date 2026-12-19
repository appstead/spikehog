import { cleanup, fireEvent, render, screen, within } from '@testing-library/preact';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { App } from './app';
import { fakeApi, session } from './test/fakeApi';
import { overviewRoutes } from './test/fixtures';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  history.replaceState(null, '', '/');
});

describe('App', () => {
  it('starts with the first-run setup while no password is set', async () => {
    fakeApi({ 'GET /api/session': session({ setupRequired: true }) });
    render(<App />);

    expect(await screen.findByText('Вітаємо! Захистимо вашу мережу за 3 кроки')).toBeTruthy();
  });

  it('goes on to the router step once the password is set', async () => {
    fakeApi({
      'GET /api/session': () => session(location.pathname === '/welcome' ? { authenticated: true } : { setupRequired: true }),
      'POST /api/setup': { status: 201, body: { authenticated: true, minPasswordLength: 10, platform: 'docker' } },
      'GET /api/system': { status: 200, body: { version: 'dev', dnsAddress: '192.168.0.42' } },
    });
    render(<App />);

    fireEvent.input(await screen.findByLabelText('Код налаштування'), { target: { value: 'ABCDE-FGHJK' } });
    fireEvent.input(screen.getByLabelText('Пароль'), { target: { value: 'correct horse battery' } });
    fireEvent.input(screen.getByLabelText('Повторіть пароль'), { target: { value: 'correct horse battery' } });
    fireEvent.click(screen.getByRole('button', { name: 'Далі' }));

    expect(await screen.findByRole('heading', { name: 'Вкажіть spikehog як DNS у роутері' })).toBeTruthy();
    expect(location.pathname).toBe('/welcome');

    // toasts show outside the panel's shell too
    fireEvent.click(await screen.findByRole('button', { name: 'Копіювати' }));
    expect(await screen.findByText(/Адресу виділено/)).toBeTruthy();
  });

  it('asks for the password without a session', async () => {
    fakeApi({ 'GET /api/session': session() });
    render(<App />);

    expect(await screen.findByText('Вхід до spikehog')).toBeTruthy();
  });

  it('opens the panel with a session and navigates without reloading', async () => {
    fakeApi({ ...overviewRoutes(), 'GET /api/session': session({ authenticated: true }) });
    render(<App />);

    expect(await screen.findByRole('heading', { name: 'Огляд' })).toBeTruthy();
    expect(await screen.findByText('31 905')).toBeTruthy();

    fireEvent.click(screen.getByRole('link', { name: 'Пристрої' }));

    expect(await screen.findByRole('heading', { name: 'Пристрої' })).toBeTruthy();
    expect(location.pathname).toBe('/devices');
  });

  it('goes back to login when the session ends', async () => {
    let authenticated = true;
    fakeApi({
      ...overviewRoutes(),
      'GET /api/session': () => session({ authenticated }),
      'POST /api/pause': { status: 401, body: { error: 'unauthorized', message: 'log in first' } },
    });
    render(<App />);
    expect(await screen.findByRole('switch')).toBeTruthy();

    // the password was reset elsewhere: the next action finds the session gone
    authenticated = false;
    fireEvent.click(screen.getByRole('switch'));

    expect(await screen.findByText('Сесія завершилась. Увійдіть знову.')).toBeTruthy();
  });

  it('puts the sections in a tab bar on a phone', async () => {
    vi.stubGlobal('matchMedia', (query: string) => ({
      matches: query.includes('max-width'),
      addEventListener: () => undefined,
      removeEventListener: () => undefined,
    }));
    fakeApi({ ...overviewRoutes(), 'GET /api/session': session({ authenticated: true }) });
    render(<App />);

    expect(await screen.findByRole('heading', { name: 'Огляд' })).toBeTruthy();
    const tabs = within(screen.getByRole('navigation', { name: 'Розділи' })).getAllByRole('link');
    expect(tabs.map((t) => t.textContent)).toEqual(['Огляд', 'Журнал', 'Списки', 'Пристрої']);
    expect(tabs[0]?.getAttribute('aria-current')).toBe('page');
    expect(screen.queryByRole('complementary')).toBeNull();

    fireEvent.click(screen.getByRole('link', { name: 'Налаштування' }));

    expect(await screen.findByRole('heading', { name: 'Налаштування' })).toBeTruthy();
    expect(screen.getByRole('link', { name: 'Налаштування' }).getAttribute('aria-current')).toBe('page');
  });
});


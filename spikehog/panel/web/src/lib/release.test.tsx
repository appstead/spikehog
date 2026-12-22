import { cleanup, fireEvent, render, screen } from '@testing-library/preact';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { App } from '../app';
import { fakeApi, session } from '../test/fakeApi';
import { ok, overviewRoutes, systemBody } from '../test/fixtures';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe('useNewRelease', () => {
  it('offers to reload the page after an update that ended the session', async () => {
    let version = '0.4.0';
    let authenticated = true;
    const calls = fakeApi({
      ...overviewRoutes(),
      'GET /api/session': () => session({ authenticated }),
      'GET /api/system': () => ok({ ...systemBody, version }),
      'POST /api/pause': { status: 401, body: { error: 'unauthorized', message: 'log in first' } },
      'POST /api/login': () => {
        authenticated = true;

        return ok({ authenticated: true });
      },
    });
    render(<App />);
    expect(await screen.findByRole('switch')).toBeTruthy();
    await vi.waitFor(() => {
      expect(calls.some((c) => c.key === 'GET /api/system')).toBe(true);
    });
    expect(screen.queryByText(/spikehog оновлено/)).toBeNull();

    // the update restarts the panel: its sessions are gone
    version = '0.5.0';
    authenticated = false;
    fireEvent.click(screen.getByRole('switch'));
    fireEvent.input(await screen.findByLabelText('Пароль'), { target: { value: 'correct horse battery' } });
    fireEvent.click(screen.getByRole('button', { name: 'Увійти' }));

    expect(await screen.findByText(/spikehog оновлено до 0\.5\.0/)).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Перезавантажити сторінку' })).toBeTruthy();
  });
});

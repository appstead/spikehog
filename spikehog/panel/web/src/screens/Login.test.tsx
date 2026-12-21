import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/preact';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { PlatformContext } from '../lib/platform';
import { fakeApi } from '../test/fakeApi';
import { fakePasskeyPrompt } from '../test/fakePasskey';
import { ok } from '../test/fixtures';
import { Login } from './Login';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

function submit(password: string) {
  fireEvent.input(screen.getByLabelText('Пароль'), { target: { value: password } });
  fireEvent.click(screen.getByRole('button', { name: /^Увійти$/ }));
}

describe('Login', () => {
  it('offers a passkey only where the browser can use one', () => {
    render(<Login onLoggedIn={vi.fn()} />);
    expect(screen.queryByRole('button', { name: 'Увійти з passkey' })).toBeNull();
  });

  it('logs in with a passkey', async () => {
    const prompt = fakePasskeyPrompt();
    const calls = fakeApi({
      'POST /api/login/passkey/begin': ok({ ceremony: 'c1', publicKey: { challenge: 'AQID', rpId: 'localhost', allowCredentials: [{ type: 'public-key', id: 'AQID' }] } }),
      'POST /api/login/passkey': ok({ authenticated: true }),
    });
    const onLoggedIn = vi.fn();
    render(<Login onLoggedIn={onLoggedIn} />);

    fireEvent.click(screen.getByRole('button', { name: 'Увійти з passkey' }));

    await waitFor(() => {
      expect(onLoggedIn).toHaveBeenCalled();
    });
    expect(prompt.get).toHaveLength(1);
    expect(calls.find((c) => c.key === 'POST /api/login/passkey')?.body).toMatchObject({
      ceremony: 'c1',
      credential: { id: 'AQID', response: { authenticatorData: 'Aw', signature: 'BA', userHandle: 'BQ' } },
    });
  });

  it('counts a refused passkey like a wrong password, and says nothing when the prompt is closed', async () => {
    fakePasskeyPrompt();
    fakeApi({
      'POST /api/login/passkey/begin': ok({ ceremony: 'c1', publicKey: { challenge: 'AQID' } }),
      'POST /api/login/passkey': { status: 401, body: { error: 'passkey_rejected', message: 'no', attemptsLeft: 4 } },
    });
    render(<Login onLoggedIn={vi.fn()} />);

    fireEvent.click(screen.getByRole('button', { name: 'Увійти з passkey' }));
    expect(await screen.findByText('Passkey не прийнято. Ще 4 спроби.')).toBeTruthy();

    cleanup();
    fakePasskeyPrompt('NotAllowedError');
    render(<Login onLoggedIn={vi.fn()} />);
    fireEvent.click(screen.getByRole('button', { name: 'Увійти з passkey' }));
    await waitFor(() => {
      expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Увійти з passkey' }).disabled).toBe(false);
    });
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('names the password reset command of a macOS install', () => {
    render(
      <PlatformContext.Provider value="macos">
        <Login onLoggedIn={vi.fn()} />
      </PlatformContext.Provider>,
    );

    expect(screen.getByText(/reset-password$/).textContent).toBe('sudo -u _spikehog /opt/spikehog/bin/spikehog-panel reset-password');
  });

  it('says how many attempts are left after a wrong password', async () => {
    fakeApi({ 'POST /api/login': { status: 401, body: { error: 'wrong_password', message: 'x', attemptsLeft: 2 } } });
    render(<Login onLoggedIn={vi.fn()} />);

    submit('wrong password');

    expect(await screen.findByRole('alert')).toHaveProperty(
      'textContent',
      expect.stringContaining('Ще 2 спроби — потім вхід заблокується на 1 хвилину.'),
    );
    expect(screen.getByLabelText('Пароль')).toHaveProperty('value', '');
  });

  it('counts a lockout down and blocks the button until it ends', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    fakeApi({ 'POST /api/login': { status: 429, body: { error: 'locked', message: 'x', retryAfterSec: 3 } } });
    render(<Login onLoggedIn={vi.fn()} />);

    submit('anything at all');

    expect(await screen.findByText(/Спробуйте через 0:03/)).toBeTruthy();
    expect(screen.getByRole('button', { name: /Увійти/ })).toHaveProperty('disabled', true);

    vi.advanceTimersByTime(3_100);
    await waitFor(() => {
      expect(screen.getByRole('button', { name: /Увійти/ })).toHaveProperty('disabled', false);
    });
  });

  it('calls onLoggedIn on success', async () => {
    const calls = fakeApi({ 'POST /api/login': { status: 200, body: { authenticated: true, minPasswordLength: 10, platform: 'docker' } } });
    const onLoggedIn = vi.fn();
    render(<Login onLoggedIn={onLoggedIn} />);

    submit('correct horse battery');

    await waitFor(() => {
      expect(onLoggedIn).toHaveBeenCalledOnce();
    });
    expect(calls[0]?.body).toEqual({ password: 'correct horse battery' });
  });
});

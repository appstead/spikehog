import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/preact';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { PlatformContext } from '../lib/platform';
import { fakeApi } from '../test/fakeApi';
import { Setup } from './Setup';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function fill(password: string, repeat: string, code = 'ABCDE-FGHJK') {
  fireEvent.input(screen.getByLabelText('Код налаштування'), { target: { value: code } });
  fireEvent.input(screen.getByLabelText('Пароль'), { target: { value: password } });
  fireEvent.input(screen.getByLabelText('Повторіть пароль'), { target: { value: repeat } });
  fireEvent.click(screen.getByRole('button', { name: /Далі/ }));
}

describe('Setup', () => {
  it('tells where to find a lost setup code on the platform it runs on', () => {
    const { unmount } = render(<Setup minPasswordLength={10} https={null} onDone={vi.fn()} onAlreadySetUp={vi.fn()} />);
    expect(screen.getByText(/setup-code$/).textContent).toBe('docker exec spikehog-panel /app/spikehog-panel setup-code');
    unmount();

    render(
      <PlatformContext.Provider value="macos">
        <Setup minPasswordLength={10} https={null} onDone={vi.fn()} onAlreadySetUp={vi.fn()} />
      </PlatformContext.Provider>,
    );
    expect(screen.getByText(/setup-code$/).textContent).toBe('sudo -u _spikehog /opt/spikehog/bin/spikehog-panel setup-code');
  });

  it('offers HTTPS before the password goes over the network, with the fingerprint to check', () => {
    const fingerprint = 'AB:CD:EF:01';
    render(<Setup minPasswordLength={10} https={{ port: 8443, fingerprint }} onDone={vi.fn()} onAlreadySetUp={vi.fn()} />);

    expect(screen.getByText(/піде мережею відкрито/)).toBeTruthy();
    expect(screen.getByText(fingerprint)).toBeTruthy();
    expect(screen.getByRole('link', { name: 'https://localhost:8443/' }).getAttribute('href')).toBe(`https://localhost:8443${location.pathname}`);
  });

  it('checks the passwords before sending them', () => {
    const calls = fakeApi({});
    render(<Setup minPasswordLength={10} https={null} onDone={vi.fn()} onAlreadySetUp={vi.fn()} />);

    fill('short', 'short');
    expect(screen.getByRole('alert').textContent).toContain('Щонайменше 10 символів');

    fill('correct horse battery', 'correct horse batter');
    expect(screen.getByRole('alert').textContent).toContain('Паролі не збігаються');
    expect(calls).toHaveLength(0);
  });

  it('shows the strength while typing', () => {
    render(<Setup minPasswordLength={10} https={null} onDone={vi.fn()} onAlreadySetUp={vi.fn()} />);

    fireEvent.input(screen.getByLabelText('Пароль'), { target: { value: 'Correct-Horse-Battery-1' } });

    expect(screen.getByText('Дуже надійний')).toBeTruthy();
  });

  it('sets the password and moves on', async () => {
    const calls = fakeApi({ 'POST /api/setup': { status: 201, body: { authenticated: true, minPasswordLength: 10, platform: 'docker' } } });
    const onDone = vi.fn();
    render(<Setup minPasswordLength={10} https={null} onDone={onDone} onAlreadySetUp={vi.fn()} />);

    fill('correct horse battery', 'correct horse battery');

    await waitFor(() => {
      expect(onDone).toHaveBeenCalledOnce();
    });
    expect(calls[0]?.body).toEqual({ password: 'correct horse battery', code: 'ABCDE-FGHJK' });
  });

  it('sends the setup code as printed, whatever case it was typed in', async () => {
    const calls = fakeApi({ 'POST /api/setup': { status: 201, body: { authenticated: true, minPasswordLength: 10, platform: 'docker' } } });
    const onDone = vi.fn();
    render(<Setup minPasswordLength={10} https={null} onDone={onDone} onAlreadySetUp={vi.fn()} />);

    fill('correct horse battery', 'correct horse battery', ' abcde-fghjk ');

    await waitFor(() => {
      expect(onDone).toHaveBeenCalledOnce();
    });
    expect(calls[0]?.body).toEqual({ password: 'correct horse battery', code: 'ABCDE-FGHJK' });
  });

  it('asks for the setup code before sending anything', () => {
    const calls = fakeApi({});
    render(<Setup minPasswordLength={10} https={null} onDone={vi.fn()} onAlreadySetUp={vi.fn()} />);

    fill('correct horse battery', 'correct horse battery', '');

    expect(screen.getByRole('alert').textContent).toContain('Введіть код налаштування');
    expect(screen.getByLabelText('Код налаштування').getAttribute('aria-invalid')).toBe('true');
    expect(calls).toHaveLength(0);
  });

  it('explains a wrong setup code and marks the code field', async () => {
    fakeApi({ 'POST /api/setup': { status: 403, body: { error: 'bad_setup_code', message: 'x' } } });
    const onDone = vi.fn();
    render(<Setup minPasswordLength={10} https={null} onDone={onDone} onAlreadySetUp={vi.fn()} />);

    fill('correct horse battery', 'correct horse battery', 'WRONG-CODE1');

    expect((await screen.findByRole('alert')).textContent).toContain('Неправильний код налаштування');
    expect(screen.getByLabelText('Код налаштування').getAttribute('aria-invalid')).toBe('true');
    expect(screen.getByLabelText('Повторіть пароль').getAttribute('aria-invalid')).toBe('false');
    expect(onDone).not.toHaveBeenCalled();
  });

  it('says how long to wait after too many wrong codes', async () => {
    fakeApi({ 'POST /api/setup': { status: 429, body: { error: 'locked', message: 'x', retryAfterSec: 90 } } });
    render(<Setup minPasswordLength={10} https={null} onDone={vi.fn()} onAlreadySetUp={vi.fn()} />);

    fill('correct horse battery', 'correct horse battery');

    expect((await screen.findByRole('alert')).textContent).toContain('Спробуйте через 1:30');
  });

  it('tells to open the panel by the server address when the host name is refused', async () => {
    fakeApi({ 'POST /api/setup': { status: 403, body: { error: 'bad_host', message: 'x' } } });
    render(<Setup minPasswordLength={10} https={null} onDone={vi.fn()} onAlreadySetUp={vi.fn()} />);

    fill('correct horse battery', 'correct horse battery');

    expect((await screen.findByRole('alert')).textContent).toContain('за IP-адресою сервера');
  });

  it('hands over to login when someone set the password first', async () => {
    fakeApi({ 'POST /api/setup': { status: 409, body: { error: 'already_set_up', message: 'x' } } });
    const onAlreadySetUp = vi.fn();
    render(<Setup minPasswordLength={10} https={null} onDone={vi.fn()} onAlreadySetUp={onAlreadySetUp} />);

    fill('correct horse battery', 'correct horse battery');

    await waitFor(() => {
      expect(onAlreadySetUp).toHaveBeenCalledOnce();
    });
  });
});

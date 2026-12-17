import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/preact';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { fakeApi } from '../test/fakeApi';
import { Setup } from './Setup';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function fill(password: string, repeat: string) {
  fireEvent.input(screen.getByLabelText('Пароль'), { target: { value: password } });
  fireEvent.input(screen.getByLabelText('Повторіть пароль'), { target: { value: repeat } });
  fireEvent.click(screen.getByRole('button', { name: /Далі/ }));
}

describe('Setup', () => {
  it('checks the passwords before sending them', () => {
    const calls = fakeApi({});
    render(<Setup minPasswordLength={10} onDone={vi.fn()} onAlreadySetUp={vi.fn()} />);

    fill('short', 'short');
    expect(screen.getByRole('alert').textContent).toContain('Щонайменше 10 символів');

    fill('correct horse battery', 'correct horse batter');
    expect(screen.getByRole('alert').textContent).toContain('Паролі не збігаються');
    expect(calls).toHaveLength(0);
  });

  it('shows the strength while typing', () => {
    render(<Setup minPasswordLength={10} onDone={vi.fn()} onAlreadySetUp={vi.fn()} />);

    fireEvent.input(screen.getByLabelText('Пароль'), { target: { value: 'Correct-Horse-Battery-1' } });

    expect(screen.getByText('Дуже надійний')).toBeTruthy();
  });

  it('sets the password and moves on', async () => {
    const calls = fakeApi({ 'POST /api/setup': { status: 201, body: { authenticated: true, minPasswordLength: 10 } } });
    const onDone = vi.fn();
    render(<Setup minPasswordLength={10} onDone={onDone} onAlreadySetUp={vi.fn()} />);

    fill('correct horse battery', 'correct horse battery');

    await waitFor(() => {
      expect(onDone).toHaveBeenCalledOnce();
    });
    expect(calls[0]?.body).toEqual({ password: 'correct horse battery' });
  });

  it('hands over to login when someone set the password first', async () => {
    fakeApi({ 'POST /api/setup': { status: 409, body: { error: 'already_set_up', message: 'x' } } });
    const onAlreadySetUp = vi.fn();
    render(<Setup minPasswordLength={10} onDone={vi.fn()} onAlreadySetUp={onAlreadySetUp} />);

    fill('correct horse battery', 'correct horse battery');

    await waitFor(() => {
      expect(onAlreadySetUp).toHaveBeenCalledOnce();
    });
  });
});

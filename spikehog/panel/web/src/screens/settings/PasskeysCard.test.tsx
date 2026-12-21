import { cleanup, fireEvent, render, screen, within } from '@testing-library/preact';
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';

import { fakeApi } from '../../test/fakeApi';
import { fakePasskeyPrompt } from '../../test/fakePasskey';
import { ok } from '../../test/fixtures';
import type { FakeReply } from '../../test/fakeApi';
import { Toasts } from '../../ui/toast';
import { PasskeysCard } from './PasskeysCard';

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

const iphone = { id: 'k1', name: 'iPhone', host: 'nas.local', createdAt: '2026-12-14T10:00:00Z', lastUsedAt: '2026-12-20T10:00:00Z' };
const here = { host: 'localhost', available: true };
const challenge = {
  ceremony: 'c1',
  publicKey: {
    challenge: 'AQID',
    rp: { id: 'localhost', name: 'spikehog' },
    user: { id: 'BAU', name: 'spikehog', displayName: 'spikehog' },
    pubKeyCredParams: [{ type: 'public-key', alg: -7 }],
  },
};

const page = () =>
  render(
    <>
      <PasskeysCard />
      <Toasts />
    </>,
  );

function fillAndSubmit(name: string, password: string) {
  fireEvent.input(screen.getByLabelText('Назва'), { target: { value: name } });
  fireEvent.input(screen.getByLabelText('Пароль до панелі'), { target: { value: password } });
  fireEvent.click(screen.getByRole('button', { name: 'Створити passkey' }));
}

describe('PasskeysCard', () => {
  it('shows each passkey with the address it works on', async () => {
    fakePasskeyPrompt();
    fakeApi({ 'GET /api/passkeys': ok({ items: [iphone], here }) });
    page();

    const row = (await screen.findByText('iPhone')).closest('li');
    expect(row).not.toBeNull();
    expect(within(row as HTMLElement).getByText('nas.local')).toBeTruthy();
  });

  it('makes a passkey on this device after the password, and sends the device\'s answer', async () => {
    const prompt = fakePasskeyPrompt();
    let items: unknown[] = [];
    const calls = fakeApi({
      'GET /api/passkeys': () => ok({ items, here }),
      'POST /api/passkeys/begin': ok(challenge),
      'POST /api/passkeys': (body) => {
        items = [{ ...iphone, name: 'Ноутбук', host: 'localhost', lastUsedAt: undefined }];

        return { status: 201, body: { ...iphone, name: (body as { name: string }).name } };
      },
    });
    page();

    fireEvent.click(await screen.findByRole('button', { name: /Додати/ }));
    fillAndSubmit('Ноутбук', 'correct horse battery');

    expect(await screen.findByText('Passkey «Ноутбук» додано')).toBeTruthy();
    expect(calls.find((c) => c.key === 'POST /api/passkeys/begin')?.body).toEqual({ password: 'correct horse battery' });
    expect(prompt.create).toHaveLength(1);
    expect(calls.find((c) => c.key === 'POST /api/passkeys')?.body).toEqual({
      ceremony: 'c1',
      name: 'Ноутбук',
      credential: {
        id: 'AQID',
        rawId: 'AQID',
        type: 'public-key',
        response: { clientDataJSON: 'AQ', attestationObject: 'Ag', transports: ['internal'] },
        clientExtensionResults: {},
      },
    });
  });

  it('says so when the password is wrong, and when the device prompt is closed', async () => {
    fakePasskeyPrompt('NotAllowedError');
    let begin: FakeReply = { status: 401, body: { error: 'wrong_password', message: 'wrong password', attemptsLeft: 4 } };
    fakeApi({ 'GET /api/passkeys': ok({ items: [], here }), 'POST /api/passkeys/begin': () => begin });
    page();

    fireEvent.click(await screen.findByRole('button', { name: /Додати/ }));
    fillAndSubmit('Ноутбук', 'wrong');
    expect(await screen.findByText('Неправильний пароль. Ще 4 спроби.')).toBeTruthy();

    begin = ok(challenge);
    fillAndSubmit('Ноутбук', 'correct horse battery');
    expect(await screen.findByText('Створення passkey скасовано.')).toBeTruthy();
  });

  it('explains why this address cannot have a passkey and offers none', async () => {
    fakePasskeyPrompt();
    fakeApi({ 'GET /api/passkeys': ok({ items: [], here: { host: '192.168.1.20', available: false, reason: 'ip_address' } }) });
    page();

    expect(await screen.findByText(/не до IP-адреси/)).toBeTruthy();
    expect(screen.getByRole<HTMLButtonElement>('button', { name: /Додати/ }).disabled).toBe(true);
  });

  it('removes a passkey after asking', async () => {
    fakePasskeyPrompt();
    const calls = fakeApi({
      'GET /api/passkeys': ok({ items: [iphone], here }),
      'DELETE /api/passkeys': { status: 204 },
    });
    page();

    fireEvent.click(await screen.findByRole('button', { name: 'Видалити «iPhone»' }));
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Видалити' }));

    expect(await screen.findByText('Passkey «iPhone» видалено')).toBeTruthy();
    expect(calls.find((c) => c.key === 'DELETE /api/passkeys')?.body).toEqual({ id: 'k1' });
  });
});

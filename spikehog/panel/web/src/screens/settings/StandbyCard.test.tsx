import { cleanup, fireEvent, render, screen, within } from '@testing-library/preact';
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';

import { fakeApi } from '../../test/fakeApi';
import { fail, ok, standbyPaired, standbyPrimary } from '../../test/fixtures';
import { Toasts } from '../../ui/toast';
import { StandbyCard } from './StandbyCard';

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

const alone = { node: 'nas', primary: null, standbys: [] };

const card = (onCopied = vi.fn()) =>
  render(
    <>
      <StandbyCard onCopied={onCopied} />
      <Toasts />
    </>,
  );

const fillAndSubmit = async (address: string, token: string) => {
  fireEvent.input(await screen.findByLabelText('Адреса основного spikehog'), { target: { value: address } });
  fireEvent.input(screen.getByLabelText('Токен'), { target: { value: token } });
  fireEvent.click(screen.getByRole('button', { name: 'Зробити резервним' }));
};

describe('StandbyCard', () => {
  it('makes this spikehog a standby with the address and token, then shows the primary', async () => {
    let paired = false;
    const onCopied = vi.fn();
    const calls = fakeApi({
      'GET /api/standby': () => ok(paired ? standbyPaired() : alone),
      'POST /api/standby': () => {
        paired = true;

        return ok({ fingerprint: standbyPaired().primary.fingerprint });
      },
    });
    card(onCopied);

    await fillAndSubmit(' 192.168.0.42 ', ' spikehog_abc ');

    expect(await screen.findByText(/Копіює з 192.168.0.42:8443/)).toBeTruthy();
    expect(calls.find((c) => c.key === 'POST /api/standby')?.body).toEqual({ address: '192.168.0.42', token: 'spikehog_abc' });
    expect(onCopied).toHaveBeenCalledOnce();
  });

  it('says why the primary refused, in words the user can act on', async () => {
    fakeApi({ 'GET /api/standby': ok(alone), 'POST /api/standby': fail(502, 'primary_wrong_scope') });
    card();

    await fillAndSubmit('192.168.0.42', 'spikehog_abc');

    expect((await screen.findByRole('alert')).textContent).toContain('доступом «Резервний сервер»');
  });

  it('on a primary, says it has standbys and still offers to become one', async () => {
    fakeApi({ 'GET /api/standby': ok(standbyPrimary()) });
    card();

    expect(await screen.findByText(/його копіюють 1 резервний сервер/)).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Зробити резервним' })).toBeTruthy();
  });

  it('shows a failed sync and a clock that is off', async () => {
    fakeApi({ 'GET /api/standby': ok(standbyPaired({ error: 'sync_version', clockSkewSec: -600 })) });
    card();

    expect(await screen.findByText(/різні версії spikehog — оновіть обидва/)).toBeTruthy();
    expect(screen.getByText(/розходяться на 10 хвилин/)).toBeTruthy();
  });

  it('syncs now on request', async () => {
    const calls = fakeApi({ 'GET /api/standby': ok(standbyPaired()), 'POST /api/standby/sync': { status: 204 } });
    card();

    fireEvent.click(await screen.findByRole('button', { name: 'Синхронізувати зараз' }));

    expect(await screen.findByText('Синхронізовано.')).toBeTruthy();
    expect(calls.some((c) => c.key === 'POST /api/standby/sync')).toBe(true);
  });

  it('unpairs only once it is confirmed', async () => {
    let paired = true;
    const calls = fakeApi({
      'GET /api/standby': () => ok(paired ? standbyPaired() : alone),
      'DELETE /api/standby': () => {
        paired = false;

        return { status: 204 };
      },
    });
    card();

    fireEvent.click(await screen.findByRole('button', { name: 'Від’єднати' }));
    expect(calls.some((c) => c.key === 'DELETE /api/standby')).toBe(false);

    const dialog = await screen.findByRole('dialog', { name: 'Від’єднати від основного?' });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Від’єднати' }));

    expect(await screen.findByRole('button', { name: 'Зробити резервним' })).toBeTruthy();
  });
});

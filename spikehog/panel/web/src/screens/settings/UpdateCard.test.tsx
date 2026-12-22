import { cleanup, fireEvent, render, screen } from '@testing-library/preact';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { fakeApi } from '../../test/fakeApi';
import { ok, updateBody } from '../../test/fixtures';
import { Toasts } from '../../ui/toast';
import { UpdateCard } from './UpdateCard';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

const card = () =>
  render(
    <>
      <UpdateCard />
      <Toasts />
    </>,
  );

const installer = 'curl -fsSL https://raw.githubusercontent.com/appstead/spikehog/main/spikehog/install.sh | sh';

describe('UpdateCard', () => {
  it('installs the new release on a native install with one press, then waits for it', async () => {
    const calls = fakeApi({
      'GET /api/update': ok(updateBody()),
      'POST /api/update': { status: 202, body: updateBody({ pending: true }) },
    });
    card();

    expect(await screen.findByText('Вийшла версія 0.4.0. Встановлено 0.3.0.')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Оновити до 0.4.0' }));

    expect(await screen.findByText(/Оновлення встановлюється/)).toBeTruthy();
    expect(calls.find((c) => c.key === 'POST /api/update')?.body).toEqual({ version: '0.4.0' });
    expect(screen.queryByRole('button', { name: 'Оновити до 0.4.0' })).toBeNull();
  });

  it('shows the installer command where the panel cannot update (the image)', async () => {
    fakeApi({ 'GET /api/update': ok(updateBody({ updater: false })) });
    card();

    expect(await screen.findByText(installer)).toBeTruthy();
    expect(screen.queryByRole('button', { name: /Оновити до/ })).toBeNull();
  });

  it('says a release that did not start was put back', async () => {
    fakeApi({
      'GET /api/update': ok(updateBody({ last: { state: 'rolled_back', version: '0.4.0', from: '0.3.0', reason: 'unhealthy', at: '' } })),
    });
    card();

    expect((await screen.findByRole('alert')).textContent).toContain('Версія 0.4.0 не запустилась, тому spikehog повернув попередню (0.3.0)');
    expect(screen.getByRole('button', { name: 'Оновити до 0.4.0' })).toBeTruthy();
  });

  it('says why a download was not installed', async () => {
    fakeApi({
      'GET /api/update': ok(updateBody({ last: { state: 'failed', version: '0.4.0', from: '0.3.0', reason: 'bad_archive', at: '' } })),
    });
    card();

    expect((await screen.findByRole('alert')).textContent).toContain('не збігся з контрольною сумою');
  });

  it('says so when the newest release runs', async () => {
    fakeApi({ 'GET /api/update': ok(updateBody({ current: '0.4.0', available: false })) });
    card();

    expect(await screen.findByText('Встановлено 0.4.0 — це остання версія.')).toBeTruthy();
  });

  it('turns the daily check off', async () => {
    let off = false;
    const calls = fakeApi({
      'GET /api/update': () => ok(updateBody({ checkOff: off, latest: off ? '' : '0.4.0', available: !off })),
      'GET /api/preferences': () => ok({ hideAddresses: false, httpsOnly: false, hsts: false, updateCheckOff: off }),
      'PUT /api/preferences': (body) => {
        off = (body as { updateCheckOff: boolean }).updateCheckOff;

        return ok(body);
      },
    });
    card();

    fireEvent.click(await screen.findByRole('switch', { name: 'Перевіряти оновлення' }));

    expect(await screen.findByText('Встановлено 0.3.0. Перевірку оновлень вимкнено.')).toBeTruthy();
    expect(calls.find((c) => c.key === 'PUT /api/preferences')?.body).toEqual({
      hideAddresses: false,
      httpsOnly: false,
      hsts: false,
      updateCheckOff: true,
    });
  });

  it('waits for the outcome while the update runs', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    let polls = 0;
    fakeApi({
      'GET /api/update': () => {
        polls += 1;

        return polls === 1 ? ok(updateBody({ pending: true })) : ok(updateBody({ current: '0.4.0', available: false }));
      },
    });
    card();

    expect(await screen.findByText(/Оновлення встановлюється/)).toBeTruthy();
    await vi.advanceTimersByTimeAsync(3000);

    expect(await screen.findByText('Встановлено 0.4.0 — це остання версія.')).toBeTruthy();
  });

  it('gives the installer command when nothing picked the update up', async () => {
    fakeApi({ 'GET /api/update': ok(updateBody({ last: { state: 'failed', version: '0.4.0', reason: 'no_answer', at: '' } })) });
    card();

    const alert = await screen.findByRole('alert');
    expect(alert.textContent).toContain('Служба оновлення на сервері не відповіла');
    expect(alert.textContent).toContain(installer);
  });
});

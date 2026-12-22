import { cleanup, fireEvent, render, screen } from '@testing-library/preact';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { parseAnomalies } from '../api/anomalies';
import { fakeApi } from '../test/fakeApi';
import { anomaliesBody, dgaFinding } from '../test/fixtures';
import { AnomalyList } from './Anomalies';
import { Toasts } from './toast';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const tunnel = { ...dgaFinding, id: 'beef', kind: 'tunnel', domain: 'tunnel-test.com', count: 120, examples: [] };
const flood = { ...dgaFinding, id: 'cafe', kind: 'flood', count: 2400, baseline: 90, examples: [] };

const list = (items: readonly Record<string, unknown>[], muted = 0, onChanged = vi.fn()) => {
  render(
    <>
      <AnomalyList data={parseAnomalies(anomaliesBody(items, muted))} onChanged={onChanged} showDevice />
      <Toasts />
    </>,
  );

  return onChanged;
};

describe('AnomalyList', () => {
  it('says what each kind of finding saw and what it may mean', () => {
    list([dgaFinding, tunnel, flood]);

    expect(screen.getByText('Планшет · Шукає сайти, яких не існує')).toBeTruthy();
    expect(screen.getByText(/64 неіснуючі сайти за 10 хвилин/)).toBeTruthy();
    expect(screen.getByText('qx7kz2mfa9.com · p3jwm4tt2c.net')).toBeTruthy();
    expect(screen.getByText(/120 довгих випадкових імен до tunnel-test\.com/)).toBeTruthy();
    expect(screen.getByText(/2\s400 запитів за 10 хвилин, а зазвичай близько 90/)).toBeTruthy();
    expect(screen.getAllByText('5 хв тому')).toHaveLength(3);
  });

  it('stops showing a kind of finding for its device once the user says it is normal', async () => {
    const calls = fakeApi({ 'DELETE /api/anomalies': { status: 204 } });
    const onChanged = list([dgaFinding]);

    fireEvent.click(screen.getByRole('button', { name: 'Це нормально' }));

    expect(await screen.findByText(/Більше не показуватимемо/)).toBeTruthy();
    expect(calls.find((c) => c.key === 'DELETE /api/anomalies')?.body).toEqual({ id: 'f00d', mute: true });
    expect(onChanged).toHaveBeenCalledOnce();
  });

  it('opens the journal of the device', () => {
    list([dgaFinding]);

    fireEvent.click(screen.getByRole('button', { name: /Журнал пристрою/ }));

    expect(location.pathname).toBe('/journal');
    expect(location.search).toBe('?device=a1b2c3d4e5f6');
  });

  it('opens the journal of the address when no device is known there', () => {
    list([{ ...dgaFinding, device: undefined }]);

    fireEvent.click(screen.getByRole('button', { name: /Журнал пристрою/ }));

    expect(location.search).toBe('?client=192.168.0.131');
  });

  it('shows silenced kinds again on request', async () => {
    const calls = fakeApi({ 'DELETE /api/anomalies/mutes': { status: 204 } });
    list([dgaFinding], 2);

    expect(screen.getByText(/Приглушено: 2/)).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Показувати знову' }));

    expect(await screen.findByText('Знову показуватимемо все.')).toBeTruthy();
    expect(calls.some((c) => c.key === 'DELETE /api/anomalies/mutes')).toBe(true);
  });
});

import { cleanup, fireEvent, render, screen } from '@testing-library/preact';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { fakeApi } from '../test/fakeApi';
import type { FakeReply } from '../test/fakeApi';
import { fail, ok } from '../test/fixtures';
import { Toasts } from '../ui/toast';
import { PauseMenu } from './PauseMenu';
import { statusPollMs } from './protectionStatus';

beforeEach(() => {
  vi.useFakeTimers();
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

/** Lets the fake answers and the renders they cause run, without moving the clock. */
const settle = () => vi.advanceTimersByTimeAsync(0);

const page = () =>
  render(
    <>
      <PauseMenu />
      <Toasts />
    </>,
  );

describe('PauseMenu', () => {
  it('pauses for the chosen time, then shows protection back on once the pause ends on the server', async () => {
    let status: FakeReply = ok({ enabled: true });
    const calls = fakeApi({
      'GET /api/status': () => status,
      'POST /api/pause': () => {
        status = ok({ enabled: false, resumesInSec: 300 });

        return status;
      },
    });
    page();
    await settle();

    fireEvent.click(screen.getByRole('button', { name: /Пауза/ }));
    fireEvent.click(screen.getByRole('menuitem', { name: 'На 5 хвилин' }));
    await settle();

    expect(calls.find((c) => c.key === 'POST /api/pause')?.body).toEqual({ minutes: 5 });
    expect(screen.getByText('Захист на паузі')).toBeTruthy();
    expect(screen.getByText('Захист на паузі на 5 хвилин. Він увімкнеться сам.')).toBeTruthy();

    // the server ends the pause on its own: one poll later the header says so
    status = ok({ enabled: true });
    await vi.advanceTimersByTimeAsync(statusPollMs);

    expect(screen.getByText('Захист активний')).toBeTruthy();
  });

  it('offers every pause length', async () => {
    fakeApi({ 'GET /api/status': ok({ enabled: true }) });
    page();
    await settle();

    fireEvent.click(screen.getByRole('button', { name: /Пауза/ }));

    expect(screen.getAllByRole('menuitem').map((m) => m.textContent)).toEqual([
      'На 5 хвилин', 'На 30 хвилин', 'На 1 годину', 'На 8 годин',
    ]);
  });

  it('resumes a paused protection', async () => {
    const calls = fakeApi({
      'GET /api/status': ok({ enabled: false }),
      'POST /api/resume': ok({ enabled: true }),
    });
    page();
    await settle();

    fireEvent.click(screen.getByRole('button', { name: 'Відновити' }));
    await settle();

    expect(calls.some((c) => c.key === 'POST /api/resume')).toBe(true);
    expect(screen.getByText('Захист активний')).toBeTruthy();
    expect(screen.getByText('Захист знову працює.')).toBeTruthy();
  });

  it('picks up a pause made on another device', async () => {
    let status: FakeReply = ok({ enabled: true });
    fakeApi({ 'GET /api/status': () => status });
    page();
    await settle();
    expect(screen.getByText('Захист активний')).toBeTruthy();

    status = ok({ enabled: false, resumesInSec: 1800 });
    await vi.advanceTimersByTimeAsync(statusPollMs);

    expect(screen.getByText('Захист на паузі')).toBeTruthy();
  });

  it('keeps the control on screen after a failed load and brings it back with the next poll', async () => {
    let status: FakeReply = fail(502, 'blocky_unavailable');
    fakeApi({ 'GET /api/status': () => status });
    page();
    await settle();

    expect(screen.getByText('Стан захисту невідомий')).toBeTruthy();

    status = ok({ enabled: true });
    await vi.advanceTimersByTimeAsync(statusPollMs);

    expect(screen.getByText('Захист активний')).toBeTruthy();
    expect(screen.getByRole('button', { name: /Пауза/ })).toBeTruthy();
  });

  it('asks again on request while the status is unknown', async () => {
    let status: FakeReply = fail(500, 'internal');
    fakeApi({ 'GET /api/status': () => status });
    page();
    await settle();

    status = ok({ enabled: false });
    fireEvent.click(screen.getByRole('button', { name: 'Перевірити' }));
    await settle();

    expect(screen.getByText('Захист на паузі')).toBeTruthy();
  });
});

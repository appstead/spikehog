import { cleanup, fireEvent, render, screen } from '@testing-library/preact';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { fakeApi } from '../test/fakeApi';
import type { FakeReply } from '../test/fakeApi';
import { fail, ok } from '../test/fixtures';
import { Toasts } from '../ui/toast';
import { PauseMenu } from './PauseMenu';
import { ProtectionCard } from './ProtectionCard';

beforeEach(() => {
  vi.useFakeTimers();
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

const settle = () => vi.advanceTimersByTimeAsync(0);

const page = () =>
  render(
    <>
      <ProtectionCard />
      <Toasts />
    </>,
  );

describe('ProtectionCard', () => {
  it('pauses for 5 minutes with the switch and counts the pause down', async () => {
    const calls = fakeApi({
      'GET /api/status': ok({ enabled: true }),
      'POST /api/pause': ok({ enabled: false, resumesInSec: 300 }),
    });
    page();
    await settle();
    expect(screen.getByRole('switch').getAttribute('aria-checked')).toBe('true');

    fireEvent.click(screen.getByRole('switch'));
    await settle();

    expect(calls.find((c) => c.key === 'POST /api/pause')?.body).toEqual({ minutes: 5 });
    expect(screen.getByRole('switch').getAttribute('aria-checked')).toBe('false');
    expect(screen.getByText('Увімкнеться сам через 5:00.')).toBeTruthy();

    await vi.advanceTimersByTimeAsync(10_000);

    expect(screen.getByText('Увімкнеться сам через 4:50.')).toBeTruthy();
  });

  it('resumes with the switch', async () => {
    const calls = fakeApi({
      'GET /api/status': ok({ enabled: false }),
      'POST /api/resume': ok({ enabled: true }),
    });
    page();
    await settle();

    fireEvent.click(screen.getByRole('switch'));
    await settle();

    expect(calls.some((c) => c.key === 'POST /api/resume')).toBe(true);
    expect(screen.getByText('Захист активний')).toBeTruthy();
  });

  it('says the DNS server is down only when the panel says so', async () => {
    fakeApi({ 'GET /api/status': fail(502, 'blocky_unavailable') });
    page();
    await settle();

    expect(screen.getByText('Немає зв’язку з DNS')).toBeTruthy();
  });

  it('blames the connection to the panel, not DNS, when the panel does not answer', async () => {
    vi.stubGlobal('fetch', () => Promise.reject(new TypeError('offline')));
    page();
    await settle();

    expect(screen.queryByText('Немає зв’язку з DNS')).toBeNull();
    expect(screen.getByText('Стан захисту невідомий')).toBeTruthy();
    expect(screen.getByText(/Немає зв’язку з spikehog/)).toBeTruthy();
  });

  it('reports a failed switch in a toast and keeps the status shown', async () => {
    fakeApi({
      'GET /api/status': ok({ enabled: true }),
      'POST /api/pause': fail(502, 'blocky_unavailable'),
    });
    page();
    await settle();

    fireEvent.click(screen.getByRole('switch'));
    await settle();

    expect(screen.getByText(/DNS-сервер spikehog не відповідає\. Панель працює/)).toBeTruthy();
    expect(screen.getByRole('switch').getAttribute('aria-checked')).toBe('true');
  });

  it('shows the same status as the header menu, asked for once', async () => {
    let status: FakeReply = ok({ enabled: true });
    const calls = fakeApi({ 'GET /api/status': () => status });
    render(
      <>
        <ProtectionCard />
        <PauseMenu />
      </>,
    );
    await settle();

    status = ok({ enabled: false });
    await vi.advanceTimersByTimeAsync(15_000);

    expect(screen.getAllByText('Захист на паузі')).toHaveLength(2);
    expect(calls.filter((c) => c.key === 'GET /api/status')).toHaveLength(2);
  });
});

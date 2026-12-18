import { afterEach, describe, expect, it, vi } from 'vitest';

import { restoreBackup } from './backup';
import { ApiError, request, requestTimeoutMs } from './client';

afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

/** A fetch that never answers and ignores its signal, like a phone that has just left the Wi-Fi. */
function hangingFetch(): void {
  vi.stubGlobal('fetch', () => new Promise<Response>(() => undefined));
}

async function codeOf(p: Promise<unknown>): Promise<string> {
  try {
    await p;
  } catch (err) {
    return err instanceof ApiError ? err.code : 'not an ApiError';
  }

  return 'resolved';
}

describe('request', () => {
  it('gives up on a request that never answers and reports no connection', async () => {
    vi.useFakeTimers();
    hangingFetch();

    const code = codeOf(request('GET', '/api/status'));
    await vi.advanceTimersByTimeAsync(requestTimeoutMs);

    expect(await code).toBe('network');
  });

  it('waits the whole timeout before giving up', async () => {
    vi.useFakeTimers();
    hangingFetch();
    let settled = false;

    void request('GET', '/api/status').catch(() => {
      settled = true;
    });
    await vi.advanceTimersByTimeAsync(requestTimeoutMs - 1);

    expect(settled).toBe(false);
  });

  it('aborts the fetch it gave up on', async () => {
    vi.useFakeTimers();
    let signal: AbortSignal | null = null;
    vi.stubGlobal('fetch', (_: string, init: RequestInit) => {
      signal = init.signal ?? null;

      return new Promise<Response>(() => undefined);
    });

    const code = codeOf(request('GET', '/api/status'));
    await vi.advanceTimersByTimeAsync(requestTimeoutMs);

    expect(await code).toBe('network');
    expect(signal).not.toBeNull();
    expect((signal as AbortSignal | null)?.aborted).toBe(true);
  });

  it('gives a backup restore longer than other requests', async () => {
    vi.useFakeTimers();
    hangingFetch();
    let settled = false;

    void restoreBackup({ format: 'spikehog-backup', version: 1 }).catch(() => {
      settled = true;
    });
    await vi.advanceTimersByTimeAsync(requestTimeoutMs);

    expect(settled).toBe(false);
  });
});

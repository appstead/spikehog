import { cleanup, fireEvent, render, screen } from '@testing-library/preact';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { useLoad } from './useLoad';

afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

const settle = () => vi.advanceTimersByTimeAsync(0);

/** Answers come back only when the test settles them, in any order. */
function answers() {
  const pending: { resolve: (v: string) => void; reject: (e: unknown) => void }[] = [];
  const fetcher = () =>
    new Promise<string>((resolve, reject) => {
      pending.push({ resolve, reject });
    });

  return { fetcher, pending };
}

function View({ fetcher, pollMs }: { readonly fetcher: () => Promise<string>; readonly pollMs?: number }) {
  const [state, reload] = useLoad(fetcher, pollMs);

  return (
    <>
      <p>{state.kind === 'ok' ? state.data : state.kind}</p>
      <button type="button" onClick={reload}>
        reload
      </button>
    </>
  );
}

describe('useLoad', () => {
  it('keeps the newest answer when an older request answers last', async () => {
    vi.useFakeTimers();
    const { fetcher, pending } = answers();
    render(<View fetcher={fetcher} />);
    fireEvent.click(screen.getByRole('button', { name: 'reload' }));

    pending[1]?.resolve('new');
    await settle();
    pending[0]?.resolve('old');
    await settle();

    expect(screen.getByText('new')).toBeTruthy();
  });

  it('keeps the data on screen when a quiet poll fails', async () => {
    vi.useFakeTimers();
    const { fetcher, pending } = answers();
    render(<View fetcher={fetcher} pollMs={1000} />);
    pending[0]?.resolve('data');
    await settle();

    await vi.advanceTimersByTimeAsync(1000);
    pending[1]?.reject(new Error('offline'));
    await settle();

    expect(screen.getByText('data')).toBeTruthy();
  });

  it('shows the error when the first load fails', async () => {
    vi.useFakeTimers();
    const { fetcher, pending } = answers();
    render(<View fetcher={fetcher} pollMs={1000} />);

    pending[0]?.reject(new Error('offline'));
    await settle();

    expect(screen.getByText('error')).toBeTruthy();
  });

  it('waits with a poll for the request before it, however slow the server is', async () => {
    vi.useFakeTimers();
    const { fetcher, pending } = answers();
    render(<View fetcher={fetcher} pollMs={1000} />);

    await vi.advanceTimersByTimeAsync(3500);
    expect(pending).toHaveLength(1);

    pending[0]?.resolve('slow');
    await settle();
    expect(screen.getByText('slow')).toBeTruthy();

    await vi.advanceTimersByTimeAsync(1000);
    expect(pending).toHaveLength(2);
  });
});

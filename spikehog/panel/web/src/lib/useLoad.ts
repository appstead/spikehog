import { useCallback, useEffect, useRef, useState } from 'preact/hooks';

export type Load<T> =
  | { readonly kind: 'loading' }
  | { readonly kind: 'ok'; readonly data: T }
  | { readonly kind: 'error'; readonly error: unknown };

/**
 * Loads data when the screen opens and on reload(); a reload keeps the old data on screen until the new
 * arrives, and every pollMs it reloads quietly. An answer to an older request is dropped, as is every
 * answer still on its way when replace() puts data the screen already has (a write's answer) in place.
 */
export function useLoad<T>(fetcher: () => Promise<T>, pollMs?: number): [Load<T>, () => void, (data: T) => void] {
  const [state, setState] = useState<Load<T>>({ kind: 'loading' });
  const seq = useRef(0);
  const fetchRef = useRef(fetcher);
  fetchRef.current = fetcher;

  const reload = useCallback(() => {
    const mine = ++seq.current;
    fetchRef.current().then(
      (data) => {
        if (mine === seq.current) {
          setState({ kind: 'ok', data });
        }
      },
      (error: unknown) => {
        if (mine === seq.current) {
          setState((prev) => (prev.kind === 'ok' && pollMs !== undefined ? prev : { kind: 'error', error }));
        }
      },
    );
  }, [pollMs]);

  useEffect(() => {
    reload();
    if (pollMs === undefined) {
      return undefined;
    }
    const timer = setInterval(reload, pollMs);

    return () => {
      clearInterval(timer);
    };
  }, [reload, pollMs]);

  const replace = useCallback((data: T) => {
    ++seq.current;
    setState({ kind: 'ok', data });
  }, []);

  return [state, reload, replace];
}

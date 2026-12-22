import { useCallback, useEffect, useRef, useState } from 'preact/hooks';

export type Load<T> =
  | { readonly kind: 'loading' }
  | { readonly kind: 'ok'; readonly data: T }
  | { readonly kind: 'error'; readonly error: unknown };

/**
 * Loads data when the screen opens and on reload(); a reload keeps the old data on screen until the new
 * arrives, and every pollMs it reloads quietly. An answer to an older request is dropped, as is every
 * answer still on its way when replace() puts data the screen already has (a write's answer) in place. A
 * poll waits for the request before it: with a slow server each would otherwise drop the other's answer.
 */
export function useLoad<T>(fetcher: () => Promise<T>, pollMs?: number): [Load<T>, () => void, (data: T) => void] {
  const [state, setState] = useState<Load<T>>({ kind: 'loading' });
  const seq = useRef(0);
  const loading = useRef(false);
  const fetchRef = useRef(fetcher);
  fetchRef.current = fetcher;

  const reload = useCallback(() => {
    const mine = ++seq.current;
    loading.current = true;
    fetchRef.current().then(
      (data) => {
        if (mine === seq.current) {
          loading.current = false;
          setState({ kind: 'ok', data });
        }
      },
      (error: unknown) => {
        if (mine === seq.current) {
          loading.current = false;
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
    const timer = setInterval(() => {
      if (!loading.current) {
        reload();
      }
    }, pollMs);

    return () => {
      clearInterval(timer);
    };
  }, [reload, pollMs]);

  const replace = useCallback((data: T) => {
    ++seq.current;
    loading.current = false;
    setState({ kind: 'ok', data });
  }, []);

  return [state, reload, replace];
}

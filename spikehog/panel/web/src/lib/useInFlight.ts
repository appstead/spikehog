import { useCallback, useRef, useState } from 'preact/hooks';

export interface InFlight {
  /** The work for key is still running: its button stays disabled. */
  readonly has: (key: string) => boolean;
  /** Runs work for key unless work for the same key is still running. */
  readonly run: (key: string, work: () => Promise<void>) => Promise<void>;
}

/**
 * Actions in flight, by key (a domain, say). The check is synchronous, so a second click that lands before
 * the disabled button renders sends nothing.
 */
export function useInFlight(): InFlight {
  const keys = useRef(new Set<string>());
  const [, rerender] = useState(0);

  const run = useCallback(async (key: string, work: () => Promise<void>) => {
    if (keys.current.has(key)) {
      return;
    }
    keys.current.add(key);
    rerender((n) => n + 1);
    try {
      await work();
    } finally {
      keys.current.delete(key);
      rerender((n) => n + 1);
    }
  }, []);

  const has = useCallback((key: string) => keys.current.has(key), []);

  return { has, run };
}

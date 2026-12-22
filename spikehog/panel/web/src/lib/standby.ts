import { useEffect, useState } from 'preact/hooks';

import { getStandby } from '../api/standby';
import type { StandbyView } from '../api/standby';
import { t } from '../i18n';

const standbyChanged = 'spikehog:standby';

/**
 * Whether this spikehog is a standby or has standbys, for the banner and the notes on the journal and the
 * report; null until known or when it cannot be read, since those are extras (the Settings card reports errors).
 * With pollMs it reads again that often.
 */
export function useStandby(pollMs?: number): StandbyView | null {
  const [view, setView] = useState<StandbyView | null>(null);

  useEffect(() => {
    let live = true;
    const load = () => {
      getStandby().then(
        (v) => {
          if (live) {
            setView(v);
          }
        },
        () => {
          // nothing to show: the Settings card loads it again and says what failed
        },
      );
    };

    load();
    window.addEventListener(standbyChanged, load);
    const timer = pollMs === undefined ? undefined : setInterval(load, pollMs);

    return () => {
      live = false;
      window.removeEventListener(standbyChanged, load);
      clearInterval(timer);
    };
  }, [pollMs]);

  return view;
}

/** Tells every useStandby to read again: after pairing or unpairing. */
export function announceStandbyChange(): void {
  window.dispatchEvent(new Event(standbyChanged));
}

/** " · this server only, <name>" when there are two spikehogs, each with its own journal; empty otherwise. */
export function nodeSuffix(view: StandbyView | null): string {
  if (view === null || (view.primary === null && view.standbys.length === 0)) {
    return '';
  }

  return t('standby.nodeSuffix', { node: view.node });
}

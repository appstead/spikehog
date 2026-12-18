import { useEffect, useState } from 'preact/hooks';

import { ApiError } from '../api/client';
import { getStatus, statusChanged } from '../api/status';
import type { ProtectionStatus } from '../api/status';

/** How often the status is asked for; a pause made elsewhere, or one that ended, shows up within this time. */
export const statusPollMs = 15_000;

export type StatusState =
  | { readonly kind: 'loading' }
  /** at: when the status arrived, epoch ms, to count a timed pause down from. */
  | { readonly kind: 'ok'; readonly status: ProtectionStatus; readonly at: number }
  | { readonly kind: 'error'; readonly error: unknown };

/*
 * One status for every view of it (the sidebar card and the header menu), so they never disagree. It polls
 * only while something shows it, and forgets the status when the last view goes.
 */
let state: StatusState = { kind: 'loading' };
let seq = 0;
let poll: ReturnType<typeof setInterval> | null = null;
const listeners = new Set<(s: StatusState) => void>();

function publish(next: StatusState): void {
  state = next;
  for (const l of listeners) {
    l(state);
  }
}

/** Shows a status this tab already has (a pause's answer); answers still on their way are dropped. */
export function showStatus(status: ProtectionStatus): void {
  ++seq;
  publish({ kind: 'ok', status, at: Date.now() });
}

/** Asks for the status now; an answer to an older request is dropped. */
export function refreshStatus(): void {
  const mine = ++seq;
  getStatus().then(
    (status) => {
      if (mine === seq) {
        publish({ kind: 'ok', status, at: Date.now() });
      }
    },
    (error: unknown) => {
      // a lost session sends the whole app to login; the status it had stays until then
      if (mine === seq && !(error instanceof ApiError && error.code === 'unauthorized')) {
        publish({ kind: 'error', error });
      }
    },
  );
}

function start(): void {
  refreshStatus();
  poll = setInterval(refreshStatus, statusPollMs);
  addEventListener(statusChanged, refreshStatus);
}

function stop(): void {
  if (poll !== null) {
    clearInterval(poll);
    poll = null;
  }
  removeEventListener(statusChanged, refreshStatus);
  ++seq;
  state = { kind: 'loading' };
}

/** The protection status, kept current: polled, and asked again after this tab pauses or resumes. */
export function useProtectionStatus(): StatusState {
  const [current, setCurrent] = useState(state);

  useEffect(() => {
    listeners.add(setCurrent);
    if (listeners.size === 1) {
      start();
    } else {
      setCurrent(state);
    }

    return () => {
      listeners.delete(setCurrent);
      if (listeners.size === 0) {
        stop();
      }
    };
  }, []);

  return current;
}

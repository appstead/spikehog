import { ChevronDown, Pause, Play, RefreshCw } from 'lucide-preact';
import { useEffect, useRef, useState } from 'preact/hooks';

import { ApiError } from '../api/client';
import { pause, resume } from '../api/status';
import type { ProtectionStatus } from '../api/status';
import { errorText } from '../ui/errors';
import { showToast } from '../ui/toast';
import { refreshStatus, showStatus, useProtectionStatus } from './protectionStatus';

const choices: readonly (readonly [number, string])[] = [
  [5, '5 хвилин'],
  [30, '30 хвилин'],
  [60, '1 годину'],
  [8 * 60, '8 годин'],
];

/** The page header's status pill and pause menu; the sidebar card shows the same status. */
export function PauseMenu() {
  const state = useProtectionStatus();
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const root = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) {
      return undefined;
    }
    const close = (e: Event) => {
      if (e instanceof KeyboardEvent ? e.key === 'Escape' : !root.current?.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    addEventListener('keydown', close);
    addEventListener('mousedown', close);

    return () => {
      removeEventListener('keydown', close);
      removeEventListener('mousedown', close);
    };
  }, [open]);

  const run = async (action: () => Promise<ProtectionStatus>, done: string) => {
    setOpen(false);
    setBusy(true);
    try {
      showStatus(await action());
      showToast({ tone: 'info', text: done });
    } catch (err) {
      // a lost session already sends the app to login, which says so itself
      if (!(err instanceof ApiError && err.code === 'unauthorized')) {
        showToast({ tone: 'error', text: errorText(err) });
      }
    } finally {
      setBusy(false);
    }
  };

  // on a phone this is the only view of the status, so an unknown one still shows, with a way to ask again
  if (state.kind === 'loading') {
    return (
      <div class="pause-menu" aria-busy="true">
        <span class="status-pill status-pill-idle">Перевіряємо захист…</span>
      </div>
    );
  }

  if (state.kind === 'error') {
    return (
      <div class="pause-menu">
        <span class="status-pill status-pill-idle" title={errorText(state.error)}>
          Стан захисту невідомий
        </span>
        <button type="button" class="button button-secondary" onClick={refreshStatus}>
          <RefreshCw size={16} aria-hidden="true" />
          Перевірити
        </button>
      </div>
    );
  }

  const { status } = state;

  if (!status.enabled) {
    return (
      <div class="pause-menu">
        <span class="status-pill status-pill-paused">Захист на паузі</span>
        <button type="button" class="button button-secondary" disabled={busy} onClick={() => void run(resume, 'Захист знову працює.')}>
          <Play size={16} aria-hidden="true" />
          Відновити
        </button>
      </div>
    );
  }

  return (
    <div class="pause-menu" ref={root}>
      <span class="status-pill status-pill-on">Захист активний</span>
      <button
        type="button"
        class="button button-secondary"
        aria-haspopup="menu"
        aria-expanded={open}
        disabled={busy}
        onClick={() => {
          setOpen(!open);
        }}
      >
        <Pause size={16} aria-hidden="true" />
        Пауза
        <ChevronDown size={16} aria-hidden="true" />
      </button>
      {open && (
        <ul class="menu" role="menu" aria-label="Поставити захист на паузу">
          {choices.map(([minutes, label]) => (
            <li key={minutes} role="none">
              <button
                type="button"
                role="menuitem"
                onClick={() => void run(() => pause(minutes), `Захист на паузі на ${label}. Він увімкнеться сам.`)}
              >
                На {label}
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

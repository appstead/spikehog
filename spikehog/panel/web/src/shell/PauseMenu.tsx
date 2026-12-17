import { ChevronDown, Pause, Play } from 'lucide-preact';
import { useEffect, useRef, useState } from 'preact/hooks';

import { getStatus, pause, resume, statusChanged } from '../api/status';
import type { ProtectionStatus } from '../api/status';
import { errorText } from '../ui/errors';
import { showToast } from '../ui/toast';

const choices: readonly (readonly [number, string])[] = [
  [5, '5 хвилин'],
  [30, '30 хвилин'],
  [60, '1 годину'],
  [8 * 60, '8 годин'],
];

/** The page header's status pill and pause menu; the sidebar card shows the same status. */
export function PauseMenu() {
  const [status, setStatus] = useState<ProtectionStatus | null>(null);
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const root = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const load = () => {
      getStatus().then(setStatus, () => {
        setStatus(null);
      });
    };
    load();
    addEventListener(statusChanged, load);

    return () => {
      removeEventListener(statusChanged, load);
    };
  }, []);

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
      setStatus(await action());
      showToast({ tone: 'info', text: done });
    } catch (err) {
      showToast({ tone: 'error', text: errorText(err) });
    } finally {
      setBusy(false);
    }
  };

  if (status === null) {
    return null;
  }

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

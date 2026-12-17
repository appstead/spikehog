import { ShieldAlert, ShieldCheck, ShieldOff } from 'lucide-preact';
import { useCallback, useEffect, useState } from 'preact/hooks';

import { ApiError } from '../api/client';
import { getStatus, pause, resume, statusChanged } from '../api/status';
import type { ProtectionStatus } from '../api/status';
import { clock } from '../lib/plural';

/** How often the card asks for the status; a pause made elsewhere shows up within this time. */
const pollMs = 15_000;
/** The switch pauses for this long; longer pauses come from the overview's pause menu. */
const switchPauseMinutes = 5;

type State =
  | { readonly kind: 'loading' }
  | { readonly kind: 'ok'; readonly status: ProtectionStatus; readonly at: number }
  | { readonly kind: 'unavailable' };

export function ProtectionCard() {
  const [state, setState] = useState<State>({ kind: 'loading' });
  const [busy, setBusy] = useState(false);
  const [now, setNow] = useState(() => Date.now());

  const show = useCallback((status: ProtectionStatus) => {
    setState({ kind: 'ok', status, at: Date.now() });
  }, []);

  const refresh = useCallback(async () => {
    try {
      show(await getStatus());
    } catch (err) {
      if (err instanceof ApiError && err.code !== 'unauthorized') {
        setState({ kind: 'unavailable' });
      }
    }
  }, [show]);

  useEffect(() => {
    void refresh();
    const poll = setInterval(() => void refresh(), pollMs);
    const tick = setInterval(() => {
      setNow(Date.now());
    }, 1000);
    const changed = () => void refresh();
    addEventListener(statusChanged, changed);

    return () => {
      clearInterval(poll);
      clearInterval(tick);
      removeEventListener(statusChanged, changed);
    };
  }, [refresh]);

  const toggle = async () => {
    if (state.kind !== 'ok' || busy) {
      return;
    }
    setBusy(true);
    try {
      show(state.status.enabled ? await pause(switchPauseMinutes) : await resume());
    } catch {
      setState({ kind: 'unavailable' });
    } finally {
      setBusy(false);
    }
  };

  if (state.kind === 'loading') {
    return <div class="protection protection-loading" aria-busy="true" />;
  }

  if (state.kind === 'unavailable') {
    return (
      <div class="protection protection-down" role="status">
        <div class="protection-row">
          <ShieldAlert size={18} aria-hidden="true" />
          <strong>Немає зв’язку з DNS</strong>
        </div>
        <p>DNS-сервер spikehog не відповідає. Якщо він вимкнений, сайти в мережі не відкриватимуться.</p>
      </div>
    );
  }

  const { status, at } = state;
  const left = status.resumesInSec === null ? null : status.resumesInSec - (now - at) / 1000;

  return (
    <div class={status.enabled ? 'protection protection-on' : 'protection protection-paused'} role="status">
      <div class="protection-row">
        {status.enabled ? <ShieldCheck size={18} aria-hidden="true" /> : <ShieldOff size={18} aria-hidden="true" />}
        <strong>{status.enabled ? 'Захист активний' : 'Захист на паузі'}</strong>
        <button
          type="button"
          role="switch"
          class="switch"
          aria-checked={status.enabled}
          aria-label={status.enabled ? `Поставити захист на паузу на ${String(switchPauseMinutes)} хвилин` : 'Відновити захист'}
          disabled={busy}
          onClick={() => void toggle()}
        >
          <span class="switch-thumb" />
        </button>
      </div>
      <p>
        {status.enabled
          ? 'Реклама, трекери й загрози блокуються на всіх пристроях.'
          : left !== null && left > 0
            ? `Увімкнеться сам через ${clock(left)}.`
            : 'Реклама й загрози зараз не блокуються.'}
      </p>
    </div>
  );
}

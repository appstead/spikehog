import { ShieldAlert, ShieldCheck, ShieldOff, ShieldQuestionMark } from 'lucide-preact';
import { useEffect, useState } from 'preact/hooks';

import { ApiError } from '../api/client';
import { pause, resume } from '../api/status';
import { clock } from '../lib/plural';
import { errorText } from '../ui/errors';
import { showToast } from '../ui/toast';
import { showStatus, useProtectionStatus } from './protectionStatus';

/** The switch pauses for this long; longer pauses come from the overview's pause menu. */
const switchPauseMinutes = 5;

export function ProtectionCard() {
  const state = useProtectionStatus();
  const [busy, setBusy] = useState(false);
  const [now, setNow] = useState(() => Date.now());

  useEffect(() => {
    const tick = setInterval(() => {
      setNow(Date.now());
    }, 1000);

    return () => {
      clearInterval(tick);
    };
  }, []);

  const toggle = async () => {
    if (state.kind !== 'ok' || busy) {
      return;
    }
    setBusy(true);
    try {
      showStatus(state.status.enabled ? await pause(switchPauseMinutes) : await resume());
    } catch (err) {
      // a lost session already sends the app to login, which says so itself
      if (!(err instanceof ApiError && err.code === 'unauthorized')) {
        showToast({ tone: 'error', text: errorText(err) });
      }
    } finally {
      setBusy(false);
    }
  };

  if (state.kind === 'loading') {
    return <div class="protection protection-loading" aria-busy="true" />;
  }

  if (state.kind === 'error') {
    return state.error instanceof ApiError && state.error.code === 'blocky_unavailable' ? (
      <div class="protection protection-down" role="status">
        <div class="protection-row">
          <ShieldAlert size={18} aria-hidden="true" />
          <strong>Немає зв’язку з DNS</strong>
        </div>
        <p>DNS-сервер spikehog не відповідає. Якщо він вимкнений, сайти в мережі не відкриватимуться.</p>
      </div>
    ) : (
      <div class="protection protection-unknown" role="status">
        <div class="protection-row">
          <ShieldQuestionMark size={18} aria-hidden="true" />
          <strong>Стан захисту невідомий</strong>
        </div>
        <p>{errorText(state.error)}</p>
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

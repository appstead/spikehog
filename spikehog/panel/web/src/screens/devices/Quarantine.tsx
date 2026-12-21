import { useState } from 'preact/hooks';

import { setQuarantine, updateDevice } from '../../api/devices';
import type { Device, QuarantineMode } from '../../api/devices';
import { Badge } from '../../ui/Badge';
import { deviceTitle } from '../../ui/DeviceIcon';
import { errorText } from '../../ui/errors';
import { Segmented } from '../../ui/Segmented';
import { showToast } from '../../ui/toast';

const modeHints: Readonly<Record<QuarantineMode, string>> = {
  '': 'Новий пристрій одразу отримує те саме, що й решта мережі.',
  filter: 'Новий пристрій, поки ви його не дозволите, отримує фільтр дитячого профілю: реклама, загрози, 18+, обхід DNS.',
  block: 'Новий пристрій не отримує інтернету, поки ви його не дозволите. Пристрої, які вже є в списку, вважаються своїми.',
};

/** Devices → what a device the user has not approved gets. */
export function QuarantineBar({ mode, onSaved }: { readonly mode: QuarantineMode; readonly onSaved: () => void }) {
  const [busy, setBusy] = useState(false);

  const change = async (next: QuarantineMode) => {
    if (busy || next === mode) {
      return;
    }
    setBusy(true);
    try {
      const applied = await setQuarantine(next);
      showToast({
        tone: 'success',
        text: applied ? (next === '' ? 'Карантин вимкнено.' : 'Карантин увімкнено.') : 'Збережено. Застосується, щойно spikehog відповість.',
      });
      onSaved();
    } catch (err) {
      showToast({ tone: 'error', text: errorText(err) });
    } finally {
      setBusy(false);
    }
  };

  return (
    <section class="quarantine-bar" aria-label="Карантин для нових пристроїв">
      <strong>Нові пристрої</strong>
      <Segmented
        label="Що отримує новий пристрій"
        value={mode}
        options={[
          { value: '', label: 'Пускати' },
          { value: 'filter', label: 'Карантин: фільтр' },
          { value: 'block', label: 'Карантин: без інтернету' },
        ]}
        onChange={(v) => void change(v)}
      />
      <p class="muted">{modeHints[mode]}</p>
    </section>
  );
}

/** Lets a quarantined device out; resolves to true on success. */
export async function approve(d: Device): Promise<boolean> {
  try {
    const res = await updateDevice(d.id, { approve: true });
    showToast({
      tone: 'success',
      text: res.applied ? `«${deviceTitle(d)}» дозволено.` : 'Збережено. Застосується, щойно spikehog відповість.',
    });

    return true;
  } catch (err) {
    showToast({ tone: 'error', text: errorText(err) });

    return false;
  }
}

/** A device card's line while the device waits for approval. */
export function QuarantineRow({ device, onSaved }: { readonly device: Device; readonly onSaved: () => void }) {
  const [busy, setBusy] = useState(false);

  return (
    <div class="device-quarantine">
      <Badge tone="warning">Карантин</Badge>
      <span class="muted">Чекає, поки ви його дозволите або дасте назву.</span>
      <button
        type="button"
        class="button button-secondary button-small"
        disabled={busy}
        aria-label={`Дозволити «${deviceTitle(device)}» (${device.ip})`}
        onClick={() => {
          setBusy(true);
          void approve(device).then((ok) => {
            setBusy(false);
            if (ok) {
              onSaved();
            }
          });
        }}
      >
        Дозволити
      </button>
    </div>
  );
}

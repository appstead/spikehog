import { useState } from 'preact/hooks';

import { setQuarantine, updateDevice } from '../../api/devices';
import type { Device, QuarantineMode } from '../../api/devices';
import { t } from '../../i18n';
import type { Key } from '../../i18n';
import { Badge } from '../../ui/Badge';
import { deviceTitle } from '../../ui/DeviceIcon';
import { errorText } from '../../ui/errors';
import { Segmented } from '../../ui/Segmented';
import { showToast } from '../../ui/toast';

const modeHints: Readonly<Record<QuarantineMode, Key>> = {
  '': 'quarantine.offHint',
  filter: 'quarantine.filterHint',
  block: 'quarantine.blockHint',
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
        text: applied ? (next === '' ? t('quarantine.off') : t('quarantine.on')) : t('devices.pending'),
      });
      onSaved();
    } catch (err) {
      showToast({ tone: 'error', text: errorText(err) });
    } finally {
      setBusy(false);
    }
  };

  return (
    <section class="quarantine-bar" aria-label={t('quarantine.bar')}>
      <strong>{t('quarantine.newDevices')}</strong>
      <Segmented
        label={t('quarantine.mode')}
        value={mode}
        options={[
          { value: '', label: t('quarantine.letIn') },
          { value: 'filter', label: t('quarantine.filter') },
          { value: 'block', label: t('quarantine.block') },
        ]}
        onChange={(v) => void change(v)}
      />
      <p class="muted">{t(modeHints[mode])}</p>
    </section>
  );
}

/** Lets a quarantined device out; resolves to true on success. */
export async function approve(d: Device): Promise<boolean> {
  try {
    const res = await updateDevice(d.id, { approve: true });
    showToast({
      tone: 'success',
      text: res.applied ? t('quarantine.approved', { name: deviceTitle(d) }) : t('devices.pending'),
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
      <Badge tone="warning">{t('quarantine.badge')}</Badge>
      <span class="muted">{t('quarantine.waiting')}</span>
      <button
        type="button"
        class="button button-secondary button-small"
        disabled={busy}
        aria-label={t('quarantine.approve', { name: deviceTitle(device), ip: device.ip })}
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
        {t('devices.allow')}
      </button>
    </div>
  );
}

import { ChevronDown, Pause } from 'lucide-preact';
import { useState } from 'preact/hooks';

import { pauseKind, pauseMinutes, updateDevice } from '../../api/devices';
import type { Device, DeviceKind } from '../../api/devices';
import { t } from '../../i18n';
import { clockTime } from '../../lib/format';
import { Alert } from '../../ui/Alert';
import { ConfirmDialog } from '../../ui/ConfirmDialog';
import { Dialog } from '../../ui/Dialog';
import { deviceTitle, kindTitle } from '../../ui/DeviceIcon';
import { errorText } from '../../ui/errors';
import { showToast } from '../../ui/toast';

/** "15 хв", "1 год". */
export function pauseLabel(minutes: number): string {
  return minutes < 60 ? t('devicePause.minutes', { n: minutes }) : t('devicePause.hours', { n: minutes / 60 });
}

/** What pausing d would cut off besides d itself; null when nothing, so one click is enough. */
function pauseRisk(d: Device, you: boolean): string | null {
  switch (d.role) {
    case 'router':
      return t('devicePause.riskRouter');
    case 'spikehog':
      return t('devicePause.riskSpikehog');
    case null:
      return you ? t('devicePause.riskYou') : null;
    default: {
      const never: never = d.role;

      return never;
    }
  }
}

type RowProps = {
  readonly device: Device;
  /** The device this browser runs on. */
  readonly you: boolean;
  readonly onSaved: () => void;
};

/** A device's pause on its card: the lengths to pick, or the pause and its end. */
export function DevicePauseRow({ device: d, you, onSaved }: RowProps) {
  const [busy, setBusy] = useState(false);
  const [asking, setAsking] = useState<number | null>(null);
  const title = deviceTitle(d);
  const paused = d.override?.mode === 'blocked' ? d.override : null;
  const risk = pauseRisk(d, you);

  const send = async (minutes: number | null) => {
    setBusy(true);
    try {
      const res = await updateDevice(d.id, { override: minutes === null ? { mode: null } : { mode: 'blocked', minutes } });
      const done = minutes === null ? t('devicePause.resumed', { name: title }) : t('devicePause.done', { name: title, length: pauseLabel(minutes) });
      showToast({ tone: 'success', text: res.applied ? done : t('devices.pending') });
      onSaved();
    } catch (err) {
      showToast({ tone: 'error', text: errorText(err) });
    } finally {
      setBusy(false);
      setAsking(null);
    }
  };

  if (paused !== null) {
    return (
      <div class="device-schedule device-schedule-blocked">
        <span class="device-schedule-status">
          <Pause size={14} aria-hidden="true" />
          {t('devicePause.until', { time: clockTime(paused.until, Date.now()) })}
        </span>
        <span class="device-schedule-actions">
          <button type="button" class="button button-ghost button-small" disabled={busy} onClick={() => void send(null)}>
            {t('devicePause.resume')}
          </button>
        </span>
      </div>
    );
  }

  return (
    <div class="device-schedule">
      <span class="device-schedule-status">
        <Pause size={14} aria-hidden="true" />
        {t('devicePause.label')}
      </span>
      <span class="device-schedule-actions" role="group" aria-label={t('devicePause.for', { name: title, ip: d.ip })}>
        {pauseMinutes.map((m) => (
          <button
            key={m}
            type="button"
            class="button button-ghost button-small"
            disabled={busy}
            onClick={() => {
              if (risk === null) {
                void send(m);
              } else {
                setAsking(m);
              }
            }}
          >
            {pauseLabel(m)}
          </button>
        ))}
      </span>
      {asking !== null && risk !== null && (
        <ConfirmDialog
          icon={<Pause size={20} />}
          title={t('devicePause.confirm', { name: title, length: pauseLabel(asking) })}
          confirmLabel={t('devicePause.confirmLabel')}
          busy={busy}
          onConfirm={() => void send(asking)}
          onCancel={() => {
            setAsking(null);
          }}
        >
          {risk}
        </ConfirmDialog>
      )}
    </div>
  );
}

type GroupProps = {
  readonly devices: readonly Device[];
  readonly you: string | null;
  readonly onSaved: () => void;
};

/** "Dinner, all phones offline": pauses every device of a kind but the router and spikehog's machine. */
export function GroupPause({ devices, you, onSaved }: GroupProps) {
  const kinds = [...new Set(devices.flatMap((d) => (d.kind === null ? [] : [d.kind])))];
  const [open, setOpen] = useState(false);
  const [kind, setKind] = useState<DeviceKind | null>(null);
  const [busy, setBusy] = useState(false);

  if (kinds.length === 0) {
    return null;
  }

  const chosen = kind !== null && kinds.includes(kind) ? kind : (kinds[0] ?? 'phone');
  const ofKind = devices.filter((d) => d.kind === chosen);
  const targets = ofKind.filter((d) => d.role === null);
  const left = ofKind.length - targets.length;
  const paused = ofKind.filter((d) => d.override?.mode === 'blocked').length;

  const run = async (minutes: number) => {
    setBusy(true);
    try {
      const res = await pauseKind(chosen, minutes);
      const done =
        minutes === 0
          ? t('devicePause.groupResumed', { count: res.devices, n: res.devices })
          : t('devicePause.groupDone', { count: res.devices, n: res.devices, length: pauseLabel(minutes) });
      showToast({ tone: 'success', text: res.applied ? done : t('devices.pending') });
      setOpen(false);
      onSaved();
    } catch (err) {
      showToast({ tone: 'error', text: errorText(err) });
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
      <button
        type="button"
        class="button button-secondary button-small"
        onClick={() => {
          setOpen(true);
        }}
      >
        <Pause size={14} aria-hidden="true" />
        {t('devicePause.group')}
      </button>
      {open && (
        <Dialog
          icon={<Pause size={20} />}
          tone="brand"
          title={t('devicePause.groupTitle')}
          text={t('devicePause.groupText')}
          busy={busy}
          onClose={() => {
            setOpen(false);
          }}
        >
          <div class="group-pause">
            <label class="field-label" for="group-pause-kind">
              {t('devices.kind')}
            </label>
            <div class="select">
              <select
                id="group-pause-kind"
                value={chosen}
                disabled={busy}
                onChange={(e) => {
                  setKind(kinds.find((k) => k === e.currentTarget.value) ?? null);
                }}
              >
                {kinds.map((k) => (
                  <option key={k} value={k}>
                    {kindTitle(k)}
                  </option>
                ))}
              </select>
              <ChevronDown size={16} aria-hidden="true" />
            </div>
            <p class="muted">
              {targets.length === 0
                ? t('devicePause.groupNone')
                : t('devicePause.groupWho', { count: targets.length, n: targets.length, names: targets.map(deviceTitle).join(', ') })}
            </p>
            {left > 0 && <p class="muted">{t('devicePause.groupLeft', { count: left, n: left })}</p>}
            {targets.some((d) => d.id === you) && <Alert tone="info">{t('devicePause.riskYou')}</Alert>}
            <div class="setting-buttons" role="group" aria-label={t('devicePause.groupLength')}>
              {pauseMinutes.map((m) => (
                <button
                  key={m}
                  type="button"
                  class="button button-primary button-small"
                  disabled={busy || targets.length === 0}
                  onClick={() => void run(m)}
                >
                  {pauseLabel(m)}
                </button>
              ))}
            </div>
            <div class="dialog-actions">
              {paused > 0 && (
                <button type="button" class="button button-secondary" disabled={busy} onClick={() => void run(0)}>
                  {t('devicePause.groupResume', { count: paused, n: paused })}
                </button>
              )}
              <button
                type="button"
                class="button button-ghost"
                disabled={busy}
                onClick={() => {
                  setOpen(false);
                }}
              >
                {t('common.cancel')}
              </button>
            </div>
          </div>
        </Dialog>
      )}
    </>
  );
}

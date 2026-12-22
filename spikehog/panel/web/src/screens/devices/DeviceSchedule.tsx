import { Clock, Plus, Trash2 } from 'lucide-preact';
import { useState } from 'preact/hooks';

import { ApiError } from '../../api/client';
import { maxAllow, maxWindows, updateDevice, weekDays } from '../../api/devices';
import type { Device, DeviceChange, DeviceList, ScheduleWindow, WeekDay } from '../../api/devices';
import { t } from '../../i18n';
import type { Key } from '../../i18n';
import { clockTime } from '../../lib/format';
import { DeviceIcon, deviceTitle } from '../../ui/DeviceIcon';
import { errorText } from '../../ui/errors';
import { showToast } from '../../ui/toast';

/** How long "pause" and "more time" last, in minutes. */
export const overrideMinutes = 30;

const dayLabels: Readonly<Record<WeekDay, Key>> = {
  mon: 'day.mon', tue: 'day.tue', wed: 'day.wed', thu: 'day.thu', fri: 'day.fri', sat: 'day.sat', sun: 'day.sun',
};

/** A new window: school nights. */
const schoolNights: ScheduleWindow = { days: ['mon', 'tue', 'wed', 'thu', 'sun'], from: '22:00', to: '07:00' };

/** What a kids device gets now, in words; null when it has no timetable. */
export function modeText(d: Device, now: number): string | null {
  const until = d.modeUntil === null ? '' : t('schedule.until', { time: clockTime(d.modeUntil, now) });

  switch (d.mode) {
    case null:
      return null;
    case 'blocked':
      return d.override === null ? t('schedule.blocked', { until }) : t('schedule.paused', { until });
    case 'kids':
      if (d.override !== null) {
        return t('schedule.extra', { until });
      }

      return d.modeUntil === null ? t('schedule.free') : t('schedule.open', { until });
  }
}

async function send(d: Device, change: DeviceChange, done: string): Promise<boolean> {
  try {
    const res = await updateDevice(d.id, change);
    showToast({ tone: 'success', text: res.applied ? done : t('devices.pending') });

    return true;
  } catch (err) {
    showToast({ tone: 'error', text: err instanceof ApiError && err.code === 'bad_schedule' ? t('schedule.bad') : errorText(err) });

    return false;
  }
}

type ScheduleProps = {
  readonly device: Device;
  readonly clock: DeviceList['clock'];
  readonly onSaved: () => void;
};

/** The timetable of a kids device on its card: what it gets now, a pause or more time, and the editor. */
export function DeviceScheduleRow({ device: d, clock, onSaved }: ScheduleProps) {
  const [editing, setEditing] = useState(false);
  const [busy, setBusy] = useState(false);
  const title = deviceTitle(d);

  const override = async (change: DeviceChange, done: string) => {
    setBusy(true);
    if (await send(d, change, done)) {
      onSaved();
    }
    setBusy(false);
  };

  if (editing) {
    return (
      <ScheduleEditor
        device={d}
        clock={clock}
        onDone={(saved) => {
          setEditing(false);
          if (saved) {
            onSaved();
          }
        }}
      />
    );
  }

  const status = modeText(d, Date.now());

  return (
    <div class={d.mode === 'blocked' ? 'device-schedule device-schedule-blocked' : 'device-schedule'}>
      <span class="device-schedule-status">
        <Clock size={14} aria-hidden="true" />
        {status ?? t('schedule.none')}
      </span>
      <span class="device-schedule-actions">
        {d.override !== null ? (
          <button
            type="button"
            class="button button-ghost button-small"
            disabled={busy}
            onClick={() => void override({ override: { mode: null } }, t('schedule.back', { name: title }))}
          >
            {t('schedule.cancel')}
          </button>
        ) : d.mode === 'blocked' ? (
          <button
            type="button"
            class="button button-ghost button-small"
            disabled={busy}
            onClick={() =>
              void override({ override: { mode: 'kids', minutes: overrideMinutes } }, t('schedule.moreDone', { name: title, minutes: overrideMinutes }))
            }
          >
            {t('schedule.more', { minutes: overrideMinutes })}
          </button>
        ) : (
          <button
            type="button"
            class="button button-ghost button-small"
            disabled={busy}
            onClick={() =>
              void override(
                { override: { mode: 'blocked', minutes: overrideMinutes } },
                t('schedule.pauseDone', { name: title, minutes: overrideMinutes }),
              )
            }
          >
            {t('schedule.pause', { minutes: overrideMinutes })}
          </button>
        )}
        <button
          type="button"
          class="button button-ghost button-small"
          aria-label={t('schedule.for', { name: title, ip: d.ip })}
          onClick={() => {
            setEditing(true);
          }}
        >
          {t('schedule.title')}
        </button>
      </span>
    </div>
  );
}

/** Domains typed one per line, or separated by commas or spaces. */
function splitDomains(text: string): string[] {
  return text.split(/[\s,]+/).filter((s) => s !== '');
}

type EditorProps = {
  readonly device: Device;
  readonly clock: DeviceList['clock'];
  readonly onDone: (saved: boolean) => void;
};

function ScheduleEditor({ device: d, clock, onDone }: EditorProps) {
  const [windows, setWindows] = useState<readonly ScheduleWindow[]>(d.schedule?.blocked ?? []);
  const [allow, setAllow] = useState((d.schedule?.allow ?? []).join('\n'));
  const [busy, setBusy] = useState(false);
  const domains = splitDomains(allow);
  const incomplete = windows.some((w) => w.days.length === 0 || w.from === '' || w.to === '');

  const change = (i: number, w: ScheduleWindow) => {
    setWindows(windows.map((old, j) => (j === i ? w : old)));
  };

  const submit = async (e: Event) => {
    e.preventDefault();
    setBusy(true);
    const ok = await send(d, { schedule: { blocked: windows, allow: domains } }, t('schedule.saved', { name: deviceTitle(d) }));
    setBusy(false);
    if (ok) {
      onDone(true);
    }
  };

  return (
    <form class="schedule-editor" onSubmit={(e) => void submit(e)}>
      <div class="schedule-editor-head">
        <DeviceIcon kind={d.kind} size={18} />
        <strong>{t('schedule.offline')}</strong>
        <span class="muted">
          {t('schedule.serverTime', { time: clock.time, zone: clock.zone })}
        </span>
      </div>

      {windows.length === 0 && <p class="muted">{t('schedule.noWindows')}</p>}

      {windows.map((w, i) => (
        <fieldset key={i} class="schedule-window">
          <legend class="sr-only">{t('schedule.window', { n: i + 1 })}</legend>
          <div class="schedule-days" role="group" aria-label={t('schedule.days', { n: i + 1 })}>
            {weekDays.map((day) => {
              const on = w.days.includes(day);

              return (
                <button
                  key={day}
                  type="button"
                  class={on ? 'day-toggle day-toggle-on' : 'day-toggle'}
                  aria-pressed={on}
                  onClick={() => {
                    change(i, { ...w, days: on ? w.days.filter((x) => x !== day) : weekDays.filter((x) => x === day || w.days.includes(x)) });
                  }}
                >
                  {t(dayLabels[day])}
                </button>
              );
            })}
          </div>
          <div class="schedule-times">
            <label class="input input-time">
              <span class="sr-only">{t('schedule.start', { n: i + 1 })}</span>
              <input
                type="time"
                required
                value={w.from}
                onInput={(e) => {
                  change(i, { ...w, from: e.currentTarget.value });
                }}
              />
            </label>
            <span aria-hidden="true">–</span>
            <label class="input input-time">
              <span class="sr-only">{t('schedule.end', { n: i + 1 })}</span>
              <input
                type="time"
                required
                value={w.to}
                onInput={(e) => {
                  change(i, { ...w, to: e.currentTarget.value });
                }}
              />
            </label>
            <button
              type="button"
              class="icon-button"
              aria-label={t('schedule.remove', { n: i + 1 })}
              onClick={() => {
                setWindows(windows.filter((_, j) => j !== i));
              }}
            >
              <Trash2 size={16} />
            </button>
          </div>
        </fieldset>
      ))}

      {windows.length < maxWindows && (
        <button
          type="button"
          class="link-button"
          onClick={() => {
            setWindows([...windows, schoolNights]);
          }}
        >
          <Plus size={16} aria-hidden="true" />
          {t('schedule.add')}
        </button>
      )}

      <div class="field">
        <label class="field-label" for={`allow-${d.id}`}>
          {t('schedule.allow')}
        </label>
        <textarea
          id={`allow-${d.id}`}
          class="textarea"
          rows={3}
          placeholder={'school.example\n*.classroom.example'}
          value={allow}
          onInput={(e) => {
            setAllow(e.currentTarget.value);
          }}
        />
        <span class="field-hint">
          {t('schedule.allowHint', { max: maxAllow })}
        </span>
      </div>

      <div class="device-edit-actions">
        <button type="submit" class="button button-primary button-small" disabled={busy || incomplete || domains.length > maxAllow}>
          {t('schedule.save')}
        </button>
        <button
          type="button"
          class="button button-ghost button-small"
          onClick={() => {
            onDone(false);
          }}
        >
          {t('schedule.cancel')}
        </button>
      </div>
    </form>
  );
}

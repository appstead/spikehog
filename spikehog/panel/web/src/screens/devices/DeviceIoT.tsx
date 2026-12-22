import { ListChecks } from 'lucide-preact';
import { useEffect, useRef, useState } from 'preact/hooks';

import { ApiError } from '../../api/client';
import { getLearned, maxIoTAllow, updateDevice } from '../../api/devices';
import type { Device, DeviceChange } from '../../api/devices';
import { t } from '../../i18n';
import { num, shortDate } from '../../lib/format';
import { deviceTitle } from '../../ui/DeviceIcon';
import { Dialog } from '../../ui/Dialog';
import { errorText } from '../../ui/errors';
import { showToast } from '../../ui/toast';

type Props = { readonly device: Device; readonly onSaved: () => void };

/** An iot device's card line: learning its list, or how many domains it may reach. */
export function DeviceIoTRow({ device: d, onSaved }: Props) {
  const [editing, setEditing] = useState(false);
  const [busy, setBusy] = useState(false);

  const change = async (c: DeviceChange, done: string) => {
    setBusy(true);
    try {
      const res = await updateDevice(d.id, c);
      showToast({ tone: 'success', text: res.applied ? done : t('devices.pending') });
      onSaved();

      return true;
    } catch (err) {
      showToast({ tone: 'error', text: iotErrorText(err) });

      return false;
    } finally {
      setBusy(false);
    }
  };

  const n = d.iotAllow.length;

  return (
    <div class="device-iot">
      {d.learnSince === null ? (
        <span>
          {n === 0 ? t('iot.empty') : t('iot.allowed', { count: n, n: num(n) })}
        </span>
      ) : (
        <span>
          {t('iot.learning', { since: shortDate(d.learnSince), until: shortDate(d.learnSince + 7 * 86_400_000) })}
        </span>
      )}
      <span class="device-iot-actions">
        <button
          type="button"
          class="button button-secondary button-small"
          disabled={busy}
          onClick={() => {
            setEditing(true);
          }}
        >
          <ListChecks size={14} aria-hidden="true" />
          {d.learnSince === null ? t('iot.change') : t('iot.review')}
        </button>
        {d.learnSince === null && (
          <button
            type="button"
            class="button button-ghost button-small"
            disabled={busy}
            onClick={() => void change({ learn: true }, t('iot.learnStarted', { name: deviceTitle(d) }))}
          >
            {t('iot.relearn')}
          </button>
        )}
      </span>
      {editing && (
        <IoTListDialog
          device={d}
          busy={busy}
          onClose={() => {
            setEditing(false);
          }}
          onSave={async (iotAllow) => {
            if (await change({ iotAllow }, t('iot.limited', { name: deviceTitle(d) }))) {
              setEditing(false);
            }
          }}
        />
      )}
    </div>
  );
}

function iotErrorText(err: unknown): string {
  return err instanceof ApiError && err.code === 'bad_iot_allow'
    ? t('iot.bad', { max: num(maxIoTAllow) })
    : errorText(err);
}

type DialogProps = {
  readonly device: Device;
  readonly busy: boolean;
  readonly onClose: () => void;
  readonly onSave: (list: readonly string[]) => Promise<void>;
};

/** The list to review: what learning found on top of the current one, editable before it applies. */
function IoTListDialog({ device: d, busy, onClose, onSave }: DialogProps) {
  const [text, setText] = useState<string | null>(null);
  const [failed, setFailed] = useState<string | null>(null);
  const [asked, setAsked] = useState(0);
  // read once per opening: every devices poll brings a new array, which must not replace the text being edited
  const current = useRef(d.iotAllow);

  useEffect(() => {
    let live = true;
    getLearned(d.id).then(
      (l) => {
        if (live) {
          setText(l.proposal.join('\n'));
          setAsked(l.domains.length);
        }
      },
      (err: unknown) => {
        // the current list still can be edited without the query log
        if (live) {
          setFailed(errorText(err));
          setText(current.current.join('\n'));
        }
      },
    );

    return () => {
      live = false;
    };
  }, [d.id]);

  const lines = (text ?? '').split('\n').map((l) => l.trim()).filter((l) => l !== '');

  return (
    <Dialog
      icon={<ListChecks size={20} />}
      tone="brand"
      title={t('iot.dialog', { name: deviceTitle(d) })}
      text={t('iot.dialogText')}
      busy={busy}
      onClose={onClose}
    >
      <form
        onSubmit={(e) => {
          e.preventDefault();
          void onSave(lines);
        }}
      >
        <div class="field">
          <label class="field-label" for={`iot-${d.id}`}>
            {t('iot.list')}
          </label>
          <textarea
            id={`iot-${d.id}`}
            class="textarea"
            rows={12}
            disabled={text === null}
            placeholder={'api.samsung.com\n*.netflix.com'}
            value={text ?? ''}
            onInput={(e) => {
              setText(e.currentTarget.value);
            }}
          />
          <span class="field-hint">
            {text === null
              ? t('iot.reading')
              : failed === null
                ? t('iot.asked', { count: asked, n: num(asked), max: num(maxIoTAllow) })
                : t('iot.noJournal', { reason: failed, max: num(maxIoTAllow) })}
          </span>
        </div>
        <div class="dialog-actions">
          <button type="button" class="button button-secondary" disabled={busy} onClick={onClose}>
            {t('iot.cancel')}
          </button>
          <button type="submit" class="button button-primary" disabled={busy || text === null}>
            {t('iot.save')}
          </button>
        </div>
      </form>
    </Dialog>
  );
}

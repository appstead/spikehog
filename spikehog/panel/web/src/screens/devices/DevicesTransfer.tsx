import { Download, Upload } from 'lucide-preact';
import { useRef, useState } from 'preact/hooks';

import { maxBackupBytes } from '../../api/backup';
import { ApiError } from '../../api/client';
import type { ErrorCode } from '../../api/client';
import { devicesExportURL, importDevices, summarizeDevicesFile } from '../../api/devices';
import { t } from '../../i18n';
import type { Key } from '../../i18n';
import { num } from '../../lib/format';
import { ConfirmDialog } from '../../ui/ConfirmDialog';
import { errorText } from '../../ui/errors';
import { showToast } from '../../ui/toast';

const importProblems: Partial<Record<ErrorCode, Key>> = {
  bad_devices: 'transfer.bad',
  too_large: 'transfer.tooLarge',
};

function importErrorText(err: unknown): string {
  const key = err instanceof ApiError ? importProblems[err.code] : undefined;

  return key === undefined ? errorText(err) : t(key);
}

export function importText(devices: number): string {
  return t('transfer.text', { count: devices, n: num(devices) });
}

type Pending = { readonly file: unknown; readonly devices: number };

export type DevicesTransferProps = { readonly onImported: () => void };

/** Export and import of the devices' names, kinds and profiles: to move them to another install. */
export function DevicesTransfer({ onImported }: DevicesTransferProps) {
  const input = useRef<HTMLInputElement>(null);
  const [pending, setPending] = useState<Pending | null>(null);
  const [busy, setBusy] = useState(false);

  const pick = async (picked: File) => {
    if (picked.size > maxBackupBytes) {
      showToast({ tone: 'error', text: t('transfer.tooLarge') });

      return;
    }

    let file: unknown = null;
    try {
      file = JSON.parse(await picked.text());
    } catch {
      // not JSON: summarizeDevicesFile says it is no devices file
    }

    const summary = summarizeDevicesFile(file);
    if (summary === null) {
      showToast({
        tone: 'error',
        text: t('transfer.notDevices'),
      });

      return;
    }

    if (summary.devices === 0) {
      showToast({ tone: 'error', text: t('transfer.empty') });

      return;
    }

    setPending({ file, devices: summary.devices });
  };

  const run = async (p: Pending) => {
    setBusy(true);
    try {
      const r = await importDevices(p.file);
      showToast({
        tone: 'success',
        text: t('transfer.done', { updated: num(r.updated), added: num(r.added) }),
      });
      setPending(null);
      onImported();
    } catch (err) {
      showToast({ tone: 'error', text: importErrorText(err) });
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
      <a
        class="button button-secondary button-small"
        href={devicesExportURL}
        download
        title={t('transfer.exportTitle')}
      >
        <Download size={14} aria-hidden="true" />
        {t('transfer.export')}
      </a>
      <button
        type="button"
        class="button button-ghost button-small"
        onClick={() => {
          input.current?.click();
        }}
      >
        <Upload size={14} aria-hidden="true" />
        {t('transfer.import')}
      </button>
      <input
        ref={input}
        type="file"
        accept="application/json,.json"
        class="sr-only"
        tabIndex={-1}
        aria-hidden="true"
        aria-label={t('transfer.file')}
        onChange={(e) => {
          const picked = e.currentTarget.files?.[0];
          e.currentTarget.value = '';
          if (picked !== undefined) {
            void pick(picked);
          }
        }}
      />
      {pending !== null && (
        <ConfirmDialog
          icon={<Upload size={20} />}
          title={t('transfer.confirm')}
          confirmLabel={t('transfer.confirmLabel')}
          busy={busy}
          onConfirm={() => void run(pending)}
          onCancel={() => {
            setPending(null);
          }}
        >
          {importText(pending.devices)}
        </ConfirmDialog>
      )}
    </>
  );
}

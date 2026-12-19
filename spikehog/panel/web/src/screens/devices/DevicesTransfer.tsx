import { Download, Upload } from 'lucide-preact';
import { useRef, useState } from 'preact/hooks';

import { maxBackupBytes } from '../../api/backup';
import { ApiError } from '../../api/client';
import type { ErrorCode } from '../../api/client';
import { devicesExportURL, importDevices, summarizeDevicesFile } from '../../api/devices';
import { num } from '../../lib/format';
import { plural } from '../../lib/plural';
import { ConfirmDialog } from '../../ui/ConfirmDialog';
import { errorText } from '../../ui/errors';
import { showToast } from '../../ui/toast';

const tooLarge = 'Файл завеликий для файлу пристроїв spikehog.';

const importProblems: Partial<Record<ErrorCode, string>> = {
  bad_devices: 'Цей файл не вдалося імпортувати: він пошкоджений або зроблений новішою версією spikehog. Нічого не змінено.',
  too_large: tooLarge,
};

function importErrorText(err: unknown): string {
  return (err instanceof ApiError ? importProblems[err.code] : undefined) ?? errorText(err);
}

function devicesWord(n: number): string {
  return plural(n, 'пристрій', 'пристрої', 'пристроїв');
}

export function importText(devices: number): string {
  return (
    `У файлі ${num(devices)} ${devicesWord(devices)}. Ті, що spikehog уже бачив, отримають назви, типи й профілі з файлу: ` +
    'він знаходить їх за MAC-адресою, а без неї — за IP. Решту буде додано, і spikehog упізнає їх, щойно вони підключаться. ' +
    'Правила й налаштування не зміняться.'
  );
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
      showToast({ tone: 'error', text: tooLarge });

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
        text: 'Це не файл пристроїв spikehog. Виберіть файл, збережений кнопкою «Експорт» тут або в налаштуваннях.',
      });

      return;
    }

    if (summary.devices === 0) {
      showToast({ tone: 'error', text: 'У цьому файлі немає пристроїв.' });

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
        text: `Пристрої імпортовано: оновлено ${num(r.updated)}, додано ${num(r.added)}.`,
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
        title="Назви, типи й профілі пристроїв в одному файлі"
      >
        <Download size={14} aria-hidden="true" />
        Експорт
      </a>
      <button
        type="button"
        class="button button-ghost button-small"
        onClick={() => {
          input.current?.click();
        }}
      >
        <Upload size={14} aria-hidden="true" />
        Імпорт
      </button>
      <input
        ref={input}
        type="file"
        accept="application/json,.json"
        class="sr-only"
        tabIndex={-1}
        aria-hidden="true"
        aria-label="Файл пристроїв"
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
          title="Імпортувати пристрої?"
          confirmLabel="Імпортувати"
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

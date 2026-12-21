import { RefreshCw } from 'lucide-preact';
import type { ComponentChildren } from 'preact';
import { useEffect, useRef, useState } from 'preact/hooks';

import { ApiError } from '../../api/client';
import type { ErrorCode } from '../../api/client';
import { changePreferences } from '../../api/preferences';
import { getUpdate, startUpdate } from '../../api/update';
import type { UpdateInfo, UpdateResult } from '../../api/update';
import { useCommands } from '../../lib/platform';
import { useLoad } from '../../lib/useLoad';
import { Alert } from '../../ui/Alert';
import { errorText } from '../../ui/errors';
import { LoadError, Skeleton } from '../../ui/Page';
import { SettingRow, Toggle } from '../../ui/SettingRow';
import { showToast } from '../../ui/toast';

// while an update runs the panel restarts with it, so the card asks again until it answers with the outcome
const pendingPollMs = 3000;

// update.sh's reasons for a failed update
const failures: Readonly<Record<string, (version: string) => string>> = {
  download: (v) => `Не вдалося завантажити версію ${v}. Перевірте інтернет на сервері й спробуйте пізніше.`,
  bad_archive: (v) => `Завантажений архів версії ${v} не збігся з контрольною сумою випуску, тому його не встановлено.`,
  rollback_failed: (v) => `Версія ${v} не запустилась, і попередня теж. Перевірте служби spikehog на сервері.`,
};

/** What went wrong with the last update, in words; null when there is nothing to say. */
function outcomeText(last: UpdateResult): string | null {
  switch (last.state) {
    case 'rolled_back':
      return `Версія ${last.version} не запустилась, тому spikehog повернув попередню${last.from === null ? '' : ` (${last.from})`}. Налаштування й журнал на місці.`;
    case 'failed': {
      const text = failures[last.reason ?? ''];

      return text === undefined ? `Оновити до ${last.version} не вдалося. Нічого не змінено.` : text(last.version);
    }
    case 'downloading':
    case 'installing':
    case 'done':
    case 'refused':
      return null;
  }
}

const startProblems: Partial<Record<ErrorCode, string>> = {
  update_pending: 'Оновлення вже триває.',
  no_updater: 'Ця установка не оновлюється з панелі: виконайте команду на сервері.',
  bad_version: 'Ця версія не новіша за встановлену.',
};

function startErrorText(err: unknown): string {
  return (err instanceof ApiError ? startProblems[err.code] : undefined) ?? errorText(err);
}

/** Settings → Оновлення: the newest release, and on native installs the button that installs it. */
export function UpdateCard() {
  const [polling, setPolling] = useState(false);
  const [info, reload, replace] = useLoad(getUpdate, polling ? pendingPollMs : undefined);
  const [busy, setBusy] = useState(false);
  const commands = useCommands();
  // the release this page was loaded with: once another answers, its scripts are out of date
  const loadedWith = useRef<string | null>(null);

  if (info.kind === 'ok') {
    loadedWith.current ??= info.data.current;
  }
  const pending = info.kind === 'ok' && info.data.pending;
  useEffect(() => {
    setPolling(pending);
  }, [pending]);

  const update = async (version: string) => {
    setBusy(true);
    try {
      replace(await startUpdate(version));
      showToast({ tone: 'success', text: `Оновлення до ${version} почалося.` });
    } catch (err) {
      showToast({ tone: 'error', text: startErrorText(err) });
    } finally {
      setBusy(false);
    }
  };

  const setCheck = async (on: boolean) => {
    setBusy(true);
    try {
      await changePreferences({ updateCheckOff: !on });
      reload();
    } catch (err) {
      showToast({ tone: 'error', text: errorText(err) });
    } finally {
      setBusy(false);
    }
  };

  let body: ComponentChildren;
  switch (info.kind) {
    case 'loading':
      body = <Skeleton height={96} />;
      break;
    case 'error':
      body = <LoadError text={errorText(info.error)} onRetry={reload} />;
      break;
    case 'ok':
      body = (
        <UpdateBody
          info={info.data}
          busy={busy}
          updated={loadedWith.current !== null && loadedWith.current !== info.data.current}
          command={commands.update}
          onUpdate={(v) => void update(v)}
          onCheck={(on) => void setCheck(on)}
        />
      );
      break;
  }

  return (
    <section class="card panel-card" aria-labelledby="update-title">
      <div class="card-head">
        <h2 id="update-title">Оновлення</h2>
      </div>
      {body}
    </section>
  );
}

type UpdateBodyProps = {
  readonly info: UpdateInfo;
  readonly busy: boolean;
  /** The panel now runs another release than the one this page came with. */
  readonly updated: boolean;
  readonly command: string;
  readonly onUpdate: (version: string) => void;
  readonly onCheck: (on: boolean) => void;
};

function UpdateBody({ info, busy, updated, command, onUpdate, onCheck }: UpdateBodyProps) {
  const { latest, last } = info;
  const outcome = last !== null && last.version === latest && !info.pending ? outcomeText(last) : null;

  let state: string;
  if (info.pending) {
    state = 'Оновлення встановлюється. DNS може замовкнути на кілька секунд; ця сторінка дочекається результату.';
  } else if (info.available && latest !== null) {
    state = `Вийшла версія ${latest}. Встановлено ${info.current}.`;
  } else if (info.checkOff) {
    state = `Встановлено ${info.current}. Перевірку оновлень вимкнено.`;
  } else if (latest === null) {
    state = `Встановлено ${info.current}. Панель ще не перевіряла нові версії.`;
  } else {
    state = `Встановлено ${info.current} — це остання версія.`;
  }

  return (
    <>
      {updated && !info.pending && (
        <Alert tone="info">
          spikehog оновлено до {info.current}.{' '}
          <button
            type="button"
            class="link-button"
            onClick={() => {
              location.reload();
            }}
          >
            Перезавантажити сторінку
          </button>
        </Alert>
      )}
      {outcome !== null && <Alert tone="error">{outcome}</Alert>}
      <p class="setting-text" role="status">
        {state}
      </p>
      {info.available && latest !== null && !info.pending && (
        info.updater ? (
          <div class="update-actions">
            <button
              type="button"
              class="button button-primary button-small"
              disabled={busy}
              onClick={() => {
                onUpdate(latest);
              }}
            >
              <RefreshCw size={16} aria-hidden="true" />
              Оновити до {latest}
            </button>
          </div>
        ) : (
          <p class="setting-text">
            Щоб оновити, виконайте на сервері <code>{command}</code> — налаштування й журнал залишаться.
          </p>
        )
      )}
      <SettingRow
        title="Перевіряти оновлення"
        text="Раз на день панель питає GitHub про нові випуски spikehog. Нічого про вашу мережу не передається."
      >
        <Toggle label="Перевіряти оновлення" on={!info.checkOff} disabled={busy} onChange={onCheck} />
      </SettingRow>
    </>
  );
}

import { RefreshCw } from 'lucide-preact';
import type { ComponentChildren } from 'preact';
import { useEffect, useState } from 'preact/hooks';

import { ApiError } from '../../api/client';
import type { ErrorCode } from '../../api/client';
import { changePreferences } from '../../api/preferences';
import { getUpdate, startUpdate } from '../../api/update';
import type { UpdateInfo, UpdateResult } from '../../api/update';
import { t, tRich } from '../../i18n';
import type { Key } from '../../i18n';
import { useCommands } from '../../lib/platform';
import { sawRelease } from '../../lib/release';
import { useLoad } from '../../lib/useLoad';
import { Alert } from '../../ui/Alert';
import { errorText } from '../../ui/errors';
import { LoadError, Skeleton } from '../../ui/Page';
import { SettingRow, Toggle } from '../../ui/SettingRow';
import { showToast } from '../../ui/toast';

// while an update runs the panel restarts with it, so the card asks again until it answers with the outcome
const pendingPollMs = 3000;

// update.sh's reasons for a failed update; no_answer is the panel's own: nothing picked the request up
const failures: Readonly<Record<string, Key>> = {
  download: 'update.download',
  bad_archive: 'update.badArchive',
  bad_signature: 'update.badSignature',
  no_space: 'update.noSpace',
  rollback_failed: 'update.rollbackFailed',
  no_answer: 'update.noAnswer',
};

/** What went wrong with the last update, in words; null when there is nothing to say. */
function outcomeText(last: UpdateResult, command: string): string | null {
  switch (last.state) {
    case 'rolled_back':
      return t('update.rolledBack', { version: last.version, from: last.from === null ? '' : ` (${last.from})` });
    case 'failed': {
      const key = failures[last.reason ?? ''];

      return t(key ?? 'update.failed', { version: last.version, command });
    }
    case 'downloading':
    case 'installing':
    case 'done':
    case 'refused':
      return null;
  }
}

const startProblems: Partial<Record<ErrorCode, Key>> = {
  update_pending: 'update.pending',
  no_updater: 'update.noUpdater',
  bad_version: 'update.badVersion',
};

function startErrorText(err: unknown): string {
  const key = err instanceof ApiError ? startProblems[err.code] : undefined;

  return key === undefined ? errorText(err) : t(key);
}

/** Settings → Updates: the newest release, and on native installs the button that installs it. */
export function UpdateCard() {
  const [polling, setPolling] = useState(false);
  const [info, reload, replace] = useLoad(getUpdate, polling ? pendingPollMs : undefined);
  const [busy, setBusy] = useState(false);
  const commands = useCommands();
  const current = info.kind === 'ok' ? info.data.current : null;
  // once another release answers, the shell offers to reload the page
  useEffect(() => {
    if (current !== null) {
      sawRelease(current);
    }
  }, [current]);
  const pending = info.kind === 'ok' && info.data.pending;
  useEffect(() => {
    setPolling(pending);
  }, [pending]);

  const update = async (version: string) => {
    setBusy(true);
    try {
      replace(await startUpdate(version));
      showToast({ tone: 'success', text: t('update.started', { version }) });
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
        <h2 id="update-title">{t('update.title')}</h2>
      </div>
      {body}
    </section>
  );
}

type UpdateBodyProps = {
  readonly info: UpdateInfo;
  readonly busy: boolean;
  readonly command: string;
  readonly onUpdate: (version: string) => void;
  readonly onCheck: (on: boolean) => void;
};

function UpdateBody({ info, busy, command, onUpdate, onCheck }: UpdateBodyProps) {
  const { latest, last } = info;
  const outcome = last !== null && last.version === latest && !info.pending ? outcomeText(last, command) : null;

  let state: string;
  if (info.pending) {
    state = t('update.installing');
  } else if (info.available && latest !== null) {
    state = t('update.available', { latest, current: info.current });
  } else if (info.checkOff) {
    state = t('update.checkOff', { current: info.current });
  } else if (latest === null) {
    state = t('update.notChecked', { current: info.current });
  } else {
    state = t('update.latest', { current: info.current });
  }

  return (
    <>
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
              {t('update.to', { version: latest })}
            </button>
          </div>
        ) : (
          <p class="setting-text">
            {tRich('update.command', { command: <code>{command}</code> })}
          </p>
        )
      )}
      <SettingRow
        title={t('update.check')}
        text={t('update.checkText')}
      >
        <Toggle label={t('update.check')} on={!info.checkOff} disabled={busy} onChange={onCheck} />
      </SettingRow>
    </>
  );
}

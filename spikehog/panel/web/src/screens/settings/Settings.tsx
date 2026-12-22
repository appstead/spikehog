import { Fragment } from 'preact';
import type { ComponentChildren } from 'preact';
import { Download, Router as RouterIcon, Trash2, Upload } from 'lucide-preact';
import { useEffect, useRef, useState } from 'preact/hooks';

import {
  backupURL,
  getNightlyBackup,
  getNightlyBackups,
  maxBackupBytes,
  nightlyBackupURL,
  restoreBackup,
  summarizeBackup,
} from '../../api/backup';
import type { BackupSummary, NightlyBackup } from '../../api/backup';
import { ApiError, optionalNumber } from '../../api/client';
import type { ErrorCode } from '../../api/client';
import { changePreferences, getPreferences } from '../../api/preferences';
import { clearQueries } from '../../api/queries';
import { changePassword, getSession } from '../../api/session';
import { changeSettings, getSettings, maxCustomServers } from '../../api/settings';
import type { ApplyState, Provider, Settings as SettingsData, SettingsChange } from '../../api/settings';
import { getSystem } from '../../api/system';
import { t, tRich } from '../../i18n';
import type { Key } from '../../i18n';
import { fileSize, num, shortDate } from '../../lib/format';
import { lengthProblem } from '../../lib/password';
import { useCommands } from '../../lib/platform';
import { navigate } from '../../lib/router';
import { useLoad } from '../../lib/useLoad';
import { AddressBox } from '../../ui/AddressBox';
import { Alert } from '../../ui/Alert';
import { Badge } from '../../ui/Badge';
import { ConfirmDialog } from '../../ui/ConfirmDialog';
import { errorText } from '../../ui/errors';
import { LoadError, PageHeader, Skeleton } from '../../ui/Page';
import { PasswordField } from '../../ui/PasswordField';
import { Segmented } from '../../ui/Segmented';
import { SettingRow, Toggle } from '../../ui/SettingRow';
import { showToast } from '../../ui/toast';
import { AssistantsCard } from './AssistantsCard';
import { DhcpCard } from './DhcpCard';
import { HttpsCard } from './HttpsCard';
import { LocalNamesCard } from './LocalNamesCard';
import { LanguageCard } from './LanguageCard';
import { NotificationsCard } from './NotificationsCard';
import { PasskeysCard } from './PasskeysCard';
import { StandbyCard } from './StandbyCard';
import { UpdateCard } from './UpdateCard';

/** While the DNS server restarts with new settings the screen asks this often. */
const applyPollMs = 1500;

const hour = 3600;

const providerChoices: readonly { readonly value: Provider; readonly title: Key; readonly text: Key }[] = [
  { value: 'secure', title: 'settings.secure', text: 'settings.secureText' },
  { value: 'cloudflare', title: 'settings.cloudflare', text: 'settings.cloudflareText' },
  { value: 'google', title: 'settings.google', text: 'settings.googleText' },
  { value: 'custom', title: 'settings.custom', text: 'settings.customText' },
];

const settingsProblems: Partial<Record<ErrorCode, Key>> = {
  bad_upstream: 'settings.badUpstream',
  bad_settings: 'settings.badSettings',
  bad_local_name: 'settings.badLocalName',
};

function settingsErrorText(err: unknown): string {
  const key = err instanceof ApiError ? settingsProblems[err.code] : undefined;

  return key === undefined ? errorText(err) : t(key);
}

export function Settings() {
  const [pending, setPending] = useState(false);
  const [state, reload, replace] = useLoad(getSettings, pending ? applyPollMs : undefined);
  const [generation, setGeneration] = useState(0);
  const [busy, setBusy] = useState(false);
  const apply = state.kind === 'ok' ? state.data.apply : null;
  const lastApply = useRef<ApplyState | null>(null);

  useEffect(() => {
    setPending(apply === 'pending');
    if (lastApply.current === 'pending' && apply === 'applied') {
      showToast({ tone: 'success', text: t('settings.applied') });
    }
    lastApply.current = apply;
  }, [apply]);

  const save = async (change: SettingsChange): Promise<boolean> => {
    setBusy(true);
    try {
      replace(await changeSettings(change));

      return true;
    } catch (err) {
      showToast({ tone: 'error', text: settingsErrorText(err) });

      return false;
    } finally {
      setBusy(false);
    }
  };

  let dnsCards: ComponentChildren;
  switch (state.kind) {
    case 'loading':
      dnsCards = (
        <>
          <Skeleton height={380} />
          <Skeleton height={320} />
        </>
      );
      break;
    case 'error':
      dnsCards = <LoadError text={errorText(state.error)} onRetry={reload} />;
      break;
    case 'ok':
      dnsCards = (
        <>
          <ProviderCard settings={state.data} busy={busy} save={save} />
          <BlockingCard settings={state.data} busy={busy} save={save} />
          <LocalNamesCard settings={state.data} busy={busy} save={save} />
        </>
      );
      break;
  }

  return (
    <>
      <PageHeader title={t('settings.title')} subtitle={t('settings.subtitle')} />
      {apply !== null && <ApplyNotice state={apply} />}
      {/* a new key loads again the cards that show what a restore or a sync changed; the others keep what is
          typed in them */}
      <div class="settings-grid">
        <div class="settings-column">
          <Fragment key={generation}>{dnsCards}</Fragment>
          <DhcpCard />
          <StandbyCard
            onCopied={() => {
              setGeneration((g) => g + 1);
              reload();
            }}
          />
        </div>
        <div class="settings-column">
          {state.kind === 'ok' && <JournalCard key={`journal-${String(generation)}`} settings={state.data} busy={busy} save={save} onCleared={reload} />}
          <LanguageCard key={`language-${String(generation)}`} />
          <NotificationsCard />
          <PasswordCard />
          <PasskeysCard />
          <HttpsCard key={`https-${String(generation)}`} />
          <SystemCard
            onRestored={() => {
              setGeneration((g) => g + 1);
              reload();
            }}
          />
          <UpdateCard key={`update-${String(generation)}`} />
        </div>
      </div>
      <div class="settings-wide">
        <AssistantsCard />
      </div>
    </>
  );
}

function ApplyNotice({ state }: { readonly state: ApplyState }) {
  const commands = useCommands();
  switch (state) {
    case 'applied':
      return null;
    case 'pending':
      return (
        <div class="apply-notice" role="status">
          <Alert tone="info">{t('settings.applying')}</Alert>
        </div>
      );
    case 'rejected':
      return (
        <div class="apply-notice">
          <Alert tone="error">{t('settings.failed')}</Alert>
        </div>
      );
    case 'unsupported':
      return (
        <div class="apply-notice">
          <Alert tone="info">{tRich('settings.restartNeeded', { command: <code>{commands.restart}</code> })}</Alert>
        </div>
      );
  }
}

type CardProps = {
  readonly settings: SettingsData;
  readonly busy: boolean;
  readonly save: (change: SettingsChange) => Promise<boolean>;
};

function ProviderCard({ settings, busy, save }: CardProps) {
  const [custom, setCustom] = useState(settings.provider === 'custom');
  const [servers, setServers] = useState(settings.provider === 'custom' ? settings.servers.join('\n') : '');
  const chosen: Provider = custom ? 'custom' : settings.provider;

  const pick = (p: Provider) => {
    if (p === 'custom') {
      setCustom(true);

      return;
    }
    setCustom(false);
    if (p !== settings.provider) {
      void save({ provider: p });
    }
  };

  const saveServers = async (e: Event) => {
    e.preventDefault();
    const list = servers
      .split('\n')
      .map((s) => s.trim())
      .filter((s) => s !== '');
    await save({ provider: 'custom', servers: list });
  };

  return (
    <section class="card panel-card" aria-labelledby="provider-title">
      <div class="card-head">
        <div>
          <h2 id="provider-title">{t('settings.provider')}</h2>
          <p>{t('settings.providerText')}</p>
        </div>
      </div>
      <div class="choice-list" role="radiogroup" aria-labelledby="provider-title">
        {providerChoices.map((c) => (
          <label key={c.value} class={chosen === c.value ? 'choice choice-on' : 'choice'}>
            <input
              type="radio"
              name="provider"
              value={c.value}
              checked={chosen === c.value}
              disabled={busy}
              onChange={() => {
                pick(c.value);
              }}
            />
            <span>
              <span class="choice-title">
                {t(c.title)}
                {c.value === 'secure' && <Badge tone="brand">{t('settings.recommended')}</Badge>}
              </span>
              <span class="choice-text">{t(c.text)}</span>
            </span>
          </label>
        ))}
      </div>
      {chosen === 'custom' && (
        <form class="custom-servers" onSubmit={(e) => void saveServers(e)}>
          <label class="field-label" for="custom-servers">
            {t('settings.servers', { max: maxCustomServers })}
          </label>
          <textarea
            id="custom-servers"
            class="textarea"
            rows={3}
            spellcheck={false}
            placeholder={'https://dns.example/dns-query\n192.168.0.1'}
            value={servers}
            onInput={(e) => {
              setServers(e.currentTarget.value);
            }}
          />
          <p class="setting-text">{t('settings.plainWarning')}</p>
          <button type="submit" class="button button-primary" disabled={busy || servers.trim() === ''}>
            {t('settings.saveServers')}
          </button>
        </form>
      )}
    </section>
  );
}

function BlockingCard({ settings, busy, save }: CardProps) {
  return (
    <section class="card panel-card" aria-labelledby="blocking-title">
      <div class="card-head">
        <h2 id="blocking-title">{t('settings.blocking')}</h2>
      </div>
      <SettingRow title={t('settings.blockAnswer')} text={t('settings.blockAnswerText')}>
        <Segmented
          label={t('settings.blockAnswer')}
          value={settings.blockType}
          options={[
            { value: 'zeroIp', label: '0.0.0.0' },
            { value: 'nxDomain', label: 'NXDOMAIN' },
          ]}
          onChange={(v) => {
            if (!busy && v !== 'custom' && v !== settings.blockType) {
              void save({ blockType: v });
            }
          }}
        />
      </SettingRow>
      <SettingRow title={t('settings.refresh')} text={t('settings.refreshText')}>
        <Segmented
          label={t('settings.refresh')}
          value={String(settings.refreshPeriodSec)}
          options={[
            { value: String(6 * hour), label: t('settings.every6h') },
            { value: String(24 * hour), label: t('settings.daily') },
            { value: String(7 * 24 * hour), label: t('settings.weekly') },
          ]}
          onChange={(v) => {
            if (!busy && Number(v) !== settings.refreshPeriodSec) {
              void save({ refreshPeriodSec: Number(v) });
            }
          }}
        />
      </SettingRow>
      <SettingRow title={t('settings.rebinding')} text={t('settings.rebindingText')}>
        <Toggle
          label={t('settings.rebinding')}
          on={settings.rebinding}
          disabled={busy}
          onChange={(on) => void save({ rebinding: on })}
        />
      </SettingRow>
      <SettingRow title={t('settings.prefetch')} text={t('settings.prefetchText')}>
        <Toggle
          label={t('settings.prefetch')}
          on={settings.prefetching}
          disabled={busy}
          onChange={(on) => void save({ prefetching: on })}
        />
      </SettingRow>
      <BypassRow settings={settings} busy={busy} save={save} />
      <NRDRow settings={settings} busy={busy} save={save} />
    </section>
  );
}

function BypassRow({ settings, busy, save }: CardProps) {
  const text = settings.bypassAvailable
    ? t('settings.bypassText')
    : t('settings.bypassMissing');

  return (
    <>
      <SettingRow title={t('settings.bypass')} text={text}>
        <Toggle
          label={t('settings.bypass')}
          on={settings.blockBypass}
          disabled={busy || (!settings.bypassAvailable && !settings.blockBypass)}
          onChange={(on) => void save({ blockBypass: on })}
        />
      </SettingRow>
      <p class="setting-text">{t('settings.bypassRouter')}</p>
    </>
  );
}

function NRDRow({ settings, busy, save }: CardProps) {
  const text =
    settings.nrd === 'custom'
      ? t('settings.nrdCustom')
      : t('settings.nrdText');

  return (
    <SettingRow title={t('settings.nrd')} text={text}>
      <Segmented
        label={t('settings.nrd')}
        value={settings.nrd}
        options={[
          { value: 'off', label: t('settings.nrdOff') },
          { value: 'generated', label: t('settings.nrdGenerated') },
          { value: 'all', label: t('settings.nrdAll') },
        ]}
        onChange={(v) => {
          if (!busy && v !== 'custom' && v !== settings.nrd) {
            void save({ nrd: v });
          }
        }}
      />
    </SettingRow>
  );
}

function JournalCard({ settings, busy, save, onCleared }: CardProps & { readonly onCleared: () => void }) {
  return (
    <section class="card panel-card" aria-labelledby="journal-title">
      <div class="card-head">
        <div>
          <h2 id="journal-title">{t('settings.journal')}</h2>
          <p>{t('settings.journalText')}</p>
        </div>
      </div>
      <SettingRow title={t('settings.keep')} text={t('settings.keepText', { size: fileSize(settings.logBytes) })}>
        <Segmented
          label={t('settings.keep')}
          value={String(settings.logRetentionDays)}
          options={[
            { value: '1', label: t('settings.day1') },
            { value: '7', label: t('settings.days7') },
            { value: '30', label: t('settings.days30') },
          ]}
          onChange={(v) => {
            if (!busy && Number(v) !== settings.logRetentionDays) {
              void save({ logRetentionDays: Number(v) });
            }
          }}
        />
      </SettingRow>
      <HideAddressesRow />
      <ClearJournalRow settings={settings} onCleared={onCleared} />
    </section>
  );
}

function ClearJournalRow({ settings, onCleared }: { readonly settings: SettingsData; readonly onCleared: () => void }) {
  const [asking, setAsking] = useState(false);
  const [busy, setBusy] = useState(false);
  const days = settings.logRetentionDays;

  const clear = async () => {
    setBusy(true);
    try {
      const n = await clearQueries();
      showToast({ tone: 'success', text: t('settings.cleared', { count: n, n: num(n) }) });
      setAsking(false);
      onCleared();
    } catch (err) {
      showToast({ tone: 'error', text: errorText(err) });
    } finally {
      setBusy(false);
    }
  };

  return (
    <SettingRow title={t('settings.clear')} text={t('settings.clearText')}>
      <button
        type="button"
        class="button button-danger button-small"
        onClick={() => {
          setAsking(true);
        }}
      >
        <Trash2 size={14} aria-hidden="true" />
        {t('settings.clearButton')}
      </button>
      {asking && (
        <ConfirmDialog
          icon={<Trash2 size={20} />}
          title={t('settings.clearConfirm')}
          confirmLabel={t('settings.clear')}
          busy={busy}
          onConfirm={() => void clear()}
          onCancel={() => {
            setAsking(false);
          }}
        >
          {days > 0
            ? t('settings.clearDays', { count: days, size: fileSize(settings.logBytes) })
            : t('settings.clearAll', { size: fileSize(settings.logBytes) })}{' '}
          {t('settings.clearNote')}
        </ConfirmDialog>
      )}
    </SettingRow>
  );
}

function HideAddressesRow() {
  const [prefs, , replace] = useLoad(getPreferences);
  const [busy, setBusy] = useState(false);

  const change = async (hideAddresses: boolean) => {
    setBusy(true);
    try {
      replace(await changePreferences({ hideAddresses }));
    } catch (err) {
      showToast({ tone: 'error', text: errorText(err) });
    } finally {
      setBusy(false);
    }
  };

  return (
    <SettingRow title={t('settings.hide')} text={t('settings.hideText')}>
      <Toggle
        label={t('settings.hide')}
        on={prefs.kind === 'ok' && prefs.data.hideAddresses}
        disabled={busy || prefs.kind !== 'ok'}
        onChange={(on) => void change(on)}
      />
    </SettingRow>
  );
}

function newPasswordText(problem: 'too_short' | 'too_long', min: number): string {
  switch (problem) {
    case 'too_short':
      return t('settings.tooShort', { min });
    case 'too_long':
      return t('settings.tooLong');
  }
}

function PasswordCard() {
  const [session] = useLoad(getSession);
  const [current, setCurrent] = useState('');
  const [next, setNext] = useState('');
  const [problem, setProblem] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const min = session.kind === 'ok' ? session.data.minPasswordLength : 10;

  const submit = async (e: Event) => {
    e.preventDefault();
    const length = lengthProblem(next, min);
    if (length !== null) {
      setProblem(newPasswordText(length, min));

      return;
    }

    setBusy(true);
    try {
      await changePassword(current, next);
      setCurrent('');
      setNext('');
      showToast({ tone: 'success', text: t('settings.passwordChanged') });
    } catch (err) {
      if (err instanceof ApiError && err.code === 'wrong_password') {
        const left = optionalNumber(err.body, 'attemptsLeft') ?? 0;
        setProblem(t('settings.wrongCurrent', { count: left }));
      } else if (err instanceof ApiError && err.code === 'locked') {
        const sec = optionalNumber(err.body, 'retryAfterSec') ?? 60;
        setProblem(t('settings.locked', { sec }));
      } else if (err instanceof ApiError && err.code === 'weak_password') {
        setProblem(newPasswordText('too_short', min));
      } else {
        setProblem(errorText(err));
      }
    } finally {
      setBusy(false);
    }
  };

  return (
    <section class="card panel-card" aria-labelledby="password-title">
      <div class="card-head">
        <div>
          <h2 id="password-title">{t('settings.access')}</h2>
          <p>{t('settings.accessText')}</p>
        </div>
      </div>
      <form class="password-form" onSubmit={(e) => void submit(e)} noValidate>
        <div class="password-fields">
          <PasswordField
            id="current-password"
            label={t('settings.current')}
            value={current}
            onInput={(v) => {
              setCurrent(v);
              setProblem(null);
            }}
            autoComplete="current-password"
          />
          <PasswordField
            id="next-password"
            label={t('settings.new')}
            value={next}
            onInput={(v) => {
              setNext(v);
              setProblem(null);
            }}
            autoComplete="new-password"
            canReveal
            invalid={problem !== null}
            {...(problem === null ? {} : { describedBy: 'password-problem' })}
          />
        </div>
        {problem !== null && (
          <Alert tone="error" id="password-problem">
            {problem}
          </Alert>
        )}
        <div class="password-actions">
          <p class="setting-text">{t('settings.sessionsEnd')}</p>
          <button type="submit" class="button button-secondary" disabled={busy || current === '' || next === ''}>
            {t('settings.changePassword')}
          </button>
        </div>
      </form>
    </section>
  );
}

function SystemCard({ onRestored }: { readonly onRestored: () => void }) {
  const [system, reload] = useLoad(getSystem);

  let body: ComponentChildren;
  switch (system.kind) {
    case 'loading':
      body = <Skeleton height={140} />;
      break;
    case 'error':
      body = <LoadError text={errorText(system.error)} onRetry={reload} />;
      break;
    case 'ok':
      body = (
        <>
          {system.data.dnsAddress !== null && (
            <SettingRow title={t('settings.dnsAddress')} text={t('settings.dnsAddressText')}>
              <AddressBox label={t('settings.dnsAddress')} address={system.data.dnsAddress} size="small" />
            </SettingRow>
          )}
          <SettingRow title={t('settings.version', { version: system.data.version })} text={system.data.device ?? 'spikehog'}>
            <button
              type="button"
              class="button button-secondary button-small"
              onClick={() => {
                navigate('welcome');
              }}
            >
              <RouterIcon size={16} aria-hidden="true" />
              {t('settings.router')}
            </button>
          </SettingRow>
        </>
      );
      break;
  }

  return (
    <section class="card panel-card" aria-labelledby="system-title">
      <div class="card-head">
        <h2 id="system-title">{t('settings.system')}</h2>
      </div>
      {body}
      <BackupRow onRestored={onRestored} />
    </section>
  );
}

type PendingRestore = { readonly backup: unknown; readonly summary: BackupSummary };

const restoreProblems: Partial<Record<ErrorCode, Key>> = {
  bad_backup: 'backup.bad',
  bad_settings: 'backup.badSettings',
  bad_upstream: 'backup.badSettings',
  too_large: 'backup.tooLarge',
  no_backup: 'backup.gone',
};

function restoreErrorText(err: unknown): string {
  const key = err instanceof ApiError ? restoreProblems[err.code] : undefined;

  return key === undefined ? errorText(err) : t(key);
}

function restoreText({ rules, devices }: BackupSummary): string {
  return devices > 0
    ? t('backup.restoreTextDevices', { count: devices, n: num(devices), rules: num(rules) })
    : t('backup.restoreText', { rules: num(rules) });
}

function BackupRow({ onRestored }: { readonly onRestored: () => void }) {
  const input = useRef<HTMLInputElement>(null);
  const [pending, setPending] = useState<PendingRestore | null>(null);
  const [busy, setBusy] = useState(false);

  const pick = async (file: File) => {
    if (file.size > maxBackupBytes) {
      showToast({ tone: 'error', text: t('backup.tooLarge') });

      return;
    }

    let backup: unknown = null;
    try {
      backup = JSON.parse(await file.text());
    } catch {
      // not JSON: summarizeBackup says it is no backup
    }

    const summary = summarizeBackup(backup);
    if (summary === null) {
      showToast({ tone: 'error', text: t('backup.notBackup') });

      return;
    }

    setPending({ backup, summary });
  };

  const restore = async (p: PendingRestore) => {
    setBusy(true);
    try {
      const r = await restoreBackup(p.backup);
      const what = {
        rules: t('backup.rules', { count: r.rules, n: num(r.rules) }),
        devices: t('backup.devices', { count: r.devices, n: num(r.devices) }),
      };
      showToast({ tone: 'success', text: t(r.settings ? 'backup.restoredSettings' : 'backup.restored', what) });
      setPending(null);
      onRestored();
    } catch (err) {
      showToast({ tone: 'error', text: restoreErrorText(err) });
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
      <SettingRow title={t('backup.title')} text={t('backup.text')}>
        <div class="setting-buttons">
          <a class="button button-secondary button-small" href={backupURL} download>
            <Download size={14} aria-hidden="true" />
            {t('backup.export')}
          </a>
          <button
            type="button"
            class="button button-ghost button-small"
            onClick={() => {
              input.current?.click();
            }}
          >
            <Upload size={14} aria-hidden="true" />
            {t('backup.import')}
          </button>
          <input
            ref={input}
            type="file"
            accept="application/json,.json"
            class="sr-only"
            tabIndex={-1}
            aria-hidden="true"
            onChange={(e) => {
              const file = e.currentTarget.files?.[0];
              e.currentTarget.value = '';
              if (file !== undefined) {
                void pick(file);
              }
            }}
          />
        </div>
      </SettingRow>
      <NightlyBackups
        onPick={(backup, summary) => {
          setPending({ backup, summary });
        }}
      />
      {pending !== null && (
        <ConfirmDialog
          icon={<Upload size={20} />}
          title={t('backup.confirm')}
          confirmLabel={t('backup.confirmLabel')}
          busy={busy}
          onConfirm={() => void restore(pending)}
          onCancel={() => {
            setPending(null);
          }}
        >
          {restoreText(pending.summary)}
        </ConfirmDialog>
      )}
    </>
  );
}

/** The backups the panel wrote at night; one is restored like a chosen file, after the same question. */
function NightlyBackups({ onPick }: { readonly onPick: (backup: unknown, summary: BackupSummary) => void }) {
  const [list, reload] = useLoad(getNightlyBackups);
  const [opening, setOpening] = useState<string | null>(null);

  const open = async (b: NightlyBackup) => {
    setOpening(b.name);
    try {
      const backup = await getNightlyBackup(b.name);
      const summary = summarizeBackup(backup);
      if (summary === null) {
        showToast({ tone: 'error', text: t('backup.bad') });

        return;
      }
      onPick(backup, summary);
    } catch (err) {
      showToast({ tone: 'error', text: restoreErrorText(err) });
    } finally {
      setOpening(null);
    }
  };

  let body: ComponentChildren = null;
  switch (list.kind) {
    case 'loading':
      break;
    case 'error':
      body = <LoadError text={errorText(list.error)} onRetry={reload} />;
      break;
    case 'ok':
      body =
        list.data.length === 0 ? (
          <p class="setting-text">{t('backup.nightlyNone')}</p>
        ) : (
          <ul class="token-list" aria-label={t('backup.nightly')}>
            {list.data.map((b) => (
              <li key={b.name} class="token-row">
                <div class="token-name">
                  <p class="setting-title">{t('backup.nightlyOf', { date: shortDate(b.created) })}</p>
                  <p class="setting-text">{fileSize(b.size)}</p>
                </div>
                <a
                  class="button button-ghost button-small"
                  href={nightlyBackupURL(b.name)}
                  download
                  aria-label={t('backup.nightlyDownload', { date: shortDate(b.created) })}
                >
                  <Download size={14} aria-hidden="true" />
                </a>
                <button
                  type="button"
                  class="button button-secondary button-small"
                  disabled={opening !== null}
                  aria-label={t('backup.nightlyRestore', { date: shortDate(b.created) })}
                  onClick={() => void open(b)}
                >
                  {t('backup.confirmLabel')}
                </button>
              </li>
            ))}
          </ul>
        );
      break;
  }

  return (
    <>
      <SettingRow title={t('backup.nightly')} text={t('backup.nightlyText')}>
        {null}
      </SettingRow>
      {body}
    </>
  );
}

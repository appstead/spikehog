import type { ComponentChildren } from 'preact';
import { Download, Router as RouterIcon, Trash2, Upload } from 'lucide-preact';
import { useEffect, useRef, useState } from 'preact/hooks';

import { maxBackupBytes, backupURL, restoreBackup, summarizeBackup } from '../../api/backup';
import type { BackupSummary } from '../../api/backup';
import { ApiError, optionalNumber } from '../../api/client';
import type { ErrorCode } from '../../api/client';
import { changePreferences, getPreferences } from '../../api/preferences';
import { clearQueries } from '../../api/queries';
import { changePassword, getSession } from '../../api/session';
import { changeSettings, getSettings, maxCustomServers } from '../../api/settings';
import type { ApplyState, Provider, Settings as SettingsData, SettingsChange } from '../../api/settings';
import { getSystem } from '../../api/system';
import { fileSize, num } from '../../lib/format';
import { lengthProblem } from '../../lib/password';
import { useCommands } from '../../lib/platform';
import { plural } from '../../lib/plural';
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

const providerChoices: readonly { readonly value: Provider; readonly title: string; readonly text: string }[] = [
  { value: 'secure', title: 'Quad9 + Cloudflare Security', text: 'Додатково блокують шкідливі домени на своєму боці' },
  { value: 'cloudflare', title: 'Cloudflare', text: 'Найшвидший, без фільтрації' },
  { value: 'google', title: 'Google Public DNS', text: 'Без фільтрації' },
  { value: 'custom', title: 'Свій сервер', text: 'Адреса DoH, DoT або звичайного DNS' },
];

const settingsProblems: Partial<Record<ErrorCode, string>> = {
  bad_upstream:
    'Не вдалося прочитати адресу сервера. Приклади: 1.1.1.1, https://dns.example/dns-query, tcp-tls:dns.example:853.',
  bad_settings: 'DNS-сервер не зможе працювати з такими налаштуваннями.',
  bad_local_name:
    'Ім’я не підходить: потрібна адреса з домашньої мережі (192.168.x.x, 10.x.x.x, 172.16–31.x.x, fd…) і ім’я з латинських літер, цифр і дефісів.',
};

function settingsErrorText(err: unknown): string {
  return (err instanceof ApiError ? settingsProblems[err.code] : undefined) ?? errorText(err);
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
      showToast({ tone: 'success', text: 'Налаштування застосовано' });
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
      <PageHeader title="Налаштування" subtitle="DNS-сервер, блокування, журнал, сповіщення, доступ до панелі й AI-асистенти" />
      {apply !== null && <ApplyNotice state={apply} />}
      {/* a restore changes what every card shows: a new key loads them all again */}
      <div class="settings-grid" key={generation}>
        <div class="settings-column">
          {dnsCards}
          <DhcpCard />
          <StandbyCard
            onCopied={() => {
              setGeneration((g) => g + 1);
              reload();
            }}
          />
        </div>
        <div class="settings-column">
          {state.kind === 'ok' && <JournalCard settings={state.data} busy={busy} save={save} onCleared={reload} />}
          <LanguageCard />
          <NotificationsCard />
          <PasswordCard />
          <PasskeysCard />
          <HttpsCard />
          <SystemCard
            onRestored={() => {
              setGeneration((g) => g + 1);
              reload();
            }}
          />
          <UpdateCard />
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
          <Alert tone="info">Застосовуємо: DNS-сервер перезапускається — кілька секунд пристрої можуть чекати на відповідь.</Alert>
        </div>
      );
    case 'rejected':
      return (
        <div class="apply-notice">
          <Alert tone="error">
            DNS-сервер не запустився з цими налаштуваннями, тому працює з налаштуваннями з config.yml. Змініть налаштування,
            щоб спробувати ще раз.
          </Alert>
        </div>
      );
    case 'unsupported':
      return (
        <div class="apply-notice">
          <Alert tone="info">Налаштування збережуться, але застосуються лише після перезапуску spikehog: <code>{commands.restart}</code></Alert>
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
          <h2 id="provider-title">DNS-провайдер</h2>
          <p>Куди spikehog пересилає дозволені запити. Усі варіанти, крім свого сервера, — зашифровані (DNS over HTTPS).</p>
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
                {c.title}
                {c.value === 'secure' && <Badge tone="brand">Рекомендовано</Badge>}
              </span>
              <span class="choice-text">{c.text}</span>
            </span>
          </label>
        ))}
      </div>
      {chosen === 'custom' && (
        <form class="custom-servers" onSubmit={(e) => void saveServers(e)}>
          <label class="field-label" for="custom-servers">
            Адреси серверів — по одній на рядок, до {maxCustomServers}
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
          <p class="setting-text">
            Без шифрування (просто IP-адреса) провайдер і ваш інтернет-оператор бачать, які сайти ви відкриваєте.
          </p>
          <button type="submit" class="button button-primary" disabled={busy || servers.trim() === ''}>
            Зберегти сервери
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
        <h2 id="blocking-title">Блокування</h2>
      </div>
      <SettingRow title="Відповідь на заблокований запит" text="0.0.0.0 — сайт одразу бачить «немає з’єднання». NXDOMAIN — «домен не існує».">
        <Segmented
          label="Відповідь на заблокований запит"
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
      <SettingRow title="Оновлювати списки" text="Нові рекламні й фішингові домени з’являються щодня.">
        <Segmented
          label="Оновлювати списки"
          value={String(settings.refreshPeriodSec)}
          options={[
            { value: String(6 * hour), label: 'Кожні 6 год' },
            { value: String(24 * hour), label: 'Щодня' },
            { value: String(7 * 24 * hour), label: 'Щотижня' },
          ]}
          onChange={(v) => {
            if (!busy && Number(v) !== settings.refreshPeriodSec) {
              void save({ refreshPeriodSec: Number(v) });
            }
          }}
        />
      </SettingRow>
      <SettingRow title="Захист від DNS rebinding" text="Не дає сайтам з інтернету звертатися до пристроїв у вашій мережі.">
        <Toggle
          label="Захист від DNS rebinding"
          on={settings.rebinding}
          disabled={busy}
          onChange={(on) => void save({ rebinding: on })}
        />
      </SettingRow>
      <SettingRow title="Попереднє завантаження кешу" text="Популярні сайти відкриваються швидше. Трохи більше запитів до провайдера.">
        <Toggle
          label="Попереднє завантаження кешу"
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
    ? 'Не дає пристроям ходити повз spikehog через зашифрований DNS (DoH, DoT). На дитячих пристроях — завжди. Може зламати робочий VPN.'
    : 'У вашому config.yml немає списку doh. Його додає повторний запуск інсталятора.';

  return (
    <>
      <SettingRow title="Блокувати обхід DNS для всіх" text={text}>
        <Toggle
          label="Блокувати обхід DNS для всіх"
          on={settings.blockBypass}
          disabled={busy || (!settings.bypassAvailable && !settings.blockBypass)}
          onChange={(on) => void save({ blockBypass: on })}
        />
      </SettingRow>
      <p class="setting-text">
        Пристрій із DNS-сервером, прописаним вручну (наприклад, 8.8.8.8), DNS не зупинить. Це робить роутер: правило, що
        блокує вихідні з’єднання на порти 53 і 853 для всіх, крім spikehog.
      </p>
    </>
  );
}

function NRDRow({ settings, busy, save }: CardProps) {
  const text =
    settings.nrd === 'custom'
      ? 'Список нових доменів задано у вашому config.yml.'
      : 'Фішинг і шкідливе ПЗ часто живуть на доменах, зареєстрованих кілька днів тому. «Підозрілі» — лише схожі на згенеровані імена, легкий список. «Усі» — кожен домен за тиждень: ловить більше, але +40–70 МБ пам’яті й іноді блокує новий справжній сайт.';

  return (
    <SettingRow title="Блокувати нові домени" text={text}>
      <Segmented
        label="Блокувати нові домени"
        value={settings.nrd}
        options={[
          { value: 'off', label: 'Ні' },
          { value: 'generated', label: 'Підозрілі' },
          { value: 'all', label: 'Усі' },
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
          <h2 id="journal-title">Журнал і статистика</h2>
          <p>Зберігається лише на цьому пристрої</p>
        </div>
      </div>
      <SettingRow title="Зберігати журнал" text={`Зараз ${fileSize(settings.logBytes)} на диску`}>
        <Segmented
          label="Зберігати журнал"
          value={String(settings.logRetentionDays)}
          options={[
            { value: '1', label: '1 день' },
            { value: '7', label: '7 днів' },
            { value: '30', label: '30 днів' },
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
      showToast({ tone: 'success', text: `Журнал очищено: видалено ${num(n)} ${plural(n, 'запис', 'записи', 'записів')}` });
      setAsking(false);
      onCleared();
    } catch (err) {
      showToast({ tone: 'error', text: errorText(err) });
    } finally {
      setBusy(false);
    }
  };

  return (
    <SettingRow title="Очистити журнал" text="Видалити всі записи. Активність пристроїв обнулиться.">
      <button
        type="button"
        class="button button-danger button-small"
        onClick={() => {
          setAsking(true);
        }}
      >
        <Trash2 size={14} aria-hidden="true" />
        Очистити
      </button>
      {asking && (
        <ConfirmDialog
          icon={<Trash2 size={20} />}
          title="Очистити журнал?"
          confirmLabel="Очистити журнал"
          busy={busy}
          onConfirm={() => void clear()}
          onCancel={() => {
            setAsking(false);
          }}
        >
          {days > 0
            ? `Буде видалено всі записи за ${String(days)} ${plural(days, 'день', 'дні', 'днів')} (${fileSize(settings.logBytes)}).`
            : `Буде видалено всі записи (${fileSize(settings.logBytes)}).`}{' '}
          Загальна статистика на огляді не зміниться. Цю дію не можна скасувати.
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
    <SettingRow title="Приховувати адреси пристроїв" text="У журналі показувати лише назву, без IP.">
      <Toggle
        label="Приховувати адреси пристроїв"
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
      return `Новий пароль — щонайменше ${String(min)} символів.`;
    case 'too_long':
      return 'Новий пароль задовгий: до 72 байтів (близько 36 літер кирилицею).';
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
      showToast({ tone: 'success', text: 'Пароль змінено. Інші сесії завершено.' });
    } catch (err) {
      if (err instanceof ApiError && err.code === 'wrong_password') {
        const left = optionalNumber(err.body, 'attemptsLeft') ?? 0;
        setProblem(
          `Поточний пароль неправильний. Ще ${String(left)} ${plural(left, 'спроба', 'спроби', 'спроб')} — потім зміну пароля й вхід буде заблоковано на 1 хвилину.`,
        );
      } else if (err instanceof ApiError && err.code === 'locked') {
        const sec = optionalNumber(err.body, 'retryAfterSec') ?? 60;
        setProblem(`Забагато неправильних спроб. Спробуйте через ${String(sec)} с.`);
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
          <h2 id="password-title">Доступ до панелі</h2>
          <p>Відкривається лише з вашої домашньої мережі</p>
        </div>
      </div>
      <form class="password-form" onSubmit={(e) => void submit(e)} noValidate>
        <div class="password-fields">
          <PasswordField
            id="current-password"
            label="Поточний пароль"
            value={current}
            onInput={(v) => {
              setCurrent(v);
              setProblem(null);
            }}
            autoComplete="current-password"
          />
          <PasswordField
            id="next-password"
            label="Новий пароль"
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
          <p class="setting-text">Після зміни пароля інші сесії буде завершено.</p>
          <button type="submit" class="button button-secondary" disabled={busy || current === '' || next === ''}>
            Змінити пароль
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
            <SettingRow title="Адреса DNS-сервера" text="Вкажіть її як основний DNS у роутері.">
              <AddressBox label="Адреса DNS-сервера" address={system.data.dnsAddress} size="small" />
            </SettingRow>
          )}
          <SettingRow title={`Версія ${system.data.version}`} text={system.data.device ?? 'spikehog'}>
            <button
              type="button"
              class="button button-secondary button-small"
              onClick={() => {
                navigate('welcome');
              }}
            >
              <RouterIcon size={16} aria-hidden="true" />
              Налаштувати роутер
            </button>
          </SettingRow>
        </>
      );
      break;
  }

  return (
    <section class="card panel-card" aria-labelledby="system-title">
      <div class="card-head">
        <h2 id="system-title">Система</h2>
      </div>
      {body}
      <BackupRow onRestored={onRestored} />
    </section>
  );
}

type PendingRestore = { readonly backup: unknown; readonly summary: BackupSummary };

const tooLargeBackup = 'Файл завеликий для резервної копії spikehog.';

const restoreProblems: Partial<Record<ErrorCode, string>> = {
  bad_backup: 'Цей файл не вдалося відновити: він пошкоджений або зроблений новішою версією spikehog. Нічого не змінено.',
  bad_settings: 'DNS-сервер не зможе працювати з налаштуваннями з цієї копії, тому нічого не змінено.',
  bad_upstream: 'DNS-сервер не зможе працювати з налаштуваннями з цієї копії, тому нічого не змінено.',
  too_large: tooLargeBackup,
};

function restoreErrorText(err: unknown): string {
  return (err instanceof ApiError ? restoreProblems[err.code] : undefined) ?? errorText(err);
}

function restoreText({ rules, devices }: BackupSummary): string {
  const restored =
    devices > 0
      ? `назви й профілі ${num(devices)} ${plural(devices, 'пристрою', 'пристроїв', 'пристроїв')} і налаштування DNS-сервера — відновлено`
      : 'налаштування DNS-сервера — відновлено';

  return `Ваші правила буде замінено правилами з копії (${num(rules)}), ${restored}. Цю дію не можна скасувати.`;
}

function BackupRow({ onRestored }: { readonly onRestored: () => void }) {
  const input = useRef<HTMLInputElement>(null);
  const [pending, setPending] = useState<PendingRestore | null>(null);
  const [busy, setBusy] = useState(false);

  const pick = async (file: File) => {
    if (file.size > maxBackupBytes) {
      showToast({ tone: 'error', text: tooLargeBackup });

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
      showToast({ tone: 'error', text: 'Це не резервна копія spikehog. Виберіть файл, збережений кнопкою «Експорт».' });

      return;
    }

    setPending({ backup, summary });
  };

  const restore = async (p: PendingRestore) => {
    setBusy(true);
    try {
      const r = await restoreBackup(p.backup);
      const what = `${num(r.rules)} ${plural(r.rules, 'правило', 'правила', 'правил')}, ${num(r.devices)} ${plural(r.devices, 'пристрій', 'пристрої', 'пристроїв')}`;
      showToast({
        tone: 'success',
        text: r.settings ? `Відновлено з копії: ${what}. DNS-сервер перезапускається з налаштуваннями з копії.` : `Відновлено з копії: ${what}.`,
      });
      setPending(null);
      onRestored();
    } catch (err) {
      showToast({ tone: 'error', text: restoreErrorText(err) });
    } finally {
      setBusy(false);
    }
  };

  return (
    <SettingRow title="Резервна копія" text="Власні правила, пристрої й налаштування в одному файлі. Пароль туди не входить.">
      <div class="setting-buttons">
        <a class="button button-secondary button-small" href={backupURL} download>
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
          onChange={(e) => {
            const file = e.currentTarget.files?.[0];
            e.currentTarget.value = '';
            if (file !== undefined) {
              void pick(file);
            }
          }}
        />
      </div>
      {pending !== null && (
        <ConfirmDialog
          icon={<Upload size={20} />}
          title="Відновити з копії?"
          confirmLabel="Відновити"
          busy={busy}
          onConfirm={() => void restore(pending)}
          onCancel={() => {
            setPending(null);
          }}
        >
          {restoreText(pending.summary)}
        </ConfirmDialog>
      )}
    </SettingRow>
  );
}

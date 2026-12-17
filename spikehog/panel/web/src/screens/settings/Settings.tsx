import type { ComponentChildren } from 'preact';
import { Router as RouterIcon, Trash2 } from 'lucide-preact';
import { useEffect, useRef, useState } from 'preact/hooks';

import { ApiError, optionalNumber } from '../../api/client';
import type { ErrorCode } from '../../api/client';
import { getPreferences, setPreferences } from '../../api/preferences';
import { clearQueries } from '../../api/queries';
import { changePassword, getSession } from '../../api/session';
import { changeSettings, getSettings, maxCustomServers } from '../../api/settings';
import type { ApplyState, Provider, Settings as SettingsData, SettingsChange } from '../../api/settings';
import { getSystem } from '../../api/system';
import { fileSize, num } from '../../lib/format';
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
import { showToast } from '../../ui/toast';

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
};

function settingsErrorText(err: unknown): string {
  return (err instanceof ApiError ? settingsProblems[err.code] : undefined) ?? errorText(err);
}

export function Settings() {
  const [pending, setPending] = useState(false);
  const [state, reload, replace] = useLoad(getSettings, pending ? applyPollMs : undefined);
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
        </>
      );
      break;
  }

  return (
    <>
      <PageHeader title="Налаштування" subtitle="DNS-сервер, блокування, журнал і доступ до панелі" />
      {apply !== null && <ApplyNotice state={apply} />}
      <div class="settings-grid">
        <div class="settings-column">{dnsCards}</div>
        <div class="settings-column">
          {state.kind === 'ok' && <JournalCard settings={state.data} busy={busy} save={save} onCleared={reload} />}
          <PasswordCard />
          <SystemCard />
        </div>
      </div>
    </>
  );
}

function ApplyNotice({ state }: { readonly state: ApplyState }) {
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
          <Alert tone="info">Налаштування збережуться, але застосуються лише після перезапуску spikehog (docker compose restart).</Alert>
        </div>
      );
  }
}

type CardProps = {
  readonly settings: SettingsData;
  readonly busy: boolean;
  readonly save: (change: SettingsChange) => Promise<boolean>;
};

function SettingRow({ title, text, children }: { readonly title: string; readonly text: string; readonly children: ComponentChildren }) {
  return (
    <div class="setting-row">
      <div>
        <p class="setting-title">{title}</p>
        <p class="setting-text">{text}</p>
      </div>
      <div class="setting-control">{children}</div>
    </div>
  );
}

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
    </section>
  );
}

function Toggle(props: { readonly label: string; readonly on: boolean; readonly disabled: boolean; readonly onChange: (on: boolean) => void }) {
  return (
    <button
      type="button"
      role="switch"
      class="switch"
      aria-checked={props.on}
      aria-label={props.label}
      disabled={props.disabled}
      onClick={() => {
        props.onChange(!props.on);
      }}
    >
      <span class="switch-thumb" />
    </button>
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
      replace(await setPreferences({ hideAddresses }));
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

function PasswordCard() {
  const [session] = useLoad(getSession);
  const [current, setCurrent] = useState('');
  const [next, setNext] = useState('');
  const [problem, setProblem] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const min = session.kind === 'ok' ? session.data.minPasswordLength : 10;

  const submit = async (e: Event) => {
    e.preventDefault();
    if (next.length < min) {
      setProblem(`Новий пароль — щонайменше ${String(min)} символів.`);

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
        setProblem(`Новий пароль — щонайменше ${String(min)} символів.`);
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

function SystemCard() {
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
    </section>
  );
}

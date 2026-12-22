import { ChevronDown, Send, Trash2 } from 'lucide-preact';
import { useState } from 'preact/hooks';

import { ApiError } from '../../api/client';
import type { ErrorCode } from '../../api/client';
import { changeNotifications, getNotifications, removeChannel, testChannel } from '../../api/notifications';
import type { Channel, Notifications, NotificationsChange, NotifyEvents, ReportSchedule, TelegramInfo, TelegramProblem } from '../../api/notifications';
import { Alert } from '../../ui/Alert';
import { useLoad } from '../../lib/useLoad';
import { errorText } from '../../ui/errors';
import { LoadError, Skeleton } from '../../ui/Page';
import { SettingRow, Toggle } from '../../ui/SettingRow';
import { showToast } from '../../ui/toast';

const channelTitles: Readonly<Record<Channel, string>> = { telegram: 'Telegram', ntfy: 'ntfy' };

function notifyErrorText(err: unknown, channel: Channel): string {
  const problems: Partial<Record<ErrorCode, string>> = {
    bad_telegram: 'Перевірте токен бота (вигляд 123456:ABC…) і chat id (число або @назва каналу).',
    bad_telegram_users: 'Telegram id — це числа через кому, до 20 штук.',
    bad_ntfy: 'Адреса ntfy має вигляд https://<сервер>/<тема>, і сервер має бути в інтернеті, а не в домашній мережі.',
    notify_failed: `${channelTitles[channel]} не прийняв повідомлення. Перевірте налаштування каналу.`,
  };

  return (err instanceof ApiError ? problems[err.code] : undefined) ?? errorText(err);
}

const eventRows: readonly { readonly key: keyof NotifyEvents; readonly title: string; readonly text: string }[] = [
  { key: 'dnsDown', title: 'DNS-сервер не відповідає', text: 'І коли він знову запрацює. Без нього вся мережа без інтернету.' },
  {
    key: 'newDevice',
    title: 'Новий пристрій у мережі',
    text: 'Його назва або адреса. Якщо він у карантині, у Telegram будуть кнопки «Дозволити» і «Лишити в карантині».',
  },
  {
    key: 'kidsTime',
    title: 'Час без інтернету на дитячому пристрої',
    text: 'Коли за розкладом починається час без інтернету. У Telegram буде кнопка «+30 хв».',
  },
  { key: 'threat', title: 'Заблоковано загрозу', text: 'Фішинг або шкідливе ПЗ: який пристрій і куди звертався, раз на добу.' },
  { key: 'anomaly', title: 'Підозріла активність', text: 'Пристрій поводиться як заражений: шукає неіснуючі сайти, передає дані через DNS або засипає запитами.' },
  { key: 'report', title: 'Тижневий звіт', text: 'Запити, блокування, загрози, нові пристрої й підозріла активність за тиждень.' },
];

/** Monday first, as the week goes in Ukraine; the values are Date.getDay's. */
const weekdays: readonly { readonly value: number; readonly label: string }[] = [
  { value: 1, label: 'Понеділок' },
  { value: 2, label: 'Вівторок' },
  { value: 3, label: 'Середа' },
  { value: 4, label: 'Четвер' },
  { value: 5, label: 'П’ятниця' },
  { value: 6, label: 'Субота' },
  { value: 0, label: 'Неділя' },
];

const problemTexts: Readonly<Record<TelegramProblem, string>> = {
  conflict:
    'Telegram не передає натискання кнопок: у бота є webhook або його вже опитує інша програма, наприклад інший spikehog. Створіть для spikehog окремого бота.',
  unauthorized: 'Telegram не приймає токен бота. Вимкніть Telegram і підключіть заново.',
  unreachable: 'Немає зв’язку з Telegram, тож натискання кнопок не доходять.',
};

const hours = Array.from({ length: 24 }, (_, h) => h);

/** Settings → notifications: Telegram and ntfy, and which events to send. */
export function NotificationsCard() {
  const [state, reload, replace] = useLoad(getNotifications);
  const [busy, setBusy] = useState(false);

  const run = async (channel: Channel, action: () => Promise<Notifications | null>, done: string) => {
    setBusy(true);
    try {
      const next = await action();
      if (next !== null) {
        replace(next);
      }
      showToast({ tone: 'success', text: done });
    } catch (err) {
      showToast({ tone: 'error', text: notifyErrorText(err, channel) });
    } finally {
      setBusy(false);
    }
  };

  let body;
  switch (state.kind) {
    case 'loading':
      body = <Skeleton height={160} />;
      break;
    case 'error':
      body = <LoadError text={errorText(state.error)} onRetry={reload} />;
      break;
    case 'ok': {
      const n = state.data;
      const save = (channel: Channel, change: NotificationsChange) =>
        run(channel, () => changeNotifications(change), `${channelTitles[channel]} підключено. Надішліть тест, щоб перевірити.`);
      const actions = (channel: Channel) => ({
        test: () => run(channel, async () => (await testChannel(channel), null), 'Тестове сповіщення надіслано.'),
        remove: () => run(channel, () => removeChannel(channel), `${channelTitles[channel]} вимкнено.`),
      });

      body = (
        <>
          {n.telegram === null ? (
            <TelegramForm busy={busy} onSave={(t) => void save('telegram', { telegram: t })} />
          ) : (
            <>
              <ChannelRow title="Telegram" detail={`чат ${n.telegram.chatId}`} busy={busy} {...actions('telegram')} />
              {n.telegram.problem !== null && <Alert tone="error">{problemTexts[n.telegram.problem]}</Alert>}
              <TelegramUsersForm
                telegram={n.telegram}
                busy={busy}
                onSave={(telegramUsers) => void run('telegram', () => changeNotifications({ telegramUsers }), 'Збережено.')}
              />
            </>
          )}
          {n.ntfy === null ? (
            <NtfyForm busy={busy} onSave={(url) => void save('ntfy', { ntfy: { url } })} />
          ) : (
            <ChannelRow title="ntfy" detail={n.ntfy.server} busy={busy} {...actions('ntfy')} />
          )}
          {eventRows.map((e) => (
            <SettingRow key={e.key} title={e.title} text={e.text}>
              <Toggle
                label={e.title}
                on={n.events[e.key]}
                disabled={busy || (n.telegram === null && n.ntfy === null)}
                onChange={(on) =>
                  void run('telegram', () => changeNotifications({ events: { ...n.events, [e.key]: on } }), 'Збережено.')
                }
              />
            </SettingRow>
          ))}
          {n.events.report && (
            <ReportTimeRow
              schedule={n.report}
              disabled={busy || (n.telegram === null && n.ntfy === null)}
              onChange={(report) => void run('telegram', () => changeNotifications({ report }), 'Збережено.')}
            />
          )}
          <p class="setting-text">
            Якщо вимкнеться сам комп’ютер зі spikehog, сповістити він не зможе: для цього потрібна зовнішня перевірка, наприклад
            ping-монітор на роутері.
          </p>
        </>
      );
      break;
    }
  }

  return (
    <section class="card panel-card" aria-labelledby="notify-title">
      <div class="card-head">
        <div>
          <h2 id="notify-title">Сповіщення</h2>
          <p>Повідомлення в Telegram або ntfy, коли в мережі щось сталося</p>
        </div>
      </div>
      {body}
    </section>
  );
}

function ReportTimeRow({
  schedule,
  disabled,
  onChange,
}: {
  readonly schedule: ReportSchedule;
  readonly disabled: boolean;
  readonly onChange: (s: ReportSchedule) => void;
}) {
  return (
    <SettingRow title="Коли надсилати звіт" text="За годинником комп’ютера зі spikehog.">
      <span class="report-time">
        <label class="select">
          <span class="sr-only">День звіту</span>
          <select
            value={schedule.weekday}
            disabled={disabled}
            onChange={(e) => {
              onChange({ ...schedule, weekday: Number(e.currentTarget.value) });
            }}
          >
            {weekdays.map((d) => (
              <option key={d.value} value={d.value}>
                {d.label}
              </option>
            ))}
          </select>
          <ChevronDown size={16} aria-hidden="true" />
        </label>
        <label class="select">
          <span class="sr-only">Година звіту</span>
          <select
            value={schedule.hour}
            disabled={disabled}
            onChange={(e) => {
              onChange({ ...schedule, hour: Number(e.currentTarget.value) });
            }}
          >
            {hours.map((h) => (
              <option key={h} value={h}>
                {`${String(h).padStart(2, '0')}:00`}
              </option>
            ))}
          </select>
          <ChevronDown size={16} aria-hidden="true" />
        </label>
      </span>
    </SettingRow>
  );
}

type ChannelRowProps = {
  readonly title: string;
  readonly detail: string;
  readonly busy: boolean;
  readonly test: () => Promise<void>;
  readonly remove: () => Promise<void>;
};

function ChannelRow({ title, detail, busy, test, remove }: ChannelRowProps) {
  return (
    <SettingRow title={title} text={`Підключено · ${detail}`}>
      <span class="device-edit-actions">
        <button type="button" class="button button-ghost button-small" disabled={busy} onClick={() => void test()}>
          <Send size={14} aria-hidden="true" /> Тест
        </button>
        <button
          type="button"
          class="icon-button"
          aria-label={`Вимкнути ${title}`}
          disabled={busy}
          onClick={() => void remove()}
        >
          <Trash2 size={16} />
        </button>
      </span>
    </SettingRow>
  );
}

function TelegramForm({ busy, onSave }: { readonly busy: boolean; readonly onSave: (t: { botToken: string; chatId: string }) => void }) {
  const [botToken, setToken] = useState('');
  const [chatId, setChat] = useState('');

  return (
    <form
      class="notify-form"
      onSubmit={(e) => {
        e.preventDefault();
        onSave({ botToken: botToken.trim(), chatId: chatId.trim() });
      }}
    >
      <p class="setting-title">Telegram</p>
      <p class="setting-text">Створіть бота в @BotFather і напишіть йому; chat id покаже, наприклад, @userinfobot.</p>
      <label class="input">
        <span class="sr-only">Токен бота</span>
        <input
          type="password"
          autoComplete="off"
          placeholder="Токен бота"
          value={botToken}
          onInput={(e) => {
            setToken(e.currentTarget.value);
          }}
        />
      </label>
      <label class="input">
        <span class="sr-only">Chat id</span>
        <input
          placeholder="Chat id"
          value={chatId}
          onInput={(e) => {
            setChat(e.currentTarget.value);
          }}
        />
      </label>
      <button type="submit" class="button button-primary button-small" disabled={busy || botToken.trim() === '' || chatId.trim() === ''}>
        Підключити Telegram
      </button>
    </form>
  );
}

/** Who may press the buttons: Telegram user ids, for a group chat. */
function TelegramUsersForm({
  telegram,
  busy,
  onSave,
}: {
  readonly telegram: TelegramInfo;
  readonly busy: boolean;
  readonly onSave: (users: readonly number[]) => void;
}) {
  const [text, setText] = useState(telegram.users.join(', '));
  const parts = text.split(/[\s,]+/).filter((p) => p !== '');
  const valid = parts.every((p) => /^[1-9][0-9]{0,15}$/.test(p));

  return (
    <form
      class="notify-form"
      onSubmit={(e) => {
        e.preventDefault();
        onSave(parts.map(Number));
      }}
    >
      <p class="setting-text">
        Кнопки під повідомленнями може натиснути будь-хто в чаті, тож найкраще — особистий чат із ботом. Для групи впишіть, хто
        може натискати: їхні Telegram id покаже @userinfobot. Порожньо — будь-хто.
      </p>
      <label class="input">
        <span class="sr-only">Хто може натискати кнопки</span>
        <input
          inputMode="numeric"
          autoComplete="off"
          placeholder="Telegram id через кому"
          value={text}
          aria-invalid={!valid}
          onInput={(e) => {
            setText(e.currentTarget.value);
          }}
        />
      </label>
      {!valid && <p class="setting-text">Telegram id — це лише цифри.</p>}
      <button type="submit" class="button button-ghost button-small" disabled={busy || !valid}>
        Зберегти, хто може натискати
      </button>
    </form>
  );
}

function NtfyForm({ busy, onSave }: { readonly busy: boolean; readonly onSave: (url: string) => void }) {
  const [url, setURL] = useState('');

  return (
    <form
      class="notify-form"
      onSubmit={(e) => {
        e.preventDefault();
        onSave(url.trim());
      }}
    >
      <p class="setting-title">ntfy</p>
      <p class="setting-text">Тема ntfy працює як пароль: хто її знає, той читає повідомлення. Візьміть довгу випадкову назву.</p>
      <label class="input">
        <span class="sr-only">Адреса теми ntfy</span>
        <input
          type="url"
          autoComplete="off"
          placeholder="https://ntfy.sh/ваша-тема"
          value={url}
          onInput={(e) => {
            setURL(e.currentTarget.value);
          }}
        />
      </label>
      <button type="submit" class="button button-primary button-small" disabled={busy || url.trim() === ''}>
        Підключити ntfy
      </button>
    </form>
  );
}

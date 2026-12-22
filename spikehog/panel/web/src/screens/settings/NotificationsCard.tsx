import { ChevronDown, Send, Trash2 } from 'lucide-preact';
import { useState } from 'preact/hooks';

import { ApiError } from '../../api/client';
import type { ErrorCode } from '../../api/client';
import { changeNotifications, getNotifications, removeChannel, testChannel } from '../../api/notifications';
import type { Channel, Notifications, NotificationsChange, NotifyEvents, ReportSchedule, TelegramInfo, TelegramProblem } from '../../api/notifications';
import { t } from '../../i18n';
import type { Key } from '../../i18n';
import { Alert } from '../../ui/Alert';
import { useLoad } from '../../lib/useLoad';
import { ConfirmDialog } from '../../ui/ConfirmDialog';
import { errorText } from '../../ui/errors';
import { LoadError, Skeleton } from '../../ui/Page';
import { SettingRow, Toggle } from '../../ui/SettingRow';
import { showToast } from '../../ui/toast';

const channelTitles: Readonly<Record<Channel, string>> = { telegram: 'Telegram', ntfy: 'ntfy' };

function notifyErrorText(err: unknown, channel: Channel): string {
  const problems: Partial<Record<ErrorCode, Key>> = {
    bad_telegram: 'notify.badTelegram',
    bad_telegram_users: 'notify.badUsers',
    bad_ntfy: 'notify.badNtfy',
    notify_failed: 'notify.failed',
  };
  const key = err instanceof ApiError ? problems[err.code] : undefined;

  return key === undefined ? errorText(err) : t(key, { channel: channelTitles[channel] });
}

const eventRows: readonly { readonly key: keyof NotifyEvents; readonly title: Key; readonly text: Key }[] = [
  { key: 'dnsDown', title: 'notify.dnsDown', text: 'notify.dnsDownText' },
  { key: 'slowDns', title: 'notify.slowDns', text: 'notify.slowDnsText' },
  {
    key: 'newDevice',
    title: 'notify.newDevice',
    text: 'notify.newDeviceText',
  },
  {
    key: 'kidsTime',
    title: 'notify.kidsTime',
    text: 'notify.kidsTimeText',
  },
  { key: 'threat', title: 'notify.threat', text: 'notify.threatText' },
  { key: 'anomaly', title: 'notify.anomaly', text: 'notify.anomalyText' },
  { key: 'report', title: 'notify.report', text: 'notify.reportText' },
];

/** Monday first, as the week goes in Ukraine; the values are Date.getDay's. */
const weekdays: readonly { readonly value: number; readonly label: Key }[] = [
  { value: 1, label: 'weekday.mon' },
  { value: 2, label: 'weekday.tue' },
  { value: 3, label: 'weekday.wed' },
  { value: 4, label: 'weekday.thu' },
  { value: 5, label: 'weekday.fri' },
  { value: 6, label: 'weekday.sat' },
  { value: 0, label: 'weekday.sun' },
];

const problemTexts: Readonly<Record<TelegramProblem, Key>> = {
  conflict: 'notify.conflict',
  unauthorized: 'notify.unauthorized',
  unreachable: 'notify.unreachable',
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
        run(channel, () => changeNotifications(change), t('notify.connected', { channel: channelTitles[channel] }));
      const actions = (channel: Channel) => ({
        test: () => run(channel, async () => (await testChannel(channel), null), t('notify.testSent')),
        remove: () => run(channel, () => removeChannel(channel), t('notify.removed', { channel: channelTitles[channel] })),
      });

      body = (
        <>
          {n.telegram === null ? (
            <TelegramForm busy={busy} onSave={(tg) => void save('telegram', { telegram: tg })} />
          ) : (
            <>
              <ChannelRow title="Telegram" detail={t('notify.chat', { chat: n.telegram.chatId })} busy={busy} {...actions('telegram')} />
              {n.telegram.problem !== null && <Alert tone="error">{t(problemTexts[n.telegram.problem])}</Alert>}
              <TelegramUsersForm
                telegram={n.telegram}
                busy={busy}
                onSave={(telegramUsers) => void run('telegram', () => changeNotifications({ telegramUsers }), t('notify.saved'))}
              />
            </>
          )}
          {n.ntfy === null ? (
            <NtfyForm busy={busy} onSave={(url) => void save('ntfy', { ntfy: { url } })} />
          ) : (
            <ChannelRow title="ntfy" detail={n.ntfy.server} busy={busy} {...actions('ntfy')} />
          )}
          {eventRows.map((e) => (
            <SettingRow key={e.key} title={t(e.title)} text={t(e.text)}>
              <Toggle
                label={t(e.title)}
                on={n.events[e.key]}
                disabled={busy || (n.telegram === null && n.ntfy === null)}
                onChange={(on) =>
                  void run('telegram', () => changeNotifications({ events: { ...n.events, [e.key]: on } }), t('notify.saved'))
                }
              />
            </SettingRow>
          ))}
          {n.events.report && (
            <ReportTimeRow
              schedule={n.report}
              disabled={busy || (n.telegram === null && n.ntfy === null)}
              onChange={(report) => void run('telegram', () => changeNotifications({ report }), t('notify.saved'))}
            />
          )}
          <p class="setting-text">
            {t('notify.offline')}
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
          <h2 id="notify-title">{t('notify.title')}</h2>
          <p>{t('notify.text')}</p>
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
    <SettingRow title={t('notify.when')} text={t('notify.whenText')}>
      <span class="report-time">
        <label class="select">
          <span class="sr-only">{t('notify.day')}</span>
          <select
            value={schedule.weekday}
            disabled={disabled}
            onChange={(e) => {
              onChange({ ...schedule, weekday: Number(e.currentTarget.value) });
            }}
          >
            {weekdays.map((d) => (
              <option key={d.value} value={d.value}>
                {t(d.label)}
              </option>
            ))}
          </select>
          <ChevronDown size={16} aria-hidden="true" />
        </label>
        <label class="select">
          <span class="sr-only">{t('notify.hour')}</span>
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
  const [removing, setRemoving] = useState(false);

  return (
    <SettingRow title={title} text={t('notify.connectedDetail', { detail })}>
      <span class="device-edit-actions">
        <button type="button" class="button button-ghost button-small" disabled={busy} onClick={() => void test()}>
          <Send size={14} aria-hidden="true" /> {t('notify.test')}
        </button>
        <button
          type="button"
          class="icon-button"
          aria-label={t('notify.remove', { channel: title })}
          disabled={busy}
          onClick={() => {
            setRemoving(true);
          }}
        >
          <Trash2 size={16} />
        </button>
      </span>
      {removing && (
        <ConfirmDialog
          icon={<Trash2 size={20} />}
          title={t('notify.removeConfirm', { channel: title })}
          confirmLabel={t('notify.removeLabel')}
          busy={busy}
          onConfirm={() => {
            void remove().then(() => {
              setRemoving(false);
            });
          }}
          onCancel={() => {
            setRemoving(false);
          }}
        >
          {t('notify.removeText')}
        </ConfirmDialog>
      )}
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
      <p class="setting-text">{t('notify.botHint')}</p>
      <label class="input">
        <span class="sr-only">{t('notify.token')}</span>
        <input
          type="password"
          autoComplete="off"
          placeholder={t('notify.token')}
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
        {t('notify.connectTelegram')}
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
        {t('notify.usersHint')}
      </p>
      <label class="input">
        <span class="sr-only">{t('notify.users')}</span>
        <input
          inputMode="numeric"
          autoComplete="off"
          placeholder={t('notify.usersPlaceholder')}
          value={text}
          aria-invalid={!valid}
          onInput={(e) => {
            setText(e.currentTarget.value);
          }}
        />
      </label>
      {!valid && <p class="setting-text">{t('notify.digits')}</p>}
      <button type="submit" class="button button-ghost button-small" disabled={busy || !valid}>
        {t('notify.saveUsers')}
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
      <p class="setting-text">{t('notify.ntfyHint')}</p>
      <label class="input">
        <span class="sr-only">{t('notify.ntfyTopic')}</span>
        <input
          type="url"
          autoComplete="off"
          placeholder={t('notify.ntfyPlaceholder')}
          value={url}
          onInput={(e) => {
            setURL(e.currentTarget.value);
          }}
        />
      </label>
      <button type="submit" class="button button-primary button-small" disabled={busy || url.trim() === ''}>
        {t('notify.connectNtfy')}
      </button>
    </form>
  );
}

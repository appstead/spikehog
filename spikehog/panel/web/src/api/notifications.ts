import { asRecord, field, isBool, isNumber, isString, listField, request } from './client';

export const channels = ['telegram', 'ntfy'] as const;
export type Channel = (typeof channels)[number];

export interface NotifyEvents {
  readonly newDevice: boolean;
  readonly threat: boolean;
  readonly dnsDown: boolean;
  /** A device behaving unusually: many sites that do not exist, DNS tunnelling, a flood of queries. */
  readonly anomaly: boolean;
  /** The weekly report, at ReportSchedule. */
  readonly report: boolean;
  /** A kids device's schedule starts a time without internet; Telegram adds a "+30 хв" button. */
  readonly kidsTime: boolean;
  /** An upstream DNS server answered slowly for two 5-minute rounds in a row. */
  readonly slowDns: boolean;
}

/** Why Telegram does not hand the panel the presses of its buttons. */
export const telegramProblems = ['conflict', 'unauthorized', 'unreachable'] as const;
export type TelegramProblem = (typeof telegramProblems)[number];

export interface TelegramInfo {
  readonly chatId: string;
  /** Telegram user ids who may press the buttons; empty lets anyone in the chat. */
  readonly users: readonly number[];
  readonly problem: TelegramProblem | null;
}

/** When the weekly report goes out, by the spikehog machine's clock. */
export interface ReportSchedule {
  /** 0 is Sunday, as Date.getDay. */
  readonly weekday: number;
  /** 0 to 23. */
  readonly hour: number;
}

/** Which channels are set up; the bot token and the ntfy topic never leave the server. */
export interface Notifications {
  readonly telegram: TelegramInfo | null;
  readonly ntfy: { readonly server: string } | null;
  readonly events: NotifyEvents;
  readonly report: ReportSchedule;
}

export interface NotificationsChange {
  readonly telegram?: { readonly botToken: string; readonly chatId: string };
  readonly telegramUsers?: readonly number[];
  readonly ntfy?: { readonly url: string };
  readonly events?: NotifyEvents;
  readonly report?: ReportSchedule;
}

const isTelegramProblem = (v: unknown): v is TelegramProblem => telegramProblems.some((p) => p === v);

function parseTelegram(v: unknown): TelegramInfo {
  const o = asRecord(v);
  const problem = field(o, 'problem', isString);

  return {
    chatId: field(o, 'chatId', isString),
    users: listField(o, 'users', (u) => field({ u }, 'u', isNumber)),
    problem: isTelegramProblem(problem) ? problem : null,
  };
}

function parseNotifications(v: unknown): Notifications {
  const o = asRecord(v);
  const e = asRecord(o.events);
  const r = asRecord(o.report);

  return {
    telegram: o.telegram === null || o.telegram === undefined ? null : parseTelegram(o.telegram),
    ntfy: o.ntfy === null || o.ntfy === undefined ? null : { server: field(asRecord(o.ntfy), 'server', isString) },
    events: {
      newDevice: field(e, 'newDevice', isBool),
      threat: field(e, 'threat', isBool),
      dnsDown: field(e, 'dnsDown', isBool),
      anomaly: field(e, 'anomaly', isBool),
      report: field(e, 'report', isBool),
      kidsTime: field(e, 'kidsTime', isBool),
      slowDns: field(e, 'slowDns', isBool),
    },
    report: { weekday: field(r, 'weekday', isNumber), hour: field(r, 'hour', isNumber) },
  };
}

export async function getNotifications(): Promise<Notifications> {
  return parseNotifications(await request('GET', '/api/notifications'));
}

export async function changeNotifications(change: NotificationsChange): Promise<Notifications> {
  return parseNotifications(await request('PUT', '/api/notifications', change));
}

export async function removeChannel(channel: Channel): Promise<Notifications> {
  return parseNotifications(await request('DELETE', '/api/notifications', { channel }));
}

/** Sends a test message through one channel; fails with notify_failed when the channel refused it. */
export async function testChannel(channel: Channel): Promise<void> {
  await request('POST', '/api/notifications/test', { channel });
}

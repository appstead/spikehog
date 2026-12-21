import { asRecord, field, isBool, isString, request } from './client';

export const channels = ['telegram', 'ntfy'] as const;
export type Channel = (typeof channels)[number];

export interface NotifyEvents {
  readonly newDevice: boolean;
  readonly threat: boolean;
  readonly dnsDown: boolean;
  /** A device behaving unusually: many sites that do not exist, DNS tunnelling, a flood of queries. */
  readonly anomaly: boolean;
}

/** Which channels are set up; the bot token and the ntfy topic never leave the server. */
export interface Notifications {
  readonly telegram: { readonly chatId: string } | null;
  readonly ntfy: { readonly server: string } | null;
  readonly events: NotifyEvents;
}

export interface NotificationsChange {
  readonly telegram?: { readonly botToken: string; readonly chatId: string };
  readonly ntfy?: { readonly url: string };
  readonly events?: NotifyEvents;
}

function parseNotifications(v: unknown): Notifications {
  const o = asRecord(v);
  const e = asRecord(o.events);

  return {
    telegram: o.telegram === null || o.telegram === undefined ? null : { chatId: field(asRecord(o.telegram), 'chatId', isString) },
    ntfy: o.ntfy === null || o.ntfy === undefined ? null : { server: field(asRecord(o.ntfy), 'server', isString) },
    events: {
      newDevice: field(e, 'newDevice', isBool),
      threat: field(e, 'threat', isBool),
      dnsDown: field(e, 'dnsDown', isBool),
      anomaly: field(e, 'anomaly', isBool),
    },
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

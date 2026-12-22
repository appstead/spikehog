import {
  asRecord, field, isNumber, isString, listField, oneOf, optionalString, request, timeField,
} from './client';

export const statusFilters = ['all', 'blocked', 'threats', 'allowed'] as const;
export type StatusFilter = (typeof statusFilters)[number];

export const windows = ['1h', '24h', '7d'] as const;
export type Window = (typeof windows)[number];

export interface QueryFilter {
  readonly status: StatusFilter;
  /** A device's id: every address it uses. Wins over client. */
  readonly device: string | null;
  /** One address, when no device is known there; null with device, or for every device. */
  readonly client: string | null;
  /** Text the domain contains. */
  readonly q: string;
  readonly window: Window;
}

export interface BlockMatch {
  /** The list group of config.yml (ads, threats, mine, …). */
  readonly list: string;
  readonly rule: string | null;
}

export interface QueryEntry {
  readonly id: number;
  /** Epoch ms. */
  readonly time: number;
  readonly clientIp: string;
  readonly deviceName: string | null;
  readonly clientName: string | null;
  readonly domain: string;
  readonly type: string;
  readonly status: 'blocked' | 'allowed';
  /** Blocky's response type: RESOLVED, CACHED, BLOCKED, … */
  readonly responseType: string;
  readonly durationMs: number;
  readonly reason: string;
  readonly blockedBy: readonly BlockMatch[];
}

export interface QueryPage {
  readonly items: readonly QueryEntry[];
  readonly nextCursor: string | null;
}

export interface QueryCounts {
  readonly all: number;
  readonly blocked: number;
  readonly threats: number;
  readonly allowed: number;
}

export function parseMatch(v: unknown): BlockMatch {
  const o = asRecord(v);

  return { list: field(o, 'list', isString), rule: optionalString(o, 'rule') };
}

export function parseEntry(v: unknown): QueryEntry {
  const o = asRecord(v);

  return {
    id: field(o, 'id', isNumber),
    time: timeField(o, 'time'),
    clientIp: field(o, 'clientIp', isString),
    deviceName: optionalString(o, 'deviceName'),
    clientName: optionalString(o, 'clientName'),
    domain: field(o, 'domain', isString),
    type: field(o, 'type', isString),
    status: field(o, 'status', oneOf(['blocked', 'allowed'] as const)),
    responseType: field(o, 'responseType', isString),
    durationMs: field(o, 'durationMs', isNumber),
    reason: field(o, 'reason', isString),
    blockedBy: listField(o, 'blockedBy', parseMatch),
  };
}

function filterParams(f: QueryFilter): URLSearchParams {
  const p = new URLSearchParams({ window: f.window });
  if (f.device !== null) {
    p.set('device', f.device);
  } else if (f.client !== null) {
    p.set('client', f.client);
  }
  const q = f.q.trim();
  if (q !== '') {
    p.set('q', q);
  }

  return p;
}

export interface QueriesOptions {
  /** Continues after a page's nextCursor. */
  readonly cursor?: string;
  readonly signal?: AbortSignal;
}

export async function getQueries(f: QueryFilter, { cursor, ...options }: QueriesOptions = {}): Promise<QueryPage> {
  const p = filterParams(f);
  p.set('status', f.status);
  if (cursor !== undefined) {
    p.set('cursor', cursor);
  }

  const o = asRecord(await request('GET', `/api/queries?${p.toString()}`, undefined, options));

  return { items: listField(o, 'items', parseEntry), nextCursor: optionalString(o, 'nextCursor') };
}

export async function getQueryCounts(f: QueryFilter, options: Pick<QueriesOptions, 'signal'> = {}): Promise<QueryCounts> {
  const o = asRecord(await request('GET', `/api/queries/counts?${filterParams(f).toString()}`, undefined, options));

  return {
    all: field(o, 'all', isNumber),
    blocked: field(o, 'blocked', isNumber),
    threats: field(o, 'threats', isNumber),
    allowed: field(o, 'allowed', isNumber),
  };
}

/** Deletes the whole journal and returns how many entries went; Blocky's own statistics stay. */
export async function clearQueries(): Promise<number> {
  const o = asRecord(await request('DELETE', '/api/queries', {}));

  return field(o, 'deleted', isNumber);
}

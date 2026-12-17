import { asRecord, asString, field, isBool, isNumber, isString, listField, optionalNumber, optionalTime, request } from './client';

export interface ListGroup {
  /** The group's name in config.yml: ads, threats, mine, adult, or the user's own. */
  readonly name: string;
  /** URLs, files or inline rules. */
  readonly sources: readonly string[];
  /** Domains Blocky holds for the group; null when it cannot tell (statistics off). */
  readonly entries: number | null;
  readonly everyone: boolean;
  readonly kids: boolean;
}

export interface RefreshState {
  readonly running: boolean;
  readonly finishedAt: number | null;
  readonly failed: boolean;
}

export interface Lists {
  readonly groups: readonly ListGroup[];
  /** 0 means the lists are never downloaded again. */
  readonly refreshPeriodSec: number;
  readonly refresh: RefreshState;
}

function parseGroup(v: unknown): ListGroup {
  const o = asRecord(v);

  return {
    name: field(o, 'name', isString),
    sources: listField(o, 'sources', asString),
    entries: optionalNumber(o, 'entries'),
    everyone: field(o, 'everyone', isBool),
    kids: field(o, 'kids', isBool),
  };
}

export function parseRefresh(v: unknown): RefreshState {
  const o = asRecord(v);

  return { running: field(o, 'running', isBool), finishedAt: optionalTime(o, 'finishedAt'), failed: field(o, 'failed', isBool) };
}

export async function getLists(): Promise<Lists> {
  const o = asRecord(await request('GET', '/api/lists'));

  return {
    groups: listField(o, 'groups', parseGroup),
    refreshPeriodSec: field(o, 'refreshPeriodSec', isNumber),
    refresh: parseRefresh(o.refresh),
  };
}

export async function refreshLists(): Promise<RefreshState> {
  return parseRefresh(await request('POST', '/api/lists/refresh', {}));
}

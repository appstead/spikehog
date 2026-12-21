import { asRecord, field, isBool, isString, oneOf, optionalString, optionalTime, request } from './client';

export type UpdateState = 'downloading' | 'installing' | 'done' | 'rolled_back' | 'refused' | 'failed';

const updateStates: readonly UpdateState[] = ['downloading', 'installing', 'done', 'rolled_back', 'refused', 'failed'];

/** How the last update went, as spikehog-update wrote it; reason is one of its own words. */
export interface UpdateResult {
  readonly state: UpdateState;
  readonly version: string;
  readonly from: string | null;
  readonly reason: string | null;
}

export interface UpdateInfo {
  /** The running release; "dev" for a build without one. */
  readonly current: string;
  /** The newest published release, null before the first check or with checks off. */
  readonly latest: string | null;
  readonly available: boolean;
  /** Epoch milliseconds of the last check. */
  readonly checkedAt: number | null;
  readonly checkOff: boolean;
  /** This install updates itself when asked (a native install); otherwise the installer does it. */
  readonly updater: boolean;
  /** An update was asked for and has not finished. */
  readonly pending: boolean;
  readonly last: UpdateResult | null;
}

function parseResult(v: unknown): UpdateResult {
  const o = asRecord(v);

  return {
    state: field(o, 'state', oneOf(updateStates)),
    version: field(o, 'version', isString),
    from: optionalString(o, 'from'),
    reason: optionalString(o, 'reason'),
  };
}

export function parseUpdateInfo(v: unknown): UpdateInfo {
  const o = asRecord(v);

  return {
    current: field(o, 'current', isString),
    latest: optionalString(o, 'latest'),
    available: field(o, 'available', isBool),
    checkedAt: optionalTime(o, 'checkedAt'),
    checkOff: field(o, 'checkOff', isBool),
    updater: field(o, 'updater', isBool),
    pending: field(o, 'pending', isBool),
    last: o.last === undefined || o.last === null ? null : parseResult(o.last),
  };
}

export async function getUpdate(): Promise<UpdateInfo> {
  return parseUpdateInfo(await request('GET', '/api/update'));
}

/** Asks this install's updater for release version; the answer says the update is pending. */
export async function startUpdate(version: string): Promise<UpdateInfo> {
  return parseUpdateInfo(await request('POST', '/api/update', { version }));
}

import {
  asRecord, field, isBool, isNumber, isString, listField, oneOf, optionalString, optionalTime, request, timeField,
} from './client';

/** Why the last sync of a standby failed (standby.go). */
export type SyncErrorCode =
  | 'primary_unreachable'
  | 'primary_not_spikehog'
  | 'primary_changed'
  | 'primary_bad_token'
  | 'primary_wrong_scope'
  | 'primary_failed'
  | 'sync_refused'
  | 'sync_version';

const syncErrorCodes: readonly SyncErrorCode[] = [
  'primary_unreachable', 'primary_not_spikehog', 'primary_changed', 'primary_bad_token', 'primary_wrong_scope',
  'primary_failed', 'sync_refused', 'sync_version',
];

/** This spikehog's primary, when it is a standby. */
export interface PrimaryInfo {
  /** host:port of the primary's HTTPS. */
  readonly address: string;
  /** SHA-256 of the primary's certificate authority, pinned when paired. */
  readonly fingerprint: string;
  readonly pairedAt: number;
  readonly lastSync: number | null;
  readonly lastTry: number | null;
  readonly error: SyncErrorCode | null;
  /** The primary's clock minus this one's, in seconds; 0 when they agree within a minute. */
  readonly clockSkewSec: number;
  readonly release: string | null;
}

/** A standby as the primary last heard from it. */
export interface StandbyInfo {
  readonly address: string;
  readonly name: string;
  readonly release: string;
  readonly lastSync: number;
  /** It runs another backup version: it copies nothing until both are updated. */
  readonly versionMismatch: boolean;
  /** It answered a DNS query just now. */
  readonly dns: boolean;
}

export interface StandbyView {
  /** This machine's name: each spikehog keeps its own journal. */
  readonly node: string;
  readonly primary: PrimaryInfo | null;
  readonly standbys: readonly StandbyInfo[];
}

/** An unknown code from a newer panel reads as a generic failure rather than breaking the page. */
function syncError(o: Record<string, unknown>): SyncErrorCode | null {
  const v = optionalString(o, 'error');
  if (v === null) {
    return null;
  }

  return oneOf(syncErrorCodes)(v) ? v : 'primary_failed';
}

function parsePrimary(v: unknown): PrimaryInfo | null {
  if (v === undefined || v === null) {
    return null;
  }

  const o = asRecord(v);

  return {
    address: field(o, 'address', isString),
    fingerprint: field(o, 'fingerprint', isString),
    pairedAt: timeField(o, 'pairedAt'),
    lastSync: optionalTime(o, 'lastSync'),
    lastTry: optionalTime(o, 'lastTry'),
    error: syncError(o),
    clockSkewSec: o.clockSkewSec === undefined ? 0 : field(o, 'clockSkewSec', isNumber),
    release: optionalString(o, 'release'),
  };
}

function parseStandby(v: unknown): StandbyInfo {
  const o = asRecord(v);

  return {
    address: field(o, 'address', isString),
    name: field(o, 'name', isString),
    release: field(o, 'release', isString),
    lastSync: timeField(o, 'lastSync'),
    versionMismatch: field(o, 'versionMismatch', isBool),
    dns: field(o, 'dns', isBool),
  };
}

export function parseStandbyView(v: unknown): StandbyView {
  const o = asRecord(v);

  return {
    node: field(o, 'node', isString),
    primary: parsePrimary(o.primary),
    standbys: listField(o, 'standbys', parseStandby),
  };
}

export async function getStandby(): Promise<StandbyView> {
  return parseStandbyView(await request('GET', '/api/standby'));
}

/** Pairing connects to the primary and copies it once: it takes as long as a restore. */
const pairTimeoutMs = 60_000;

/** The fingerprint of the CA that answers at address, to compare with the primary's; sends no token. */
export async function getPrimaryFingerprint(address: string): Promise<string> {
  return field(asRecord(await request('POST', '/api/standby/fingerprint', { address })), 'fingerprint', isString);
}

export interface Pairing {
  readonly address: string;
  readonly token: string;
  /** The fingerprint the user confirmed; the panel sends the token to no other certificate. */
  readonly fingerprint: string;
}

/** Makes this spikehog a standby of the primary, whose CA it pins. */
export async function pairStandby(p: Pairing): Promise<void> {
  await request('POST', '/api/standby', p, { timeoutMs: pairTimeoutMs });
}

export async function unpairStandby(): Promise<void> {
  await request('DELETE', '/api/standby', {});
}

export async function syncStandbyNow(): Promise<void> {
  await request('POST', '/api/standby/sync', {}, { timeoutMs: pairTimeoutMs });
}

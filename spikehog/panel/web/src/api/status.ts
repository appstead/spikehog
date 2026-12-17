import { asRecord, field, isBool, optionalNumber, request } from './client';

export interface ProtectionStatus {
  readonly enabled: boolean;
  /** Seconds until a timed pause ends; null when not paused or paused without an end. */
  readonly resumesInSec: number | null;
}

export function parseStatus(v: unknown): ProtectionStatus {
  const o = asRecord(v);

  return { enabled: field(o, 'enabled', isBool), resumesInSec: optionalNumber(o, 'resumesInSec') };
}

export async function getStatus(): Promise<ProtectionStatus> {
  return parseStatus(await request('GET', '/api/status'));
}

/** Fired after this tab pauses or resumes protection, so every view of the status catches up. */
export const statusChanged = 'spikehog:status';

export async function pause(minutes: number): Promise<ProtectionStatus> {
  const st = parseStatus(await request('POST', '/api/pause', { minutes }));
  dispatchEvent(new Event(statusChanged));

  return st;
}

export async function resume(): Promise<ProtectionStatus> {
  const st = parseStatus(await request('POST', '/api/resume', {}));
  dispatchEvent(new Event(statusChanged));

  return st;
}

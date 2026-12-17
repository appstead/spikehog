import { asRecord, field, isBool, request } from './client';

/** The panel's own choices; changing one does not restart the DNS server. */
export interface Preferences {
  /** The journal shows device names without IP addresses. */
  readonly hideAddresses: boolean;
}

export function parsePreferences(v: unknown): Preferences {
  const o = asRecord(v);

  return { hideAddresses: field(o, 'hideAddresses', isBool) };
}

export async function getPreferences(): Promise<Preferences> {
  return parsePreferences(await request('GET', '/api/preferences'));
}

/** Saves prefs in place of every saved preference. */
export async function setPreferences(prefs: Preferences): Promise<Preferences> {
  return parsePreferences(await request('PUT', '/api/preferences', prefs));
}

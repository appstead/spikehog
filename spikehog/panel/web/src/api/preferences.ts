import { asRecord, field, isBool, request } from './client';

/** The panel's own choices; changing one does not restart the DNS server. */
export interface Preferences {
  /** The journal shows device names without IP addresses. */
  readonly hideAddresses: boolean;
  /** Plain HTTP redirects to HTTPS; the server takes it on only from a page served over HTTPS. */
  readonly httpsOnly: boolean;
  /** Browsers keep to HTTPS for a year (HSTS); it needs httpsOnly. */
  readonly hsts: boolean;
  /** No daily look at the project's releases. */
  readonly updateCheckOff: boolean;
}

export function parsePreferences(v: unknown): Preferences {
  const o = asRecord(v);

  return {
    hideAddresses: field(o, 'hideAddresses', isBool),
    httpsOnly: field(o, 'httpsOnly', isBool),
    hsts: field(o, 'hsts', isBool),
    updateCheckOff: field(o, 'updateCheckOff', isBool),
  };
}

export async function getPreferences(): Promise<Preferences> {
  return parsePreferences(await request('GET', '/api/preferences'));
}

/**
 * Changes some preferences. The server replaces them all, so the others are read fresh first: a copy one
 * card loaded earlier would undo what another card changed since (HTTPS only, for one).
 */
export async function changePreferences(change: Partial<Preferences>): Promise<Preferences> {
  const current = await getPreferences();

  return parsePreferences(await request('PUT', '/api/preferences', { ...current, ...change }));
}

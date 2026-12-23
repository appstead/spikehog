import { isLang } from '../i18n';
import type { Lang } from '../i18n';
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
  /** The panel's and its messages' language; null leaves the panel to the browser's, the messages Ukrainian. */
  readonly language: Lang | null;
}

export function parsePreferences(v: unknown): Preferences {
  const o = asRecord(v);

  return {
    hideAddresses: field(o, 'hideAddresses', isBool),
    httpsOnly: field(o, 'httpsOnly', isBool),
    hsts: field(o, 'hsts', isBool),
    updateCheckOff: field(o, 'updateCheckOff', isBool),
    language: isLang(o.language) ? o.language : null,
  };
}

/** The body PUT /api/preferences takes: no language is the absent field. */
function body(p: Preferences): Record<string, unknown> {
  const { language, ...rest } = p;

  return language === null ? rest : { ...rest, language };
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

  return parsePreferences(await request('PUT', '/api/preferences', body({ ...current, ...change })));
}

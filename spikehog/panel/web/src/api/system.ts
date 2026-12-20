import { asRecord, field, isBool, isNumber, isString, optionalString, request } from './client';

export interface SystemInfo {
  readonly version: string;
  /** The address devices use as their DNS server; null when the panel cannot tell. */
  readonly dnsAddress: string | null;
  /** The board, e.g. "Raspberry Pi 4 Model B Rev 1.4"; null on machines that do not name it. */
  readonly device: string | null;
}

export async function getSystem(): Promise<SystemInfo> {
  const o = asRecord(await request('GET', '/api/system'));

  return {
    version: field(o, 'version', isString),
    dnsAddress: optionalString(o, 'dnsAddress'),
    device: optionalString(o, 'device'),
  };
}

export interface SetupCheck {
  readonly dns: { readonly ok: boolean; readonly ms: number };
  /** entries: blocked domains over all lists. */
  readonly lists: { readonly ok: boolean; readonly entries: number };
  /** seen: this device's queries reached spikehog in the last 10 minutes. */
  readonly thisDevice: { readonly ip: string; readonly seen: boolean };
}

/**
 * Whether a lookup of the probe name with this token reached spikehog (see lib/browserProbe). False can also
 * mean the query log has not been written yet: ask again for a few seconds.
 */
export async function checkBrowser(token: string): Promise<boolean> {
  const o = asRecord(await request('GET', `/api/check/browser?token=${encodeURIComponent(token)}`));

  return field(o, 'seen', isBool);
}

export async function getCheck(): Promise<SetupCheck> {
  const o = asRecord(await request('GET', '/api/check'));
  const dns = asRecord(o.dns);
  const lists = asRecord(o.lists);
  const device = asRecord(o.thisDevice);

  return {
    dns: { ok: field(dns, 'ok', isBool), ms: field(dns, 'ms', isNumber) },
    lists: { ok: field(lists, 'ok', isBool), entries: field(lists, 'entries', isNumber) },
    thisDevice: { ip: field(device, 'ip', isString), seen: field(device, 'seen', isBool) },
  };
}

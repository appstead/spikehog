import { asRecord, asString, field, isBool, isNumber, listField, oneOf, request } from './client';

export const providers = ['secure', 'cloudflare', 'google', 'custom'] as const;
export type Provider = (typeof providers)[number];

/** custom: config.yml asks for something the panel does not offer (an IP address, for one). */
export const blockTypes = ['zeroIp', 'nxDomain', 'custom'] as const;
export type BlockType = (typeof blockTypes)[number];

/**
 * applied: the DNS server runs with these settings; pending: it is restarting with them; rejected: it could
 * not run with them and runs on config.yml alone; unsupported: nothing restarts it (spikehog-dns is absent).
 */
/**
 * Newly registered domains blocked for every device: generated — machine-made names of the last 7 days (light);
 * all — every domain of the last 7 days (+40–70 MB of memory); custom — config.yml defines the list itself.
 */
export const nrdLevels = ['off', 'generated', 'all', 'custom'] as const;
export type NRDLevel = (typeof nrdLevels)[number];

export const applyStates = ['applied', 'pending', 'rejected', 'unsupported'] as const;
export type ApplyState = (typeof applyStates)[number];

export interface Settings {
  readonly provider: Provider;
  /** The servers as the DNS server spells them (https://dns.google/dns-query, tcp+udp:1.1.1.1). */
  readonly servers: readonly string[];
  readonly blockType: BlockType;
  /** 0 means the lists are never downloaded again. */
  readonly refreshPeriodSec: number;
  readonly rebinding: boolean;
  readonly prefetching: boolean;
  /** 0 keeps the journal forever. */
  readonly logRetentionDays: number;
  /** Devices without a profile are blocked from encrypted DNS servers too (kids devices always are). */
  readonly blockBypass: boolean;
  /** False when config.yml has no doh list group (one from before 0.4). */
  readonly bypassAvailable: boolean;
  readonly nrd: NRDLevel;
  readonly logBytes: number;
  readonly apply: ApplyState;
}

/** A change to some settings; the others keep their values. servers goes with provider 'custom' only. */
export interface SettingsChange {
  readonly provider?: Provider;
  readonly servers?: readonly string[];
  readonly blockType?: Exclude<BlockType, 'custom'>;
  readonly refreshPeriodSec?: number;
  readonly rebinding?: boolean;
  readonly prefetching?: boolean;
  readonly logRetentionDays?: number;
  readonly blockBypass?: boolean;
  readonly nrd?: Exclude<NRDLevel, 'custom'>;
}

/** At most this many own servers. */
export const maxCustomServers = 4;

export function parseSettings(v: unknown): Settings {
  const o = asRecord(v);

  return {
    provider: field(o, 'provider', oneOf(providers)),
    servers: listField(o, 'servers', asString),
    blockType: field(o, 'blockType', oneOf(blockTypes)),
    refreshPeriodSec: field(o, 'refreshPeriodSec', isNumber),
    rebinding: field(o, 'rebinding', isBool),
    prefetching: field(o, 'prefetching', isBool),
    logRetentionDays: field(o, 'logRetentionDays', isNumber),
    blockBypass: field(o, 'blockBypass', isBool),
    bypassAvailable: field(o, 'bypassAvailable', isBool),
    nrd: field(o, 'nrd', oneOf(nrdLevels)),
    logBytes: field(o, 'logBytes', isNumber),
    apply: field(o, 'apply', oneOf(applyStates)),
  };
}

export async function getSettings(): Promise<Settings> {
  return parseSettings(await request('GET', '/api/settings'));
}

/** Saves a change; the DNS server restarts with it within seconds (apply is 'pending' until then). */
export async function changeSettings(change: SettingsChange): Promise<Settings> {
  return parseSettings(await request('PUT', '/api/settings', change));
}

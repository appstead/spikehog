import { asRecord, field, isBool, isString, listField, oneOf, optionalTime, request } from './client';
import { profiles } from './devices';
import type { Profile } from './devices';
import { parseMatch } from './queries';
import type { BlockMatch } from './queries';
import { parseRule } from './rules';
import type { Rule } from './rules';

/** Who decides a site check's answer (sitecheck.go). */
export const siteCauses = ['paused', 'pause', 'iot', 'quarantine', 'schedule', 'rule', 'list', 'allowRule', 'none'] as const;
export type SiteCause = (typeof siteCauses)[number];

export interface SiteCheckDevice {
  readonly id: string;
  readonly name: string;
  readonly ip: string;
  readonly profile: Profile;
}

export interface SiteCheck {
  readonly domain: string;
  /** null: a device without a profile. */
  readonly device: SiteCheckDevice | null;
  readonly blocked: boolean;
  readonly cause: SiteCause;
  readonly blockedBy: readonly BlockMatch[];
  /** The user's rules that cover the domain. */
  readonly rules: readonly Rule[];
  /** When the device's pause ends (cause pause), or its schedule lets it back on (cause schedule). */
  readonly until: number | null;
}

function parseDevice(v: unknown): SiteCheckDevice {
  const o = asRecord(v);

  return {
    id: field(o, 'id', isString),
    name: field(o, 'name', isString),
    ip: field(o, 'ip', isString),
    profile: field(o, 'profile', oneOf(profiles)),
  };
}

export function parseSiteCheck(v: unknown): SiteCheck {
  const o = asRecord(v);

  return {
    domain: field(o, 'domain', isString),
    device: o.device === null ? null : parseDevice(o.device),
    blocked: field(o, 'blocked', isBool),
    cause: field(o, 'cause', oneOf(siteCauses)),
    blockedBy: listField(o, 'blockedBy', parseMatch),
    rules: listField(o, 'rules', parseRule),
    until: optionalTime(o, 'until'),
  };
}

/** Why domain is blocked or not, for a device (its id) or for any device without a profile (null). */
export async function checkSite(domain: string, device: string | null): Promise<SiteCheck> {
  const q = new URLSearchParams({ domain });
  if (device !== null) {
    q.set('device', device);
  }

  return parseSiteCheck(await request('GET', `/api/check/site?${q.toString()}`));
}

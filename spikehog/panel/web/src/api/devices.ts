import {
  asRecord, asString, field, isBool, isNumber, isRecord, isString, listField, oneOf, optionalString, request, timeField,
} from './client';

export const deviceKinds = [
  'phone', 'tablet', 'laptop', 'desktop', 'tv', 'console', 'speaker', 'camera', 'iot', 'other',
] as const;
export type DeviceKind = (typeof deviceKinds)[number];

export const profiles = ['standard', 'kids'] as const;
export type Profile = (typeof profiles)[number];

/** The panel's limit on a device name, in characters. */
export const maxDeviceName = 40;

export interface Device {
  readonly id: string;
  /** The address to show: IPv4 when the device has one. */
  readonly ip: string;
  readonly addresses: readonly string[];
  readonly mac: string | null;
  readonly name: string | null;
  readonly kind: DeviceKind | null;
  readonly profile: Profile;
  /** What the router told Blocky. */
  readonly hostname: string | null;
  readonly queriesDay: number;
  readonly blockedDay: number;
  readonly firstSeen: number;
  readonly lastSeen: number;
  readonly online: boolean;
  readonly new: boolean;
}

export interface DeviceList {
  readonly devices: readonly Device[];
  readonly counts: { readonly all: number; readonly online: number; readonly new: number };
  /** List groups the kids profile adds; empty means safe search only. */
  readonly kidsGroups: readonly string[];
}

/** What to change on a device; an absent field keeps what the panel has, which another tab may have changed. */
export interface DeviceChange {
  /** Empty removes the name. */
  readonly name?: string;
  /** null removes the kind. */
  readonly kind?: DeviceKind | null;
  readonly profile?: Profile;
}

export interface DeviceUpdate {
  readonly id: string;
  /** Blocky uses the profile change already. */
  readonly applied: boolean;
}

const isKind = oneOf(deviceKinds);

export function parseDevice(v: unknown): Device {
  const o = asRecord(v);
  const kind = optionalString(o, 'kind');

  return {
    id: field(o, 'id', isString),
    ip: field(o, 'ip', isString),
    addresses: listField(o, 'addresses', asString),
    mac: optionalString(o, 'mac'),
    name: optionalString(o, 'name'),
    kind: kind === null ? null : field(o, 'kind', isKind),
    profile: field(o, 'profile', oneOf(profiles)),
    hostname: optionalString(o, 'hostname'),
    queriesDay: field(o, 'queriesDay', isNumber),
    blockedDay: field(o, 'blockedDay', isNumber),
    firstSeen: timeField(o, 'firstSeen'),
    lastSeen: timeField(o, 'lastSeen'),
    online: field(o, 'online', isBool),
    new: field(o, 'new', isBool),
  };
}

export async function getDevices(): Promise<DeviceList> {
  const o = asRecord(await request('GET', '/api/devices'));
  const counts = asRecord(o.counts);

  return {
    devices: listField(o, 'devices', parseDevice),
    counts: {
      all: field(counts, 'all', isNumber),
      online: field(counts, 'online', isNumber),
      new: field(counts, 'new', isNumber),
    },
    kidsGroups: listField(o, 'kidsGroups', asString),
  };
}

export async function updateDevice(id: string, change: DeviceChange): Promise<DeviceUpdate> {
  const o = asRecord(
    await request('PUT', '/api/devices', {
      id,
      ...(change.name === undefined ? {} : { name: change.name }),
      ...(change.kind === undefined ? {} : { kind: change.kind ?? '' }),
      ...(change.profile === undefined ? {} : { profile: change.profile }),
    }),
  );

  return { id: field(o, 'id', isString), applied: field(o, 'applied', isBool) };
}

/** GET downloads the devices file (the panel names it); the browser sends the session cookie. */
export const devicesExportURL = '/api/devices/export';

/** What a file holds for a devices import, to say so first; null when it is no devices file or backup. */
export interface DevicesFileSummary {
  readonly devices: number;
}

/** A devices file, or a full backup: an import takes its devices alone. */
export function summarizeDevicesFile(v: unknown): DevicesFileSummary | null {
  if (!isRecord(v) || v.version !== 1 || (v.format !== 'spikehog-devices' && v.format !== 'spikehog-backup')) {
    return null;
  }

  return { devices: Array.isArray(v.devices) ? v.devices.length : 0 };
}

export interface DevicesImport {
  /** Devices spikehog had not seen: it knows them once they connect. */
  readonly added: number;
  /** Devices it knew, found by MAC address (by IP address for one without). */
  readonly updated: number;
}

/** Imports a parsed devices file as it is; the panel checks every device before it changes any. */
export async function importDevices(file: unknown): Promise<DevicesImport> {
  const o = asRecord(await request('POST', '/api/devices/import', file));

  return { added: field(o, 'added', isNumber), updated: field(o, 'updated', isNumber) };
}

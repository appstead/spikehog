import {
  asRecord, asString, field, isBool, isNumber, isRecord, isString, listField, oneOf, optionalString, optionalTime, request,
  timeField,
} from './client';
import { isKnownBackup } from './backup';

export const deviceKinds = [
  'phone', 'tablet', 'laptop', 'desktop', 'tv', 'console', 'speaker', 'camera', 'iot', 'other',
] as const;
export type DeviceKind = (typeof deviceKinds)[number];

export const profiles = ['standard', 'kids', 'iot'] as const;
export type Profile = (typeof profiles)[number];

/** List groups a kids device can have besides its profile's. */
export const categories = ['social', 'gaming', 'gambling', 'video'] as const;
export type Category = (typeof categories)[number];

/** What a device the user has not approved gets: '' the network's defaults (quarantine off), filter the kids lists, block no internet. */
export const quarantineModes = ['', 'filter', 'block'] as const;
export type QuarantineMode = (typeof quarantineModes)[number];

/** The panel's limit on a device name, in characters. */
export const maxDeviceName = 40;

export const weekDays = ['mon', 'tue', 'wed', 'thu', 'fri', 'sat', 'sun'] as const;
export type WeekDay = (typeof weekDays)[number];

/** A weekly window without internet, on the spikehog host's clock; "22:00"–"07:00" ends the next morning. */
export interface ScheduleWindow {
  readonly days: readonly WeekDay[];
  readonly from: string;
  readonly to: string;
}

/** A kids device's timetable: windows without internet, and the domains reachable in them. */
export interface DeviceSchedule {
  readonly blocked: readonly ScheduleWindow[];
  readonly allow: readonly string[];
}

/** blocked: no internet; kids: the kids profile, whatever the schedule says. */
/** Devices a pause would cut more than themselves off: the router, and the machine spikehog runs on. */
export const deviceRoles = ['router', 'spikehog'] as const;
export type DeviceRole = (typeof deviceRoles)[number];

/** The pause lengths the panel offers, in minutes. */
export const pauseMinutes = [15, 30, 60, 120] as const;

export const modes = ['kids', 'blocked'] as const;
export type Mode = (typeof modes)[number];

export interface Override {
  readonly mode: Mode;
  readonly until: number;
}

/** The panel's limit on an iot device's list. */
export const maxIoTAllow = 300;

/** The panel's limits on a schedule and on an override. */
export const maxWindows = 14;
export const maxAllow = 50;
export const maxOverrideMinutes = 720;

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
  /** The brand the MAC address belongs to, when spikehog knows it. */
  readonly vendor: string | null;
  /** The MAC address is one the device made up (a phone's private Wi-Fi address): it names no brand. */
  readonly privateMac: boolean;
  readonly queriesDay: number;
  readonly blockedDay: number;
  readonly firstSeen: number;
  readonly lastSeen: number;
  readonly online: boolean;
  readonly new: boolean;
  readonly schedule: DeviceSchedule | null;
  /** A pause (blocked, any device) or a kids device's extra time (kids); only while it lasts. */
  readonly override: Override | null;
  readonly role: DeviceRole | null;
  /** What a kids device with a timetable gets now, until modeUntil; null without a timetable. */
  readonly mode: Mode | null;
  readonly modeUntil: number | null;
  readonly categories: readonly Category[];
  /** Waits for the user's approval while quarantine is on. */
  readonly quarantined: boolean;
  /** An iot device's list: the domains it may reach. */
  readonly iotAllow: readonly string[];
  /** While an iot device's list is learned: since when; it resolves like a standard device meanwhile. */
  readonly learnSince: number | null;
  /** The address spikehog's DHCP server keeps for the device. */
  readonly fixedIp: string | null;
  /** Another device uses fixedIp now: this one has a temporary address until that ends. */
  readonly fixedIpBusy: boolean;
}

export interface DeviceList {
  readonly devices: readonly Device[];
  readonly counts: { readonly all: number; readonly online: number; readonly new: number };
  /** List groups the kids profile adds; empty means safe search only. */
  readonly kidsGroups: readonly string[];
  /** The spikehog host's clock, which schedules run on: "21:40", "EET". */
  readonly clock: { readonly time: string; readonly zone: string };
  readonly quarantine: QuarantineMode;
  /** spikehog's DHCP server is set up: a device with a MAC address can get a fixed address. */
  readonly dhcp: boolean;
  /** The id of the device this browser runs on, when spikehog knows it. */
  readonly you: string | null;
}

/** What to change on a device; an absent field keeps what the panel has, which another tab may have changed. */
export interface DeviceChange {
  /** Empty removes the name. */
  readonly name?: string;
  /** null removes the kind. */
  readonly kind?: DeviceKind | null;
  readonly profile?: Profile;
  /** Replaces the schedule; one with no windows and no domains removes it. */
  readonly schedule?: DeviceSchedule;
  /** Starts an override for minutes from now; mode null ends the current one. */
  readonly override?: { readonly mode: Mode; readonly minutes: number } | { readonly mode: null };
  readonly categories?: readonly Category[];
  /** Lets a quarantined device out; a name or a kids profile does too. */
  readonly approve?: true;
  /** Replaces an iot device's list and ends its learning. */
  readonly iotAllow?: readonly string[];
  /** Starts (true) or ends learning an iot device's list. */
  readonly learn?: boolean;
  /** An IPv4 address the DHCP server keeps for the device; empty removes it. */
  readonly fixedIp?: string;
}

export interface DeviceUpdate {
  readonly id: string;
  /** Blocky uses the profile change already. */
  readonly applied: boolean;
  /** The change loads or unloads a category's list: the DNS server restarts for a few seconds. */
  readonly restarting: boolean;
}

const isKind = oneOf(deviceKinds);
const isMode = oneOf(modes);
const isCategory = oneOf(categories);

function parseCategory(v: unknown): Category {
  if (!isCategory(v)) {
    throw new TypeError(`unknown category ${String(v)}`);
  }

  return v;
}

function parseWindow(v: unknown): ScheduleWindow {
  const o = asRecord(v);

  return {
    days: listField(o, 'days', (d) => {
      if (!oneOf(weekDays)(d)) {
        throw new TypeError(`unknown day ${String(d)}`);
      }

      return d;
    }),
    from: field(o, 'from', isString),
    to: field(o, 'to', isString),
  };
}

function parseSchedule(v: unknown): DeviceSchedule | null {
  if (v === undefined || v === null) {
    return null;
  }
  const o = asRecord(v);

  return { blocked: listField(o, 'blocked', parseWindow), allow: listField(o, 'allow', asString) };
}

function parseOverride(v: unknown): Override | null {
  if (v === undefined || v === null) {
    return null;
  }
  const o = asRecord(v);

  return { mode: field(o, 'mode', isMode), until: timeField(o, 'until') };
}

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
    vendor: optionalString(o, 'vendor'),
    privateMac: o.privateMac === true,
    queriesDay: field(o, 'queriesDay', isNumber),
    blockedDay: field(o, 'blockedDay', isNumber),
    firstSeen: timeField(o, 'firstSeen'),
    lastSeen: timeField(o, 'lastSeen'),
    online: field(o, 'online', isBool),
    new: field(o, 'new', isBool),
    schedule: parseSchedule(o.schedule),
    override: parseOverride(o.override),
    role: o.role === undefined ? null : field(o, 'role', oneOf(deviceRoles)),
    mode: o.mode === undefined ? null : field(o, 'mode', isMode),
    modeUntil: optionalTime(o, 'modeUntil'),
    categories: listField(o, 'categories', parseCategory),
    quarantined: o.quarantined === true,
    iotAllow: o.iotAllow === undefined ? [] : listField(o, 'iotAllow', asString),
    learnSince: optionalTime(o, 'learnSince'),
    fixedIp: optionalString(o, 'fixedIp'),
    fixedIpBusy: o.fixedIpBusy === true,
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
    clock: (() => {
      const c = asRecord(o.clock);

      return { time: field(c, 'time', isString), zone: field(c, 'zone', isString) };
    })(),
    quarantine: field(o, 'quarantine', oneOf(quarantineModes)),
    dhcp: field(o, 'dhcp', isBool),
    you: optionalString(o, 'you'),
  };
}

export interface KindPause {
  /** How many devices changed. */
  readonly devices: number;
  readonly applied: boolean;
}

/** Pauses every device of kind for minutes, but the router and spikehog's machine; 0 resumes them all. */
export async function pauseKind(kind: DeviceKind, minutes: number): Promise<KindPause> {
  const o = asRecord(await request('POST', '/api/devices/pause', { kind, minutes }));

  return { devices: field(o, 'devices', isNumber), applied: field(o, 'applied', isBool) };
}

/** Sets what new devices get; resolves to whether Blocky uses it already. */
export async function setQuarantine(mode: QuarantineMode): Promise<boolean> {
  return field(asRecord(await request('PUT', '/api/devices/quarantine', { mode })), 'applied', isBool);
}

export async function updateDevice(id: string, change: DeviceChange): Promise<DeviceUpdate> {
  const o = asRecord(
    await request('PUT', '/api/devices', {
      id,
      ...(change.name === undefined ? {} : { name: change.name }),
      ...(change.kind === undefined ? {} : { kind: change.kind ?? '' }),
      ...(change.profile === undefined ? {} : { profile: change.profile }),
      ...(change.schedule === undefined ? {} : { schedule: change.schedule }),
      ...(change.categories === undefined ? {} : { categories: change.categories }),
      ...(change.approve === undefined ? {} : { approve: true }),
      ...(change.iotAllow === undefined ? {} : { iotAllow: change.iotAllow }),
      ...(change.learn === undefined ? {} : { learn: change.learn }),
      ...(change.fixedIp === undefined ? {} : { fixedIp: change.fixedIp }),
      ...(change.override === undefined
        ? {}
        : { override: change.override.mode === null ? { mode: '', minutes: 0 } : change.override }),
    }),
  );

  return { id: field(o, 'id', isString), applied: field(o, 'applied', isBool), restarting: o.restarting === true };
}

/** What an iot device asked for while learning, and the list that suggests. */
export interface Learned {
  readonly since: number;
  /** When a week of learning ends: the list is complete enough then. */
  readonly until: number;
  readonly domains: readonly { readonly domain: string; readonly queries: number }[];
  /** The current list and the names learned, a site with many names as "*.site". */
  readonly proposal: readonly string[];
}

export async function getLearned(id: string): Promise<Learned> {
  const o = asRecord(await request('GET', `/api/iot/learned?id=${encodeURIComponent(id)}`));

  return {
    since: timeField(o, 'since'),
    until: timeField(o, 'until'),
    domains: listField(o, 'domains', (v) => {
      const d = asRecord(v);

      return { domain: field(d, 'domain', isString), queries: field(d, 'queries', isNumber) };
    }),
    proposal: listField(o, 'proposal', asString),
  };
}

/** Adds a domain to the list of the iot device at client; resolves to whether Blocky uses it already. */
export async function allowForIoT(client: string, domain: string): Promise<boolean> {
  return field(asRecord(await request('POST', '/api/iot/allow', { client, domain })), 'applied', isBool);
}

/** GET downloads the devices file (the panel names it); the browser sends the session cookie. */
export const devicesExportURL = '/api/devices/export';

/** What a file holds for a devices import, to say so first; null when it is no devices file or backup. */
export interface DevicesFileSummary {
  readonly devices: number;
}

/** A devices file, or a full backup: an import takes its devices alone. */
export function summarizeDevicesFile(v: unknown): DevicesFileSummary | null {
  if (!isRecord(v) || !((v.format === 'spikehog-devices' && v.version === 1) || isKnownBackup(v))) {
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

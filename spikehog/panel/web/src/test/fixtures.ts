import type { FakeReply } from './fakeApi';

const now = Date.now();
const iso = (msAgo: number) => new Date(now - msAgo).toISOString();
const hour = 3_600_000;

export const statsBody = {
  summary: { queries: 31905, blocked: 4382, cacheHitRate: 0.41 },
  perHour: [
    { hour: iso(2 * hour), queries: 1200, blocked: 300, filtered: 0 },
    { hour: iso(hour), queries: 1882, blocked: 358, filtered: 0 },
  ],
  topBlockedDomains: [
    { name: 'googleads.g.doubleclick.net', count: 1204 },
    { name: 'app-measurement.com', count: 642 },
  ],
};

export const tablet = {
  id: 'a1b2c3d4e5f6',
  ip: '192.168.0.131',
  addresses: ['192.168.0.131', 'fd00::131'],
  mac: 'd0:c5:d3:11:22:17',
  name: 'Планшет',
  kind: 'tablet',
  profile: 'standard',
  queriesDay: 1734,
  blockedDay: 416,
  firstSeen: iso(48 * hour),
  lastSeen: iso(60_000),
  online: true,
  new: false,
};

export const stranger = {
  id: 'ffeeddccbbaa',
  ip: '192.168.0.143',
  addresses: ['192.168.0.143'],
  mac: 'a4:83:e7:00:00:2c',
  hostname: 'android-5f1c',
  profile: 'standard',
  queriesDay: 1906,
  blockedDay: 419,
  firstSeen: iso(20 * 60_000),
  lastSeen: iso(30_000),
  online: true,
  new: true,
};

export const devicesBody = (over: Record<string, unknown> = {}) => ({
  devices: [stranger, tablet],
  counts: { all: 2, online: 2, new: 1 },
  kidsGroups: ['ads', 'threats', 'mine', 'adult'],
  clock: { time: '21:40', zone: 'EET' },
  quarantine: '',
  dhcp: false,
  ...over,
});

export const blockedEntry = {
  id: 42,
  time: iso(5000),
  clientIp: '192.168.0.131',
  deviceName: 'Планшет',
  domain: 'googleads.g.doubleclick.net',
  type: 'A',
  status: 'blocked',
  responseType: 'BLOCKED',
  responseCode: 'NOERROR',
  durationMs: 0,
  reason: 'BLOCKED (ads: *.doubleclick.net)',
  blockedBy: [{ list: 'ads', rule: '*.doubleclick.net' }],
};

export const allowedEntry = {
  id: 41,
  time: iso(6000),
  clientIp: '192.168.0.143',
  domain: 'github.com',
  type: 'AAAA',
  status: 'allowed',
  responseType: 'CACHED',
  responseCode: 'NOERROR',
  durationMs: 0,
  reason: 'CACHED',
};

export const listsBody = {
  groups: [
    { name: 'ads', sources: ['https://cdn.jsdelivr.net/gh/hagezi/dns-blocklists@latest/wildcard/pro.txt'], entries: 236632, everyone: true, kids: true },
    { name: 'adult', sources: ['https://example.com/nsfw.txt'], everyone: false, kids: true },
  ],
  refreshPeriodSec: 21600,
  refresh: { running: false, failed: false },
};

export const ok = (body: unknown): FakeReply => ({ status: 200, body });
export const fail = (status: number, error: string): FakeReply => ({ status, body: { error, message: error } });

/** Every read the overview makes, answered. */
export function overviewRoutes(): Record<string, FakeReply> {
  return {
    'GET /api/status': ok({ enabled: true }),
    'GET /api/stats': ok(statsBody),
    'GET /api/queries/counts': ok({ all: 31905, blocked: 4382, threats: 27, allowed: 27523 }),
    'GET /api/devices': ok(devicesBody()),
    'GET /api/lists': ok(listsBody),
    'GET /api/anomalies': ok(anomaliesBody()),
    'GET /api/report': ok(reportBody()),
    'GET /api/dns/speed': ok({ slow: [] }),
  };
}

/** The week to 21 December 9:00 UTC: a busy network, a threat on the tablet, one new phone. */
export const reportBody = (over: Record<string, unknown> = {}) => ({
  from: '2026-12-14T09:00:00Z',
  to: '2026-12-21T09:00:00Z',
  partial: false,
  queries: 214_530,
  blocked: 25_744,
  threats: 3,
  topBlocked: [
    { domain: 'googleads.g.doubleclick.net', queries: 4210 },
    { domain: 'app-measurement.com', queries: 2875 },
  ],
  threatDevices: [{ id: 'a1b2c3d4e5f6', name: 'Планшет', ip: '192.168.0.131', count: 3 }],
  newDevices: [{ id: 'f6e5d4c3b2a1', ip: '192.168.0.150' }],
  newDeviceCount: 1,
  anomalies: 0,
  ...over,
});

/** A DGA finding on the tablet, 5 minutes ago. */
export const dgaFinding = {
  id: 'f00d', kind: 'dga', device: 'a1b2c3d4e5f6', ip: '192.168.0.131', name: 'Планшет', count: 64,
  examples: ['qx7kz2mfa9.com', 'p3jwm4tt2c.net'],
  first: new Date(Date.now() - 15 * 60_000).toISOString(), last: new Date(Date.now() - 5 * 60_000).toISOString(),
};

export const anomaliesBody = (items: readonly Record<string, unknown>[] = [], muted = 0) => ({ items, muted });

export const settingsBody = (over: Record<string, unknown> = {}) => ({
  provider: 'secure',
  servers: ['https://dns.quad9.net/dns-query', 'https://security.cloudflare-dns.com/dns-query'],
  blockType: 'zeroIp',
  refreshPeriodSec: 21600,
  rebinding: true,
  prefetching: true,
  logRetentionDays: 7,
  blockBypass: false,
  bypassAvailable: true,
  nrd: 'off',
  localSuffix: 'lan',
  localNames: [],
  logBytes: 43_000_000,
  apply: 'applied',
  ...over,
});

export const systemBody = { version: '0.1.0', dnsAddress: '192.168.0.42', device: 'Raspberry Pi 4 Model B Rev 1.4' };

export const checkBody = (over: Record<string, unknown> = {}) => ({
  dns: { ok: true, ms: 3 },
  lists: { ok: true, entries: 1068531 },
  thisDevice: { ip: '192.168.0.131', seen: true },
  ...over,
});

/** GET /api/notifications' Telegram channel: anyone in the chat may press, presses arrive. */
export const telegramBody = (over: Record<string, unknown> = {}) => ({ chatId: '-1001234', users: [], problem: '', ...over });

export const notificationsBody = (over: Record<string, unknown> = {}) => ({
  telegram: null,
  ntfy: null,
  events: { newDevice: true, threat: true, dnsDown: true, anomaly: true, report: true, kidsTime: true, slowDns: true },
  report: { weekday: 1, hour: 9 },
  ...over,
});

/** GET /api/update: a native install one release behind, never updated from the panel. */
export const updateBody = (over: Record<string, unknown> = {}) => ({
  current: '0.3.0',
  latest: '0.4.0',
  available: true,
  checkedAt: '2026-12-21T09:00:00Z',
  checkOff: false,
  updater: true,
  pending: false,
  ...over,
});

export const dhcpNet = {
  interface: 'eth0',
  serverIp: '192.168.0.5',
  subnet: '192.168.0.0/24',
  router: '192.168.0.1',
  rangeStart: '192.168.0.100',
  rangeEnd: '192.168.0.199',
  leaseSeconds: 43200,
};

/** GET /api/dhcp: not set up yet, with the proposal read from the network. */
export const dhcpBody = (over: Record<string, unknown> = {}) => ({
  supported: true,
  config: null,
  proposal: { ...dhcpNet, enabled: false },
  running: false,
  status: null,
  probe: null,
  leases: 0,
  ...over,
});

/** GET /api/dhcp while spikehog serves addresses. */
export const dhcpServing = (over: Record<string, unknown> = {}) =>
  dhcpBody({
    config: { ...dhcpNet, enabled: true },
    running: true,
    status: { at: new Date().toISOString(), serving: true },
    leases: 7,
    ...over,
  });

/** GET /api/standby on a primary with one standby that keeps up. */
export const standbyPrimary = (over: Record<string, unknown> = {}) => ({
  node: 'pi',
  primary: null,
  standbys: [
    { address: '192.168.0.43', name: 'nas', release: '0.5.0', lastSync: new Date().toISOString(), versionMismatch: false, dns: true, ...over },
  ],
});

/** GET /api/standby on a standby of 192.168.0.42. */
export const standbyPaired = (over: Record<string, unknown> = {}) => ({
  node: 'nas',
  primary: {
    address: '192.168.0.42:8443',
    fingerprint: 'AB:CD:EF:01:23:45:67:89:AB:CD:EF:01:23:45:67:89:AB:CD:EF:01:23:45:67:89:AB:CD:EF:01:23:45:67:89',
    pairedAt: '2026-12-14T10:00:00Z',
    lastSync: new Date().toISOString(),
    lastTry: new Date().toISOString(),
    release: '0.5.0',
    ...over,
  },
  standbys: [],
});

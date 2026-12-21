import { asRecord, asString, field, isBool, isNumber, isString, listField, optionalString, request, timeField } from './client';

/** The DHCP settings the user edits; reservations come from the devices' fixed addresses. */
export interface DhcpSettings {
  readonly enabled: boolean;
  readonly interface: string;
  readonly serverIp: string;
  readonly subnet: string;
  readonly router: string;
  readonly rangeStart: string;
  readonly rangeEnd: string;
  readonly leaseSeconds: number;
}

export interface DhcpStatus {
  /** Epoch milliseconds of spikehog-dhcp's last report. */
  readonly at: number;
  readonly serving: boolean;
  readonly error: string | null;
  /** Another DHCP server found while serving. */
  readonly conflict: { readonly server: string; readonly at: number } | null;
}

export interface DhcpProbe {
  readonly interface: string;
  readonly at: number;
  /** The other DHCP servers that answered; empty means the network is clear. */
  readonly servers: readonly string[];
  /** Set when the check could not run: one of spikehog-dhcp's error words (dhcpconf). */
  readonly error: string | null;
}

export interface DhcpInfo {
  /** False on macOS: the card is not shown. */
  readonly supported: boolean;
  /** null until DHCP was set up. */
  readonly config: DhcpSettings | null;
  /** Values read from the current network, for the first setup. */
  readonly proposal: DhcpSettings | null;
  /** spikehog-dhcp reported lately. */
  readonly running: boolean;
  readonly status: DhcpStatus | null;
  readonly probe: DhcpProbe | null;
  /** Devices holding an address now. */
  readonly leases: number;
}

const absent = (v: unknown): boolean => v === undefined || v === null;

function parseSettings(v: unknown): DhcpSettings {
  const o = asRecord(v);

  return {
    enabled: field(o, 'enabled', isBool),
    interface: field(o, 'interface', isString),
    serverIp: field(o, 'serverIp', isString),
    subnet: field(o, 'subnet', isString),
    router: field(o, 'router', isString),
    rangeStart: field(o, 'rangeStart', isString),
    rangeEnd: field(o, 'rangeEnd', isString),
    leaseSeconds: field(o, 'leaseSeconds', isNumber),
  };
}

function parseStatus(v: unknown): DhcpStatus {
  const o = asRecord(v);
  const c = absent(o.conflict) ? null : asRecord(o.conflict);

  return {
    at: timeField(o, 'at'),
    serving: field(o, 'serving', isBool),
    error: optionalString(o, 'error'),
    conflict: c === null ? null : { server: field(c, 'server', isString), at: timeField(c, 'at') },
  };
}

export function parseProbe(v: unknown): DhcpProbe {
  const o = asRecord(v);

  return {
    interface: field(o, 'interface', isString),
    at: timeField(o, 'at'),
    servers: listField(o, 'servers', asString),
    error: optionalString(o, 'error'),
  };
}

export function parseDhcpInfo(v: unknown): DhcpInfo {
  const o = asRecord(v);

  return {
    supported: field(o, 'supported', isBool),
    config: absent(o.config) ? null : parseSettings(o.config),
    proposal: absent(o.proposal) ? null : parseSettings(o.proposal),
    running: field(o, 'running', isBool),
    status: absent(o.status) ? null : parseStatus(o.status),
    probe: absent(o.probe) ? null : parseProbe(o.probe),
    leases: field(o, 'leases', isNumber),
  };
}

export async function getDhcp(): Promise<DhcpInfo> {
  return parseDhcpInfo(await request('GET', '/api/dhcp'));
}

// the panel waits up to 20 s for spikehog-dhcp to start and listen for offers
const probeTimeoutMs = 30_000;

/** Looks for DHCP servers on the network through spikehog-dhcp. */
export async function probeDhcp(iface: string): Promise<DhcpProbe> {
  return parseProbe(await request('POST', '/api/dhcp/probe', { interface: iface }, { timeoutMs: probeTimeoutMs }));
}

/** Saves the settings; override turns DHCP on although the network check could not run. */
export async function setDhcp(settings: DhcpSettings, override = false): Promise<DhcpInfo> {
  return parseDhcpInfo(await request('PUT', '/api/dhcp', { ...settings, override }));
}

import { asRecord, asString, field, isNumber, isString, listField, oneOf, optionalNumber, optionalString, request, timeField } from './client';

/** dga — many sites that do not exist; tunnel — many long random names under one site; flood — far more queries than usual. */
export const anomalyKinds = ['dga', 'tunnel', 'flood'] as const;
export type AnomalyKind = (typeof anomalyKinds)[number];

/** A device that behaved unusually in a 10-minute window (or several, one after another). */
export interface Anomaly {
  readonly id: string;
  readonly kind: AnomalyKind;
  /** The device's id; null when no device is known at the address. */
  readonly device: string | null;
  readonly ip: string;
  /** The device's name, if it has one. */
  readonly name: string | null;
  /** A tunnel's site. */
  readonly domain: string | null;
  /** dga: sites that do not exist; tunnel: long random names; flood: queries in 10 minutes. */
  readonly count: number;
  /** A flood's usual queries in 10 minutes. */
  readonly baseline: number | null;
  readonly examples: readonly string[];
  /** Epoch milliseconds. */
  readonly first: number;
  readonly last: number;
}

export interface Anomalies {
  readonly items: readonly Anomaly[];
  /** How many kinds of finding are silenced on a device. */
  readonly muted: number;
}

function parseAnomaly(v: unknown): Anomaly {
  const o = asRecord(v);

  return {
    id: field(o, 'id', isString),
    kind: field(o, 'kind', oneOf(anomalyKinds)),
    device: optionalString(o, 'device'),
    ip: field(o, 'ip', isString),
    name: optionalString(o, 'name'),
    domain: optionalString(o, 'domain'),
    count: field(o, 'count', isNumber),
    baseline: optionalNumber(o, 'baseline'),
    examples: listField(o, 'examples', asString),
    first: timeField(o, 'first'),
    last: timeField(o, 'last'),
  };
}

export function parseAnomalies(v: unknown): Anomalies {
  const o = asRecord(v);

  return { items: listField(o, 'items', parseAnomaly), muted: field(o, 'muted', isNumber) };
}

export async function getAnomalies(): Promise<Anomalies> {
  return parseAnomalies(await request('GET', '/api/anomalies'));
}

/** Hides a finding; mute also silences its kind on its device (and its site, for a tunnel). */
export async function dismissAnomaly(id: string, mute: boolean): Promise<void> {
  await request('DELETE', '/api/anomalies', { id, mute });
}

/** Every kind of finding shows again. */
export async function unmuteAnomalies(): Promise<void> {
  await request('DELETE', '/api/anomalies/mutes', {});
}

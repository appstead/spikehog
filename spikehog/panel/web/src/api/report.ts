import { asRecord, field, isBool, isNumber, isString, listField, optionalString, request, timeField } from './client';

/** A device as the report names it; id is null for an address no device is known at. */
export interface ReportDevice {
  readonly id: string | null;
  readonly name: string | null;
  readonly ip: string;
  readonly count: number;
}

/** The last 7 days of the network, as the weekly message tells it. */
export interface WeeklyReport {
  /** Epoch milliseconds; from is where the data starts, later than 7 days ago when partial. */
  readonly from: number;
  readonly to: number;
  /** The journal keeps less than the week. */
  readonly partial: boolean;
  readonly queries: number;
  readonly blocked: number;
  readonly threats: number;
  readonly topBlocked: readonly { readonly domain: string; readonly queries: number }[];
  readonly threatDevices: readonly ReportDevice[];
  /** The latest of newDeviceCount devices first seen in the week. */
  readonly newDevices: readonly ReportDevice[];
  readonly newDeviceCount: number;
  readonly anomalies: number;
}

function parseDevice(v: unknown): ReportDevice {
  const o = asRecord(v);

  return {
    id: optionalString(o, 'id'),
    name: optionalString(o, 'name'),
    ip: field(o, 'ip', isString),
    count: typeof o.count === 'number' ? o.count : 0,
  };
}

export function parseReport(v: unknown): WeeklyReport {
  const o = asRecord(v);

  return {
    from: timeField(o, 'from'),
    to: timeField(o, 'to'),
    partial: field(o, 'partial', isBool),
    queries: field(o, 'queries', isNumber),
    blocked: field(o, 'blocked', isNumber),
    threats: field(o, 'threats', isNumber),
    topBlocked: listField(o, 'topBlocked', (d) => {
      const r = asRecord(d);

      return { domain: field(r, 'domain', isString), queries: field(r, 'queries', isNumber) };
    }),
    threatDevices: listField(o, 'threatDevices', parseDevice),
    newDevices: listField(o, 'newDevices', parseDevice),
    newDeviceCount: field(o, 'newDeviceCount', isNumber),
    anomalies: field(o, 'anomalies', isNumber),
  };
}

/** The report as of now; the server keeps it for up to 10 minutes. */
export async function getReport(): Promise<WeeklyReport> {
  return parseReport(await request('GET', '/api/report'));
}

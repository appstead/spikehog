import { asRecord, field, isNumber, isString, listField, request, timeField } from './client';

export interface HourPoint {
  /** Start of the hour, epoch ms. */
  readonly hour: number;
  readonly queries: number;
  readonly blocked: number;
}

export interface NameCount {
  readonly name: string;
  readonly count: number;
}

/** Blocky's statistics over the last 24 hours. */
export interface Stats {
  readonly queries: number;
  readonly blocked: number;
  /** Share of lookups answered from the cache, 0..1. */
  readonly cacheHitRate: number;
  /** Oldest first. */
  readonly perHour: readonly HourPoint[];
  readonly topBlocked: readonly NameCount[];
}

function parseHour(v: unknown): HourPoint {
  const o = asRecord(v);

  return { hour: timeField(o, 'hour'), queries: field(o, 'queries', isNumber), blocked: field(o, 'blocked', isNumber) };
}

function parseNameCount(v: unknown): NameCount {
  const o = asRecord(v);

  return { name: field(o, 'name', isString), count: field(o, 'count', isNumber) };
}

export function parseStats(v: unknown): Stats {
  const o = asRecord(v);
  const summary = asRecord(o.summary);

  return {
    queries: field(summary, 'queries', isNumber),
    blocked: field(summary, 'blocked', isNumber),
    cacheHitRate: field(summary, 'cacheHitRate', isNumber),
    perHour: listField(o, 'perHour', parseHour).sort((a, b) => a.hour - b.hour),
    topBlocked: listField(o, 'topBlockedDomains', parseNameCount),
  };
}

export async function getStats(): Promise<Stats> {
  return parseStats(await request('GET', '/api/stats'));
}

/** An upstream DNS server, as Blocky names it, and the 95th percentile of its answers in the last 15 minutes. */
export interface SlowUpstream {
  readonly upstream: string;
  readonly p95Ms: number;
  readonly queries: number;
}

/** The upstreams slow for the last two 5-minute rounds, slowest first. */
export async function getSlowUpstreams(): Promise<readonly SlowUpstream[]> {
  return listField(asRecord(await request('GET', '/api/dns/speed')), 'slow', (v) => {
    const o = asRecord(v);

    return {
      upstream: field(o, 'upstream', isString),
      p95Ms: field(o, 'p95Ms', isNumber),
      queries: field(o, 'queries', isNumber),
    };
  });
}

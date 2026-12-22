// The panel API: JSON under /api; errors are { error, message } and the UI branches on `error` only.

/** Error codes the panel sends, plus `network` (no answer) and `unexpected` (an answer we cannot read). */
export type ErrorCode =
  | 'unauthorized'
  | 'setup_required'
  | 'already_set_up'
  | 'bad_setup_code'
  | 'weak_password'
  | 'wrong_password'
  | 'locked'
  | 'bad_duration'
  | 'blocky_unavailable'
  | 'stats_disabled'
  | 'querylog_unavailable'
  | 'bad_filter'
  | 'bad_domain'
  | 'too_broad'
  | 'bad_action'
  | 'too_many_rules'
  | 'rule_not_found'
  | 'read_only_rule'
  | 'bad_name'
  | 'bad_kind'
  | 'bad_profile'
  | 'bad_schedule'
  | 'bad_override'
  | 'bad_pause'
  | 'bad_categories'
  | 'bad_quarantine'
  | 'bad_iot_allow'
  | 'bad_telegram'
  | 'bad_telegram_users'
  | 'bad_language'
  | 'bad_ntfy'
  | 'bad_report_time'
  | 'bad_version'
  | 'no_updater'
  | 'update_pending'
  | 'bad_channel'
  | 'not_configured'
  | 'notify_failed'
  | 'device_not_found'
  | 'anomaly_not_found'
  | 'https_required'
  | 'https_off'
  | 'passkey_unavailable'
  | 'no_passkey'
  | 'passkey_rejected'
  | 'passkey_expired'
  | 'bad_passkey'
  | 'bad_passkey_name'
  | 'too_many_passkeys'
  | 'passkey_not_found'
  | 'config_unreadable'
  | 'bad_settings'
  | 'bad_upstream'
  | 'bad_local_name'
  | 'bad_backup'
  | 'no_backup'
  | 'bad_devices'
  | 'too_large'
  | 'bad_scope'
  | 'too_many_tokens'
  | 'token_not_found'
  | 'dhcp_unsupported'
  | 'dhcp_not_running'
  | 'dhcp_probe_needed'
  | 'dhcp_probe_failed'
  | 'dhcp_other_server'
  | 'bad_dhcp'
  | 'bad_interface'
  | 'dhcp_not_set_up'
  | 'bad_fixed_ip'
  | 'fixed_ip_taken'
  | 'no_mac'
  | 'standby_managed'
  | 'not_standby'
  | 'bad_address'
  | 'bad_token'
  | 'standby_self'
  | 'primary_unreachable'
  | 'primary_not_spikehog'
  | 'primary_changed'
  | 'primary_bad_token'
  | 'primary_wrong_scope'
  | 'primary_failed'
  | 'sync_refused'
  | 'sync_version'
  | 'cross_origin'
  | 'bad_host'
  | 'json_required'
  | 'bad_request'
  | 'not_found'
  | 'internal'
  | 'network'
  | 'unexpected';

const knownCodes: ReadonlySet<string> = new Set<ErrorCode>([
  'unauthorized', 'setup_required', 'already_set_up', 'bad_setup_code', 'weak_password', 'wrong_password', 'locked',
  'bad_duration', 'blocky_unavailable', 'stats_disabled', 'querylog_unavailable', 'bad_filter', 'bad_domain',
  'too_broad', 'bad_action', 'too_many_rules', 'rule_not_found', 'read_only_rule', 'bad_name', 'bad_kind',
  'bad_profile', 'bad_schedule', 'bad_override', 'bad_pause', 'bad_categories', 'bad_quarantine', 'bad_iot_allow', 'bad_telegram', 'bad_telegram_users', 'bad_language', 'bad_ntfy', 'bad_report_time', 'bad_version', 'no_updater', 'update_pending', 'bad_channel',
  'not_configured', 'notify_failed', 'device_not_found', 'anomaly_not_found', 'https_required', 'https_off',
  'passkey_unavailable', 'no_passkey', 'passkey_rejected', 'passkey_expired', 'bad_passkey', 'bad_passkey_name', 'too_many_passkeys', 'passkey_not_found', 'config_unreadable', 'bad_settings', 'bad_upstream', 'bad_local_name', 'bad_backup', 'no_backup',
  'bad_devices', 'too_large', 'bad_scope', 'too_many_tokens', 'token_not_found', 'dhcp_unsupported', 'dhcp_not_running', 'dhcp_probe_needed', 'dhcp_probe_failed', 'dhcp_other_server', 'bad_dhcp', 'bad_interface', 'dhcp_not_set_up', 'bad_fixed_ip', 'fixed_ip_taken', 'no_mac',
  'standby_managed', 'not_standby', 'bad_address', 'bad_token', 'standby_self', 'primary_unreachable', 'primary_not_spikehog', 'primary_changed', 'primary_bad_token', 'primary_wrong_scope', 'primary_failed', 'sync_refused', 'sync_version',
  'cross_origin', 'bad_host', 'json_required', 'bad_request', 'not_found', 'internal', 'network', 'unexpected',
]);

function isErrorCode(v: string): v is ErrorCode {
  return knownCodes.has(v);
}

export class ApiError extends Error {
  constructor(
    readonly code: ErrorCode,
    readonly status: number,
    /** The whole error body, for fields some codes carry (attemptsLeft, retryAfterSec). */
    readonly body: Readonly<Record<string, unknown>>,
  ) {
    super(`panel API: ${code} (${String(status)})`);
    this.name = 'ApiError';
  }
}

export function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null && !Array.isArray(v);
}

let unauthorizedHandler: (() => void) | null = null;

/** Called when a request finds the session gone (expired, or the password was reset). */
export function onUnauthorized(handler: (() => void) | null): void {
  unauthorizedHandler = handler;
}

type Method = 'GET' | 'POST' | 'PUT' | 'DELETE';

/** How long a request may take before it counts as no answer; a phone off Wi-Fi would wait minutes. */
export const requestTimeoutMs = 15_000;

export interface RequestOptions {
  /** Overrides requestTimeoutMs for a request the panel needs longer for (a backup restore). */
  readonly timeoutMs?: number;
  /** Gives the request up: nobody waits for its answer any more. */
  readonly signal?: AbortSignal;
}

/** Sends a request and returns the parsed JSON body (null for 204), or throws ApiError. */
export async function request(method: Method, path: string, body?: unknown, options: RequestOptions = {}): Promise<unknown> {
  const controller = new AbortController();
  const init: RequestInit = {
    method,
    credentials: 'same-origin',
    headers: { Accept: 'application/json' },
    signal: controller.signal,
  };
  if (body !== undefined) {
    init.headers = { Accept: 'application/json', 'Content-Type': 'application/json' };
    init.body = JSON.stringify(body);
  }

  /* a timer of our own rather than AbortSignal.timeout, so the answer counts as lost even when fetch
     ignores the signal, and reading a stalled body is bounded too */
  const timedOut = new Promise<never>((_, reject) => {
    controller.signal.addEventListener('abort', () => {
      reject(new ApiError('network', 0, {}));
    });
  });
  const abort = () => {
    controller.abort();
  };
  const timer = setTimeout(abort, options.timeoutMs ?? requestTimeoutMs);
  options.signal?.addEventListener('abort', abort);
  if (options.signal?.aborted === true) {
    abort();
  }

  try {
    return await answer(await Promise.race([send(path, init), timedOut]), timedOut);
  } finally {
    clearTimeout(timer);
    options.signal?.removeEventListener('abort', abort);
  }
}

async function send(path: string, init: RequestInit): Promise<Response> {
  try {
    return await fetch(path, init);
  } catch {
    throw new ApiError('network', 0, {});
  }
}

async function answer(res: Response, timedOut: Promise<never>): Promise<unknown> {
  if (res.status === 204) {
    return null;
  }

  let data: unknown;
  try {
    data = await Promise.race([res.json() as Promise<unknown>, timedOut]);
  } catch (err) {
    if (err instanceof ApiError) {
      throw err;
    }
    throw new ApiError('unexpected', res.status, {});
  }

  if (res.ok) {
    return data;
  }

  const errBody = isRecord(data) ? data : {};
  const raw = typeof errBody.error === 'string' ? errBody.error : '';
  const code: ErrorCode = isErrorCode(raw) ? raw : 'unexpected';

  if (code === 'unauthorized') {
    unauthorizedHandler?.();
  }

  throw new ApiError(code, res.status, errBody);
}

/** Reads a field of an API object, failing loudly on a contract mismatch. */
export function field<T>(o: Record<string, unknown>, key: string, check: (v: unknown) => v is T): T {
  const v = o[key];
  if (!check(v)) {
    throw new ApiError('unexpected', 200, { field: key });
  }

  return v;
}

export const isBool = (v: unknown): v is boolean => typeof v === 'boolean';
export const isNumber = (v: unknown): v is number => typeof v === 'number' && Number.isFinite(v);
export const isString = (v: unknown): v is string => typeof v === 'string';

/** An optional number: absent or null gives null. */
export function optionalNumber(o: Record<string, unknown>, key: string): number | null {
  const v = o[key];

  return v === undefined || v === null ? null : field(o, key, isNumber);
}

export function asRecord(v: unknown): Record<string, unknown> {
  if (!isRecord(v)) {
    throw new ApiError('unexpected', 200, {});
  }

  return v;
}

/** An optional string: absent, null or empty gives null. */
export function optionalString(o: Record<string, unknown>, key: string): string | null {
  const v = o[key];

  return v === undefined || v === null || v === '' ? null : field(o, key, isString);
}

/** A list field; Go sends a nil slice as null, which is an empty list. */
export function listField<T>(o: Record<string, unknown>, key: string, parse: (v: unknown) => T): T[] {
  const v = o[key];
  if (v === undefined || v === null) {
    return [];
  }
  if (!Array.isArray(v)) {
    throw new ApiError('unexpected', 200, { field: key });
  }

  return v.map(parse);
}

/** An RFC 3339 time as epoch milliseconds. */
export function timeField(o: Record<string, unknown>, key: string): number {
  const ms = Date.parse(field(o, key, isString));
  if (Number.isNaN(ms)) {
    throw new ApiError('unexpected', 200, { field: key });
  }

  return ms;
}

/** An optional RFC 3339 time: absent gives null. */
export function optionalTime(o: Record<string, unknown>, key: string): number | null {
  return o[key] === undefined || o[key] === null ? null : timeField(o, key);
}

/** One of a closed set of strings. */
export function oneOf<T extends string>(values: readonly T[]): (v: unknown) => v is T {
  return (v: unknown): v is T => typeof v === 'string' && (values as readonly string[]).includes(v);
}

export function asString(v: unknown): string {
  if (!isString(v)) {
    throw new ApiError('unexpected', 200, {});
  }

  return v;
}

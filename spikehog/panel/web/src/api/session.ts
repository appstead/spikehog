import { platforms } from '../lib/platform';
import type { Platform } from '../lib/platform';
import { ApiError, asRecord, field, isBool, isNumber, isString, oneOf, optionalNumber, request } from './client';

export interface Session {
  readonly setupRequired: boolean;
  readonly authenticated: boolean;
  readonly minPasswordLength: number;
  readonly platform: Platform;
  /** The panel's HTTPS port and the SHA-256 fingerprint of its CA; null when HTTPS is off. */
  readonly https: { readonly port: number; readonly fingerprint: string } | null;
}

export function parseSession(v: unknown): Session {
  const o = asRecord(v);

  return {
    setupRequired: o.setupRequired === undefined ? false : field(o, 'setupRequired', isBool),
    authenticated: field(o, 'authenticated', isBool),
    minPasswordLength: field(o, 'minPasswordLength', isNumber),
    platform: field(o, 'platform', oneOf(platforms)),
    https: o.https === undefined || o.https === null ? null : parseHTTPS(asRecord(o.https)),
  };
}

function parseHTTPS(o: Record<string, unknown>): { readonly port: number; readonly fingerprint: string } {
  return { port: field(o, 'port', isNumber), fingerprint: field(o, 'fingerprint', isString) };
}

export async function getSession(): Promise<Session> {
  return parseSession(await request('GET', '/api/session'));
}

/**
 * Sets the first password; the answer starts a session. code is the one-time setup code the installer
 * printed, which proves the sender has access to the server.
 */
export async function setup(password: string, code: string): Promise<Session> {
  return parseSession(await request('POST', '/api/setup', { password, code }));
}

export type LoginResult =
  | { readonly kind: 'ok' }
  | { readonly kind: 'wrong_password'; readonly attemptsLeft: number }
  | { readonly kind: 'locked'; readonly retryAfterSec: number };

/** Logs in; a wrong password or a lockout is a result, other failures throw ApiError. */
export async function login(password: string): Promise<LoginResult> {
  try {
    await request('POST', '/api/login', { password });

    return { kind: 'ok' };
  } catch (err) {
    if (!(err instanceof ApiError)) {
      throw err;
    }

    if (err.code === 'wrong_password') {
      return { kind: 'wrong_password', attemptsLeft: optionalNumber(err.body, 'attemptsLeft') ?? 0 };
    }
    if (err.code === 'locked') {
      return { kind: 'locked', retryAfterSec: optionalNumber(err.body, 'retryAfterSec') ?? 60 };
    }

    throw err;
  }
}

export async function logout(): Promise<void> {
  await request('POST', '/api/logout', {});
}

/** Changes the password; every other session ends, this one gets a new cookie. */
export async function changePassword(current: string, next: string): Promise<void> {
  await request('POST', '/api/password', { current, next });
}

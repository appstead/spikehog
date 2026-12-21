import { creationJSON, creationOptions, assertionJSON, requestOptions } from '../lib/webauthn';
import type { CreationOptionsJSON, RequestOptionsJSON } from '../lib/webauthn';
import { asRecord, field, isBool, isString, listField, oneOf, optionalTime, request, timeField } from './client';

/** The panel keeps at most this many passkeys (passkeys.go). */
export const maxPasskeys = 20;

/** The longest passkey name the panel accepts, in characters. */
export const maxPasskeyName = 60;

export interface Passkey {
  readonly id: string;
  readonly name: string;
  /** The name the panel was opened by when it was made: it works only there. */
  readonly host: string;
  readonly createdAt: number;
  /** null until it logged in once. */
  readonly lastUsedAt: number | null;
}

export type PasskeyReason = 'ip_address' | 'insecure';

export interface Passkeys {
  readonly items: readonly Passkey[];
  /** This page's address as the server saw it: whether a passkey can be made and used here. */
  readonly here: { readonly host: string; readonly available: boolean; readonly reason: PasskeyReason | null };
}

function parsePasskey(v: unknown): Passkey {
  const o = asRecord(v);

  return {
    id: field(o, 'id', isString),
    name: field(o, 'name', isString),
    host: field(o, 'host', isString),
    createdAt: timeField(o, 'createdAt'),
    lastUsedAt: optionalTime(o, 'lastUsedAt'),
  };
}

export function parsePasskeys(v: unknown): Passkeys {
  const o = asRecord(v);
  const here = asRecord(o.here);

  return {
    items: listField(o, 'items', parsePasskey),
    here: {
      host: field(here, 'host', isString),
      available: field(here, 'available', isBool),
      reason: here.reason === undefined ? null : field(here, 'reason', oneOf<PasskeyReason>(['ip_address', 'insecure'])),
    },
  };
}

export async function getPasskeys(): Promise<Passkeys> {
  return parsePasskeys(await request('GET', '/api/passkeys'));
}

interface Challenge<T> {
  readonly ceremony: string;
  readonly publicKey: T;
}

function parseChallenge<T>(v: unknown): Challenge<T> {
  const o = asRecord(v);

  return { ceremony: field(o, 'ceremony', isString), publicKey: asRecord(o.publicKey) as unknown as T };
}

/**
 * Makes a passkey on this device: the password again, then the device's own prompt (Touch ID, a PIN, a
 * security key). Throws ApiError, or the browser's DOMException when the prompt is closed.
 */
export async function addPasskey(password: string, name: string): Promise<Passkey> {
  const challenge = parseChallenge<CreationOptionsJSON>(await request('POST', '/api/passkeys/begin', { password }));
  const cred = await navigator.credentials.create({ publicKey: creationOptions(challenge.publicKey) });
  if (!(cred instanceof PublicKeyCredential)) {
    throw new DOMException('no passkey was made', 'NotAllowedError');
  }

  return parsePasskey(await request('POST', '/api/passkeys', { ceremony: challenge.ceremony, name, credential: creationJSON(cred) }));
}

export async function removePasskey(id: string): Promise<void> {
  await request('DELETE', '/api/passkeys', { id });
}

/** Logs in with a passkey made for this address; a refusal arrives as ApiError like a wrong password. */
export async function loginWithPasskey(): Promise<void> {
  const challenge = parseChallenge<RequestOptionsJSON>(await request('POST', '/api/login/passkey/begin', {}));
  const cred = await navigator.credentials.get({ publicKey: requestOptions(challenge.publicKey) });
  if (!(cred instanceof PublicKeyCredential)) {
    throw new DOMException('no passkey was chosen', 'NotAllowedError');
  }

  await request('POST', '/api/login/passkey', { ceremony: challenge.ceremony, credential: assertionJSON(cred) });
}

// The browser side of WebAuthn: the panel sends options with binary fields as base64url, and wants the
// authenticator's answer back the same way. Written by hand: parseCreationOptionsFromJSON and toJSON are
// missing from browsers the panel still supports.

/** Why this page cannot use a passkey; null when it can. */
export type PasskeyBlock = 'unsupported' | 'ip_address' | 'insecure';

const ipAddress = /^(\d{1,3}\.){3}\d{1,3}$|^\[?[0-9a-f:]+\]?$/i;

export function passkeyBlock(): PasskeyBlock | null {
  if (ipAddress.test(location.hostname)) {
    return 'ip_address';
  }
  if (!window.isSecureContext) {
    return 'insecure';
  }
  if (typeof window.PublicKeyCredential !== 'function' || !('credentials' in navigator)) {
    return 'unsupported';
  }

  return null;
}

export function fromBase64url(s: string): ArrayBuffer {
  const b64 = s.replace(/-/g, '+').replace(/_/g, '/').padEnd(Math.ceil(s.length / 4) * 4, '=');
  const bin = atob(b64);
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) {
    out[i] = bin.charCodeAt(i);
  }

  return out.buffer;
}

export function toBase64url(buf: ArrayBuffer): string {
  let bin = '';
  for (const b of new Uint8Array(buf)) {
    bin += String.fromCharCode(b);
  }

  return btoa(bin).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

/** A server-sent credential descriptor, its id base64url. */
interface DescriptorJSON {
  readonly type: 'public-key';
  readonly id: string;
  readonly transports?: readonly AuthenticatorTransport[];
}

function descriptors(list: readonly DescriptorJSON[] | undefined): PublicKeyCredentialDescriptor[] | undefined {
  return list?.map((d) => ({
    type: d.type,
    id: fromBase64url(d.id),
    ...(d.transports === undefined ? {} : { transports: [...d.transports] }),
  }));
}

/** The options of navigator.credentials.create as the panel sends them. */
export interface CreationOptionsJSON extends Omit<PublicKeyCredentialCreationOptions, 'challenge' | 'user' | 'excludeCredentials'> {
  readonly challenge: string;
  readonly user: { readonly id: string; readonly name: string; readonly displayName: string };
  readonly excludeCredentials?: readonly DescriptorJSON[];
}

/** The options of navigator.credentials.get as the panel sends them. */
export interface RequestOptionsJSON extends Omit<PublicKeyCredentialRequestOptions, 'challenge' | 'allowCredentials'> {
  readonly challenge: string;
  readonly allowCredentials?: readonly DescriptorJSON[];
}

export function creationOptions(o: CreationOptionsJSON): PublicKeyCredentialCreationOptions {
  const { excludeCredentials, ...rest } = o;
  const exclude = descriptors(excludeCredentials);

  return {
    ...rest,
    challenge: fromBase64url(o.challenge),
    user: { ...o.user, id: fromBase64url(o.user.id) },
    ...(exclude === undefined ? {} : { excludeCredentials: exclude }),
  };
}

export function requestOptions(o: RequestOptionsJSON): PublicKeyCredentialRequestOptions {
  const { allowCredentials, ...rest } = o;
  const allow = descriptors(allowCredentials);

  return { ...rest, challenge: fromBase64url(o.challenge), ...(allow === undefined ? {} : { allowCredentials: allow }) };
}

/** A new passkey's answer, for the panel. */
export function creationJSON(cred: PublicKeyCredential): Record<string, unknown> {
  const r = cred.response as AuthenticatorAttestationResponse;

  return {
    id: cred.id,
    rawId: toBase64url(cred.rawId),
    type: cred.type,
    response: {
      clientDataJSON: toBase64url(r.clientDataJSON),
      attestationObject: toBase64url(r.attestationObject),
      transports: typeof r.getTransports === 'function' ? r.getTransports() : [],
    },
    clientExtensionResults: cred.getClientExtensionResults(),
  };
}

/** A login's signed answer, for the panel. */
export function assertionJSON(cred: PublicKeyCredential): Record<string, unknown> {
  const r = cred.response as AuthenticatorAssertionResponse;

  return {
    id: cred.id,
    rawId: toBase64url(cred.rawId),
    type: cred.type,
    response: {
      clientDataJSON: toBase64url(r.clientDataJSON),
      authenticatorData: toBase64url(r.authenticatorData),
      signature: toBase64url(r.signature),
      ...(r.userHandle === null ? {} : { userHandle: toBase64url(r.userHandle) }),
    },
    clientExtensionResults: cred.getClientExtensionResults(),
  };
}

/** The user closed the browser's passkey prompt, or it timed out: nothing to report as an error. */
export function isCancelled(err: unknown): boolean {
  return err instanceof DOMException && (err.name === 'NotAllowedError' || err.name === 'AbortError');
}

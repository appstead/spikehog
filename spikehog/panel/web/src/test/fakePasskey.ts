import { vi } from 'vitest';

/** Stands in for the browser's PublicKeyCredential, so `instanceof` holds for what the fake prompt returns. */
class FakeCredential {
  readonly type = 'public-key';

  constructor(
    readonly id: string,
    readonly rawId: ArrayBuffer,
    readonly response: Record<string, unknown>,
  ) {}

  getClientExtensionResults(): Record<string, unknown> {
    return {};
  }
}

const bytes = (...b: number[]) => new Uint8Array(b).buffer;

/**
 * Gives the page WebAuthn: a passkey prompt that answers with fixed bytes, or fails as `fail` says
 * (NotAllowedError is a closed prompt). Returns the options each call received.
 */
export function fakePasskeyPrompt(fail?: string): { create: unknown[]; get: unknown[] } {
  const seen = { create: [] as unknown[], get: [] as unknown[] };
  const answer = (kind: 'create' | 'get') => (opts: unknown) => {
    seen[kind].push(opts);
    if (fail !== undefined) {
      return Promise.reject(new DOMException('prompt closed', fail));
    }

    const response =
      kind === 'create'
        ? { clientDataJSON: bytes(1), attestationObject: bytes(2), getTransports: () => ['internal'] }
        : { clientDataJSON: bytes(1), authenticatorData: bytes(3), signature: bytes(4), userHandle: bytes(5) };

    return Promise.resolve(new FakeCredential('AQID', bytes(1, 2, 3), response));
  };

  vi.stubGlobal('PublicKeyCredential', FakeCredential);
  vi.stubGlobal('isSecureContext', true);
  Object.defineProperty(navigator, 'credentials', {
    configurable: true,
    value: { create: answer('create'), get: answer('get') },
  });

  return seen;
}

import { afterEach, describe, expect, it, vi } from 'vitest';

import { fakePasskeyPrompt } from '../test/fakePasskey';
import { creationOptions, fromBase64url, passkeyBlock, requestOptions, toBase64url } from './webauthn';

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('base64url', () => {
  it('turns the server\'s base64url into bytes and back, without padding', () => {
    const raw = new Uint8Array([251, 255, 0, 62, 63]).buffer;

    expect(toBase64url(raw)).toBe('-_8APj8');
    expect(new Uint8Array(fromBase64url('-_8APj8'))).toEqual(new Uint8Array(raw));
  });
});

describe('creationOptions', () => {
  it('gives the browser bytes where the server sent base64url', () => {
    const opts = creationOptions({
      challenge: 'AQID',
      rp: { id: 'nas.local', name: 'spikehog' },
      user: { id: 'BAU', name: 'spikehog', displayName: 'spikehog' },
      pubKeyCredParams: [{ type: 'public-key', alg: -7 }],
      excludeCredentials: [{ type: 'public-key', id: 'Bgc' }],
    });

    expect(new Uint8Array(opts.challenge as ArrayBuffer)).toEqual(new Uint8Array([1, 2, 3]));
    expect(new Uint8Array(opts.user.id as ArrayBuffer)).toEqual(new Uint8Array([4, 5]));
    expect(new Uint8Array(opts.excludeCredentials?.[0]?.id as ArrayBuffer)).toEqual(new Uint8Array([6, 7]));
    expect(opts.rp.id).toBe('nas.local');
  });

  it('leaves out an allow list the server did not send', () => {
    expect('allowCredentials' in requestOptions({ challenge: 'AQID' })).toBe(false);
  });
});

describe('passkeyBlock', () => {
  it('needs a secure page and a browser with WebAuthn', () => {
    expect(passkeyBlock()).toBe('insecure');

    vi.stubGlobal('isSecureContext', true);
    expect(passkeyBlock()).toBe('unsupported');

    fakePasskeyPrompt();
    expect(passkeyBlock()).toBeNull();
  });
});

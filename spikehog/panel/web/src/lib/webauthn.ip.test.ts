// @vitest-environment-options { "url": "https://192.168.1.20:8443/" }
import { afterEach, describe, expect, it, vi } from 'vitest';

import { fakePasskeyPrompt } from '../test/fakePasskey';
import { passkeyBlock } from './webauthn';

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('passkeyBlock on an IP address', () => {
  it('asks for a name: WebAuthn cannot tie a passkey to an address', () => {
    fakePasskeyPrompt();

    expect(passkeyBlock()).toBe('ip_address');
  });
});

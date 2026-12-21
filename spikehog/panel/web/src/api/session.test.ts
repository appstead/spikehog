import { afterEach, describe, expect, it, vi } from 'vitest';

import { fakeApi } from '../test/fakeApi';
import { ApiError } from './client';
import { login, parseSession } from './session';

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('parseSession', () => {
  it('reads the session and rejects a body that breaks the contract', () => {
    expect(parseSession({ authenticated: true, minPasswordLength: 10, platform: 'macos' })).toEqual({
      setupRequired: false,
      authenticated: true,
      minPasswordLength: 10,
      platform: 'macos',
      https: null,
    });
    expect(parseSession({ authenticated: true, minPasswordLength: 10, platform: 'docker', https: { port: 8443, fingerprint: 'AB:CD' } }).https).toEqual({
      port: 8443,
      fingerprint: 'AB:CD',
    });
    expect(() => parseSession({ authenticated: 'yes', minPasswordLength: 10, platform: 'docker' })).toThrow(ApiError);
    expect(parseSession({ authenticated: true, minPasswordLength: 10, platform: 'linux' }).platform).toBe('linux');
    // an unknown platform would show commands that do not exist there
    expect(() => parseSession({ authenticated: true, minPasswordLength: 10, platform: 'windows' })).toThrow(ApiError);
    expect(() => parseSession(null)).toThrow(ApiError);
  });
});

describe('login', () => {
  it('turns a wrong password and a lockout into results', async () => {
    fakeApi({
      'POST /api/login': (body) =>
        (body as { password: string }).password === 'wrong'
          ? { status: 401, body: { error: 'wrong_password', message: 'x', attemptsLeft: 2 } }
          : { status: 429, body: { error: 'locked', message: 'x', retryAfterSec: 42 } },
    });

    expect(await login('wrong')).toEqual({ kind: 'wrong_password', attemptsLeft: 2 });
    expect(await login('again')).toEqual({ kind: 'locked', retryAfterSec: 42 });
  });

  it('throws other failures with their code', async () => {
    fakeApi({ 'POST /api/login': { status: 409, body: { error: 'setup_required', message: 'x' } } });

    await expect(login('x')).rejects.toMatchObject({ code: 'setup_required' });
  });

  it('reports a dropped connection as network', async () => {
    fakeApi({});

    await expect(login('x')).rejects.toMatchObject({ code: 'network' });
  });
});

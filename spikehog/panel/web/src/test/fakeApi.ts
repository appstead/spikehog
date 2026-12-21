import { vi } from 'vitest';

export interface FakeReply {
  readonly status: number;
  readonly body?: unknown;
}

export interface Call {
  readonly key: string;
  readonly body: unknown;
}

/** A reply worked out per request, from its body and full "METHOD /path?query" key; a promise answers when it settles. */
export type FakeRoute = FakeReply | ((body: unknown, key: string) => FakeReply | Promise<FakeReply>);

/**
 * Replaces fetch with answers by "METHOD /path?query", falling back to "METHOD /path"; a function reply sees
 * the request body and key. Calls keep the full URL.
 */
export function fakeApi(routes: Record<string, FakeRoute>): Call[] {
  const calls: Call[] = [];

  vi.stubGlobal('fetch', (input: string, init?: RequestInit) => {
    const key = `${init?.method ?? 'GET'} ${input}`;
    const body: unknown = typeof init?.body === 'string' ? JSON.parse(init.body) : undefined;
    calls.push({ key, body });

    const route = routes[key] ?? routes[key.split('?')[0] ?? key];
    if (route === undefined) {
      return Promise.reject(new TypeError(`no fake for ${key}`));
    }

    return Promise.resolve(typeof route === 'function' ? route(body, key) : route).then(
      (reply) => new Response(reply.body === undefined ? null : JSON.stringify(reply.body), { status: reply.status }),
    );
  });

  return calls;
}

export const session = (
  over: Partial<{ setupRequired: boolean; authenticated: boolean; https: { port: number; fingerprint: string } }> = {},
) => ({
  status: 200,
  body: { setupRequired: false, authenticated: false, minPasswordLength: 10, platform: 'docker', ...over },
});

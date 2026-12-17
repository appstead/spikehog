import { vi } from 'vitest';

export interface FakeReply {
  readonly status: number;
  readonly body?: unknown;
}

export interface Call {
  readonly key: string;
  readonly body: unknown;
}

/**
 * Replaces fetch with answers by "METHOD /path?query", falling back to "METHOD /path"; a function reply sees
 * the request body. Calls keep the full URL.
 */
export function fakeApi(routes: Record<string, FakeReply | ((body: unknown) => FakeReply)>): Call[] {
  const calls: Call[] = [];

  vi.stubGlobal('fetch', (input: string, init?: RequestInit) => {
    const key = `${init?.method ?? 'GET'} ${input}`;
    const body: unknown = typeof init?.body === 'string' ? JSON.parse(init.body) : undefined;
    calls.push({ key, body });

    const route = routes[key] ?? routes[key.split('?')[0] ?? key];
    if (route === undefined) {
      return Promise.reject(new TypeError(`no fake for ${key}`));
    }

    const reply = typeof route === 'function' ? route(body) : route;
    const text = reply.body === undefined ? null : JSON.stringify(reply.body);

    return Promise.resolve(new Response(text, { status: reply.status }));
  });

  return calls;
}

export const session = (over: Partial<{ setupRequired: boolean; authenticated: boolean }> = {}) => ({
  status: 200,
  body: { setupRequired: false, authenticated: false, minPasswordLength: 10, ...over },
});

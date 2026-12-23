import { asRecord, field, isString, listField, oneOf, optionalTime, request, timeField } from './client';

/** sync is a standby spikehog's: it reads the backup document and nothing else. */
export type TokenScope = 'read' | 'manage' | 'sync';

/** The panel keeps at most this many tokens (tokens.go). */
export const maxTokens = 10;

/** The longest token name the panel accepts, in characters. */
export const maxTokenName = 40;

/** An access token for an AI assistant, without its secret. */
export interface AccessToken {
  readonly id: string;
  readonly name: string;
  readonly scope: TokenScope;
  readonly createdAt: number;
  /** null until an assistant has used it. */
  readonly lastUsedAt: number | null;
}

/** The only answer that carries the secret; the panel keeps just its hash. */
export interface CreatedToken {
  readonly token: AccessToken;
  readonly secret: string;
}

function parseToken(v: unknown): AccessToken {
  const o = asRecord(v);

  return {
    id: field(o, 'id', isString),
    name: field(o, 'name', isString),
    scope: field(o, 'scope', oneOf<TokenScope>(['read', 'manage', 'sync'])),
    createdAt: timeField(o, 'createdAt'),
    lastUsedAt: optionalTime(o, 'lastUsedAt'),
  };
}

function parseList(v: unknown): AccessToken[] {
  return listField(asRecord(v), 'tokens', parseToken);
}

export async function listTokens(): Promise<AccessToken[]> {
  return parseList(await request('GET', '/api/tokens'));
}

export async function createToken(name: string, scope: TokenScope): Promise<CreatedToken> {
  const o = asRecord(await request('POST', '/api/tokens', { name, scope }));

  return { token: parseToken(o.token), secret: field(o, 'secret', isString) };
}

/** Revokes a token and returns the tokens left. */
export async function revokeToken(id: string): Promise<AccessToken[]> {
  return parseList(await request('DELETE', '/api/tokens', { id }));
}

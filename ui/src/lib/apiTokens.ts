/**
 * API tokens (Pro): what a script signs in with instead of a browser session.
 * The daemon shows a token once, in the answer that creates it, and keeps only
 * its hash, so nothing here can fetch one again. Creating one is confirmed with
 * the administrator's password (ADR-0013).
 */
import { authFetch } from '../stores/auth-store';
import type { APITokenCreated } from '../types/generated/api-token-created';
import type { APITokenList } from '../types/generated/api-token-list';
import { throwIfFailed } from './apiError';
import { stepUpHeaders } from './stepUp';

export const TOKENS_ENDPOINT = '/api/v1/tokens';
export const TOKENS_QUERY_KEY = ['api-tokens'] as const;

export type ApiToken = APITokenList['tokens'][number];
export type TokenScope = ApiToken['scope'];

export interface NewToken {
  name: string;
  scope: TokenScope;
  /** Days until it stops working; undefined for a token that never does. */
  days?: number;
}

export function isExpired(token: ApiToken): boolean {
  return token.expiresAt !== undefined && new Date(token.expiresAt) <= new Date();
}

export async function fetchTokens(signal?: AbortSignal): Promise<APITokenList> {
  const response = await throwIfFailed(await authFetch(TOKENS_ENDPOINT, signal ? { signal } : {}));
  return (await response.json()) as APITokenList;
}

export async function createToken(
  { name, scope, days }: NewToken,
  password: string,
): Promise<APITokenCreated> {
  const headers = await stepUpHeaders(password);
  const expiresAt =
    days === undefined ? undefined : new Date(Date.now() + days * 86_400_000).toISOString();
  const response = await throwIfFailed(
    await authFetch(TOKENS_ENDPOINT, {
      method: 'POST',
      body: JSON.stringify({ name, scope, expiresAt }),
      headers,
    }),
  );
  return (await response.json()) as APITokenCreated;
}

export async function revokeToken(id: string): Promise<void> {
  await throwIfFailed(
    await authFetch(`${TOKENS_ENDPOINT}/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  );
}

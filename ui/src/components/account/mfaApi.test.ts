import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiFailure } from '../../lib/apiError';

// authFetch expires the session through the query client on a dead session,
// and jsdom has no real one.
vi.mock('../../lib/queryClient', () => ({
  getQueryClient: () => ({ cancelQueries: vi.fn().mockResolvedValue(undefined), clear: vi.fn() }),
}));

import { invalidateCsrfToken } from '../../lib/csrf';
import { useAuthStore } from '../../stores/auth-store';
import { mfaApi } from './mfaApi';

/**
 * These are the tests mfaApi never had.
 *
 * It was converged onto lib/csrf in #953 precisely because carrying its own
 * token helper meant the two could disagree — and they did: the shared helper
 * caches and retries on 403, the local copy did neither. Converging untested
 * code on the strength of a code read alone is how the next disagreement gets
 * introduced, so the behaviour that matters is pinned here. Since #1253 the
 * client is `authFetch`, so the 401 half of the session contract is pinned too.
 */

const CSRF_ENDPOINT = '/api/v1/auth/csrf-token';

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

describe('mfaApi CSRF handling', () => {
  beforeEach(() => {
    // The token is module-level cached, so one test's token must not leak into
    // the next and mask a missing fetch.
    invalidateCsrfToken();
    // authFetch refuses to send anything without a session; the Security page
    // is reachable only behind one.
    useAuthStore.setState({ isAuthenticated: true });
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    useAuthStore.setState({ isAuthenticated: false });
  });

  it('attaches the CSRF header to a mutating POST', async () => {
    const fetchMock = vi.fn(async (input: string | URL | Request) => {
      if (String(input) === CSRF_ENDPOINT) {
        return jsonResponse({ token: 'token-1' });
      }
      return jsonResponse({ success: true, totpEnabled: true });
    });
    vi.stubGlobal('fetch', fetchMock);

    await mfaApi.totpVerify('123456');

    const post = fetchMock.mock.calls.find(([input]) =>
      String(input).endsWith('/auth/totp/verify'),
    );
    expect(post, 'the verify request was never sent').toBeDefined();
    const init = post?.[1] as RequestInit;
    // authFetch builds a Headers object, so read it as one.
    expect(new Headers(init.headers).get('X-Csrf-Token')).toBe('token-1');
    expect(init.credentials).toBe('include');
  });

  it('re-fetches the token and retries once when the daemon answers 403', async () => {
    // The daemon rotates the CSRF token on login, so a token minted before a
    // re-login is stale. This is the case the old local helper could not
    // recover from — enrolment simply failed.
    let issued = 0;
    let verifyAttempts = 0;
    const fetchMock = vi.fn(async (input: string | URL | Request) => {
      if (String(input) === CSRF_ENDPOINT) {
        issued += 1;
        return jsonResponse({ token: `token-${issued}` });
      }
      verifyAttempts += 1;
      if (verifyAttempts === 1) {
        return new Response('CSRF token invalid', { status: 403 });
      }
      return jsonResponse({ success: true, totpEnabled: true });
    });
    vi.stubGlobal('fetch', fetchMock);

    await expect(mfaApi.totpVerify('123456')).resolves.toEqual({
      success: true,
      totpEnabled: true,
    });

    expect(verifyAttempts, 'expected exactly one retry').toBe(2);
    expect(issued, 'expected a fresh token for the retry').toBe(2);

    const retry = fetchMock.mock.calls.filter(([input]) =>
      String(input).endsWith('/auth/totp/verify'),
    )[1];
    const init = retry?.[1] as RequestInit;
    expect(new Headers(init.headers).get('X-Csrf-Token')).toBe('token-2');
  });

  it('reports a 403 that survives a fresh token as a failure, and keeps the session', async () => {
    // A 403 is never a sign-out (a dead session is a 401): one retry with a
    // fresh token, then the refusal goes to the caller to show.
    let verifyAttempts = 0;
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: string | URL | Request) => {
        if (String(input) === CSRF_ENDPOINT) {
          return jsonResponse({ token: 'token-1' });
        }
        verifyAttempts += 1;
        return new Response('forbidden', { status: 403 });
      }),
    );

    await expect(mfaApi.totpVerify('123456')).rejects.toMatchObject({
      error: { code: 'permission_denied', message: 'forbidden', status: 403 },
    });
    expect(verifyAttempts, 'one retry, then report it').toBe(2);
    expect(useAuthStore.getState().isAuthenticated).toBe(true);
  });

  it('reports a permission denial with its reason and keeps the session', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: string | URL | Request) => {
        if (String(input) === CSRF_ENDPOINT) {
          return jsonResponse({ token: 'token-1' });
        }
        return jsonResponse(
          { code: 'permission_denied', message: 'nope', hint: 'Ask an administrator.' },
          403,
        );
      }),
    );

    await expect(mfaApi.totpVerify('123456')).rejects.toBeInstanceOf(ApiFailure);
    await expect(mfaApi.totpVerify('123456')).rejects.toMatchObject({
      error: { code: 'permission_denied', message: 'nope', hint: 'Ask an administrator.' },
    });
    expect(useAuthStore.getState().isAuthenticated).toBe(true);
  });

  it('maps a non-403 failure to an ApiFailure carrying the daemon text', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: string | URL | Request) => {
        if (String(input) === CSRF_ENDPOINT) {
          return jsonResponse({ token: 'token-1' });
        }
        return new Response('code already used', { status: 400 });
      }),
    );

    await expect(mfaApi.totpVerify('123456')).rejects.toMatchObject({
      name: 'ApiFailure',
      error: { status: 400, message: 'code already used' },
    });
  });

  it('does not send a CSRF header on the exempt login path', async () => {
    const fetchMock = vi.fn(async () => jsonResponse({ token: 'jwt', expiresAt: 1 }));
    vi.stubGlobal('fetch', fetchMock);

    await mfaApi.loginTotp('mfa-token', '123456');

    expect(fetchMock).toHaveBeenCalledTimes(1);
    const init = fetchMock.mock.calls[0]?.[1] as RequestInit;
    expect(new Headers(init.headers).get('X-Csrf-Token')).toBeNull();
  });

  it('refreshes and retries once when the daemon answers 401', async () => {
    let statusAttempts = 0;
    const fetchMock = vi.fn(async (input: string | URL | Request) => {
      const url = String(input);
      if (url === CSRF_ENDPOINT) {
        return jsonResponse({ token: 'token-1' });
      }
      if (url.endsWith('/auth/refresh')) {
        return jsonResponse({ ok: true });
      }
      statusAttempts += 1;
      if (statusAttempts === 1) {
        return new Response('token expired', { status: 401 });
      }
      return jsonResponse({
        totpEnabled: true,
        webauthnRegistered: false,
        webauthnCredentialCount: 0,
      });
    });
    vi.stubGlobal('fetch', fetchMock);

    await expect(mfaApi.status()).resolves.toMatchObject({ totpEnabled: true });
    expect(statusAttempts, 'expected one retry after the refresh').toBe(2);
    expect(
      fetchMock.mock.calls.some(([input]) => String(input).endsWith('/auth/refresh')),
      'the refresh endpoint was never called',
    ).toBe(true);
  });

  it('expires the session when the retry after a refresh is still 401', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: string | URL | Request) => {
        const url = String(input);
        if (url === CSRF_ENDPOINT) {
          return jsonResponse({ token: 'token-1' });
        }
        if (url.endsWith('/auth/refresh')) {
          return jsonResponse({ ok: true });
        }
        return new Response('token expired', { status: 401 });
      }),
    );

    await expect(mfaApi.status()).rejects.toThrow('Unauthorized');
    expect(useAuthStore.getState().isAuthenticated).toBe(false);
  });
});

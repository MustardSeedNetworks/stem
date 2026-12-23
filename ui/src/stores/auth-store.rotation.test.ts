/**
 * authFetch when the refresh token has already rotated. Each refresh token
 * works once, so a tab whose refresh loses to another tab's is refused while
 * the shared cookies hold a live session. Only a daemon that says the session is
 * over signs the operator out.
 */

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../lib/queryClient', () => ({
  getQueryClient: () => ({ cancelQueries: vi.fn().mockResolvedValue(undefined), clear: vi.fn() }),
}));

import { toActionError } from '../lib/apiError';
import { invalidateCsrfToken } from '../lib/csrf';
import { authFetch, probeSession, useAuthStore } from './auth-store';

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

beforeEach(() => {
  // The failure paths log a diagnostic (utils/logger); the suite fails on unexpected console output.
  vi.spyOn(console, 'warn').mockImplementation(() => undefined);
  window.localStorage.clear();
  invalidateCsrfToken();
  useAuthStore.setState({ isAuthenticated: true });
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe('authFetch after a refused refresh', () => {
  it('a refresh refused because another tab rotated the token first still retries and stays signed in', async () => {
    vi.spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(new Response(null, { status: 401 })) // initial, stale access cookie
      .mockResolvedValueOnce(new Response(null, { status: 409 })) // refresh token just rotated
      .mockResolvedValueOnce(jsonResponse({ ok: true })); // retry with the other tab's cookies
    const res = await authFetch('/api/v1/stats');
    expect(res.status).toBe(200);
    expect(useAuthStore.getState().isAuthenticated).toBe(true);
  });

  it.each([409, 429, 503])(
    'a refresh answered %i signs nobody out, and says why',
    async (status) => {
      vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) =>
        String(input).includes('/auth/refresh')
          ? jsonResponse({ code: 'rate_limited', message: 'Slow down.' }, status)
          : new Response(null, { status: 401 }),
      );
      const failure = await authFetch('/api/v1/stats').catch((error: unknown) => error);
      expect(toActionError(failure)).toMatchObject({ code: 'rate_limited', message: 'Slow down.' });
      await expect(probeSession(new AbortController().signal)).rejects.toMatchObject({
        message: 'Slow down.',
      });
      expect(useAuthStore.getState().isAuthenticated).toBe(true);
    },
  );

  it('a refresh the daemon never answers signs nobody out', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
      if (String(input).includes('/auth/refresh')) throw new TypeError('Failed to fetch');
      return new Response(null, { status: 401 });
    });
    await expect(authFetch('/api/v1/stats')).rejects.toMatchObject({ code: 'network' });
    expect(useAuthStore.getState().isAuthenticated).toBe(true);
  });

  it('a mutation whose CSRF-token fetch finds the session lapsed refreshes and is sent', async () => {
    let renewed = false;
    vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
      const url = String(input);
      if (url.includes('/auth/refresh')) {
        renewed = true;
        return jsonResponse({});
      }
      if (!renewed) return new Response(null, { status: 401 });
      return jsonResponse(url.includes('/auth/csrf-token') ? { token: 'csrf-new' } : { ok: true });
    });
    const res = await authFetch('/api/v1/test/stop', { method: 'POST' });
    expect(res.status).toBe(200);
  });
});

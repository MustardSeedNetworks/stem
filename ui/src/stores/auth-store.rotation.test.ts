/**
 * authFetch when the refresh token has already rotated. Each refresh token
 * works once, so a tab whose refresh loses to another tab's is refused while
 * the shared cookies hold a live session; the request is retried once before
 * the operator is signed out.
 */

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../lib/queryClient', () => ({
  getQueryClient: () => ({ cancelQueries: vi.fn().mockResolvedValue(undefined), clear: vi.fn() }),
}));

import { invalidateCsrfToken } from '../lib/csrf';
import { authFetch, useAuthStore } from './auth-store';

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
  it('a retry that cannot complete after a refused refresh signs out instead of throwing it', async () => {
    useAuthStore.setState({ isAuthenticated: true });
    vi.spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(new Response(null, { status: 401 })) // initial
      .mockResolvedValueOnce(new Response(null, { status: 401 })) // refresh refused
      .mockRejectedValueOnce(new TypeError('Failed to fetch')); // retry never answered
    await expect(authFetch('/api/v1/stats')).rejects.toThrow('Unauthorized');
    expect(useAuthStore.getState().isAuthenticated).toBe(false);
  });

  it('a refresh refused because another tab rotated the token first still retries and stays signed in', async () => {
    useAuthStore.setState({ isAuthenticated: true });
    vi.spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(new Response(null, { status: 401 })) // initial, stale access cookie
      .mockResolvedValueOnce(new Response(null, { status: 401 })) // refresh token already rotated
      .mockResolvedValueOnce(jsonResponse({ ok: true })); // retry with the other tab's cookies
    const res = await authFetch('/api/v1/stats');
    expect(res.status).toBe(200);
    expect(useAuthStore.getState().isAuthenticated).toBe(true);
  });
});

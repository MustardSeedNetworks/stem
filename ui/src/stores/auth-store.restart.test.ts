/**
 * authFetch across a restart. A poll in flight when the restart screen signs
 * the operator out is answered 401 by the restarted daemon; that 401 belongs
 * to the ended session and must not replace the notice saying how it ended.
 */

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../lib/queryClient', () => ({
  getQueryClient: () => ({ cancelQueries: vi.fn().mockResolvedValue(undefined), clear: vi.fn() }),
}));

import { invalidateCsrfToken } from '../lib/csrf';
import { authFetch, useAuthStore } from './auth-store';

const RESTARTED = 'Stem restarted. Sign in again.';

beforeEach(() => {
  // The refused-refresh path logs a diagnostic; the suite fails on unexpected console output.
  vi.spyOn(console, 'warn').mockImplementation(() => undefined);
  window.localStorage.clear();
  invalidateCsrfToken();
  useAuthStore.setState({ isAuthenticated: true, loginNotice: null });
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe('authFetch after its session ended', () => {
  it('a restart that finishes while the refresh is out keeps its notice', async () => {
    vi.spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(new Response(null, { status: 401 })) // poll, restarted daemon
      .mockImplementationOnce(() => {
        useAuthStore.getState().finishRestart();
        return Promise.resolve(new Response(null, { status: 403 })); // refresh refused
      })
      .mockResolvedValueOnce(new Response(null, { status: 401 })); // retry
    await expect(authFetch('/api/v1/stats')).rejects.toThrow('Unauthorized');
    expect(useAuthStore.getState().loginNotice).toBe(RESTARTED);
  });

  it('a 401 that lands after the restart finished spends no refresh', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockImplementationOnce(() => {
      useAuthStore.getState().finishRestart();
      return Promise.resolve(new Response(null, { status: 401 }));
    });
    await expect(authFetch('/api/v1/stats')).rejects.toThrow('Unauthorized');
    expect(fetchSpy).toHaveBeenCalledTimes(1);
    expect(useAuthStore.getState().loginNotice).toBe(RESTARTED);
  });
});

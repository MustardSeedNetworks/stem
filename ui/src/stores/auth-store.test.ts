/**
 * Auth-store + authFetch tests — focused on the security-sensitive behaviors
 * surfaced in the cross-model design review: single-flight refresh, cache
 * purge on teardown, 401 retry semantics, 403 authz-vs-session branching, and
 * request-shape preservation (FormData, headers, signal, credentials).
 */

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { clientFailure } from '../lib/apiError';

const cancelQueries = vi.fn().mockResolvedValue(undefined);
const clear = vi.fn();
const { passkeyLoginMock } = vi.hoisted(() => ({
  passkeyLoginMock: vi.fn(),
}));

vi.mock('../lib/queryClient', () => ({
  getQueryClient: () => ({ cancelQueries, clear }),
}));

import { invalidateCsrfToken } from '../lib/csrf';

vi.mock('../lib/webauthn', () => ({
  loginWithPasskey: passkeyLoginMock,
}));

import i18n from '../i18n';
import * as http from '../utils/http';
import { authFetch, useAuthStore } from './auth-store';

const AUTH_FLAG_KEY = 'stem-authenticated';

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

function textResponse(body: string, status: number): Response {
  return new Response(body, { status, headers: { 'Content-Type': 'text/plain' } });
}

/**
 * Mutating requests now fetch a CSRF token first, so a mock that answers every
 * URL with the case under test would answer the token endpoint with it too.
 * This answers the token endpoint and delegates the rest.
 */
function mockFetchWithCsrf(handler: (url: string) => Response): ReturnType<typeof vi.spyOn> {
  return vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
    const url = String(input);
    if (url.includes('/auth/csrf-token')) {
      return Promise.resolve(jsonResponse({ token: 'csrf-token-1' }));
    }
    return Promise.resolve(handler(url));
  });
}

beforeEach(() => {
  // The failure paths under test log a diagnostic (utils/logger); the suite fails on unexpected console output.
  vi.spyOn(console, 'warn').mockImplementation(() => undefined);
  window.localStorage.clear();
  invalidateCsrfToken();
  cancelQueries.mockClear();
  clear.mockClear();
  passkeyLoginMock.mockReset();
  useAuthStore.setState({
    isAuthenticated: false,
    loginLoading: false,
    loginError: null,
    logoutError: null,
    mfaPending: null,
    setupStatus: null,
    setupChecked: false,
    recoveryStatus: null,
    showRecoveryForm: false,
  });
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe('auth-store: login / MFA', () => {
  it('marks authenticated + sets the localStorage flag on success', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(jsonResponse({ token: 'abc' }));
    const result = await useAuthStore.getState().login('admin', 'pw');
    expect(result).toEqual({ status: 'ok' });
    expect(useAuthStore.getState().isAuthenticated).toBe(true);
    expect(window.localStorage.getItem(AUTH_FLAG_KEY)).toBe('true');
  });

  it('returns mfa-required and holds the mfaToken without authenticating', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      jsonResponse({ mfaRequired: true, mfaToken: 'tok', factor: 'totp' }),
    );
    const result = await useAuthStore.getState().login('admin', 'pw');
    expect(result).toEqual({ status: 'mfa', mfaToken: 'tok', factor: 'totp' });
    expect(useAuthStore.getState().isAuthenticated).toBe(false);
    expect(useAuthStore.getState().mfaPending).toEqual({ mfaToken: 'tok', factor: 'totp' });
  });

  it('surfaces the server message on login failure', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(textResponse('bad creds', 401));
    const result = await useAuthStore.getState().login('admin', 'pw');
    expect(result).toMatchObject({
      status: 'error',
      error: { code: 'unauthenticated', message: 'bad creds' },
    });
    expect(useAuthStore.getState().loginError).toMatchObject({ message: 'bad creds' });
  });

  it('verifyMfa authenticates and clears the pending challenge', async () => {
    useAuthStore.setState({ mfaPending: { mfaToken: 'tok', factor: 'totp' } });
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(jsonResponse({ token: 'abc' }));
    const result = await useAuthStore.getState().verifyMfa('123456');
    expect(result).toEqual({ status: 'ok' });
    expect(useAuthStore.getState().isAuthenticated).toBe(true);
    expect(useAuthStore.getState().mfaPending).toBeNull();
  });

  it('gives login and MFA verification a deadline', async () => {
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(jsonResponse({ token: 'a' }));
    await useAuthStore.getState().login('admin', 'pw');
    expect((fetchMock.mock.calls[0][1] as RequestInit).signal).toBeInstanceOf(AbortSignal);

    useAuthStore.setState({ mfaPending: { mfaToken: 'tok', factor: 'totp' } });
    await useAuthStore.getState().verifyMfa('123456');
    expect((fetchMock.mock.calls[1][1] as RequestInit).signal).toBeInstanceOf(AbortSignal);
  });

  it('distinguishes a server that did not answer from one it could not reach', async () => {
    // The deadline is driven for real rather than simulated by hand-building
    // an error named TimeoutError. That shape is not what either engine
    // produces for an aborted fetch -- Chromium raises TimeoutError, WebKit
    // AbortError -- so a test written that way agrees with an implementation
    // that is wrong on Safari. Here the injected signal is genuinely aborted
    // and the code reads it, which is what production does.
    const controller = new AbortController();
    vi.spyOn(http, 'requestDeadline').mockReturnValue(controller.signal);
    vi.spyOn(globalThis, 'fetch').mockImplementation(() => {
      controller.abort();
      return Promise.reject(new DOMException('Fetch is aborted', 'AbortError'));
    });

    const result = await useAuthStore.getState().login('admin', 'pw');

    expect(result).toMatchObject({
      status: 'error',
      error: { code: 'unreachable', message: 'The server did not answer in time.' },
    });
    // Without a deadline this never settles: loginLoading stays true and the
    // form stays disabled with no error and no retry.
    expect(useAuthStore.getState().loginLoading).toBe(false);
    expect(useAuthStore.getState().loginError?.message).toMatch(/did not answer/);
  });

  it('still reports an unreachable server distinctly', async () => {
    vi.spyOn(globalThis, 'fetch').mockRejectedValue(new TypeError('Failed to fetch'));

    const result = await useAuthStore.getState().login('admin', 'pw');

    expect(result).toMatchObject({
      status: 'error',
      error: { code: 'network', message: 'Could not reach the server.' },
    });
  });

  it('cancelMfa drops the pending challenge and clears the error', () => {
    useAuthStore.setState({
      mfaPending: { mfaToken: 'tok', factor: 'totp' },
      loginError: { code: 'unauthenticated', message: 'previous error' },
    });
    useAuthStore.getState().cancelMfa();
    expect(useAuthStore.getState().mfaPending).toBeNull();
    expect(useAuthStore.getState().loginError).toBeNull();
  });

  it('marks the session authenticated after passkey sign-in', async () => {
    passkeyLoginMock.mockResolvedValue({ token: 'abc', expiresAt: 1 });

    const result = await useAuthStore.getState().passkeyLogin();

    expect(result).toEqual({ status: 'ok' });
    expect(useAuthStore.getState().isAuthenticated).toBe(true);
    expect(window.localStorage.getItem(AUTH_FLAG_KEY)).toBe('true');
  });

  it('surfaces a rejected passkey ceremony', async () => {
    passkeyLoginMock.mockRejectedValue(
      clientFailure('aborted', 'Passkey sign-in was cancelled.', 'Start again.'),
    );

    const result = await useAuthStore.getState().passkeyLogin();

    expect(result).toMatchObject({
      status: 'error',
      error: { message: 'Passkey sign-in was cancelled.', hint: 'Start again.' },
    });
    expect(useAuthStore.getState().isAuthenticated).toBe(false);
    expect(useAuthStore.getState().loginError?.message).toBe('Passkey sign-in was cancelled.');
  });
});

describe('auth-store: logout', () => {
  it('sends the CSRF header, so the server session is actually ended', async () => {
    useAuthStore.setState({ isAuthenticated: true });
    const fetchSpy = mockFetchWithCsrf(() => jsonResponse({ status: 'ok' }));

    await useAuthStore.getState().logout();

    const call = fetchSpy.mock.calls.find((c) => String(c[0]).includes('/auth/logout'));
    expect(call, 'no request reached /auth/logout').toBeDefined();
    // fetchWithCsrf builds a plain header record, not a Headers instance.
    const init = (call as unknown as [string, RequestInit])[1];
    expect((init.headers as Record<string, string>)['X-Csrf-Token']).toBe('csrf-token-1');
    expect(useAuthStore.getState().isAuthenticated).toBe(false);
  });
});

describe('auth-store: logout with an expired access token', () => {
  // Each scenario is the sequence of logout/refresh answers the daemon gives.
  it.each([
    {
      name: 'refreshes, signs out again and tears down',
      answers: { logout: [401, 200], refresh: 200 },
      signedOut: true,
    },
    {
      name: 'tears down when the refresh token is refused too: no live session is left',
      answers: { logout: [401], refresh: 401 },
      signedOut: true,
    },
    {
      name: 'stays signed in and warns when the daemon errors',
      answers: { logout: [500], refresh: 200 },
      signedOut: false,
    },
  ])('$name', async ({ answers, signedOut }) => {
    useAuthStore.setState({ isAuthenticated: true });
    const logouts = [...answers.logout];
    const fetchSpy = mockFetchWithCsrf((url) => {
      if (url.includes('/auth/refresh')) {
        return new Response(null, { status: answers.refresh });
      }
      return new Response(null, { status: logouts.shift() ?? 500 });
    });

    await useAuthStore.getState().logout();

    expect(useAuthStore.getState().isAuthenticated).toBe(!signedOut);
    expect(useAuthStore.getState().logoutError !== null).toBe(!signedOut);
    const refreshed = fetchSpy.mock.calls.some((c) => String(c[0]).includes('/auth/refresh'));
    expect(refreshed).toBe(answers.logout[0] === 401);
  });

  it('refreshes when the CSRF-token fetch itself is refused, then signs out', async () => {
    useAuthStore.setState({ isAuthenticated: true });
    let refreshed = false;
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
      const url = String(input);
      if (url.includes('/auth/csrf-token')) {
        return Promise.resolve(
          refreshed ? jsonResponse({ token: 'csrf-token-2' }) : new Response(null, { status: 401 }),
        );
      }
      if (url.includes('/auth/refresh')) {
        refreshed = true;
        return Promise.resolve(new Response(null, { status: 200 }));
      }
      return Promise.resolve(new Response(null, { status: refreshed ? 200 : 401 }));
    });

    await useAuthStore.getState().logout();

    expect(useAuthStore.getState().isAuthenticated).toBe(false);
    expect(useAuthStore.getState().logoutError).toBeNull();
    const logouts = fetchSpy.mock.calls.filter((c) => String(c[0]).includes('/auth/logout'));
    expect(logouts).toHaveLength(1);
  });

  it('stays signed in and warns when the daemon cannot be reached', async () => {
    useAuthStore.setState({ isAuthenticated: true });
    vi.spyOn(globalThis, 'fetch').mockRejectedValue(new TypeError('network down'));

    await useAuthStore.getState().logout();

    expect(useAuthStore.getState().isAuthenticated).toBe(true);
    expect(useAuthStore.getState().logoutError).not.toBeNull();
  });
});

describe('auth-store: teardown purges the query cache', () => {
  it('logout cancels queries then clears + drops the flag', async () => {
    useAuthStore.setState({ isAuthenticated: true });
    window.localStorage.setItem(AUTH_FLAG_KEY, 'true');
    mockFetchWithCsrf(() => new Response(null, { status: 204 }));
    await useAuthStore.getState().logout();
    expect(useAuthStore.getState().isAuthenticated).toBe(false);
    expect(window.localStorage.getItem(AUTH_FLAG_KEY)).toBeNull();
    await Promise.resolve();
    expect(cancelQueries).toHaveBeenCalled();
    expect(clear).toHaveBeenCalled();
  });

  it('expireSession tears down with a message', async () => {
    useAuthStore.setState({ isAuthenticated: true });
    useAuthStore.getState().expireSession('Session expired. Please sign in again.');
    expect(useAuthStore.getState().isAuthenticated).toBe(false);
    expect(useAuthStore.getState().loginNotice).toBe('Session expired. Please sign in again.');
    await Promise.resolve();
    expect(cancelQueries).toHaveBeenCalled();
    expect(clear).toHaveBeenCalled();
  });
});

describe('authFetch', () => {
  it('throws when not authenticated', async () => {
    await expect(authFetch('/api/v1/stats')).rejects.toThrow('Not authenticated');
  });

  it('401 → refresh succeeds → returns the retried response', async () => {
    useAuthStore.setState({ isAuthenticated: true });
    const fetchSpy = vi
      .spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(new Response(null, { status: 401 })) // initial
      .mockResolvedValueOnce(new Response(null, { status: 200 })) // refresh
      .mockResolvedValueOnce(jsonResponse({ ok: true })); // retry
    const res = await authFetch('/api/v1/stats');
    expect(res.status).toBe(200);
    expect(fetchSpy).toHaveBeenCalledTimes(3);
    expect(useAuthStore.getState().isAuthenticated).toBe(true);
  });

  it('401 → refresh fails → retry still 401 → expires session and throws Unauthorized', async () => {
    useAuthStore.setState({ isAuthenticated: true });
    vi.spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(new Response(null, { status: 401 })) // initial
      .mockResolvedValueOnce(new Response(null, { status: 401 })) // refresh fails
      .mockResolvedValueOnce(new Response(null, { status: 401 })); // retry
    await expect(authFetch('/api/v1/stats')).rejects.toThrow('Unauthorized');
    expect(useAuthStore.getState().isAuthenticated).toBe(false);
  });

  it('a failed refresh leaves the sign-in message in the active locale', async () => {
    await i18n.changeLanguage('es');
    useAuthStore.setState({ isAuthenticated: true });
    vi.spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(new Response(null, { status: 401 })) // initial
      .mockResolvedValueOnce(new Response(null, { status: 401 })) // refresh fails
      .mockResolvedValueOnce(new Response(null, { status: 401 })); // retry
    await expect(authFetch('/api/v1/stats')).rejects.toThrow('Unauthorized');
    expect(useAuthStore.getState().loginNotice).toBe('Su sesión expiró, inicie sesión de nuevo');
    await i18n.changeLanguage('en');
  });

  it('concurrent 401s share a single refresh (single-flight)', async () => {
    useAuthStore.setState({ isAuthenticated: true });
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
      const url = String(input);
      if (url.includes('/auth/refresh')) {
        return Promise.resolve(new Response(null, { status: 200 }));
      }
      // First call per URL is 401, retries succeed — but we only care about refresh count.
      return Promise.resolve(new Response(null, { status: 401 }));
    });
    // Two concurrent requests both hit 401 and trigger refresh.
    await Promise.allSettled([authFetch('/api/v1/a'), authFetch('/api/v1/b')]);
    const refreshCalls = fetchSpy.mock.calls.filter((c) => String(c[0]).includes('/auth/refresh'));
    expect(refreshCalls.length).toBe(1);
  });

  it('a 401 delivered after another request refreshed retries without refreshing again', async () => {
    useAuthStore.setState({ isAuthenticated: true });
    let accessTokenValid = false;
    let deliverStale: (() => void) | undefined;
    const answer = (): Response =>
      accessTokenValid ? jsonResponse({ ok: true }) : new Response(null, { status: 401 });
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
      const url = String(input);
      if (url.includes('/auth/refresh')) {
        // The daemon CSRF-checks a refresh that presents a live access token,
        // and authFetch's refresh carries no header (routes.go).
        if (accessTokenValid) {
          return Promise.resolve(textResponse('CSRF token missing', 403));
        }
        accessTokenValid = true;
        return Promise.resolve(new Response(null, { status: 200 }));
      }
      if (url.endsWith('/stats') && deliverStale === undefined) {
        // Answered for the expired cookie, delivered only once released.
        const stale = answer();
        return new Promise((resolve) => {
          deliverStale = () => resolve(stale);
        });
      }
      return Promise.resolve(answer());
    });

    const poll = authFetch('/api/v1/stats');
    expect((await authFetch('/api/v1/tests/status')).status).toBe(200);
    deliverStale?.();

    expect((await poll).status).toBe(200);
    const refreshCalls = fetchSpy.mock.calls.filter((c) => String(c[0]).includes('/auth/refresh'));
    expect(refreshCalls).toHaveLength(1);
    expect(useAuthStore.getState().isAuthenticated).toBe(true);
  });

  /**
   * The daemon keys CSRF tokens by sha256(bearer) (internal/auth/csrf.go), so a
   * refresh mints a new access token and with it a new key that holds no token.
   * A mock that ignores request headers cannot see this: the test above passes
   * on the defect. This one answers like the daemon does.
   */
  function mockRotatingDaemon(): { sentTokens: string[] } {
    let currentToken = 'csrf-old';
    let accessTokenValid = false;
    const sentTokens: string[] = [];
    vi.spyOn(globalThis, 'fetch').mockImplementation((input, init) => {
      const url = String(input);
      if (url.includes('/auth/csrf-token')) {
        return Promise.resolve(jsonResponse({ token: currentToken }));
      }
      if (url.includes('/auth/refresh')) {
        accessTokenValid = true;
        currentToken = 'csrf-new';
        return Promise.resolve(new Response(null, { status: 200 }));
      }
      sentTokens.push(new Headers(init?.headers ?? {}).get('X-Csrf-Token') ?? '');
      if (!accessTokenValid) {
        return Promise.resolve(new Response(null, { status: 401 }));
      }
      if (sentTokens[sentTokens.length - 1] !== currentToken) {
        return Promise.resolve(textResponse('Invalid CSRF token', 403));
      }
      return Promise.resolve(jsonResponse({ ok: true }));
    });
    return { sentTokens };
  }

  it('mutation 401 → refresh → retry carries the NEW CSRF token and succeeds', async () => {
    useAuthStore.setState({ isAuthenticated: true });
    const daemon = mockRotatingDaemon();
    const res = await authFetch('/api/v1/tests/start', { method: 'POST', body: '{}' });
    expect(res.status).toBe(200);
    expect(daemon.sentTokens).toEqual(['csrf-old', 'csrf-new']);
    expect(useAuthStore.getState().isAuthenticated).toBe(true);
  });

  it('concurrent mutations woken by one refresh all retry with the new token', async () => {
    useAuthStore.setState({ isAuthenticated: true });
    const daemon = mockRotatingDaemon();
    const [a, b] = await Promise.all([
      authFetch('/api/v1/tests/start', { method: 'POST', body: '{}' }),
      authFetch('/api/v1/tests/stop', { method: 'POST', body: '{}' }),
    ]);
    expect([a.status, b.status]).toEqual([200, 200]);
    expect(daemon.sentTokens.filter((t) => t === 'csrf-new')).toHaveLength(2);
  });

  it('403 PERMISSION_DENIED → returns the response WITHOUT expiring', async () => {
    useAuthStore.setState({ isAuthenticated: true });
    mockFetchWithCsrf(() =>
      jsonResponse({ error: 'Insufficient permissions', code: 'PERMISSION_DENIED' }, 403),
    );
    const res = await authFetch('/api/v1/config/import', { method: 'POST', body: '{}' });
    expect(res.status).toBe(403);
    expect(useAuthStore.getState().isAuthenticated).toBe(true);
  });

  it('a mutating 403 that survives the fresh-token retry is returned, and never signs out', async () => {
    useAuthStore.setState({ isAuthenticated: true });
    mockFetchWithCsrf(() => textResponse('Invalid CSRF token', 403));
    const res = await authFetch('/api/v1/alerts', { method: 'PUT', body: '{}' });
    expect(res.status).toBe(403);
    expect(useAuthStore.getState().isAuthenticated).toBe(true);
  });

  it('a mutating 403 from a stale CSRF token is retried once with a fresh one and the retry is returned', async () => {
    useAuthStore.setState({ isAuthenticated: true });
    let tokens = 0;
    const sent: string[] = [];
    vi.spyOn(globalThis, 'fetch').mockImplementation((input, init) => {
      if (String(input).includes('/auth/csrf-token')) {
        tokens += 1;
        return Promise.resolve(jsonResponse({ token: `csrf-${tokens}` }));
      }
      const token = new Headers(init?.headers ?? {}).get('X-Csrf-Token') ?? '';
      sent.push(token);
      return Promise.resolve(
        token === 'csrf-1' ? textResponse('Invalid CSRF token', 403) : jsonResponse({ ok: true }),
      );
    });
    const res = await authFetch('/api/v1/alerts', { method: 'PUT', body: '{}' });
    expect(res.status).toBe(200);
    expect(sent).toEqual(['csrf-1', 'csrf-2']);
    expect(useAuthStore.getState().isAuthenticated).toBe(true);
  });

  it('a 403 on a read is returned as it is, without a retry or a sign-out', async () => {
    useAuthStore.setState({ isAuthenticated: true });
    const fetchSpy = vi
      .spyOn(globalThis, 'fetch')
      .mockResolvedValue(
        jsonResponse({ code: 'permission_denied', message: 'No.', hint: 'Ask an admin.' }, 403),
      );
    const res = await authFetch('/api/v1/config');
    expect(res.status).toBe(403);
    expect(fetchSpy).toHaveBeenCalledTimes(1);
    expect(useAuthStore.getState().isAuthenticated).toBe(true);
  });

  it('a retried request that returns 5xx is returned to the caller (not an auth failure)', async () => {
    useAuthStore.setState({ isAuthenticated: true });
    vi.spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(new Response(null, { status: 401 })) // initial
      .mockResolvedValueOnce(new Response(null, { status: 200 })) // refresh
      .mockResolvedValueOnce(new Response(null, { status: 500 })); // retry
    const res = await authFetch('/api/v1/stats');
    expect(res.status).toBe(500);
    expect(useAuthStore.getState().isAuthenticated).toBe(true);
  });

  // Every mutating route is behind the daemon's per-session CSRF manager and
  // the exempt list holds only pre-session endpoints, so an authFetch POST
  // without the header was answered 403 with a plain-text body — which the
  // branch above reads as a dead session. Starting and stopping a test both
  // go through here, so both signed the operator out instead of running
  // (#1080).
  it('attaches the CSRF header to a mutating request', async () => {
    useAuthStore.setState({ isAuthenticated: true });
    const fetchSpy = mockFetchWithCsrf(() => jsonResponse({ status: 'stopped' }));

    await authFetch('/api/v1/test/stop', { method: 'POST' });

    const stop = fetchSpy.mock.calls.find((c) => String(c[0]).includes('/test/stop'));
    expect(stop, 'no request reached /test/stop').toBeDefined();
    const headers = (stop as unknown as [string, RequestInit])[1].headers as Headers;
    expect(headers.get('X-Csrf-Token')).toBe('csrf-token-1');
  });

  it('does not fetch or attach a token for a safe request', async () => {
    useAuthStore.setState({ isAuthenticated: true });
    const fetchSpy = mockFetchWithCsrf(() => jsonResponse({ ok: true }));

    await authFetch('/api/v1/stats');

    expect(fetchSpy.mock.calls.some((c) => String(c[0]).includes('/auth/csrf-token'))).toBe(false);
    const stats = fetchSpy.mock.calls.find((c) => String(c[0]).includes('/stats'));
    expect(stats, 'no request reached /stats').toBeDefined();
    const headers = (stats as unknown as [string, RequestInit])[1].headers as Headers;
    expect(headers.has('X-Csrf-Token')).toBe(false);
  });

  it('a mutating 403 retries once with a fresh token before giving up', async () => {
    useAuthStore.setState({ isAuthenticated: true });
    let tokenIssue = 0;
    const seen: string[] = [];
    vi.spyOn(globalThis, 'fetch').mockImplementation((input, init) => {
      const url = String(input);
      if (url.includes('/auth/csrf-token')) {
        tokenIssue += 1;
        return Promise.resolve(jsonResponse({ token: `csrf-token-${tokenIssue}` }));
      }
      const sent = ((init as RequestInit).headers as Headers).get('X-Csrf-Token') ?? '';
      seen.push(sent);
      // The daemon rotates the token on login: the first (stale) one is
      // refused, the re-fetched one is accepted.
      return Promise.resolve(
        sent === 'csrf-token-2'
          ? jsonResponse({ status: 'stopped' })
          : textResponse('CSRF token invalid', 403),
      );
    });

    const res = await authFetch('/api/v1/test/stop', { method: 'POST' });

    expect(res.status).toBe(200);
    expect(seen).toEqual(['csrf-token-1', 'csrf-token-2']);
    expect(useAuthStore.getState().isAuthenticated).toBe(true);
  });

  it('preserves FormData (no Content-Type override) and forwards the abort signal + credentials', async () => {
    useAuthStore.setState({ isAuthenticated: true });
    const fetchSpy = mockFetchWithCsrf(() => jsonResponse({ ok: true }));
    const fd = new FormData();
    fd.append('f', 'v');
    const controller = new AbortController();
    await authFetch('/api/v1/upload', { method: 'POST', body: fd, signal: controller.signal });
    const upload = fetchSpy.mock.calls.find((c) => String(c[0]).includes('/upload'));
    expect(upload, 'no request reached /upload').toBeDefined();
    const init = (upload as unknown as [string, RequestInit])[1] as RequestInit & {
      headers: Headers;
    };
    expect(init.credentials).toBe('include');
    expect(init.signal).toBe(controller.signal);
    expect((init.headers as Headers).has('Content-Type')).toBe(false);
  });
});

describe('auth-store: checkStatuses keeps only host steps the pages can render', () => {
  const READ = {
    file: '/var/lib/stem/setup/setup-code',
    command: 'sudo -u stem cat /var/lib/stem/setup/setup-code',
    shell: 'posix',
  };
  const CREATE = {
    file: '/var/lib/stem/recovery/recover',
    command: 'sudo -u stem touch /var/lib/stem/recovery/recover',
    shell: 'posix',
  };

  it.each([
    { name: 'well-formed steps', setupStep: READ, triggerStep: CREATE, keep: true },
    {
      name: 'an unknown shell',
      setupStep: { ...READ, shell: 'cmd' },
      triggerStep: { ...CREATE, shell: 'cmd' },
      keep: false,
    },
    {
      name: 'an empty command',
      setupStep: { ...READ, command: '' },
      triggerStep: { ...CREATE, command: '' },
      keep: false,
    },
    { name: 'a bare path', setupStep: READ.file, triggerStep: CREATE.file, keep: false },
  ])('$name', async ({ setupStep, triggerStep, keep }) => {
    vi.spyOn(globalThis, 'fetch').mockImplementation((input) =>
      Promise.resolve(
        String(input).includes('/setup/status')
          ? jsonResponse({ needsSetup: true, setupCodeStep: setupStep })
          : jsonResponse({ active: false, triggerStep }),
      ),
    );

    await useAuthStore.getState().checkStatuses();

    const { setupStatus, recoveryStatus } = useAuthStore.getState();
    expect(setupStatus?.needsSetup).toBe(true);
    expect(setupStatus?.setupCodeStep).toEqual(keep ? READ : undefined);
    expect(recoveryStatus?.triggerStep).toEqual(keep ? CREATE : undefined);
  });
});

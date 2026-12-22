/**
 * Auth-store actions the gate and the setup wizard call: performLogin, the
 * notice and error setters, the restart hand-off, and the sign-out paths that
 * leave the session alone.
 */

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const cancelQueries = vi.fn().mockResolvedValue(undefined);
const clear = vi.fn();

vi.mock('../lib/queryClient', () => ({
  getQueryClient: () => ({ cancelQueries, clear }),
}));

import i18n from '../i18n';
import { invalidateCsrfToken } from '../lib/csrf';
import { authFetch, probeSession, useAuthStore } from './auth-store';

const AUTH_FLAG_KEY = 'stem-authenticated';

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

beforeEach(async () => {
  await i18n.changeLanguage('en');
  vi.spyOn(console, 'warn').mockImplementation(() => undefined);
  window.localStorage.clear();
  invalidateCsrfToken();
  cancelQueries.mockClear();
  clear.mockClear();
  useAuthStore.setState({
    isAuthenticated: false,
    loginNotice: null,
    logoutError: null,
    setupError: null,
    restartingSince: null,
  });
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe('auth-store: performLogin', () => {
  it('posts the credentials with cookies, then marks the session signed in', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(jsonResponse({ token: 't' }));

    await expect(useAuthStore.getState().performLogin('admin', 'pw-1')).resolves.toEqual({
      ok: true,
    });

    const [url, init] = fetchSpy.mock.calls[0] ?? [];
    expect(String(url)).toBe('/api/v1/auth/login');
    expect(init).toMatchObject({ method: 'POST', credentials: 'include' });
    expect(JSON.parse(String(init?.body))).toEqual({ username: 'admin', password: 'pw-1' });
    expect(useAuthStore.getState().isAuthenticated).toBe(true);
    expect(window.localStorage.getItem(AUTH_FLAG_KEY)).toBe('true');
  });

  it('returns the daemon refusal and stays signed out', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      jsonResponse({ code: 'unauthenticated', message: 'Wrong password', field: 'password' }, 401),
    );

    const result = await useAuthStore.getState().performLogin('admin', 'bad');

    expect(result).toMatchObject({
      ok: false,
      error: { code: 'unauthenticated', field: 'password' },
    });
    expect(useAuthStore.getState().isAuthenticated).toBe(false);
    expect(window.localStorage.getItem(AUTH_FLAG_KEY)).toBeNull();
  });

  it('refuses a 200 that is not a sign-in reply, rather than showing a session that is not there', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(jsonResponse({ unexpected: true }));

    const result = await useAuthStore.getState().performLogin('admin', 'pw-1');

    expect(result).toMatchObject({ ok: false, error: { code: 'internal' } });
    expect(useAuthStore.getState().isAuthenticated).toBe(false);
  });

  it('turns a transport failure into an error result', async () => {
    vi.spyOn(globalThis, 'fetch').mockRejectedValue(new TypeError('Failed to fetch'));

    const result = await useAuthStore.getState().performLogin('admin', 'pw-1');

    expect(result.ok).toBe(false);
    expect(useAuthStore.getState().isAuthenticated).toBe(false);
  });

  it('reports a request that outlives the deadline as unreachable', async () => {
    vi.spyOn(AbortSignal, 'timeout').mockReturnValue(AbortSignal.abort());
    vi.spyOn(globalThis, 'fetch').mockRejectedValue(new DOMException('aborted', 'AbortError'));

    await expect(useAuthStore.getState().performLogin('admin', 'pw-1')).resolves.toMatchObject({
      ok: false,
      error: { code: 'unreachable' },
    });
  });
});

describe('auth-store: setters', () => {
  it('holds the sign-in notice and the setup error until they are replaced', () => {
    const error = { code: 'unavailable' as const, message: 'Cannot write the setup code.' };

    useAuthStore.getState().setLoginNotice('Password changed.');
    useAuthStore.getState().setSetupError(error);
    expect(useAuthStore.getState()).toMatchObject({
      loginNotice: 'Password changed.',
      setupError: error,
    });

    useAuthStore.getState().setLoginNotice(null);
    useAuthStore.getState().setSetupError(null);
    expect(useAuthStore.getState()).toMatchObject({ loginNotice: null, setupError: null });
  });

  it('clearLogoutError drops a recorded sign-out failure', () => {
    useAuthStore.setState({ logoutError: { code: 'unavailable', message: 'x' } });

    useAuthStore.getState().clearLogoutError();

    expect(useAuthStore.getState().logoutError).toBeNull();
  });
});

describe('auth-store: restart hand-off', () => {
  it('beginRestart records which daemon is going down', () => {
    useAuthStore.getState().beginRestart('2030-01-01T00:00:00Z');

    expect(useAuthStore.getState().restartingSince).toBe('2030-01-01T00:00:00Z');
  });

  it('finishRestart ends the old session, says why, and purges cached data', async () => {
    window.localStorage.setItem(AUTH_FLAG_KEY, 'true');
    useAuthStore.setState({ isAuthenticated: true, restartingSince: 'old' });

    useAuthStore.getState().finishRestart();

    expect(useAuthStore.getState()).toMatchObject({
      restartingSince: null,
      isAuthenticated: false,
      loginNotice: i18n.t('security:login.restarted'),
    });
    expect(window.localStorage.getItem(AUTH_FLAG_KEY)).toBeNull();
    await vi.waitFor(() => expect(clear).toHaveBeenCalled());
  });
});

describe('auth-store: logout that cannot end the session', () => {
  function answerLogout(
    logout: Array<() => Response | Promise<Response>>,
    refresh: () => Response | Promise<Response>,
  ): void {
    vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
      const url = String(input);
      if (url.includes('/auth/csrf-token')) {
        return Promise.resolve(jsonResponse({ token: 'csrf-1' }));
      }
      if (url.includes('/auth/refresh')) {
        return Promise.resolve(refresh());
      }
      return Promise.resolve((logout.shift() ?? (() => new Response(null, { status: 500 })))());
    });
  }

  async function expectStillSignedIn(): Promise<void> {
    await useAuthStore.getState().logout();

    expect(useAuthStore.getState().isAuthenticated).toBe(true);
    expect(useAuthStore.getState().logoutError).toMatchObject({
      code: 'unavailable',
      message: i18n.t('security:login.logoutFailed'),
    });
    expect(clear).not.toHaveBeenCalled();
  }

  beforeEach(() => {
    useAuthStore.setState({ isAuthenticated: true });
  });

  it('keeps the session when the refresh before the retry fails for another reason', async () => {
    answerLogout(
      [() => new Response(null, { status: 401 })],
      () => new Response(null, { status: 500 }),
    );

    await expectStillSignedIn();
  });

  it('keeps the session when the refresh cannot reach the daemon', async () => {
    answerLogout([() => new Response(null, { status: 401 })], () => {
      throw new TypeError('network down');
    });

    await expectStillSignedIn();
  });

  it('keeps the session when the retry after a good refresh is still refused', async () => {
    answerLogout(
      [() => new Response(null, { status: 401 }), () => new Response(null, { status: 401 })],
      () => new Response(null, { status: 200 }),
    );

    await expectStillSignedIn();
  });

  it('clears an earlier logout error when a later sign-out succeeds', async () => {
    useAuthStore.setState({ logoutError: { code: 'unavailable', message: 'old' } });
    answerLogout(
      [() => new Response(null, { status: 204 })],
      () => new Response(null, { status: 200 }),
    );

    await useAuthStore.getState().logout();

    expect(useAuthStore.getState().logoutError).toBeNull();
    expect(useAuthStore.getState().isAuthenticated).toBe(false);
  });
});

describe('auth-store: probeSession', () => {
  const signal = new AbortController().signal;
  const isRefresh = (input: RequestInfo | URL) => String(input).includes('/auth/refresh');

  it('does not refresh again when another request refreshed while it was in flight', async () => {
    useAuthStore.setState({ isAuthenticated: true });
    let answerProbe: (response: Response) => void = () => undefined;
    let live = false;
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
      if (isRefresh(input)) {
        // The daemon CSRF-checks a refresh that carries a live access token.
        const status = live ? 403 : 200;
        live = true;
        return Promise.resolve(new Response(null, { status }));
      }
      if (live) {
        return Promise.resolve(new Response(null, { status: 200 }));
      }
      if (String(input).includes('/mfa/status')) {
        return new Promise((resolve) => {
          answerProbe = resolve;
        });
      }
      return Promise.resolve(new Response(null, { status: 401 }));
    });

    const probe = probeSession(signal);
    await authFetch('/api/v1/mode');
    answerProbe(new Response(null, { status: 401 }));

    await expect(probe).resolves.toBe(true);
    expect(fetchSpy.mock.calls.filter(([input]) => isRefresh(input))).toHaveLength(1);
  });

  it('finds the session another tab renewed when its own refresh is refused', async () => {
    let reads = 0;
    vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
      if (isRefresh(input)) {
        return Promise.resolve(new Response(null, { status: 401 }));
      }
      reads += 1;
      return Promise.resolve(new Response(null, { status: reads === 1 ? 401 : 200 }));
    });

    await expect(probeSession(signal)).resolves.toBe(true);
  });

  it('is false when the session is still refused after a good refresh', async () => {
    vi.spyOn(globalThis, 'fetch').mockImplementation((input) =>
      Promise.resolve(
        String(input).includes('/auth/refresh')
          ? new Response(null, { status: 200 })
          : new Response(null, { status: 401 }),
      ),
    );

    await expect(probeSession(signal)).resolves.toBe(false);
  });

  it('rejects with the daemon error when the status read fails after a refresh', async () => {
    let calls = 0;
    vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
      calls += 1;
      if (String(input).includes('/auth/refresh')) {
        return Promise.resolve(new Response(null, { status: 200 }));
      }
      return Promise.resolve(
        calls === 1
          ? new Response(null, { status: 401 })
          : jsonResponse({ code: 'unavailable', message: 'Down' }, 503),
      );
    });

    await expect(probeSession(signal)).rejects.toMatchObject({ code: 'unavailable' });
  });
});

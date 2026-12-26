/**
 * RoleContext tests.
 *
 * The role decides what a stem instance actually is — a passive Reflector or an
 * active Test Master — and switching it cancels any in-progress test. So the
 * behaviours worth pinning are the ones where getting it wrong leaves the UI
 * claiming a role the backend does not have: a failed switch must not move
 * local state, the server's echoed mode wins over the requested one, and a
 * slow first response must not overwrite a newer second.
 */

import { act, renderHook, waitFor } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { invalidateCsrfToken } from '../lib/csrf';
import { useAuthStore } from '../stores/auth-store';
import { ROLE_ENDPOINT, ROLE_STORAGE_KEY, RoleProvider, useRole } from './RoleContext';

function wrapper({ children }: { children: ReactNode }) {
  return <RoleProvider>{children}</RoleProvider>;
}

function renderRole() {
  return renderHook(() => useRole(), { wrapper });
}

/**
 * Let queued promise callbacks run and their state updates land.
 *
 * Needed only where the assertion is about something NOT happening: waitFor can
 * prove a change arrived, but proving a stale result was *ignored* means giving
 * its handler a chance to wrongly apply first. A bare setTimeout is not enough
 * — an update outside act() never reaches the hook result, so the test would
 * pass whether or not the guard exists. waitFor runs its callback inside act,
 * which is what makes the flush observable.
 */
async function flushPending(result: { current: { isSwitchingRole: boolean } }): Promise<void> {
  await waitFor(() => {
    expect(result.current.isSwitchingRole).toBe(false);
  });
}

/**
 * A successful POST /api/v1/mode reply, matching the Go ModeUpdateResponse:
 * status, the mode the server settled on, and the one it came from. All three
 * are required by the schema — a body with only `mode` is rejected as an
 * unexpected shape, which is what the malformed-body case below relies on.
 */
function modeResponse(mode: string, previous = 'reflector'): Response {
  return new Response(JSON.stringify({ status: 'updated', mode, previous }), {
    status: 200,
    headers: { 'Content-Type': 'application/json' },
  });
}

let fetchMock: ReturnType<typeof vi.fn>;

/**
 * The mode POST is preceded by a CSRF token fetch, because /api/v1/mode is a
 * mutating route behind the CSRF manager. These helpers keep the assertions
 * about the mode call rather than about call ordering — before the header was
 * added, every one of these tests read `fetchMock.mock.calls[0]` and would
 * have passed just as happily on a request the daemon answers with 403.
 */
const CSRF_ENDPOINT = '/api/v1/auth/csrf-token';
const REFRESH_ENDPOINT = '/api/v1/auth/refresh';

function csrfResponse(token = 'test-csrf-token'): Response {
  return new Response(JSON.stringify({ token }), {
    status: 200,
    headers: { 'Content-Type': 'application/json' },
  });
}

function isPost(init: unknown): boolean {
  return (init as RequestInit | undefined)?.method === 'POST';
}

/** The daemon agrees with what this browser last saw, unless a test says otherwise. */
function lastSeenRole(): string {
  return window.localStorage.getItem(ROLE_STORAGE_KEY) === 'test_master'
    ? 'test_master'
    : 'reflector';
}

/** Answers the daemon's role, read when the provider mounts signed in. */
function daemonRole(role: string): Response {
  return new Response(JSON.stringify({ mode: role }), {
    status: 200,
    headers: { 'Content-Type': 'application/json' },
  });
}

/** The arguments of the POST to /api/v1/mode, whichever call index it landed on. */
function modeCall(): [string, RequestInit] {
  const call = fetchMock.mock.calls.find(([url, init]) => url === ROLE_ENDPOINT && isPost(init));
  if (call === undefined) {
    throw new Error(
      `no request to ${ROLE_ENDPOINT}; saw ${JSON.stringify(fetchMock.mock.calls.map(([u]) => u))}`,
    );
  }
  return call as [string, RequestInit];
}

/** Answers the CSRF endpoint, then hands out `replies` to the mode calls in order. */
function respondWithSequence(...replies: Array<Response | Promise<Response>>): void {
  const queue = [...replies];
  fetchMock.mockImplementation(async (url: string, init?: RequestInit) => {
    if (url === CSRF_ENDPOINT) {
      return csrfResponse();
    }
    if (url === ROLE_ENDPOINT && !isPost(init)) {
      return daemonRole(lastSeenRole());
    }
    const next = queue.shift();
    if (next === undefined) {
      throw new Error('mode call made with no reply queued');
    }
    return next;
  });
}

/** Answers the CSRF endpoint, and everything else with `modeReply`. */
function respondWith(modeReply: Response | (() => Promise<Response>)): void {
  fetchMock.mockImplementation(async (url: string, init?: RequestInit) => {
    if (url === CSRF_ENDPOINT) {
      return csrfResponse();
    }
    if (url === ROLE_ENDPOINT && !isPost(init)) {
      return daemonRole(lastSeenRole());
    }
    return typeof modeReply === 'function' ? modeReply() : modeReply;
  });
}

beforeEach(() => {
  window.localStorage.clear();
  // The switch runs through authFetch, which refuses to send anything without a
  // session — every case below is about an operator who is signed in.
  useAuthStore.setState({ isAuthenticated: true });
  // The token is cached for the session; without this a test inherits the
  // previous test's token and never exercises the fetch.
  invalidateCsrfToken();
  fetchMock = vi.fn(async () => daemonRole(lastSeenRole()));
  vi.stubGlobal('fetch', fetchMock);
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe('initial role', () => {
  it('defaults to reflector with nothing persisted', () => {
    expect(renderRole().result.current.role).toBe('reflector');
  });

  it('restores a persisted role', () => {
    window.localStorage.setItem(ROLE_STORAGE_KEY, 'test_master');

    expect(renderRole().result.current.role).toBe('test_master');
  });

  it('falls back to reflector when the persisted value is not a role', () => {
    // A value written by an older build, or edited by hand, must not put the
    // app into an unrepresentable state.
    window.localStorage.setItem(ROLE_STORAGE_KEY, 'superuser');

    expect(renderRole().result.current.role).toBe('reflector');
  });

  it('persists the role it started with', () => {
    renderRole();

    expect(window.localStorage.getItem(ROLE_STORAGE_KEY)).toBe('reflector');
  });
});

describe('the daemon keeps the role', () => {
  it('replaces the role this browser last saw with the one the daemon is in', async () => {
    window.localStorage.setItem(ROLE_STORAGE_KEY, 'reflector');
    fetchMock.mockImplementation(async () => daemonRole('test_master'));

    const { result } = renderRole();

    expect(result.current.role).toBe('reflector');
    await waitFor(() => expect(result.current.role).toBe('test_master'));
    expect(window.localStorage.getItem(ROLE_STORAGE_KEY)).toBe('test_master');
  });

  it('keeps the role on screen when the daemon cannot be read', async () => {
    window.localStorage.setItem(ROLE_STORAGE_KEY, 'test_master');
    fetchMock.mockRejectedValue(new Error('offline'));
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});

    const { result } = renderRole();

    await waitFor(() => expect(warn).toHaveBeenCalled());
    expect(result.current.role).toBe('test_master');
  });

  it('lets a switch win over a read that answers later', async () => {
    let answerRead: (response: Response) => void = () => {};
    const read = new Promise<Response>((resolve) => {
      answerRead = resolve;
    });
    fetchMock.mockImplementation(async (url: string, init?: RequestInit) => {
      if (url === CSRF_ENDPOINT) {
        return csrfResponse();
      }
      return isPost(init) ? modeResponse('test_master') : read;
    });
    const { result } = renderRole();

    act(() => result.current.setRole('test_master'));
    await waitFor(() => expect(result.current.role).toBe('test_master'));
    await act(async () => answerRead(daemonRole('reflector')));

    expect(result.current.role).toBe('test_master');
  });

  it('does not ask before sign-in', () => {
    useAuthStore.setState({ isAuthenticated: false });
    renderRole();

    expect(fetchMock).not.toHaveBeenCalled();
  });
});

describe('switching succeeds', () => {
  it('posts the requested mode to the endpoint', async () => {
    respondWith(modeResponse('test_master'));
    const { result } = renderRole();

    act(() => result.current.setRole('test_master'));
    await waitFor(() => expect(result.current.isSwitchingRole).toBe(false));

    const [url, init] = modeCall();
    expect(url).toBe(ROLE_ENDPOINT);
    expect(init.method).toBe('POST');
    expect(init.credentials).toBe('include');
    expect(JSON.parse(init.body as string)).toEqual({ mode: 'test_master' });
  });

  it('sends the CSRF token, without which the daemon answers 403', async () => {
    // The defect this guards. /api/v1/mode is a mutating route behind the CSRF
    // manager, and this POST carried no X-Csrf-Token: every role switch from
    // the header chip or the RoleGuard banner came back
    //   403  CSRF validation failed  error="CSRF token missing"
    // in a real browser. Nothing caught it because the only E2E covering the
    // path mocks the endpoint with route.fulfill, and a mock accepts a request
    // whether or not it carries the header.
    respondWith(modeResponse('test_master'));
    const { result } = renderRole();

    act(() => result.current.setRole('test_master'));
    await waitFor(() => expect(result.current.isSwitchingRole).toBe(false));

    const [, init] = modeCall();
    // authFetch builds a Headers object rather than the plain record
    // fetchWithCsrf passed, and `(init.headers as Record<string, string>)[...]`
    // reads undefined off one — an assertion that would go green on a request
    // carrying no token at all.
    expect(new Headers(init.headers ?? {}).get('X-Csrf-Token')).toBe('test-csrf-token');

    // And the token came from the endpoint rather than being invented.
    expect(fetchMock.mock.calls.map(([url]) => url)).toContain(CSRF_ENDPOINT);
  });

  it('adopts the mode the server echoed, not the one requested', async () => {
    // The server is the authority: if it normalises the value, local state has
    // to follow it or the UI and the daemon disagree about what this stem is.
    // Start from test_master and have the server answer reflector, so the
    // assertion cannot pass by the role simply never changing.
    window.localStorage.setItem(ROLE_STORAGE_KEY, 'test_master');
    respondWith(modeResponse('reflector', 'test_master'));
    const { result } = renderRole();
    expect(result.current.role).toBe('test_master');

    act(() => result.current.setRole('test_master'));

    await waitFor(() => expect(result.current.role).toBe('reflector'));
    expect(result.current.roleSwitchError).toBeNull();
  });

  it('keeps in mind that the daemon could not save the role', async () => {
    fetchMock.mockImplementation((url: string, init?: RequestInit) => {
      if (url === CSRF_ENDPOINT) return Promise.resolve(csrfResponse());
      if (!isPost(init)) return Promise.resolve(daemonRole(lastSeenRole()));
      return Promise.resolve(
        Response.json({
          status: 'updated',
          mode: 'test_master',
          previous: 'reflector',
          notSaved: true,
        }),
      );
    });
    const { result } = renderRole();
    expect(result.current.roleNotSaved).toBe(false);

    act(() => result.current.setRole('test_master'));

    await waitFor(() => expect(result.current.roleNotSaved).toBe(true));
    expect(result.current.role).toBe('test_master');

    act(() => result.current.markRoleSaved('reflector'));
    expect(result.current.roleNotSaved).toBe(true);

    act(() => result.current.markRoleSaved('test_master'));
    expect(result.current.roleNotSaved).toBe(false);
  });

  it('persists the new role', async () => {
    respondWith(modeResponse('test_master'));
    const { result } = renderRole();

    act(() => result.current.setRole('test_master'));

    await waitFor(() => expect(window.localStorage.getItem(ROLE_STORAGE_KEY)).toBe('test_master'));
  });

  it('reports the switch as in flight and then done', async () => {
    let settle: (r: Response) => void = () => undefined;
    respondWithSequence(
      new Promise<Response>((resolve) => {
        settle = resolve;
      }),
    );
    const { result } = renderRole();

    act(() => result.current.setRole('test_master'));
    expect(result.current.isSwitchingRole).toBe(true);

    act(() => {
      settle(modeResponse('test_master'));
    });

    await waitFor(() => expect(result.current.isSwitchingRole).toBe(false));
  });
});

describe('switching fails', () => {
  it.each([
    [
      'a JSON error body with message',
      new Response(JSON.stringify({ message: 'reflector is busy' }), {
        status: 409,
        headers: { 'Content-Type': 'application/json' },
      }),
      { code: 'conflict', message: 'reflector is busy' },
    ],
    [
      'a JSON error body with only error',
      new Response(JSON.stringify({ message: 'mode locked' }), {
        status: 409,
        headers: { 'Content-Type': 'application/json' },
      }),
      { code: 'conflict', message: 'mode locked' },
    ],
    [
      'a non-JSON error body',
      new Response('gateway down', { status: 502 }),
      { code: 'unreachable', message: 'gateway down' },
    ],
  ])('surfaces %s', async (_label, response, expected) => {
    respondWith(response);
    const { result } = renderRole();

    act(() => result.current.setRole('test_master'));

    await waitFor(() => expect(result.current.roleSwitchError).toMatchObject(expected));
  });

  it('leaves the role unchanged when the switch is refused', async () => {
    // The important half: a stem that failed to become Test Master must not
    // render as one.
    respondWith(new Response('nope', { status: 500 }));
    const { result } = renderRole();

    act(() => result.current.setRole('test_master'));

    await waitFor(() => expect(result.current.roleSwitchError).not.toBeNull());
    expect(result.current.role).toBe('reflector');
    expect(window.localStorage.getItem(ROLE_STORAGE_KEY)).toBe('reflector');
  });

  it('surfaces a network failure', async () => {
    respondWith(() => Promise.reject(new TypeError('connection refused')));
    const { result } = renderRole();

    act(() => result.current.setRole('test_master'));

    await waitFor(() =>
      expect(result.current.roleSwitchError).toMatchObject({
        code: 'network',
        message: 'Could not reach the server.',
        hint: expect.any(String),
      }),
    );
    expect(result.current.role).toBe('reflector');
  });

  it('rejects a 200 whose body is not the expected shape', async () => {
    // A proxy returning an HTML success page must not be read as a role change.
    respondWith(
      new Response(JSON.stringify({ status: 'fine' }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    );
    const { result } = renderRole();

    act(() => result.current.setRole('test_master'));

    await waitFor(() =>
      expect(result.current.roleSwitchError).toMatchObject({
        message: 'unexpected server response',
        hint: expect.any(String),
      }),
    );
    expect(result.current.role).toBe('reflector');
  });

  it('clears a previous error when a new switch starts', async () => {
    respondWithSequence(new Response('nope', { status: 500 }), modeResponse('test_master'));
    const { result } = renderRole();

    act(() => result.current.setRole('test_master'));
    await waitFor(() => expect(result.current.roleSwitchError).not.toBeNull());

    act(() => result.current.setRole('test_master'));

    expect(result.current.roleSwitchError).toBeNull();
    await waitFor(() => expect(result.current.isSwitchingRole).toBe(false));
  });

  it('clears the error on request', async () => {
    respondWith(new Response('nope', { status: 500 }));
    const { result } = renderRole();

    act(() => result.current.setRole('test_master'));
    await waitFor(() => expect(result.current.roleSwitchError).not.toBeNull());

    act(() => result.current.clearRoleSwitchError());

    expect(result.current.roleSwitchError).toBeNull();
  });
});

describe('overlapping switches', () => {
  it('ignores a slow first response that lands after a newer one', async () => {
    // The reason inflightToken exists. Clicking Reflector then Test Master and
    // having the first reply arrive last would otherwise leave the UI showing
    // Reflector while the daemon is a Test Master.
    let settleFirst: (r: Response) => void = () => undefined;
    let settleSecond: (r: Response) => void = () => undefined;

    respondWithSequence(
      new Promise<Response>((resolve) => {
        settleFirst = resolve;
      }),
      new Promise<Response>((resolve) => {
        settleSecond = resolve;
      }),
    );

    const { result } = renderRole();

    act(() => result.current.setRole('reflector'));
    act(() => result.current.setRole('test_master'));

    act(() => {
      settleSecond(modeResponse('test_master'));
    });
    await waitFor(() => expect(result.current.role).toBe('test_master'));

    act(() => {
      settleFirst(modeResponse('reflector'));
    });
    await flushPending(result);

    expect(result.current.role).toBe('test_master');
    expect(result.current.isSwitchingRole).toBe(false);
  });

  it('ignores a stale failure that lands after a newer success', async () => {
    let settleFirst: (r: Response) => void = () => undefined;
    let settleSecond: (r: Response) => void = () => undefined;

    respondWithSequence(
      new Promise<Response>((resolve) => {
        settleFirst = resolve;
      }),
      new Promise<Response>((resolve) => {
        settleSecond = resolve;
      }),
    );

    const { result } = renderRole();

    act(() => result.current.setRole('reflector'));
    act(() => result.current.setRole('test_master'));

    act(() => {
      settleSecond(modeResponse('test_master'));
    });
    await waitFor(() => expect(result.current.role).toBe('test_master'));

    act(() => {
      settleFirst(new Response('too late', { status: 500 }));
    });
    await flushPending(result);

    // A stale error banner on a switch that actually succeeded is exactly as
    // misleading as a stale role.
    expect(result.current.roleSwitchError).toBeNull();
    expect(result.current.role).toBe('test_master');
  });
});

describe('switching on an expired access token', () => {
  /**
   * Answers the way the daemon does when the access token has expired: the mode
   * POST is 401 until a refresh lands, and the CSRF token rotates with the
   * refresh because the daemon keys tokens by sha256(bearer). A mock that
   * ignores headers cannot tell the fix from the defect — it would answer the
   * retry 200 whichever token it carried.
   */
  function respondLikeAnExpiredSession(): { sentTokens: string[] } {
    let currentToken = 'csrf-old';
    let accessTokenValid = false;
    const sentTokens: string[] = [];
    fetchMock.mockImplementation(async (url: string, init: RequestInit = {}) => {
      if (url === CSRF_ENDPOINT) {
        return csrfResponse(currentToken);
      }
      if (url === REFRESH_ENDPOINT) {
        accessTokenValid = true;
        currentToken = 'csrf-new';
        return new Response(null, { status: 200 });
      }
      if (!isPost(init)) {
        return daemonRole('reflector');
      }
      sentTokens.push(new Headers(init.headers ?? {}).get('X-Csrf-Token') ?? '');
      if (!accessTokenValid) {
        return new Response(null, { status: 401 });
      }
      if (sentTokens[sentTokens.length - 1] !== currentToken) {
        return new Response('Invalid CSRF token', { status: 403 });
      }
      return modeResponse('test_master');
    });
    return { sentTokens };
  }

  it('refreshes and retries, so the switch lands', async () => {
    // The defect (#1318). requestModeSwitch went through fetchWithCsrf, which
    // retries a 403 and does nothing at all with a 401, so a role switch on an
    // expired access token failed outright — "Role switch failed (HTTP 401)"
    // and the chip snapped back — where the same request through authFetch
    // refreshes and succeeds.
    const { sentTokens } = respondLikeAnExpiredSession();
    const { result } = renderRole();

    act(() => result.current.setRole('test_master'));

    await waitFor(() => expect(result.current.role).toBe('test_master'));
    expect(result.current.roleSwitchError).toBeNull();
    // A refresh really happened, and the retry carried the token minted after
    // it rather than the one the 401 invalidated.
    expect(fetchMock.mock.calls.map(([url]) => url)).toContain(REFRESH_ENDPOINT);
    expect(sentTokens).toEqual(['csrf-old', 'csrf-new']);
  });

  it('reports the failure and signs out when the refresh is refused too', async () => {
    fetchMock.mockImplementation(async (url: string, init?: RequestInit) => {
      if (url === CSRF_ENDPOINT) {
        return csrfResponse();
      }
      if (url === ROLE_ENDPOINT && !isPost(init)) {
        return daemonRole('reflector');
      }
      // Both the mode POST and the refresh are 401: the session is gone.
      return new Response(null, { status: 401 });
    });
    const { result } = renderRole();

    act(() => result.current.setRole('test_master'));

    await waitFor(() =>
      expect(result.current.roleSwitchError).toMatchObject({
        code: 'unauthenticated',
        message: 'Unauthorized',
      }),
    );
    expect(result.current.role).toBe('reflector');
    expect(useAuthStore.getState().isAuthenticated).toBe(false);
  });

  it('does not post at all when there is no session', async () => {
    useAuthStore.setState({ isAuthenticated: false });
    respondWith(modeResponse('test_master'));
    const { result } = renderRole();

    act(() => result.current.setRole('test_master'));

    await waitFor(() =>
      expect(result.current.roleSwitchError).toMatchObject({
        code: 'unauthenticated',
        message: 'Not authenticated',
      }),
    );
    expect(fetchMock.mock.calls.map(([url]) => url)).not.toContain(ROLE_ENDPOINT);
  });
});

describe('useRole outside a provider', () => {
  it('throws rather than handing back a silent default', () => {
    // A component rendered outside RoleProvider would otherwise read the
    // default role and appear to work.
    expect(() => renderHook(() => useRole())).toThrow('useRole must be used inside <RoleProvider>');
  });
});

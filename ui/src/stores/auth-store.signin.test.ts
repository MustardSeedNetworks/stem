/**
 * Sign-in paths that end without a session: a 200 whose body is not a session
 * (a proxy or the wrong service on the address), an MFA verification with no
 * challenge pending or a refused code, and the setup wizard's performLogin
 * hand-off.
 */

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const { passkeyLoginMock } = vi.hoisted(() => ({ passkeyLoginMock: vi.fn() }));

vi.mock('../lib/queryClient', () => ({
  getQueryClient: () => ({ cancelQueries: vi.fn().mockResolvedValue(undefined), clear: vi.fn() }),
}));

vi.mock('../lib/webauthn', () => ({
  loginWithPasskey: passkeyLoginMock,
}));

import { useAuthStore } from './auth-store';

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

beforeEach(() => {
  // The failure paths log a diagnostic (utils/logger); the suite fails on unexpected console output.
  vi.spyOn(console, 'warn').mockImplementation(() => undefined);
  window.localStorage.clear();
  passkeyLoginMock.mockReset();
  useAuthStore.setState({
    isAuthenticated: false,
    loginLoading: false,
    loginError: null,
    mfaPending: null,
  });
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe('auth-store: a reply that is not a session', () => {
  const unreadable = (what: string) => ({
    code: 'internal',
    message: `The server answered, but not with a valid sign-in reply (${what}).`,
  });

  it('login refuses a 200 whose body carries no session', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(jsonResponse({ hello: 'proxy' }));
    const result = await useAuthStore.getState().login('admin', 'pw');
    expect(result).toMatchObject({ status: 'error', error: unreadable('Authentication failed') });
    expect(useAuthStore.getState().isAuthenticated).toBe(false);
    expect(window.localStorage.getItem(AUTH_FLAG_KEY)).toBeNull();
  });

  it('verifyMfa refuses a 200 whose body carries no session and keeps the challenge', async () => {
    useAuthStore.setState({ mfaPending: { mfaToken: 'tok', factor: 'totp' } });
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(jsonResponse([]));
    const result = await useAuthStore.getState().verifyMfa('123456');
    expect(result).toMatchObject({ status: 'error', error: unreadable('Verification failed') });
    expect(useAuthStore.getState().mfaPending).toEqual({ mfaToken: 'tok', factor: 'totp' });
    expect(useAuthStore.getState().loginLoading).toBe(false);
  });

  it('passkeyLogin refuses a ceremony result that carries no session', async () => {
    passkeyLoginMock.mockResolvedValue({ ok: true });
    const result = await useAuthStore.getState().passkeyLogin();
    expect(result).toMatchObject({ status: 'error', error: unreadable('Passkey sign-in failed') });
    expect(useAuthStore.getState().isAuthenticated).toBe(false);
  });
});

describe('auth-store: verifyMfa failures', () => {
  it('refuses to verify when no challenge is pending, without calling the server', async () => {
    const fetchMock = vi.spyOn(globalThis, 'fetch');
    const result = await useAuthStore.getState().verifyMfa('123456');
    expect(result).toEqual({
      status: 'error',
      error: {
        code: 'precondition',
        message: 'No verification is in progress.',
        hint: 'Sign in with your username and password again.',
      },
    });
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('surfaces a rejected code and keeps the challenge for another try', async () => {
    useAuthStore.setState({ mfaPending: { mfaToken: 'tok', factor: 'totp' } });
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(textResponse('wrong code', 401));
    const result = await useAuthStore.getState().verifyMfa('000000');
    expect(result).toMatchObject({ status: 'error', error: { message: 'wrong code' } });
    expect(useAuthStore.getState().loginError).toMatchObject({ message: 'wrong code' });
    expect(useAuthStore.getState().mfaPending).not.toBeNull();
  });

  it('reports an unreachable server', async () => {
    useAuthStore.setState({ mfaPending: { mfaToken: 'tok', factor: 'totp' } });
    vi.spyOn(globalThis, 'fetch').mockRejectedValue(new TypeError('Failed to fetch'));
    const result = await useAuthStore.getState().verifyMfa('123456');
    expect(result).toMatchObject({
      status: 'error',
      error: { code: 'network', message: 'Could not reach the server.' },
    });
    expect(useAuthStore.getState().loginLoading).toBe(false);
  });
});

describe('auth-store: performLogin (the setup wizard hand-off)', () => {
  it('signs in and sets the flag', async () => {
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(jsonResponse({ token: 'a' }));
    expect(await useAuthStore.getState().performLogin('admin', 'pw')).toEqual({ ok: true });
    expect(useAuthStore.getState().isAuthenticated).toBe(true);
    expect(window.localStorage.getItem(AUTH_FLAG_KEY)).toBe('true');
    expect(JSON.parse(String((fetchMock.mock.calls[0][1] as RequestInit).body))).toEqual({
      username: 'admin',
      password: 'pw',
    });
  });

  it.each([
    ['a refusal', () => textResponse('bad creds', 401), { message: 'bad creds' }],
    [
      'a reply with no session',
      () => jsonResponse({}),
      {
        message: 'The server answered, but not with a valid sign-in reply (Authentication failed).',
      },
    ],
  ])('leaves %s on the sign-in screen', async (_, reply, error) => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(reply());
    const result = await useAuthStore.getState().performLogin('admin', 'pw');
    expect(result).toMatchObject({ ok: false, error });
    expect(useAuthStore.getState().loginError).toMatchObject(error);
    expect(useAuthStore.getState().isAuthenticated).toBe(false);
  });

  it('reports an unreachable server', async () => {
    vi.spyOn(globalThis, 'fetch').mockRejectedValue(new TypeError('Failed to fetch'));
    expect(await useAuthStore.getState().performLogin('admin', 'pw')).toMatchObject({
      ok: false,
      error: { code: 'network' },
    });
  });
});

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../i18n';
import { useAuthStore } from '../../stores/auth-store';
import { createAuthGateAdapter } from './adapters';
import type { AuthCopyT } from './authCopy';

vi.mock('../../lib/queryClient', () => ({
  getQueryClient: () => ({ cancelQueries: vi.fn().mockResolvedValue(undefined), clear: vi.fn() }),
}));

const t = i18n.t.bind(i18n) as unknown as AuthCopyT;
const signal = new AbortController().signal;

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

/** Answers each endpoint by URL; an unlisted URL fails the test by rejecting. */
function mockEndpoints(answers: Record<string, () => Response | Promise<Response>>): void {
  vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
    const answer = answers[String(input)];
    return answer ? Promise.resolve(answer()) : Promise.reject(new Error(`unmocked ${input}`));
  });
}

const setupDone = (): Response => jsonResponse({ needsSetup: false });

function probe() {
  return createAuthGateAdapter(t).probe(signal);
}

beforeEach(() => {
  window.localStorage.clear();
  useAuthStore.setState({ isAuthenticated: false, loginNotice: null, setupError: null });
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe('AuthGateAdapter.probe', () => {
  it('sends a daemon that still needs setup to setup', async () => {
    mockEndpoints({ '/api/v1/setup/status': () => jsonResponse({ needsSetup: true }) });

    await expect(probe()).resolves.toBe('setup');
    expect(useAuthStore.getState().setupError).toBeNull();
  });

  it('keeps the setup screen, and says why, when the setup code could not be written', async () => {
    mockEndpoints({
      '/api/v1/setup/status': () =>
        jsonResponse({ code: 'unavailable', message: 'Cannot write the setup code.' }, 503),
    });

    await expect(probe()).resolves.toBe('setup');
    expect(useAuthStore.getState().setupError).toMatchObject({
      message: 'Cannot write the setup code.',
    });
  });

  it('signs in on a live session', async () => {
    mockEndpoints({
      '/api/v1/setup/status': setupDone,
      '/api/v1/auth/mfa/status': () => jsonResponse({ totpEnabled: false }),
    });

    await expect(probe()).resolves.toBe('signed-in');
    expect(useAuthStore.getState().isAuthenticated).toBe(true);
  });

  it('says the session expired when a session the app thought live is gone', async () => {
    useAuthStore.setState({ isAuthenticated: true });
    mockEndpoints({
      '/api/v1/setup/status': setupDone,
      '/api/v1/auth/mfa/status': () => new Response('expired', { status: 401 }),
      '/api/v1/auth/refresh': () => new Response('expired', { status: 401 }),
    });

    await expect(probe()).resolves.toBe('signed-out');
    expect(useAuthStore.getState().isAuthenticated).toBe(false);
    expect(useAuthStore.getState().loginNotice).toBe(i18n.t('security:login.sessionExpired'));
  });

  it('rejects when the setup status cannot be read', async () => {
    vi.spyOn(globalThis, 'fetch').mockRejectedValue(new TypeError('Failed to fetch'));

    await expect(probe()).rejects.toThrow();
  });
});

/**
 * SignInGate — which screen each gate state shows, and where the sign-in,
 * forgot-password and passkey-recovery controls lead.
 */

import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../i18n';
import { useAuthStore } from '../../stores/auth-store';
import { SignInGate } from './SignInGate';

vi.mock('../../lib/queryClient', () => ({
  getQueryClient: () => ({ cancelQueries: vi.fn().mockResolvedValue(undefined), clear: vi.fn() }),
}));

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

type Answer = () => Response | Promise<Response>;

/**
 * Answers each endpoint by URL; an unlisted URL rejects, so a stray request
 * fails the test. A 401 makes the client try a refresh, which an expired
 * session also refuses, unless the test answers it itself.
 */
function mockEndpoints(answers: Record<string, Answer>): ReturnType<typeof vi.spyOn> {
  const all: Record<string, Answer> = { '/api/v1/auth/refresh': sessionGone, ...answers };
  return vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
    const answer = all[String(input)];
    return answer ? Promise.resolve(answer()) : Promise.reject(new Error(`unmocked ${input}`));
  });
}

const setupDone: Answer = () => jsonResponse({ needsSetup: false });
const sessionLive: Answer = () => jsonResponse({ totpEnabled: false });
const sessionGone: Answer = () => new Response('expired', { status: 401 });

function renderGate(): void {
  render(
    <SignInGate>
      <div data-testid="app-shell" />
    </SignInGate>,
  );
}

beforeEach(async () => {
  await i18n.changeLanguage('en');
  window.localStorage.clear();
  useAuthStore.setState({
    isAuthenticated: false,
    loginNotice: null,
    setupError: null,
    restartingSince: null,
  });
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe('SignInGate', () => {
  it('renders the app and no auth screen when the session is live', async () => {
    mockEndpoints({ '/api/v1/setup/status': setupDone, '/api/v1/auth/mfa/status': sessionLive });

    renderGate();

    expect(await screen.findByTestId('app-shell')).toBeInTheDocument();
    expect(screen.queryByTestId('login-page')).not.toBeInTheDocument();
    expect(useAuthStore.getState().isAuthenticated).toBe(true);
  });

  it('shows the sign-in page, with the trust-certificate help, when signed out', async () => {
    mockEndpoints({ '/api/v1/setup/status': setupDone, '/api/v1/auth/mfa/status': sessionGone });

    renderGate();

    expect(await screen.findByTestId('login-page')).toBeInTheDocument();
    expect(screen.getByTestId('sign-in-trust-certificate')).toBeInTheDocument();
    expect(screen.queryByTestId('app-shell')).not.toBeInTheDocument();
  });

  it('tells a signed-out operator why, when the store carries a notice', async () => {
    useAuthStore.setState({ loginNotice: 'Stem restarted. Sign in again.' });
    mockEndpoints({ '/api/v1/setup/status': setupDone, '/api/v1/auth/mfa/status': sessionGone });

    renderGate();

    expect(await screen.findByTestId('login-notice')).toHaveTextContent(
      'Stem restarted. Sign in again.',
    );
  });

  it('shows the first-run wizard while setup is pending', async () => {
    mockEndpoints({ '/api/v1/setup/status': () => jsonResponse({ needsSetup: true }) });

    renderGate();

    expect(await screen.findByTestId('setup-wizard')).toBeInTheDocument();
    expect(screen.queryByTestId('login-page')).not.toBeInTheDocument();
  });

  it('explains the host step instead of the wizard when the setup code cannot be written', async () => {
    mockEndpoints({
      '/api/v1/setup/status': () =>
        jsonResponse(
          {
            code: 'unavailable',
            message: 'Cannot write the setup code.',
            hint: 'Check the data dir.',
          },
          503,
        ),
    });

    renderGate();

    expect(await screen.findByTestId('setup-unavailable')).toHaveTextContent(
      'Cannot write the setup code.',
    );
    expect(screen.queryByTestId('setup-wizard')).not.toBeInTheDocument();
    expect(screen.queryByTestId('login-page')).not.toBeInTheDocument();
  });

  it('offers a retry when the daemon cannot be reached, and probes again on it', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockRejectedValue(new TypeError('Failed'));

    renderGate();
    const retry = await screen.findByTestId('auth-retry');
    expect(screen.getByTestId('auth-unreachable')).toBeInTheDocument();
    const before = fetchSpy.mock.calls.length;

    fireEvent.click(retry);

    await waitFor(() => expect(fetchSpy.mock.calls.length).toBeGreaterThan(before));
  });

  it('signs in through the password form and then shows the app', async () => {
    let signedIn = false;
    const fetchSpy = mockEndpoints({
      '/api/v1/setup/status': setupDone,
      '/api/v1/auth/mfa/status': () =>
        signedIn ? jsonResponse({ totpEnabled: false }) : sessionGone(),
      '/api/v1/auth/login': () => {
        signedIn = true;
        return jsonResponse({});
      },
    });
    renderGate();

    fireEvent.change(await screen.findByTestId('login-username'), { target: { value: 'admin' } });
    fireEvent.change(screen.getByTestId('login-password'), { target: { value: 'pw-123456' } });
    fireEvent.click(screen.getByTestId('login-submit'));

    expect(await screen.findByTestId('app-shell')).toBeInTheDocument();
    const login = fetchSpy.mock.calls.find(([url]) => String(url) === '/api/v1/auth/login');
    expect(JSON.parse(String(login?.[1]?.body))).toEqual({
      username: 'admin',
      password: 'pw-123456',
    });
  });

  it('goes back to the probe when the app loses its session', async () => {
    let live = true;
    mockEndpoints({
      '/api/v1/setup/status': setupDone,
      '/api/v1/auth/mfa/status': () =>
        live ? jsonResponse({ totpEnabled: false }) : sessionGone(),
    });
    renderGate();
    expect(await screen.findByTestId('app-shell')).toBeInTheDocument();

    live = false;
    act(() => {
      useAuthStore.getState().expireSession();
    });

    expect(await screen.findByTestId('login-page')).toBeInTheDocument();
    expect(screen.queryByTestId('app-shell')).not.toBeInTheDocument();
  });

  it('shows the restart screen ahead of every other screen', async () => {
    mockEndpoints({ '/api/v1/setup/status': setupDone, '/api/v1/auth/mfa/status': sessionLive });
    useAuthStore.setState({ restartingSince: 'old' });

    renderGate();

    expect(screen.getByTestId('restart-progress-status')).toBeInTheDocument();
    expect(screen.queryByTestId('app-shell')).not.toBeInTheDocument();
  });
});

describe('SignInGate recovery navigation', () => {
  beforeEach(() => {
    mockEndpoints({
      '/api/v1/setup/status': setupDone,
      '/api/v1/auth/mfa/status': sessionGone,
      '/api/v1/recovery/status': () => jsonResponse({ active: false }),
    });
  });

  async function openFileRecovery(): Promise<void> {
    renderGate();
    fireEvent.click(await screen.findByTestId('login-forgot-password'));
    await screen.findByTestId('recovery-page');
  }

  it('forgot password opens file recovery, and cancel returns to sign-in', async () => {
    await openFileRecovery();
    expect(screen.queryByTestId('login-page')).not.toBeInTheDocument();

    fireEvent.click(screen.getByTestId('recovery-cancel'));

    expect(await screen.findByTestId('login-page')).toBeInTheDocument();
  });

  it('file recovery leads to passkey recovery, and its cancel returns to sign-in', async () => {
    await openFileRecovery();

    fireEvent.click(screen.getByTestId('recovery-use-passkey'));
    expect(await screen.findByTestId('passkey-recovery-page')).toBeInTheDocument();
    expect(screen.queryByTestId('recovery-page')).not.toBeInTheDocument();

    fireEvent.click(screen.getByTestId('passkey-recovery-cancel'));
    expect(await screen.findByTestId('login-page')).toBeInTheDocument();
  });
});

/**
 * FirstRunSetup.test.tsx — Stem's half of the shared first-run wizard: the
 * claim carries the update choice, the new administrator is signed in, and
 * the role step saves the role through the daemon before setup is done.
 */

import { render, screen, waitFor } from '@testing-library/react';
import userEvent, { type UserEvent } from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { RoleProvider } from '../../contexts/RoleContext';
import i18n from '../../i18n';
import { invalidateCsrfToken } from '../../lib/csrf';
import { type PerformLoginResult, useAuthStore } from '../../stores/auth-store';
import { FirstRunSetup } from './FirstRunSetup';
import { SETUP_COMPLETE_ENDPOINT, SETUP_STATUS_ENDPOINT } from './setupAdapter';

const CSRF_ENDPOINT = '/api/v1/auth/csrf-token';

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

type Handler = (init: RequestInit | undefined) => Response;
let fetchMock: ReturnType<typeof vi.fn>;
// No delay between keystrokes: the flow types a code and a password, and the
// default per-key timer pushed the full-flow test toward Vitest's 5s limit.
let user: UserEvent;

const eth = (name: string, approved: boolean, score: number) => ({
  name,
  approved,
  score,
  speed: 1000,
});

// A host whose best interface is approved already.
const HOST: Record<string, Handler> = {
  '/api/v1/capabilities': () =>
    jsonResponse({ reflector: { supported: true }, testMaster: { supported: true } }),
  '/api/v1/interfaces': () => jsonResponse([eth('eth0', true, 90)]),
};

function daemon(routes: Record<string, Handler>): void {
  fetchMock.mockImplementation(async (url: string, init?: RequestInit) => {
    if (url === CSRF_ENDPOINT) {
      return jsonResponse({ token: 'csrf' });
    }
    const handler = routes[url] ?? HOST[url];
    if (handler === undefined) {
      throw new Error(`unexpected request to ${url}`);
    }
    return handler(init);
  });
}

function bodies(url: string): unknown[] {
  return fetchMock.mock.calls
    .filter(
      ([called, init]) => called === url && (init as RequestInit | undefined)?.body !== undefined,
    )
    .map(([, init]) => JSON.parse(String((init as RequestInit).body)));
}

const pending = (): Response =>
  jsonResponse({
    needsSetup: true,
    defaultUsername: 'admin',
    defaultUpdates: 'on',
    setupCodeStep: {
      shell: 'posix',
      file: '/var/lib/stem/setup/setup-code',
      command: 'sudo cat /var/lib/stem/setup/setup-code',
    },
  });

function renderSetup(signIn: () => Promise<PerformLoginResult>, onDone = vi.fn()) {
  render(
    <RoleProvider>
      <FirstRunSetup signIn={signIn} onDone={onDone} code={undefined} />
    </RoleProvider>,
  );
  return onDone;
}

async function claim(): Promise<void> {
  await user.type(await screen.findByTestId('setup-code'), 'ABCD-EFGH');
  await user.type(screen.getByTestId('setup-password'), 'correct-horse-battery');
  await user.click(screen.getByTestId('setup-account-continue'));
  await user.click(await screen.findByTestId('setup-updates-off'));
  await user.click(screen.getByTestId('setup-submit'));
}

beforeEach(async () => {
  user = userEvent.setup({ delay: null });
  await i18n.changeLanguage('en');
  invalidateCsrfToken();
  window.localStorage.clear();
  fetchMock = vi.fn();
  vi.spyOn(globalThis, 'fetch').mockImplementation(fetchMock as unknown as typeof fetch);
});

afterEach(() => {
  vi.restoreAllMocks();
  invalidateCsrfToken();
  useAuthStore.setState({ isAuthenticated: false });
});

describe('FirstRunSetup', () => {
  it('claims with the update choice, then saves the role and finishes', async () => {
    daemon({
      [SETUP_STATUS_ENDPOINT]: pending,
      [SETUP_COMPLETE_ENDPOINT]: () => jsonResponse({ success: true }),
      '/api/v1/mode': (init) =>
        init?.method === 'POST'
          ? jsonResponse({ status: 'ok', mode: 'test_master', previous: 'reflector' })
          : jsonResponse({ mode: 'reflector' }),
    });
    const signIn = vi.fn(async (): Promise<PerformLoginResult> => {
      useAuthStore.setState({ isAuthenticated: true });
      return { ok: true };
    });
    const onDone = renderSetup(signIn);

    expect(await screen.findByTestId('setup-code-step')).toHaveTextContent(
      'sudo cat /var/lib/stem/setup/setup-code',
    );
    await claim();

    await screen.findByTestId('setup-secure-skip');
    expect(bodies(SETUP_COMPLETE_ENDPOINT)).toEqual([
      { code: 'ABCD-EFGH', username: 'admin', password: 'correct-horse-battery', updates: 'off' },
    ]);
    expect(signIn).toHaveBeenCalledWith('admin', 'correct-horse-battery');

    await user.click(screen.getByTestId('setup-secure-skip'));
    await user.click(await screen.findByTestId('setup-readiness-continue'));
    await user.click(await screen.findByTestId('setup-role-test-master'));
    expect(onDone).not.toHaveBeenCalled();
    await user.click(screen.getByTestId('setup-role-finish'));

    await waitFor(() => expect(onDone).toHaveBeenCalledWith('signed-in'));
    expect(bodies('/api/v1/mode')).toEqual([{ mode: 'test_master' }]);
  });

  it('stays on the role step with the reason when the role cannot be saved', async () => {
    daemon({
      [SETUP_STATUS_ENDPOINT]: pending,
      [SETUP_COMPLETE_ENDPOINT]: () => jsonResponse({ success: true }),
      '/api/v1/mode': (init) =>
        init?.method === 'POST'
          ? jsonResponse({ code: 'conflict', message: 'A test is running.', requestId: 'r1' }, 409)
          : jsonResponse({ mode: 'test_master' }),
    });
    const onDone = renderSetup(async () => {
      useAuthStore.setState({ isAuthenticated: true });
      return { ok: true };
    });

    await claim();
    await user.click(await screen.findByTestId('setup-secure-skip'));
    await user.click(await screen.findByTestId('setup-readiness-continue'));
    await user.click(await screen.findByTestId('setup-role-finish'));

    expect(await screen.findByTestId('setup-role-error')).toHaveTextContent('A test is running.');
    expect(onDone).not.toHaveBeenCalled();
  });

  it('starts the role step on the role the daemon is in', async () => {
    daemon({
      [SETUP_STATUS_ENDPOINT]: pending,
      [SETUP_COMPLETE_ENDPOINT]: () => jsonResponse({ success: true }),
      '/api/v1/mode': (init) =>
        init?.method === 'POST'
          ? jsonResponse({ status: 'ok', mode: 'test_master', previous: 'test_master' })
          : jsonResponse({ mode: 'test_master' }),
    });
    const onDone = renderSetup(async () => {
      useAuthStore.setState({ isAuthenticated: true });
      return { ok: true };
    });

    await claim();
    await user.click(await screen.findByTestId('setup-secure-skip'));
    await user.click(await screen.findByTestId('setup-readiness-continue'));
    await waitFor(() => expect(screen.getByTestId('setup-role-test-master')).toBeChecked());
    await user.click(screen.getByTestId('setup-role-finish'));

    await waitFor(() => expect(onDone).toHaveBeenCalledWith('signed-in'));
    expect(bodies('/api/v1/mode')).toEqual([{ mode: 'test_master' }]);
  });

  it('approves the best interface with the password during setup', async () => {
    let approved = false;
    daemon({
      [SETUP_STATUS_ENDPOINT]: pending,
      [SETUP_COMPLETE_ENDPOINT]: () => jsonResponse({ success: true }),
      '/api/v1/mode': () => jsonResponse({ mode: 'test_master' }),
      '/api/v1/interfaces': () => jsonResponse([eth('eth0', false, 40), eth('eth1', approved, 90)]),
      '/api/v1/auth/step-up': () =>
        jsonResponse({ token: 'grant', expiresAt: '2030-01-01T00:00:00Z' }),
      '/api/v1/interfaces/approvals': () => {
        approved = true;
        return jsonResponse({ name: 'eth1', outcome: 'added' });
      },
    });
    renderSetup(async () => {
      useAuthStore.setState({ isAuthenticated: true });
      return { ok: true };
    });

    await claim();
    await user.click(await screen.findByTestId('setup-secure-skip'));
    const item = await screen.findByTestId('setup-readiness-item');
    expect(item).toHaveAttribute('data-state', 'approve');
    expect(item).toHaveTextContent('eth1');
    await user.click(screen.getByTestId('setup-readiness-approve'));
    await user.type(screen.getByTestId('setup-readiness-password'), 'correct-horse-battery');
    await user.click(screen.getByTestId('setup-readiness-approve-submit'));

    await waitFor(() =>
      expect(screen.getByTestId('setup-readiness-item')).toHaveAttribute('data-state', 'ready'),
    );
    expect(bodies('/api/v1/interfaces/approvals')).toEqual([{ name: 'eth1' }]);
  });

  it('asks for no approval where this build cannot send test traffic', async () => {
    daemon({
      [SETUP_STATUS_ENDPOINT]: pending,
      [SETUP_COMPLETE_ENDPOINT]: () => jsonResponse({ success: true }),
      '/api/v1/mode': () => jsonResponse({ mode: 'test_master' }),
      '/api/v1/capabilities': () =>
        jsonResponse({
          reflector: { supported: false, reason: 'Linux only' },
          testMaster: { supported: false, reason: 'Linux only' },
        }),
    });
    renderSetup(async () => {
      useAuthStore.setState({ isAuthenticated: true });
      return { ok: true };
    });

    await claim();
    await user.click(await screen.findByTestId('setup-secure-skip'));

    expect(await screen.findByText('This host is ready.')).toBeInTheDocument();
    expect(screen.queryByTestId('setup-readiness-item')).toBeNull();
    await user.click(screen.getByTestId('setup-readiness-continue'));
    await user.click(await screen.findByTestId('setup-role-reflector'));
    expect(screen.queryByTestId('setup-role-at-boot')).toBeNull();
  });

  it('records a reflector that starts at boot, then the role', async () => {
    let refuse = true;
    daemon({
      [SETUP_STATUS_ENDPOINT]: pending,
      [SETUP_COMPLETE_ENDPOINT]: () => jsonResponse({ success: true }),
      '/api/v1/mode': (init) =>
        init?.method === 'POST'
          ? jsonResponse({ status: 'updated', mode: 'reflector', previous: 'test_master' })
          : jsonResponse({ mode: 'test_master' }),
      '/api/v1/reflector/autostart': () =>
        refuse
          ? jsonResponse(
              { code: 'internal', message: 'The start-at-boot choice could not be saved.' },
              500,
            )
          : jsonResponse({ profile: 'all', interface: 'eth0', autostart: true }),
    });
    const onDone = renderSetup(async () => {
      useAuthStore.setState({ isAuthenticated: true });
      return { ok: true };
    });

    await claim();
    await user.click(await screen.findByTestId('setup-secure-skip'));
    await user.click(await screen.findByTestId('setup-readiness-continue'));
    await user.click(await screen.findByTestId('setup-role-reflector'));
    await user.click(screen.getByTestId('setup-role-at-boot'));
    await waitFor(() => expect(screen.getByTestId('setup-role-interface')).toHaveValue('eth0'));

    await user.click(screen.getByTestId('setup-role-finish'));
    expect(await screen.findByTestId('setup-role-boot-error')).toHaveTextContent(
      'could not be saved',
    );
    expect(bodies('/api/v1/mode')).toEqual([]);

    refuse = false;
    await user.click(screen.getByTestId('setup-role-finish'));
    await waitFor(() => expect(onDone).toHaveBeenCalledWith('signed-in'));
    expect(bodies('/api/v1/reflector/autostart').at(-1)).toEqual({
      enabled: true,
      interface: 'eth0',
      profile: 'all',
    });
    expect(bodies('/api/v1/mode')).toEqual([{ mode: 'reflector' }]);
  });

  it('ends at sign-in when the claim succeeds but the sign-in does not', async () => {
    daemon({
      [SETUP_STATUS_ENDPOINT]: pending,
      [SETUP_COMPLETE_ENDPOINT]: () => jsonResponse({ success: true }),
    });
    const onDone = renderSetup(async () => ({
      ok: false,
      error: { code: 'unauthenticated', message: 'Sign-in failed.' },
    }));

    await claim();

    await waitFor(() => expect(onDone).toHaveBeenCalledWith('claimed'));
  });

  it('puts a refused setup code back on the account step', async () => {
    daemon({
      [SETUP_STATUS_ENDPOINT]: pending,
      [SETUP_COMPLETE_ENDPOINT]: () =>
        jsonResponse(
          { code: 'invalid_input', field: 'code', message: 'The setup code is wrong or expired.' },
          400,
        ),
    });
    const signIn = vi.fn();
    renderSetup(signIn);

    await claim();

    expect(await screen.findByText('The setup code is wrong or expired.')).toBeInTheDocument();
    expect(screen.getByTestId('setup-code')).toBeInTheDocument();
    expect(signIn).not.toHaveBeenCalled();
  });

  it('hands over at once when the install is already set up', async () => {
    daemon({ [SETUP_STATUS_ENDPOINT]: () => jsonResponse({ needsSetup: false }) });
    const onDone = renderSetup(vi.fn());

    await waitFor(() => expect(onDone).toHaveBeenCalledWith('already-set-up'));
  });

  it('says why setup could not start', async () => {
    daemon({
      [SETUP_STATUS_ENDPOINT]: () =>
        jsonResponse({ code: 'unavailable', message: 'The daemon is starting.' }, 503),
    });
    renderSetup(vi.fn());

    expect(await screen.findByTestId('setup-status-error')).toHaveTextContent(
      'The daemon is starting.',
    );
  });
});

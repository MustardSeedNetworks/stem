/**
 * UpdateSection.test.tsx — Settings > Updates speaks the daemon's contract
 * (ADR-0012): GET on open, PUT both opt-ins with the CSRF header, the notice
 * and Install only while checking is on, and Install trades the password for
 * a step-up token (ADR-0013).
 */

import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../i18n';
import { invalidateCsrfToken } from '../../lib/csrf';
import { STEP_UP_HEADER } from '../../lib/stepUp';
import { useAuthStore } from '../../stores/auth-store';
import type { UpdateState } from '../../types/generated/update-state';
import {
  UPDATE_CHECK_ENDPOINT,
  UPDATE_ENDPOINT,
  UPDATE_INSTALL_ENDPOINT,
  UPDATE_SETTINGS_ENDPOINT,
  UpdateSection,
} from './UpdateSection';

const CSRF_ENDPOINT = '/api/v1/auth/csrf-token';
const CSRF_TOKEN = 'test-csrf-token';

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

function state(overrides: Partial<UpdateState> = {}): UpdateState {
  return {
    settings: { check: false, automatic: false, source: '/srv/stem-mirror' },
    availability: null,
    lastAttempt: null,
    requestPending: false,
    runActive: false,
    ...overrides,
  };
}

const available: UpdateState = state({
  settings: { check: true, automatic: false, source: 'github' },
  availability: {
    checkedAt: '2026-12-16T12:00:00Z',
    running: '0.45.1',
    latest: '0.46.0',
    available: true,
    notesUrl: 'https://github.com/MustardSeedNetworks/stem/releases/tag/v0.46.0',
  },
});

type Handler = (init: RequestInit | undefined) => Response;
let fetchMock: ReturnType<typeof vi.fn>;

function daemon(routes: Record<string, Handler>): void {
  fetchMock.mockImplementation(async (url: string, init?: RequestInit) => {
    if (url === CSRF_ENDPOINT) {
      return jsonResponse({ token: CSRF_TOKEN });
    }
    const handler = routes[url];
    if (handler === undefined) {
      throw new Error(`unexpected request to ${url}`);
    }
    return handler(init);
  });
}

function calls(url: string): RequestInit[] {
  return fetchMock.mock.calls
    .filter(([called]) => called === url)
    .map(([, init]) => init as RequestInit);
}

beforeEach(async () => {
  await i18n.changeLanguage('en');
  invalidateCsrfToken();
  useAuthStore.setState({ isAuthenticated: true });
  fetchMock = vi.fn();
  vi.spyOn(globalThis, 'fetch').mockImplementation(fetchMock as unknown as typeof fetch);
});

afterEach(() => {
  vi.restoreAllMocks();
  invalidateCsrfToken();
  useAuthStore.setState({ isAuthenticated: false });
});

describe('UpdateSection', () => {
  it('starts with both opt-ins off, no notice and the saved source', async () => {
    daemon({ [UPDATE_ENDPOINT]: () => jsonResponse(state()) });
    render(<UpdateSection />);

    const check = await screen.findByRole('switch', { name: 'Check for updates' });
    expect(check).toHaveAttribute('aria-checked', 'false');
    expect(screen.getByRole('switch', { name: 'Install updates automatically' })).toBeDisabled();
    expect(screen.getByTestId('settings-update-source')).toHaveTextContent('/srv/stem-mirror');
    expect(screen.queryByTestId('settings-update-availability')).toBeNull();
  });

  it('turns checking on with PUT {check, automatic} and the CSRF header', async () => {
    daemon({
      [UPDATE_ENDPOINT]: () => jsonResponse(state()),
      [UPDATE_SETTINGS_ENDPOINT]: () =>
        jsonResponse(state({ settings: { check: true, automatic: false, source: 'github' } })),
    });
    render(<UpdateSection />);

    await userEvent.click(await screen.findByRole('switch', { name: 'Check for updates' }));

    await waitFor(() => {
      expect(screen.getByRole('switch', { name: 'Check for updates' })).toHaveAttribute(
        'aria-checked',
        'true',
      );
    });
    const [init] = calls(UPDATE_SETTINGS_ENDPOINT);
    expect(init?.method).toBe('PUT');
    expect(new Headers(init?.headers).get('X-Csrf-Token')).toBe(CSRF_TOKEN);
    expect(JSON.parse(String(init?.body))).toEqual({ check: true, automatic: false });
    expect(screen.getByTestId('settings-update-availability')).toHaveTextContent(
      'Not checked yet.',
    );
  });

  it('turning checking off turns automatic installs off too', async () => {
    daemon({
      [UPDATE_ENDPOINT]: () =>
        jsonResponse(state({ settings: { check: true, automatic: true, source: 'github' } })),
      [UPDATE_SETTINGS_ENDPOINT]: () => jsonResponse(state()),
    });
    render(<UpdateSection />);

    await userEvent.click(await screen.findByRole('switch', { name: 'Check for updates' }));

    await waitFor(() => expect(calls(UPDATE_SETTINGS_ENDPOINT)).toHaveLength(1));
    expect(JSON.parse(String(calls(UPDATE_SETTINGS_ENDPOINT)[0]?.body))).toEqual({
      check: false,
      automatic: false,
    });
  });

  it('shows a newer release with its notes, and Check now asks the daemon', async () => {
    daemon({
      [UPDATE_ENDPOINT]: () => jsonResponse(available),
      [UPDATE_CHECK_ENDPOINT]: () => jsonResponse(available),
    });
    render(<UpdateSection />);

    expect(await screen.findByText('Version 0.46.0 is available.')).toBeInTheDocument();
    expect(screen.getByTestId('settings-update-notes')).toHaveAttribute(
      'href',
      'https://github.com/MustardSeedNetworks/stem/releases/tag/v0.46.0',
    );
    await userEvent.click(screen.getByTestId('settings-update-check-now'));
    await waitFor(() => expect(calls(UPDATE_CHECK_ENDPOINT)).toHaveLength(1));
  });

  it('Install sends the step-up token and shows the waiting request', async () => {
    daemon({
      [UPDATE_ENDPOINT]: () => jsonResponse(available),
      '/api/v1/auth/step-up': () =>
        jsonResponse({ token: 'step-up-token', expiresAt: '2026-12-16T12:05:00Z' }),
      [UPDATE_INSTALL_ENDPOINT]: () =>
        jsonResponse({ ...available, requestPending: true, runActive: true }, 202),
    });
    render(<UpdateSection />);

    await userEvent.click(await screen.findByTestId('settings-update-install'));
    await userEvent.type(screen.getByTestId('settings-update-install-password'), 'admin-pass');
    await userEvent.click(screen.getByTestId('settings-update-install-confirm'));

    expect(await screen.findByTestId('settings-update-pending')).toHaveTextContent(
      'waits for the running test or reflector',
    );
    const [init] = calls(UPDATE_INSTALL_ENDPOINT);
    expect(new Headers(init?.headers).get(STEP_UP_HEADER)).toBe('step-up-token');
    expect(screen.queryByTestId('settings-update-install')).toBeNull();
  });

  it('keeps the saved state and says so when the daemon refuses', async () => {
    daemon({
      [UPDATE_ENDPOINT]: () => jsonResponse(state()),
      [UPDATE_SETTINGS_ENDPOINT]: () =>
        jsonResponse(
          {
            code: 'unavailable',
            message: 'The update settings could not be saved.',
            hint: 'Check that the data directory is writable, then try again.',
            requestId: 'req-upd-1',
          },
          503,
        ),
    });
    render(<UpdateSection />);
    const toggle = await screen.findByRole('switch', { name: 'Check for updates' });

    await userEvent.click(toggle);

    expect(await screen.findByTestId('action-error')).toHaveTextContent(
      'The update settings could not be saved.',
    );
    expect(screen.getByTestId('action-error-request-id')).toHaveTextContent('req-upd-1');
    expect(toggle).toHaveAttribute('aria-checked', 'false');
  });

  it('shows how the last attempt ended', async () => {
    daemon({
      [UPDATE_ENDPOINT]: () =>
        jsonResponse(
          state({
            lastAttempt: {
              at: '2026-12-16T03:10:00Z',
              outcome: 'rolled_back',
              from: '0.45.1',
              to: '0.46.0',
            },
          }),
        ),
    });
    render(<UpdateSection />);

    expect(await screen.findByTestId('settings-update-last-attempt')).toHaveTextContent(
      'Last update to 0.46.0 failed and was rolled back to 0.45.1',
    );
  });

  it.each([
    ['installed', 'Last update: 0.45.1 to 0.46.0'],
    ['up_to_date', 'already up to date (0.45.1)'],
    ['failed', 'Last update attempt failed'],
    ['run_active', 'waited for a running test or reflector'],
    ['something_new', 'something_new'],
  ])('names the %s outcome', async (outcome, text) => {
    daemon({
      [UPDATE_ENDPOINT]: () =>
        jsonResponse(
          state({
            lastAttempt: { at: '2026-12-16T03:10:00Z', outcome, from: '0.45.1', to: '0.46.0' },
          }),
        ),
    });
    render(<UpdateSection />);

    expect(await screen.findByTestId('settings-update-last-attempt')).toHaveTextContent(text);
  });

  it('says when the source could not be reached, or that Stem is up to date', async () => {
    const checked = (error?: string): UpdateState =>
      state({
        settings: { check: true, automatic: false, source: 'github' },
        availability: {
          checkedAt: '2026-12-16T12:00:00Z',
          running: '0.45.1',
          available: false,
          ...(error ? { error } : {}),
        },
      });
    daemon({ [UPDATE_ENDPOINT]: () => jsonResponse(checked('dial tcp: no route to host')) });
    const { unmount } = render(<UpdateSection />);
    expect(await screen.findByTestId('settings-update-availability')).toHaveTextContent(
      'could not reach the source: dial tcp: no route to host',
    );
    unmount();

    daemon({ [UPDATE_ENDPOINT]: () => jsonResponse(checked()) });
    render(<UpdateSection />);
    expect(await screen.findByText('Stem 0.45.1 is up to date.')).toBeInTheDocument();
  });

  it('cancelling Install sends nothing', async () => {
    daemon({ [UPDATE_ENDPOINT]: () => jsonResponse(available) });
    render(<UpdateSection />);

    await userEvent.click(await screen.findByTestId('settings-update-install'));
    await userEvent.type(screen.getByTestId('settings-update-install-password'), 'admin-pass');
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }));

    await waitFor(() =>
      expect(screen.queryByTestId('settings-update-install-password')).toBeNull(),
    );
    expect(calls('/api/v1/auth/step-up')).toHaveLength(0);
    expect(calls(UPDATE_INSTALL_ENDPOINT)).toHaveLength(0);
  });

  it('keeps the dialog open with the reason when Install is refused', async () => {
    daemon({
      [UPDATE_ENDPOINT]: () => jsonResponse(available),
      '/api/v1/auth/step-up': () =>
        jsonResponse({ token: 'step-up-token', expiresAt: '2026-12-16T12:05:00Z' }),
      [UPDATE_INSTALL_ENDPOINT]: () =>
        jsonResponse(
          {
            code: 'conflict',
            message: 'No newer release is available to install.',
            hint: 'Check for updates first.',
            requestId: 'req-inst-1',
          },
          409,
        ),
    });
    render(<UpdateSection />);

    await userEvent.click(await screen.findByTestId('settings-update-install'));
    await userEvent.type(
      screen.getByTestId('settings-update-install-password'),
      'admin-pass{Enter}',
    );

    expect(await screen.findByTestId('settings-update-install-error')).toHaveTextContent(
      'No newer release is available to install.',
    );
  });

  it('says why the settings could not be loaded', async () => {
    daemon({
      [UPDATE_ENDPOINT]: () =>
        jsonResponse(
          {
            code: 'internal',
            message: 'The update settings or status could not be read.',
            hint: 'The service log names the file.',
            requestId: 'req-load-1',
          },
          500,
        ),
    });
    render(<UpdateSection />);

    expect(await screen.findByTestId('action-error')).toHaveTextContent(
      'The update settings or status could not be read.',
    );
  });
});

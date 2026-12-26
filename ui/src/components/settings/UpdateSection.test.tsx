/**
 * UpdateSection.test.tsx — Settings > Updates speaks the daemon's contract
 * (ADR-0012): GET on open, PUT the mode with the CSRF header, the notice, the
 * release notes and Install only while updates are on, and Install and Roll
 * back trade the password for a step-up token (ADR-0013).
 */

import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../i18n';
import { invalidateCsrfToken } from '../../lib/csrf';
import { STEP_UP_HEADER } from '../../lib/stepUp';
import { useAuthStore } from '../../stores/auth-store';
import type { UpdateState } from '../../types/generated/update-state';
import { UPDATE_UNDONE_LOG_ENDPOINT } from './UndoneUpdateSection';
import { UPDATE_CHANGELOG_ENDPOINT } from './UpdateChangelog';
import {
  UPDATE_CHECK_ENDPOINT,
  UPDATE_ENDPOINT,
  UPDATE_INSTALL_ENDPOINT,
  UPDATE_ROLLBACK_ENDPOINT,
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
    settings: { mode: 'off', source: '/srv/stem-mirror' },
    availability: null,
    lastAttempt: null,
    cutShort: false,
    rollback: null,
    undone: null,
    pendingAction: null,
    runActive: false,
    waitingFor: null,
    ...overrides,
  };
}

const available: UpdateState = state({
  settings: { mode: 'check', source: 'github' },
  availability: {
    checkedAt: '2026-12-16T12:00:00Z',
    running: '0.45.1',
    latest: '0.46.0',
    available: true,
    notesUrl: 'https://github.com/MustardSeedNetworks/stem/releases/tag/v0.46.0',
  },
});

const changelog = (): Response =>
  jsonResponse({
    target: '0.46.0',
    notes: [
      { tag: 'v0.46.0', body: '<b>Faster</b> RFC 2544 runs', publishedAt: '2026-12-15T00:00:00Z' },
    ],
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
  it('starts with updates off, no notice and the saved source', async () => {
    daemon({ [UPDATE_ENDPOINT]: () => jsonResponse(state()) });
    render(<UpdateSection />);

    expect(await screen.findByRole('radio', { name: /^Off/ })).toBeChecked();
    expect(screen.getByTestId('settings-update-source')).toHaveTextContent('/srv/stem-mirror');
    expect(screen.queryByTestId('settings-update-availability')).toBeNull();
    expect(screen.queryByTestId('settings-update-rollback')).toBeNull();
  });

  it.each([
    ['check', /^Check and notify/],
    ['automatic', /^Install automatically/],
  ] as const)('saves the %s mode with PUT {mode} and the CSRF header', async (mode, name) => {
    daemon({
      [UPDATE_ENDPOINT]: () => jsonResponse(state()),
      [UPDATE_SETTINGS_ENDPOINT]: () =>
        jsonResponse(state({ settings: { mode, source: 'github' } })),
    });
    render(<UpdateSection />);

    await userEvent.click(await screen.findByRole('radio', { name }));

    await waitFor(() => expect(screen.getByRole('radio', { name })).toBeChecked());
    const [init] = calls(UPDATE_SETTINGS_ENDPOINT);
    expect(init?.method).toBe('PUT');
    expect(new Headers(init?.headers).get('X-Csrf-Token')).toBe(CSRF_TOKEN);
    expect(JSON.parse(String(init?.body))).toEqual({ mode });
    expect(screen.getByTestId('settings-update-availability')).toHaveTextContent(
      'Not checked yet.',
    );
  });

  it('shows a newer release with its notes, and Check now asks the daemon', async () => {
    daemon({
      [UPDATE_ENDPOINT]: () => jsonResponse(available),
      [UPDATE_CHANGELOG_ENDPOINT]: changelog,
      [UPDATE_CHECK_ENDPOINT]: () => jsonResponse(available),
    });
    render(<UpdateSection />);

    expect(await screen.findByText('Version 0.46.0 is available.')).toBeInTheDocument();
    // The notes are the source's text: markup in them is shown, not rendered.
    expect(await screen.findByTestId('settings-update-changelog-release')).toHaveTextContent(
      'v0.46.0<b>Faster</b> RFC 2544 runs',
    );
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
      [UPDATE_CHANGELOG_ENDPOINT]: changelog,
      [UPDATE_INSTALL_ENDPOINT]: () =>
        jsonResponse({ ...available, pendingAction: 'install', runActive: true }, 202),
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

  it('says what an install held by the reflector waits for', async () => {
    daemon({
      [UPDATE_ENDPOINT]: () =>
        jsonResponse({
          ...available,
          pendingAction: 'install',
          runActive: true,
          waitingFor: 'reflector_in_use',
        }),
    });
    render(<UpdateSection />);

    expect(await screen.findByTestId('settings-update-pending')).toHaveTextContent(
      'waits for the reflector to go idle',
    );
  });

  it('does not show a queued install when nothing newer is available', async () => {
    daemon({
      [UPDATE_ENDPOINT]: () =>
        jsonResponse(
          state({
            settings: { mode: 'automatic', source: 'github' },
            pendingAction: 'install',
            runActive: true,
          }),
        ),
    });
    render(<UpdateSection />);

    expect(await screen.findByTestId('settings-update-section')).toBeInTheDocument();
    expect(screen.queryByTestId('settings-update-pending')).toBeNull();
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
    const check = await screen.findByRole('radio', { name: /^Check and notify/ });

    await userEvent.click(check);

    expect(await screen.findByTestId('action-error')).toHaveTextContent(
      'The update settings could not be saved.',
    );
    expect(screen.getByTestId('action-error-request-id')).toHaveTextContent('req-upd-1');
    expect(screen.getByRole('radio', { name: /^Off/ })).toBeChecked();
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
    ['reverted', 'Rolled back from 0.45.1 to 0.46.0'],
    ['held', 'skipped the release that was rolled back'],
    ['unsettled', 'An update to 0.46.0 is under way'],
    ['not_taken', 'nothing on this computer picked it up within 10 minutes'],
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

  it('says that an update was cut off, and how to finish it', async () => {
    const lastAttempt = {
      at: '2026-12-16T03:10:00Z',
      outcome: 'unsettled',
      from: '0.45.1',
      to: '0.46.0',
    };
    daemon({ [UPDATE_ENDPOINT]: () => jsonResponse(state({ lastAttempt, cutShort: true })) });
    const { unmount } = render(<UpdateSection />);
    const notice = await screen.findByTestId('settings-update-cut-short');
    expect(notice).toHaveTextContent('The update to 0.46.0 did not finish');
    expect(notice).toHaveTextContent('sudo stem update');
    unmount();

    daemon({ [UPDATE_ENDPOINT]: () => jsonResponse(state({ lastAttempt })) });
    render(<UpdateSection />);
    await screen.findByTestId('settings-update-last-attempt');
    expect(screen.queryByTestId('settings-update-cut-short')).toBeNull();
  });

  it('says when the source could not be reached, or that Stem is up to date', async () => {
    const checked = (error?: string): UpdateState =>
      state({
        settings: { mode: 'check', source: 'github' },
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
    daemon({
      [UPDATE_ENDPOINT]: () => jsonResponse(available),
      [UPDATE_CHANGELOG_ENDPOINT]: changelog,
    });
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
      [UPDATE_CHANGELOG_ENDPOINT]: changelog,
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

  it('Roll back warns what is discarded and sends the step-up token', async () => {
    const updated = state({
      rollback: { version: '0.45.1', replacedBy: '0.46.0', at: '2026-12-16T03:10:00Z' },
    });
    daemon({
      [UPDATE_ENDPOINT]: () => jsonResponse(updated),
      '/api/v1/auth/step-up': () =>
        jsonResponse({ token: 'step-up-token', expiresAt: '2026-12-16T12:05:00Z' }),
      [UPDATE_ROLLBACK_ENDPOINT]: () =>
        jsonResponse({ ...updated, pendingAction: 'rollback' }, 202),
    });
    render(<UpdateSection />);

    await userEvent.click(await screen.findByTestId('settings-update-rollback'));
    expect(screen.getByTestId('settings-update-rollback-dialog')).toHaveTextContent(
      'Everything saved since then is discarded',
    );
    await userEvent.type(
      screen.getByTestId('settings-update-rollback-password'),
      'admin-pass{Enter}',
    );

    expect(await screen.findByTestId('settings-update-pending')).toHaveTextContent(
      'The rollback is starting',
    );
    const [init] = calls(UPDATE_ROLLBACK_ENDPOINT);
    expect(new Headers(init?.headers).get(STEP_UP_HEADER)).toBe('step-up-token');
    expect(init?.body).toBe(JSON.stringify({ version: '0.45.1' }));
    expect(screen.queryByTestId('settings-update-rollback')).toBeNull();
  });

  it('offers no Roll back during a run, and says that one did not run', async () => {
    daemon({
      [UPDATE_ENDPOINT]: () =>
        jsonResponse(
          state({
            rollback: { version: '0.45.1', replacedBy: '0.46.0', at: '2026-12-16T03:10:00Z' },
            runActive: true,
            lastAttempt: {
              at: '2026-12-16T12:00:00Z',
              outcome: 'rollback_refused',
              from: '0.46.0',
              error: 'a run started first; ask again',
            },
          }),
        ),
    });
    render(<UpdateSection />);

    expect(await screen.findByTestId('settings-update-rollback')).toBeDisabled();
    expect(screen.getByTestId('settings-update-rollback-run-active')).toHaveTextContent(
      /stop the reflector first.*"stem reflect"/,
    );
    expect(screen.getByTestId('settings-update-last-attempt')).toHaveTextContent(
      /The rollback did not run.*a run started first; ask again/,
    );
  });

  it('says why the release notes could not be fetched', async () => {
    daemon({
      [UPDATE_ENDPOINT]: () => jsonResponse(available),
      [UPDATE_CHANGELOG_ENDPOINT]: () =>
        jsonResponse(
          { code: 'unreachable', message: 'The update source could not be reached.' },
          502,
        ),
    });
    render(<UpdateSection />);

    expect(await screen.findByTestId('settings-update-changelog-error')).toHaveTextContent(
      'The update source could not be reached.',
    );
  });

  it('says when the source publishes no release notes', async () => {
    daemon({
      [UPDATE_ENDPOINT]: () => jsonResponse(available),
      [UPDATE_CHANGELOG_ENDPOINT]: () => jsonResponse({ target: '0.46.0', notes: [] }),
    });
    render(<UpdateSection />);

    await waitFor(() =>
      expect(screen.getByTestId('settings-update-changelog')).toHaveTextContent(
        'This source publishes no release notes.',
      ),
    );
  });

  it('asks for a mode again when the saved settings were refused, and saving one replaces them', async () => {
    daemon({
      [UPDATE_ENDPOINT]: () => jsonResponse(state({ settings: { mode: null, source: 'github' } })),
      [UPDATE_SETTINGS_ENDPOINT]: () =>
        jsonResponse(state({ settings: { mode: 'off', source: 'github' } })),
    });
    render(<UpdateSection />);

    expect(await screen.findByTestId('settings-update-choose-again')).toHaveTextContent(
      'The update settings need to be chosen again.',
    );
    for (const radio of screen.getAllByRole('radio')) expect(radio).not.toBeChecked();
    expect(screen.queryByTestId('settings-update-availability')).toBeNull();

    await userEvent.click(screen.getByRole('radio', { name: /^Off/ }));

    await waitFor(() => expect(screen.getByRole('radio', { name: /^Off/ })).toBeChecked());
    expect(JSON.parse(String(calls(UPDATE_SETTINGS_ENDPOINT)[0]?.body))).toEqual({ mode: 'off' });
    expect(screen.queryByTestId('settings-update-choose-again')).toBeNull();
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

  const undone = {
    version: '0.46.0',
    at: '2026-12-16T03:10:00Z',
    cause: 'failed',
    held: true,
  } as const;
  const automatic = {
    ...available,
    settings: { mode: 'automatic', source: 'github' },
  } as const;
  const showUndone = (
    shown: UpdateState,
    log: Handler = () => jsonResponse({ lines: [] }),
  ): void => {
    daemon({
      [UPDATE_ENDPOINT]: () => jsonResponse(shown),
      [UPDATE_CHANGELOG_ENDPOINT]: changelog,
      [UPDATE_UNDONE_LOG_ENDPOINT]: log,
    });
    render(<UpdateSection />);
  };

  it.each([
    ['start_limit', /the database is large.*Install it by hand/],
    ['start_silent', /stopped getting on while it updated its database/],
    ['cut_short', /cut off before 0\.46\.0 was running/],
    ['no_room', /0\.46\.0 changed no data/],
    ['failed', /did not start as it should/],
  ] as const)('says why an update was undone: %s', async (cause, text) => {
    showUndone({ ...automatic, undone: { ...undone, cause } });
    expect(await screen.findByTestId('undone-update-cause')).toHaveTextContent(text);
  });

  it.each([
    ['lasts until a newer release', {}, 'automatic', /until a newer release is out/],
    [
      'lasts until there is room',
      { cause: 'no_room', room: 1_500_000_000 },
      'automatic',
      /again once .* has 1\.4 GB free/,
    ],
    ['has a date', { until: '2026-12-23T03:10:00Z' }, 'automatic', /alone until .*2026/],
    ['is over', { held: false }, 'automatic', /next automatic update tries 0\.46\.0 again/],
    ['does not matter in Check', {}, 'check', /does not try 0\.46\.0 again by itself/],
  ] as const)('says what comes next when the hold %s', async (_name, over, mode, text) => {
    showUndone({
      ...automatic,
      settings: { mode, source: 'github' },
      undone: { ...undone, ...over },
    });
    expect(await screen.findByTestId('undone-update-next')).toHaveTextContent(text);
  });

  it('shows what the undone release logged as text, and says the failure once', async () => {
    showUndone(
      {
        ...automatic,
        undone,
        lastAttempt: {
          at: '2026-12-17T03:10:00Z',
          outcome: 'held',
          from: '0.45.1',
          to: '0.46.0',
        },
      },
      () => jsonResponse({ lines: ['opening the database', '<b>out of memory</b>'] }),
    );

    const log = await screen.findByTestId('undone-update-log');
    expect(log).toHaveTextContent('opening the database <b>out of memory</b>');
    expect(log.querySelector('b')).toBeNull();
    expect(screen.queryByTestId('settings-update-last-attempt')).toBeNull();
    expect(screen.getByTestId('settings-update-install')).toBeEnabled();
  });

  it.each([
    [4711, /\(process 4711\).*Stop that copy/],
    [undefined, /running on this computer, so its data.*Stop that copy/],
  ])(
    'names another copy that had the data, also beside an undone update: %s',
    async (process, text) => {
      showUndone({
        ...automatic,
        undone,
        lastAttempt: {
          at: '2026-12-17T03:10:00Z',
          outcome: 'failed',
          from: '0.45.1',
          to: '0.46.0',
          error: 'raw error',
          cause: 'in_use',
          process,
        },
      });
      const attempt = await screen.findByTestId('settings-update-last-attempt');
      expect(attempt).toHaveTextContent(text);
      expect(attempt).not.toHaveTextContent('raw error');
    },
  );

  it('says why the log lines could not be loaded', async () => {
    showUndone({ ...automatic, undone }, () =>
      jsonResponse({ code: 'internal', message: 'The lines could not be read.' }, 500),
    );
    expect(await screen.findByTestId('undone-update-log-error')).toHaveTextContent(
      'The lines could not be read.',
    );
  });

  it.each(['off', null] as const)(
    'says only what happened while nothing calls out (mode %s)',
    async (mode) => {
      showUndone(
        state({ settings: { mode, source: 'github' }, undone: { ...undone, held: false } }),
      );
      expect(await screen.findByTestId('undone-update-cause')).toBeInTheDocument();
      expect(screen.queryByTestId('undone-update-next')).toBeNull();
    },
  );
});

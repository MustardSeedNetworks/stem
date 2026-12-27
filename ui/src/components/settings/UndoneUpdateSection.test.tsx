/**
 * What Settings > Updates says about an update that was undone: why, what comes
 * next, and the last lines the release logged.
 */

import { render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../i18n';
import { useAuthStore } from '../../stores/auth-store';
import type { UpdateState } from '../../types/generated/update-state';
import { UPDATE_UNDONE_LOG_ENDPOINT } from './UndoneUpdateSection';
import { UPDATE_CHANGELOG_ENDPOINT } from './UpdateChangelog';
import { UPDATE_ENDPOINT, UpdateSection } from './UpdateSection';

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
    waiting: false,
    rollback: null,
    undone: null,
    pendingAction: null,
    runActive: false,
    waitingFor: null,
    ...overrides,
  };
}

beforeEach(async () => {
  await i18n.changeLanguage('en');
  useAuthStore.setState({ isAuthenticated: true });
});

afterEach(() => {
  vi.restoreAllMocks();
  useAuthStore.setState({ isAuthenticated: false });
});

describe('an undone update in Settings', () => {
  const undone = {
    version: '0.46.0',
    at: '2026-12-16T03:10:00Z',
    cause: 'failed',
    held: true,
  } as const;
  const automatic = {
    ...state(),
    settings: { mode: 'automatic', source: 'github' },
    availability: {
      checkedAt: '2026-12-16T12:00:00Z',
      running: '0.45.1',
      latest: '0.46.0',
      available: true,
      notesUrl: 'https://github.com/MustardSeedNetworks/stem/releases/tag/v0.46.0',
    },
  } as const;
  const showUndone = (
    shown: UpdateState,
    log: () => Response = () => jsonResponse({ lines: [] }),
  ): void => {
    const answers: Record<string, () => Response> = {
      [UPDATE_ENDPOINT]: () => jsonResponse(shown),
      [UPDATE_CHANGELOG_ENDPOINT]: () => jsonResponse({ target: '0.46.0', notes: [] }),
      [UPDATE_UNDONE_LOG_ENDPOINT]: log,
    };
    vi.spyOn(globalThis, 'fetch').mockImplementation(async (url) => {
      const answer = answers[String(url)];
      if (answer === undefined) {
        throw new Error(`unexpected request to ${String(url)}`);
      }
      return answer();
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

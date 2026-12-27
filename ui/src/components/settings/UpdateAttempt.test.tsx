/**
 * What Settings > Updates says about the last attempt: how it ended, why it
 * failed, and whether it waits or was cut off.
 */

import { render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../i18n';
import { useAuthStore } from '../../stores/auth-store';
import { jsonResponse, updateState } from '../../test/updateState';
import type { UpdateState } from '../../types/generated/update-state';
import { UPDATE_ENDPOINT, UpdateSection } from './UpdateSection';

/** Answers with this state, and refuses every other request. */
function daemon(overrides: Partial<UpdateState>): void {
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (url) => {
    if (url !== UPDATE_ENDPOINT) {
      throw new Error(`unexpected request to ${url}`);
    }
    return jsonResponse(updateState(overrides));
  });
}

beforeEach(async () => {
  await i18n.changeLanguage('en');
  useAuthStore.setState({ isAuthenticated: true });
});

afterEach(() => {
  vi.restoreAllMocks();
  useAuthStore.setState({ isAuthenticated: false });
});

describe('the last update attempt in Settings', () => {
  it('shows how the last attempt ended', async () => {
    daemon({
      lastAttempt: {
        at: '2026-12-16T03:10:00Z',
        outcome: 'rolled_back',
        from: '0.45.1',
        to: '0.46.0',
      },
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
      lastAttempt: { at: '2026-12-16T03:10:00Z', outcome, from: '0.45.1', to: '0.46.0' },
    });
    render(<UpdateSection />);

    expect(await screen.findByTestId('settings-update-last-attempt')).toHaveTextContent(text);
  });

  it('names an attempt that failed before it knew the release', async () => {
    const lastAttempt = {
      at: '2026-12-16T03:10:00Z',
      outcome: 'failed',
      from: '0.45.1',
      cause: 'failed',
      error: 'the release source did not answer',
    };
    daemon({ lastAttempt });
    render(<UpdateSection />);

    expect(await screen.findByTestId('settings-update-last-attempt')).toHaveTextContent(
      'the release source did not answer',
    );
  });

  it('says that an update waits and goes on by itself', async () => {
    const lastAttempt = {
      at: '2026-12-16T03:10:00Z',
      outcome: 'unsettled',
      from: '0.45.1',
      to: '0.46.0',
      error: 'another program is changing packages',
    };
    daemon({ lastAttempt, waiting: true });
    render(<UpdateSection />);

    const attempt = await screen.findByTestId('settings-update-last-attempt');
    expect(attempt).toHaveTextContent('The update to 0.46.0 is waiting and goes on by itself.');
    expect(attempt).toHaveTextContent('another program is changing packages');
    expect(attempt).not.toHaveTextContent('under way');
    expect(screen.queryByTestId('settings-update-cut-short')).toBeNull();
  });

  it('says that an update was cut off, and how to finish it', async () => {
    const lastAttempt = {
      at: '2026-12-16T03:10:00Z',
      outcome: 'unsettled',
      from: '0.45.1',
      to: '0.46.0',
    };
    daemon({ lastAttempt, cutShort: true });
    const { unmount } = render(<UpdateSection />);
    const notice = await screen.findByTestId('settings-update-cut-short');
    expect(notice).toHaveTextContent('The update to 0.46.0 did not finish');
    expect(notice).toHaveTextContent('sudo stem update');
    unmount();

    daemon({ lastAttempt });
    render(<UpdateSection />);
    await screen.findByTestId('settings-update-last-attempt');
    expect(screen.queryByTestId('settings-update-cut-short')).toBeNull();
  });
});

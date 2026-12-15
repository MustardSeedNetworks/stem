/**
 * RestartStem.test.tsx — Restart Stem trades the password for a step-up token,
 * sends the restart with it, and hands the screen to the restart wait. A wrong
 * password stays on the dialog, signed in, and is never retried.
 */

import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../i18n';
import { invalidateCsrfToken } from '../../lib/csrf';
import { STEP_UP_HEADER } from '../../lib/stepUp';
import { useAuthStore } from '../../stores/auth-store';
import { RestartStem } from './RestartStem';

const STARTED_AT = '2026-12-14T10:00:00.000000001Z';

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

let fetchMock: ReturnType<typeof vi.fn>;

function daemon(stepUp: () => Response): void {
  fetchMock.mockImplementation(async (url: string) => {
    switch (url) {
      case '/api/v1/auth/csrf-token':
        return jsonResponse({ token: 'csrf' });
      case '/__version':
        return jsonResponse({ version: '0.43.6', startedAt: STARTED_AT });
      case '/api/v1/auth/step-up':
        return stepUp();
      case '/api/v1/service/restart':
        return jsonResponse({ startedAt: STARTED_AT }, 202);
      default:
        return jsonResponse({});
    }
  });
}

function calls(url: string): RequestInit[] {
  return fetchMock.mock.calls.filter(([u]) => u === url).map(([, init]) => init as RequestInit);
}

async function confirmWith(password: string): Promise<void> {
  const user = userEvent.setup();
  await user.click(screen.getByTestId('restart-stem-open'));
  expect(screen.getByTestId('restart-stem-warning')).toHaveTextContent(/signed out/);
  await user.type(screen.getByTestId('restart-stem-password'), password);
  await user.click(screen.getByTestId('restart-stem-confirm'));
}

beforeEach(async () => {
  await i18n.changeLanguage('en');
  invalidateCsrfToken();
  useAuthStore.setState({ isAuthenticated: true, restartingSince: null });
  fetchMock = vi.fn();
  vi.spyOn(globalThis, 'fetch').mockImplementation(fetchMock as unknown as typeof fetch);
});

afterEach(() => {
  vi.restoreAllMocks();
  invalidateCsrfToken();
});

describe('RestartStem', () => {
  it('confirms with the password, sends the restart with its token, then waits', async () => {
    daemon(() => jsonResponse({ token: 'grant-1', expiresAt: '2026-12-14T10:05:00Z' }));
    render(<RestartStem />);

    await confirmWith('admin-password');

    await waitFor(() => expect(useAuthStore.getState().restartingSince).toBe(STARTED_AT));
    expect(JSON.parse(String(calls('/api/v1/auth/step-up')[0]?.body))).toEqual({
      password: 'admin-password',
    });
    const restart = calls('/api/v1/service/restart');
    expect(restart).toHaveLength(1);
    expect(new Headers(restart[0]?.headers).get(STEP_UP_HEADER)).toBe('grant-1');
    expect(screen.queryByTestId('restart-stem-dialog')).not.toBeInTheDocument();
  });

  it('a wrong password stays on the dialog, signed in, without a retry or a restart', async () => {
    daemon(() =>
      jsonResponse(
        { code: 'permission_denied', message: 'That password is not correct.', field: 'password' },
        403,
      ),
    );
    render(<RestartStem />);

    await confirmWith('wrong');

    expect(await screen.findByTestId('restart-stem-error')).toHaveTextContent(
      'That password is not correct.',
    );
    expect(calls('/api/v1/auth/step-up')).toHaveLength(1);
    expect(calls('/api/v1/service/restart')).toHaveLength(0);
    expect(screen.getByTestId('restart-stem-password')).toHaveValue('');
    expect(useAuthStore.getState()).toMatchObject({ isAuthenticated: true, restartingSince: null });
  });

  it('the confirm button needs a password', async () => {
    render(<RestartStem />);
    await userEvent.setup().click(screen.getByTestId('restart-stem-open'));
    expect(screen.getByTestId('restart-stem-confirm')).toBeDisabled();
  });

  it('Cancel closes the dialog and forgets the password', async () => {
    daemon(() => jsonResponse({}));
    const user = userEvent.setup();
    render(<RestartStem />);
    await user.click(screen.getByTestId('restart-stem-open'));
    await user.type(screen.getByTestId('restart-stem-password'), 'secret');
    await user.click(screen.getByRole('button', { name: 'Cancel' }));
    await waitFor(() => expect(screen.queryByTestId('restart-stem-dialog')).toBeNull());
    await user.click(screen.getByTestId('restart-stem-open'));
    expect(screen.getByTestId('restart-stem-password')).toHaveValue('');
    expect(calls('/api/v1/auth/step-up')).toHaveLength(0);
  });

  it('Enter in the password field confirms', async () => {
    daemon(() => jsonResponse({ token: 't', expiresAt: '2026-12-14T10:05:00Z' }));
    const user = userEvent.setup();
    render(<RestartStem />);
    await user.click(screen.getByTestId('restart-stem-open'));
    await user.type(screen.getByTestId('restart-stem-password'), 'secret{Enter}');
    await waitFor(() => expect(calls('/api/v1/service/restart')).toHaveLength(1));
  });
});

/**
 * RestartProgress.test.tsx — the restart screen waits for /__version to
 * answer with a different startedAt, then sends the operator to sign in with
 * a notice that says why.
 */

import { render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../i18n';
import { useAuthStore } from '../../stores/auth-store';
import { SignInGate } from './SignInGate';

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

beforeEach(async () => {
  await i18n.changeLanguage('en');
});

afterEach(() => {
  vi.restoreAllMocks();
  useAuthStore.setState({ restartingSince: null });
});

describe('restart screen', () => {
  it('waits out the old daemon and a refused connection, then asks for sign-in', async () => {
    const answers: Array<() => Promise<Response>> = [
      () => Promise.resolve(jsonResponse({ startedAt: 'old' })),
      () => Promise.reject(new TypeError('connection refused')),
      () => Promise.resolve(jsonResponse({ startedAt: 'new' })),
    ];
    let probes = 0;
    vi.spyOn(globalThis, 'fetch').mockImplementation((input) => {
      const answer = answers[Math.min(probes, answers.length - 1)];
      if (String(input) === '/__version' && answer !== undefined) {
        probes += 1;
        return answer();
      }
      // Once the screen hands over, the gate probes: setup is done and the session is gone.
      return Promise.resolve(
        String(input) === '/api/v1/setup/status'
          ? jsonResponse({ needsSetup: false })
          : new Response('expired', { status: 401 }),
      );
    });
    vi.useFakeTimers({ shouldAdvanceTime: true });
    useAuthStore.setState({ isAuthenticated: true, restartingSince: 'old' });

    render(
      <SignInGate>
        <div />
      </SignInGate>,
    );
    expect(screen.getByTestId('restart-progress-status')).toHaveTextContent('Stem is restarting');

    await waitFor(() => expect(useAuthStore.getState().restartingSince).toBeNull(), {
      timeout: 10_000,
    });
    vi.useRealTimers();
    expect(useAuthStore.getState()).toMatchObject({
      isAuthenticated: false,
      loginNotice: 'Stem restarted. Sign in again.',
    });
  }, 15_000);
});

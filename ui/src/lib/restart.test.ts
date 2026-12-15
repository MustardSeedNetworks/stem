/**
 * restart.test.ts — the step-up exchange and the restart request against
 * authFetch: a refused step-up is never retried, an unreadable grant or a
 * daemon without startedAt is refused before anything restarts, and the
 * connection closing under an accepted restart counts as the restart.
 */

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../i18n';
import { useAuthStore } from '../stores/auth-store';
import { ApiFailure } from './apiError';
import { invalidateCsrfToken } from './csrf';
import { restartStem } from './restart';
import { stepUpHeaders } from './stepUp';

const STARTED_AT = '2026-12-14T10:00:00.000000001Z';
const GRANT = { token: 'grant-1', expiresAt: '2026-12-14T10:05:00Z' };

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

type Answer = () => Response | Promise<Response>;

let sent: string[];

function daemon(answers: Partial<Record<string, Answer>>): void {
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
    const url = String(input);
    if (url === '/api/v1/auth/csrf-token') {
      return jsonResponse({ token: 'csrf' });
    }
    sent.push(url);
    const answer = answers[url];
    return answer === undefined ? jsonResponse({}) : answer();
  });
}

async function failure(promise: Promise<unknown>): Promise<ApiFailure> {
  const err = await promise.then(
    () => null,
    (e: unknown) => e,
  );
  expect(err).toBeInstanceOf(ApiFailure);
  return err as ApiFailure;
}

beforeEach(async () => {
  await i18n.changeLanguage('en');
  invalidateCsrfToken();
  useAuthStore.setState({ isAuthenticated: true });
  sent = [];
});

afterEach(() => {
  vi.restoreAllMocks();
  invalidateCsrfToken();
});

describe('stepUpHeaders', () => {
  it.each([
    ['a wrong password', 'password'],
    ['a missing step-up token', 'X-Stem-Step-Up'],
  ])('a 403 naming a field (%s) is not retried', async (_case, field) => {
    // A retried step-up would count a second wrong password toward the lock,
    // and a retried guarded action would present a token already spent.
    daemon({
      '/api/v1/auth/step-up': () =>
        jsonResponse({ code: 'permission_denied', message: 'no', field }, 403),
    });
    expect((await failure(stepUpHeaders('wrong'))).error.field).toBe(field);
    expect(sent).toEqual(['/api/v1/auth/step-up']);
    expect(useAuthStore.getState().isAuthenticated).toBe(true);
  });

  it('refuses a grant it cannot read', async () => {
    daemon({ '/api/v1/auth/step-up': () => jsonResponse({ token: 42 }) });
    expect((await failure(stepUpHeaders('secret'))).error.message).toBe(
      i18n.t('errors:stepUp.unreadable'),
    );
  });
});

describe('restartStem', () => {
  it('refuses before the step-up when /__version has no startedAt', async () => {
    daemon({ '/__version': () => jsonResponse({ version: '0.43.6' }) });
    expect((await failure(restartStem('secret'))).error.message).toBe(
      i18n.t('errors:stepUp.noStartedAt'),
    );
    expect(sent).toEqual(['/__version']);
  });

  it('returns the startedAt it read when the restart is accepted', async () => {
    daemon({
      '/__version': () => jsonResponse({ startedAt: STARTED_AT }),
      '/api/v1/auth/step-up': () => jsonResponse(GRANT),
      '/api/v1/service/restart': () => jsonResponse({ startedAt: STARTED_AT }, 202),
    });
    await expect(restartStem('secret')).resolves.toBe(STARTED_AT);
  });

  it('counts the connection closing under the restart as the restart', async () => {
    daemon({
      '/__version': () => jsonResponse({ startedAt: STARTED_AT }),
      '/api/v1/auth/step-up': () => jsonResponse(GRANT),
      '/api/v1/service/restart': () => Promise.reject(new TypeError('Failed to fetch')),
    });
    await expect(restartStem('secret')).resolves.toBe(STARTED_AT);
  });

  it('passes on any other failure of the restart request', async () => {
    daemon({
      '/__version': () => jsonResponse({ startedAt: STARTED_AT }),
      '/api/v1/auth/step-up': () => jsonResponse(GRANT),
      '/api/v1/service/restart': () => Promise.reject(new DOMException('aborted', 'AbortError')),
    });
    await expect(restartStem('secret')).rejects.toThrow('aborted');
  });
});

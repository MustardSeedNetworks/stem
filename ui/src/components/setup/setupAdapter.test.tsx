/**
 * setupAdapter.test.tsx — the second-factor half of Stem's setup adapter: it
 * reaches the daemon's enrolment endpoints and rejects with the plain
 * ApiError the wizard shows, never the helpers' thrown ApiFailure.
 */

import type { SetupAdapter } from '@mustardseednetworks/auth-ui/setup';
import { render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../i18n';
import { invalidateCsrfToken } from '../../lib/csrf';
import { useAuthStore } from '../../stores/auth-store';
import { createSetupAdapter } from './setupAdapter';

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

let fetchMock: ReturnType<typeof vi.fn>;

function urlsCalled(): string[] {
  return fetchMock.mock.calls.map(([url]) => String(url));
}

function requestsTo(url: string): RequestInit[] {
  return fetchMock.mock.calls
    .filter(([called]) => String(called) === url)
    .map(([, init]) => (init ?? {}) as RequestInit);
}

function requestTo(url: string): RequestInit | undefined {
  return requestsTo(url)[0];
}

function headerOf(init: RequestInit | undefined, name: string): string | null {
  return new Headers(init?.headers).get(name);
}

function adapter(): SetupAdapter {
  return createSetupAdapter({
    t: i18n.getFixedT('en', ['setup', 'security']),
    signIn: vi.fn(),
    productSteps: [],
    onAlreadySetUp: vi.fn(),
    onComplete: vi.fn(),
  });
}

beforeEach(() => {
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

describe('createSetupAdapter', () => {
  it('enrols TOTP and draws the QR code the daemon made for it', async () => {
    fetchMock.mockImplementation(async (url: string) => {
      switch (url) {
        case '/api/v1/auth/csrf-token':
          return jsonResponse({ token: 'csrf' });
        case '/api/v1/auth/step-up':
          return jsonResponse({ token: 'step-up-1', expiresAt: '2026-12-21T00:05:00Z' });
        case '/api/v1/auth/totp/setup':
          return jsonResponse({
            secret: 'JBSWY3DP',
            provisioningUri: 'otpauth://totp/stem:admin?secret=JBSWY3DP',
            qrCodePngBase64: 'iVBORw0KGgo=',
          });
        default:
          return jsonResponse({ success: true, totpEnabled: true });
      }
    });
    const totp = adapter().totp;

    const enrolment = await totp?.begin('hunter2-password', new AbortController().signal);
    expect(enrolment).toEqual({
      secret: 'JBSWY3DP',
      uri: 'otpauth://totp/stem:admin?secret=JBSWY3DP',
    });
    expect(requestTo('/api/v1/auth/step-up')?.body).toBe(
      JSON.stringify({ password: 'hunter2-password' }),
    );
    expect(requestsTo('/api/v1/auth/totp/setup')).toHaveLength(1);
    expect(urlsCalled().indexOf('/api/v1/auth/step-up')).toBeLessThan(
      urlsCalled().indexOf('/api/v1/auth/totp/setup'),
    );
    expect(headerOf(requestTo('/api/v1/auth/totp/setup'), 'X-Stem-Step-Up')).toBe('step-up-1');
    render(<div>{totp?.renderQr?.('otpauth://totp/stem:admin?secret=JBSWY3DP')}</div>);
    expect(screen.getByTestId('totp-qr')).toHaveAttribute(
      'src',
      'data:image/png;base64,iVBORw0KGgo=',
    );
    expect(totp?.renderQr?.('otpauth://totp/other')).toBeNull();
    await expect(totp?.confirm('123456', new AbortController().signal)).resolves.toBeUndefined();
  });

  it('rejects a refused TOTP code with the daemon reason as a plain error', async () => {
    fetchMock.mockImplementation(async (url: string) =>
      url === '/api/v1/auth/csrf-token'
        ? jsonResponse({ token: 'csrf' })
        : jsonResponse(
            { code: 'invalid_input', message: 'That code is not valid.', requestId: 'r1' },
            400,
          ),
    );

    const rejection = await adapter()
      .totp?.confirm('000000', new AbortController().signal)
      .catch((thrown: unknown) => thrown);

    expect(rejection).not.toBeInstanceOf(Error);
    expect(rejection).toMatchObject({ code: 'invalid_input', message: 'That code is not valid.' });
  });

  it('asks the daemon for passkey options and sends the credential back', async () => {
    const publicKey = { challenge: 'abc', rp: { name: 'Stem' } };
    fetchMock.mockImplementation(async (url: string) => {
      switch (url) {
        case '/api/v1/auth/csrf-token':
          return jsonResponse({ token: 'csrf' });
        case '/api/v1/auth/step-up':
          return jsonResponse({ token: 'step-up-2', expiresAt: '2026-12-21T00:05:00Z' });
        case '/api/v1/auth/webauthn/register/begin':
          return jsonResponse({ publicKey });
        default:
          return jsonResponse({ success: true });
      }
    });
    const passkey = adapter().passkey;

    await expect(passkey?.begin('hunter2-password', new AbortController().signal)).resolves.toEqual(
      publicKey,
    );
    expect(requestTo('/api/v1/auth/step-up')?.body).toBe(
      JSON.stringify({ password: 'hunter2-password' }),
    );
    expect(headerOf(requestTo('/api/v1/auth/webauthn/register/begin'), 'X-Stem-Step-Up')).toBe(
      'step-up-2',
    );
    await passkey?.finish(
      { id: 'cred' } as unknown as RegistrationResponseJSON,
      new AbortController().signal,
    );
    const finish = requestTo('/api/v1/auth/webauthn/register/finish');
    expect(JSON.parse(String(finish?.body))).toEqual({
      name: expect.any(String),
      credential: { id: 'cred' },
    });
  });
});

/**
 * LicenseSection.request.test.tsx — the panel's requests match the daemon.
 *
 * #1247: all three calls were wrong at once — `/api/license*` without `/v1`
 * (the SPA handler answers those with index.html and HTTP 200, so nothing
 * 404s), no `X-Csrf-Token` on the two POSTs (403 from the CSRF manager), and
 * `{key}` where `LicenseActivateRequest` declares `licenseKey` and
 * `decodeJSONStrict` refuses unknown fields (400). Activation could not
 * succeed from the UI, and every failure surfaced as "connection failed".
 *
 * The suite that existed mocked `fetch` wholesale and asserted only rendered
 * copy, which is why three independent breaks shipped together. These assert
 * the wire: exact URL, the CSRF header, and the request body against the Go
 * type — the `check-request-fields.sh` idea applied to the browser side.
 */

import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { LicenseProvider } from '../contexts/LicenseContext';
import i18n from '../i18n';
import { invalidateCsrfToken } from '../lib/csrf';
import { useAuthStore } from '../stores/auth-store';
import { LicenseSection } from './LicenseSection';

function renderSection(): void {
  render(
    <LicenseProvider>
      <LicenseSection />
    </LicenseProvider>,
  );
}

const CSRF_ENDPOINT = '/api/v1/auth/csrf-token';
const CSRF_TOKEN = 'test-csrf-token';
const STATUS_ENDPOINT = '/api/v1/license';
const ACTIVATE_ENDPOINT = '/api/v1/license/activate';
const TRIAL_ENDPOINT = '/api/v1/license/trial';

const KEY = 'MSN1.eyJ2IjoxfQ.c2ln';

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

/** An unlicensed daemon: the panel shows the activation form and trial button. */
const UNLICENSED = {
  activated: false,
  isTrialMode: false,
  tier: 0,
  tierName: '',
  daysRemaining: 0,
  features: [],
  deviceHash: 'abc123',
  trialAvailable: true,
  message: 'No license. Start a trial or enter a license key.',
};

let fetchMock: ReturnType<typeof vi.fn>;

/**
 * Routes by URL rather than answering everything with one body: the POSTs are
 * preceded by a CSRF token fetch, and a mock that returns the license payload
 * for that call makes `getCsrfToken` throw — which the component would then
 * report as a network error, hiding whatever the test meant to check.
 */
function respondWith(post: Response): void {
  fetchMock.mockImplementation(async (url: string) => {
    if (url === CSRF_ENDPOINT) {
      return jsonResponse({ token: CSRF_TOKEN });
    }
    if (url === STATUS_ENDPOINT) {
      return jsonResponse(UNLICENSED);
    }
    return post;
  });
}

/** The arguments of the request to `url`, whichever call index it landed on. */
function callTo(url: string): [string, RequestInit] {
  const call = fetchMock.mock.calls.find(([called]) => called === url);
  if (call === undefined) {
    throw new Error(
      `no request to ${url}; saw ${JSON.stringify(fetchMock.mock.calls.map(([u]) => u))}`,
    );
  }
  return call as [string, RequestInit];
}

async function typeKeyAndActivate(): Promise<void> {
  await userEvent.type(screen.getByPlaceholderText('MSN1.<payload>.<signature>'), KEY);
  const buttons = screen.getAllByRole('button', { name: /Activate License/ });
  const activate = buttons[buttons.length - 1];
  if (activate === undefined) {
    throw new Error('activate button not rendered');
  }
  await userEvent.click(activate);
}

beforeEach(async () => {
  await i18n.changeLanguage('en');
  invalidateCsrfToken();
  useAuthStore.setState({ isAuthenticated: true });
  fetchMock = vi.fn();
  vi.spyOn(globalThis, 'fetch').mockImplementation(fetchMock as unknown as typeof fetch);
  respondWith(jsonResponse({ success: true, message: 'Licensed: Professional' }));
});

afterEach(() => {
  vi.restoreAllMocks();
  invalidateCsrfToken();
  useAuthStore.setState({ isAuthenticated: false });
});

describe('LicenseSection — requests the daemon actually serves', () => {
  it('reads status from the versioned route', async () => {
    renderSection();

    await waitFor(() => {
      expect(callTo(STATUS_ENDPOINT)).toBeDefined();
    });
  });

  it('activates with the versioned route, the CSRF header and {licenseKey}', async () => {
    renderSection();
    await screen.findByPlaceholderText('MSN1.<payload>.<signature>');

    await typeKeyAndActivate();

    await waitFor(() => {
      expect(callTo(ACTIVATE_ENDPOINT)).toBeDefined();
    });
    const [, init] = callTo(ACTIVATE_ENDPOINT);
    expect(init.method).toBe('POST');
    expect(new Headers(init.headers).get('X-Csrf-Token')).toBe(CSRF_TOKEN);
    expect(JSON.parse(String(init.body))).toEqual({ licenseKey: KEY });
  });

  it('starts a trial with the versioned route and the CSRF header', async () => {
    respondWith(jsonResponse({ success: true, message: 'Trial started', isTrialMode: true }));
    renderSection();
    const trial = await screen.findByRole('button', { name: /Start 14-Day Trial/ });

    await userEvent.click(trial);

    await waitFor(() => {
      expect(callTo(TRIAL_ENDPOINT)).toBeDefined();
    });
    const [, init] = callTo(TRIAL_ENDPOINT);
    expect(init.method).toBe('POST');
    expect(new Headers(init.headers).get('X-Csrf-Token')).toBe(CSRF_TOKEN);
  });

  it('says in Spanish that a license or a trial is active', async () => {
    await i18n.changeLanguage('es');
    respondWith(
      jsonResponse({ success: true, message: 'License activated successfully! Tier: 2' }),
    );
    renderSection();
    await userEvent.type(await screen.findByPlaceholderText('MSN1.<payload>.<signature>'), KEY);
    await userEvent.click(screen.getByRole('button', { name: /Activar/ }));
    expect(await screen.findByText('La licencia está activa.')).toBeInTheDocument();

    respondWith(jsonResponse({ success: true, message: 'Trial started!', isTrialMode: true }));
    await userEvent.click(screen.getByRole('button', { name: /Iniciar Prueba/ }));
    expect(await screen.findByText('La prueba está activa.')).toBeInTheDocument();
    expect(screen.queryByText(/started|activated/)).toBeNull();
  });

  it('shows the daemon rejection, not "connection failed", on a 400', async () => {
    respondWith(
      jsonResponse(
        { error: 'Bad Request', code: 'INVALID_REQUEST', message: 'Invalid license key format' },
        400,
      ),
    );
    renderSection();
    await screen.findByPlaceholderText('MSN1.<payload>.<signature>');

    await typeKeyAndActivate();

    await waitFor(() => {
      expect(screen.getByText('Invalid license key format')).toBeInTheDocument();
    });
  });

  it('shows the message, next step and request id of a 400 failure body', async () => {
    respondWith(
      jsonResponse(
        {
          code: 'invalid_input',
          message: 'That license key is not valid.',
          hint: 'Copy the whole key from the purchase email, including the MSN1 prefix.',
          field: 'licenseKey',
          requestId: 'req-lic-1',
        },
        400,
      ),
    );
    renderSection();
    await screen.findByPlaceholderText('MSN1.<payload>.<signature>');

    await typeKeyAndActivate();

    expect(await screen.findByTestId('action-error')).toHaveTextContent(
      'That license key is not valid.',
    );
    expect(screen.getByTestId('action-error-hint')).toHaveTextContent('purchase email');
    expect(screen.getByTestId('action-error-request-id')).toHaveTextContent('req-lic-1');
  });

  it('keeps the refusal until the key is edited', async () => {
    respondWith(
      jsonResponse(
        {
          code: 'invalid_input',
          message: 'This license has expired.',
          field: 'licenseKey',
          requestId: 'r',
        },
        400,
      ),
    );
    renderSection();
    await screen.findByPlaceholderText('MSN1.<payload>.<signature>');
    await typeKeyAndActivate();
    expect(await screen.findByTestId('action-error')).toBeInTheDocument();

    await userEvent.type(screen.getByPlaceholderText('MSN1.<payload>.<signature>'), 'x');

    await waitFor(() => expect(screen.queryByTestId('action-error')).toBeNull());
  });

  it('shows why a trial could not start', async () => {
    respondWith(
      jsonResponse(
        {
          code: 'conflict',
          message: 'A trial was already used on this device.',
          hint: 'Activate a license key instead.',
        },
        409,
      ),
    );
    renderSection();
    const trial = await screen.findByRole('button', { name: /14-day/i });

    await userEvent.click(trial);

    expect(await screen.findByTestId('action-error')).toHaveTextContent('already used');
    expect(screen.getByTestId('action-error-hint')).toHaveTextContent('Activate a license key');
  });

  it('says a refusal with a known reason in Spanish', async () => {
    await i18n.changeLanguage('es');
    respondWith(
      jsonResponse(
        {
          code: 'invalid_input',
          message: 'This license key is no longer valid.',
          hint: 'Contact Mustard Seed Networks for a new key, then enter it here.',
          field: 'licenseKey',
          requestId: 'req-lic-2',
          reason: 'withdrawn',
        },
        400,
      ),
    );
    renderSection();
    await userEvent.type(await screen.findByPlaceholderText('MSN1.<payload>.<signature>'), KEY);
    await userEvent.click(screen.getByRole('button', { name: /Activar/ }));

    expect(await screen.findByTestId('action-error')).toHaveTextContent('ya no es válida');
    expect(screen.getByTestId('action-error-hint')).toHaveTextContent('obtener una clave nueva');
    expect(screen.getByTestId('action-error-request-id')).toHaveTextContent('req-lic-2');
  });

  it('shows the new license although the disk reported an error', async () => {
    await i18n.changeLanguage('es');
    renderSection();
    await userEvent.type(await screen.findByPlaceholderText('MSN1.<payload>.<signature>'), KEY);
    const saved = { ...UNLICENSED, activated: true, saved: true, tier: 2, trialAvailable: false };
    fetchMock.mockImplementation(async (url: string) => {
      if (url === CSRF_ENDPOINT) {
        return jsonResponse({ token: CSRF_TOKEN });
      }
      return url === STATUS_ENDPOINT
        ? jsonResponse(saved)
        : jsonResponse({ code: 'internal', message: 'x', reason: 'saved_with_error' }, 500);
    });
    await userEvent.click(screen.getByRole('button', { name: /Activar/ }));

    expect(await screen.findByTestId('action-error')).toHaveTextContent('La licencia se guardó');
    expect((await screen.findAllByText('Professional')).length).toBeGreaterThan(0);
  });

  it.each([
    ['en', 'Activate', 'The license expired on Dec 23, 2026'],
    ['es', 'Activar', 'La licencia venció el 23 dic 2026'],
  ])('says in %s when a refused key ended', async (language, button, text) => {
    await i18n.changeLanguage(language);
    respondWith(
      jsonResponse(
        {
          code: 'invalid_input',
          message: 'The license expired on 2026-12-23 (UTC).',
          reason: 'expired',
          expiresAt: '2026-12-23T12:00:00Z',
        },
        400,
      ),
    );
    renderSection();
    await userEvent.type(await screen.findByPlaceholderText('MSN1.<payload>.<signature>'), KEY);
    await userEvent.click(screen.getByRole('button', { name: new RegExp(button) }));

    expect(await screen.findByTestId('action-error')).toHaveTextContent(text);
  });

  it('says in Spanish why the saved license is not in force', async () => {
    await i18n.changeLanguage('es');
    fetchMock.mockImplementation(async () =>
      jsonResponse({
        ...UNLICENSED,
        trialAvailable: false,
        message: 'This license key is no longer valid.',
        hint: 'Contact Mustard Seed Networks for a new key, then enter it here.',
        reason: 'withdrawn',
      }),
    );
    renderSection();

    expect(await screen.findByTestId('license-problem')).toHaveTextContent('ya no es válida');
  });

  it('says why the license status could not be read', async () => {
    fetchMock.mockImplementation(async (url: string) =>
      url === CSRF_ENDPOINT
        ? jsonResponse({ token: CSRF_TOKEN })
        : jsonResponse(
            {
              code: 'internal',
              message: 'The license store is unreadable.',
              hint: 'See `stem logs`.',
            },
            500,
          ),
    );
    renderSection();

    expect(await screen.findByTestId('license-load-error')).toHaveTextContent(
      'The license store is unreadable.',
    );
  });

  it('does not read an HTML page as license information', async () => {
    // The shared status logs the same bad answer; the suite fails on console output.
    vi.spyOn(console, 'warn').mockImplementation(() => undefined);
    fetchMock.mockImplementation(
      async () => new Response('<html></html>', { headers: { 'Content-Type': 'text/html' } }),
    );
    renderSection();

    expect(await screen.findByTestId('license-load-error')).toHaveTextContent(
      'not with license information',
    );
  });
});

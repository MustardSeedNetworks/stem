/**
 * LicenseSection.i18n.test.tsx — the licence panel renders real locale copy.
 *
 * #759: wrecking every EN locale file failed only 19 of 206 tests, because the
 * suite asserts on testids and on English hardcoded in components. These assert
 * visible strings in both locales against the real `internal/i18n/locales`
 * JSON, so a key that goes missing or ships untranslated fails here.
 *
 * The error paths are covered too: five of this component's user-visible
 * messages were English string literals passed to setError, which the
 * hardcoded-text detector cannot see — it reads JSX text nodes, not arguments.
 */
import { render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { LicenseProvider } from '../contexts/LicenseContext';
import i18n from '../i18n';
import { invalidateCsrfToken } from '../lib/csrf';
import { useAuthStore } from '../stores/auth-store';
import { browserInDenver } from '../test/browserInDenver';
import { LicenseSection } from './LicenseSection';

function renderSection(): void {
  render(
    <LicenseProvider>
      <LicenseSection />
    </LicenseProvider>,
  );
}

/**
 * Answers the license route with `body` and the CSRF route with a token.
 *
 * Routing by URL is not tidiness: the panel's POSTs go through `authFetch`,
 * which fetches `/api/v1/auth/csrf-token` first, and a mock that hands the
 * license payload to that call makes `getCsrfToken` throw — every assertion
 * below would then be reading the network-error copy (#1247).
 */
function stubLicense(body: unknown, ok = true) {
  vi.spyOn(globalThis, 'fetch').mockImplementation((async (url: string) => ({
    ok: url === CSRF_ENDPOINT ? true : ok,
    status: url === CSRF_ENDPOINT || ok ? 200 : 500,
    headers: new Headers({ 'Content-Type': 'application/json' }),
    json: async () => (url === CSRF_ENDPOINT ? { token: 'test-csrf-token' } : body),
  })) as unknown as typeof fetch);
}

const CSRF_ENDPOINT = '/api/v1/auth/csrf-token';

beforeEach(() => {
  invalidateCsrfToken();
  // The panel only renders behind a session, and `authFetch` refuses to send
  // anything without one.
  useAuthStore.setState({ isAuthenticated: true });
  stubLicense({ activated: false, tier: 'free', deviceId: 'dev-1', features: [] });
});

afterEach(async () => {
  vi.restoreAllMocks();
  invalidateCsrfToken();
  useAuthStore.setState({ isAuthenticated: false });
  await i18n.changeLanguage('en');
});

describe('LicenseSection — real locale copy', () => {
  it('renders the English panel, title included', async () => {
    await i18n.changeLanguage('en');
    renderSection();

    // 'Activate License' is both the form heading and the button label.
    await waitFor(() => {
      expect(screen.getAllByText('Activate License').length).toBeGreaterThan(0);
    });
    expect(screen.getByText('License')).toBeInTheDocument();
  });

  it('renders Spanish under es, with no English left behind', async () => {
    await i18n.changeLanguage('es');
    renderSection();

    await waitFor(() => {
      expect(screen.getAllByText('Activar Licencia').length).toBeGreaterThan(0);
    });
    expect(screen.getByText('Licencia')).toBeInTheDocument();
    expect(screen.queryByText('Activate License')).toBeNull();
    expect(screen.queryByText('License')).toBeNull();
  });

  it('localizes an active trial: badge, tier label and remaining days (#1498)', async () => {
    stubLicense({
      activated: true,
      isTrialMode: true,
      tier: 2,
      daysRemaining: 9,
      deviceHash: 'abcdef0123456789',
      features: [],
    });
    await i18n.changeLanguage('es');
    renderSection();

    expect(await screen.findByText('Prueba activa')).toBeInTheDocument();
    expect(screen.getByText('Nivel')).toBeInTheDocument();
    expect(screen.getByText('9 días')).toBeInTheDocument();
    for (const english of ['Trial Active', 'Tier', '9 days']) {
      expect(screen.queryByText(english)).toBeNull();
    }
  });

  it('names the features in the language of the page', async () => {
    stubLicense({
      activated: true,
      isTrialMode: false,
      tier: 2,
      deviceHash: 'abcdef0123456789',
      features: ['api_tokens', 'reports', 'rfc2544', 'trafficgen'],
    });
    await i18n.changeLanguage('es');
    renderSection();

    for (const name of ['Tokens de API', 'Informes PDF', 'RFC 2544', 'Generador de tráfico']) {
      expect(await screen.findByText(name)).toBeInTheDocument();
    }
    expect(screen.queryByText('api_tokens')).toBeNull();
  });

  it("counts a trial's last day as less than a day, not as ended", async () => {
    stubLicense({
      activated: true,
      isTrialMode: true,
      tier: 2,
      daysRemaining: 1,
      deviceHash: 'abcdef0123456789',
      features: [],
    });
    renderSection();

    expect(await screen.findByText('Trial Active')).toBeInTheDocument();
    expect(screen.getByText('less than a day')).toBeInTheDocument();
  });

  it('says why a saved license is not used', async () => {
    stubLicense({
      activated: false,
      isTrialMode: false,
      tier: 0,
      trialAvailable: false,
      daysRemaining: 0,
      deviceHash: 'abcdef0123456789',
      features: ['reflector'],
      saved: true,
      reason: 'wrong_device',
      message: 'unused',
      hint: 'unused',
    });
    await i18n.changeLanguage('es');
    renderSection();

    expect(await screen.findByText('No está en vigor')).toBeInTheDocument();
    const problem = screen.getByTestId('license-problem');
    expect(problem).toHaveTextContent('no se puede abrir en este dispositivo.');
    expect(problem).toHaveTextContent(
      'Escriba su clave de licencia actual en Configuración > Licencia.',
    );
    expect(problem).not.toHaveTextContent('unused');
  });

  it.each([
    ['trial_ended', 'Prueba terminada', 'Su prueba ha terminado'],
    ['trial_start', 'No está en vigor', 'no tiene una fecha de inicio válida'],
  ])('says what is wrong with a trial: %s', async (reason, badge, text) => {
    stubLicense({
      activated: false,
      isTrialMode: true,
      tier: 2,
      trialAvailable: false,
      daysRemaining: 0,
      deviceHash: '',
      features: ['reflector'],
      saved: true,
      reason,
    });
    await i18n.changeLanguage('es');
    renderSection();

    expect(await screen.findByText(badge)).toBeInTheDocument();
    expect(screen.getByTestId('license-problem')).toHaveTextContent(text);
    expect(screen.queryByRole('button', { name: /Prueba/ })).toBeNull();
  });

  it('sets the commands of a hint in the code font', async () => {
    stubLicense({
      activated: false,
      isTrialMode: false,
      tier: 0,
      trialAvailable: false,
      daysRemaining: 0,
      deviceHash: '',
      features: ['reflector'],
      reason: 'no_machine_id',
      message: 'unused',
      hint: 'unused',
    });
    renderSection();

    const problem = await screen.findByTestId('license-problem');
    const commands = [...problem.querySelectorAll('code')].map((code) => code.textContent);
    expect(commands).toEqual([
      'systemd-machine-id-setup',
      'dbus-uuidgen --ensure=/etc/machine-id',
      'systemd-id128 new',
    ]);
    expect(problem).not.toHaveTextContent('`');
  });

  it('localizes a paid licence: badge and expiry label', async () => {
    browserInDenver();
    stubLicense({
      activated: true,
      isTrialMode: false,
      tier: 2,
      daysRemaining: 0,
      term: 'active',
      expiresAt: '2027-01-15T00:00:00Z',
      deviceHash: 'abcdef0123456789',
      features: [],
    });
    await i18n.changeLanguage('es');
    renderSection();

    expect(await screen.findByText('Con licencia')).toBeInTheDocument();
    expect(screen.getByText('Expira')).toBeInTheDocument();
    expect(screen.getByText('14 ene 2027, 17:00')).toBeInTheDocument();
    expect(screen.queryByText('Licensed')).toBeNull();
    expect(screen.queryByText('Expires')).toBeNull();
  });

  it('shows an expired key with its date and how to renew, and no trial', async () => {
    browserInDenver();
    stubLicense({
      activated: false,
      isTrialMode: false,
      tier: 2,
      tierName: 'Professional',
      term: 'expired',
      trialAvailable: false,
      daysRemaining: 0,
      licenseKey: '…abcd',
      expiresAt: '2027-01-15T12:00:00Z',
      deviceHash: 'abcdef0123456789',
      features: ['reflector'],
    });
    renderSection();

    expect(await screen.findByText('Expired')).toBeInTheDocument();
    const term = screen.getByTestId('license-term');
    expect(term).toHaveTextContent('Your license expired on Jan 15, 2027, 5:00 AM');
    expect(term).toHaveTextContent('but a PDF report of them needs a license.');
    expect(term).toHaveTextContent('To renew, contact Mustard Seed Networks');
    expect(screen.getByText('Activate License')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /trial/i })).toBeNull();
    expect(screen.queryByText('rfc2544')).toBeNull();
  });

  it('says a license without an end never expires', async () => {
    stubLicense({
      activated: true,
      isTrialMode: false,
      tier: 2,
      term: 'active',
      trialAvailable: false,
      daysRemaining: 0,
      deviceHash: 'abcdef0123456789',
      features: [],
    });
    renderSection();

    expect(await screen.findByText('Never')).toBeInTheDocument();
    expect(screen.queryByText('Activate License')).toBeNull();
  });
});

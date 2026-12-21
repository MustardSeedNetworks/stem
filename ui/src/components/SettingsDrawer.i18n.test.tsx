/**
 * SettingsDrawer.i18n.test.tsx — the settings drawer renders real locale copy.
 *
 * #759: wrecking every EN locale file failed only 19 of 206 tests. The drawer
 * is the product's main configuration surface and had no copy assertions, so
 * its title, tabs and close control could all regress silently. The tab list
 * is asserted whole and in order — General, License & updates, Account,
 * Daemon — so a tab that comes back (Tests) or goes missing fails here.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { AppContext, type AppContextValue } from '../contexts/AppContext';
import { ROLE_STORAGE_KEY, RoleProvider } from '../contexts/RoleContext';
import i18n from '../i18n';
import { useAuthStore } from '../stores/auth-store';
import { initialStats } from '../types/api';
import { SettingsDrawer } from './SettingsDrawer';
import { ToastProvider } from './ui/Toast';

vi.mock('@mustardseednetworks/auth-ui/signin', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@mustardseednetworks/auth-ui/signin')>()),
  useAuthGate: () => ({ recheck: vi.fn() }),
}));

const appContext = {
  stats: { ...initialStats, uptime: 3661 },
  interfaces: [],
  onRefresh: () => undefined,
} as unknown as AppContextValue;

function renderDrawer() {
  return render(
    <AppContext.Provider value={appContext}>
      <RoleProvider>
        <ToastProvider>
          <SettingsDrawer isOpen={true} onClose={() => {}} />
        </ToastProvider>
      </RoleProvider>
    </AppContext.Provider>,
  );
}

function tabNames(): string[] {
  return screen.getAllByRole('tab').map((tab) => tab.textContent ?? '');
}

beforeEach(() => {
  // A Test Master is the role that used to get the extra Tests tab.
  window.localStorage.setItem(ROLE_STORAGE_KEY, 'test_master');
  useAuthStore.setState({ isAuthenticated: true });
  // LicenseSection probes /api/license on mount; DaemonSection reads /__version;
  // UpdateSection reads /api/v1/update.
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (input: RequestInfo | URL) =>
    Response.json(
      String(input).endsWith('/api/v1/update')
        ? {
            settings: { mode: 'off', source: 'github' },
            availability: null,
            lastAttempt: null,
            rollback: null,
            pendingAction: null,
            runActive: false,
          }
        : String(input).endsWith('/__version')
          ? {
              version: 'v0.40.0',
              commit: 'abc1234',
              buildTime: '2026-11-30T00:00:00Z',
              uiBuildHash: 'h',
            }
          : String(input).endsWith('/auth/mfa/status')
            ? { totpEnabled: false }
            : String(input).endsWith('/auth/webauthn/credentials')
              ? []
              : { activated: false, tier: 'free', deviceId: 'dev-1', features: [] },
    ),
  );
});

afterEach(async () => {
  window.localStorage.removeItem(ROLE_STORAGE_KEY);
  useAuthStore.setState({ isAuthenticated: false });
  vi.restoreAllMocks();
  await i18n.changeLanguage('en');
});

describe('SettingsDrawer — real locale copy', () => {
  it('renders the English title and exactly the app-wide tabs', async () => {
    await i18n.changeLanguage('en');
    renderDrawer();

    await waitFor(() => {
      expect(screen.getAllByText('Settings').length).toBeGreaterThan(0);
    });
    expect(tabNames()).toEqual(['General', 'License & updates', 'Account', 'Daemon']);
  });

  it('renders Spanish under es, with no English left behind', async () => {
    await i18n.changeLanguage('es');
    renderDrawer();

    await waitFor(() => {
      expect(screen.getAllByText('Configuración').length).toBeGreaterThan(0);
    });
    expect(tabNames()).toEqual(['General', 'Licencia y actualizaciones', 'Cuenta', 'Daemon']);
  });

  it('localizes the close control for screen readers', async () => {
    await i18n.changeLanguage('es');
    renderDrawer();

    await waitFor(() => {
      expect(screen.getAllByText('Configuración').length).toBeGreaterThan(0);
    });
    // aria-label, not JSX text — invisible to the hardcoded-text detector.
    expect(screen.getAllByLabelText(/Cerrar/i).length).toBeGreaterThan(0);
  });
});

describe('SettingsDrawer — what each tab holds', () => {
  it('keeps the update toggle with the licence, not under General', async () => {
    await i18n.changeLanguage('en');
    renderDrawer();

    expect(screen.getByTestId('settings-appearance')).toBeInTheDocument();
    expect(screen.queryByTestId('settings-update-section')).toBeNull();

    fireEvent.click(screen.getByRole('tab', { name: 'License & updates' }));
    await waitFor(() => expect(screen.getByTestId('settings-update-section')).toBeInTheDocument());
  });

  it('holds two-factor and passkeys under Account', async () => {
    await i18n.changeLanguage('en');
    renderDrawer();

    fireEvent.click(screen.getByRole('tab', { name: 'Account' }));
    await waitFor(() => expect(screen.getByTestId('account-section')).toBeInTheDocument());
    expect(await screen.findByTestId('totp-status')).toBeInTheDocument();
    expect(await screen.findByTestId('passkey-list')).toBeInTheDocument();
  });

  it('names the daemon build and its uptime under Daemon', async () => {
    await i18n.changeLanguage('en');
    renderDrawer();

    fireEvent.click(screen.getByRole('tab', { name: 'Daemon' }));
    await waitFor(() => expect(screen.getByTestId('daemon-version')).toHaveTextContent('v0.40.0'));
    expect(screen.getByTestId('daemon-commit')).toHaveTextContent('abc1234');
    expect(screen.getByTestId('settings-interfaces')).toBeInTheDocument();
    expect(screen.getByTestId('daemon-uptime')).toHaveTextContent('01:01:01');
  });
});

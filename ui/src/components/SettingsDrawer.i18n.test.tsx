/**
 * SettingsDrawer.i18n.test.tsx — the settings drawer renders real locale copy.
 *
 * #759: wrecking every EN locale file failed only 19 of 206 tests. The drawer
 * is the product's main configuration surface and had no copy assertions, so
 * its title, tabs and close control could all regress silently. Tests are
 * configured on their module pages, so a Tests tab here is a regression too.
 */
import { render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ROLE_STORAGE_KEY, RoleProvider } from '../contexts/RoleContext';
import i18n from '../i18n';
import { SettingsDrawer } from './SettingsDrawer';
import { ToastProvider } from './ui/Toast';

function renderDrawer() {
  return render(
    <RoleProvider>
      <ToastProvider>
        <SettingsDrawer isOpen={true} onClose={() => {}} />
      </ToastProvider>
    </RoleProvider>,
  );
}

function tabNames(): string[] {
  return screen.getAllByRole('tab').map((tab) => tab.textContent ?? '');
}

beforeEach(() => {
  // A Test Master is the role that used to get the extra Tests tab.
  window.localStorage.setItem(ROLE_STORAGE_KEY, 'test_master');
  // LicenseSection renders inside the drawer and probes /api/license on mount.
  vi.spyOn(globalThis, 'fetch').mockImplementation((async () => ({
    ok: true,
    status: 200,
    json: async () => ({ activated: false, tier: 'free', deviceId: 'dev-1', features: [] }),
  })) as unknown as typeof fetch);
});

afterEach(async () => {
  window.localStorage.removeItem(ROLE_STORAGE_KEY);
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
    expect(tabNames()).toEqual(['General', 'License']);
  });

  it('renders Spanish under es, with no English left behind', async () => {
    await i18n.changeLanguage('es');
    renderDrawer();

    await waitFor(() => {
      expect(screen.getAllByText('Configuración').length).toBeGreaterThan(0);
    });
    expect(tabNames()).toEqual(['General', 'Licencia']);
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

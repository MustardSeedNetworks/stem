/**
 * @fileoverview Stem - Main Application Component
 * @description Composition root: wires the providers (Role, License,
 *              Router, AppContext), assembles the AppContext surface the routed
 *              pages read, and switches between the authenticated AppShell and
 *              the signed-out screens (SignInGate). The orchestration logic
 *              lives in useTestExecution; the UI lives in AppShell / SignInGate.
 * @copyright 2025 Mustard Seed Networks. All rights reserved.
 * @license BUSL-1.1
 */

import { Button } from '@mustardseednetworks/ui-shared/Button';
import { useBuildVersion } from '@mustardseednetworks/ui-shared/useBuildVersion';
import { lazy, type ReactElement, Suspense, useCallback, useEffect } from 'react';
import { useTranslation } from 'react-i18next';
import { BrowserRouter } from 'react-router';
import { AppShell } from './AppShell';
import { ActionErrorNotice } from './components/ActionErrorNotice';
import { SignInGate } from './components/auth/SignInGate';
import { ToastProvider } from './components/ui/Toast';
import { AppContext, type AppContextValue } from './contexts/AppContext';
import { LicenseProvider } from './contexts/LicenseContext';
import { LinkSpeedContext } from './contexts/LinkSpeedContext';
import { RoleProvider } from './contexts/RoleContext';
import { useTestExecution } from './hooks/useTestExecution';
import { useTheme } from './hooks/useTheme';
import { useNavGroups } from './navGroups';
import { useAuthStore } from './stores/auth-store';
import { useShellStore } from './stores/shell-store';
import { useTestStore } from './stores/test-store';
import { useOpenHelp } from './useOpenHelp';
import { logError } from './utils/logger';

const CommandPalette = lazy(() =>
  import('./components/ui/CommandPalette').then(({ CommandPalette: component }) => ({
    default: component,
  })),
);

/** What the Reflector page's Start control runs, whatever the module pages hold. */
const REFLECT_ONLY = ['reflect'] as const;

/** The start and stop handlers report their own failures; this is for one that escapes them. */
function reportUnexpected(action: string): (error: unknown) => void {
  return (error) => logError(error, { component: 'App', action });
}

function AppContent(): ReactElement {
  const { t } = useTranslation('common');
  const navGroups = useNavGroups();
  const { isDark, toggleTheme } = useTheme();
  const buildVersion = useBuildVersion();
  const isAuthenticated = useAuthStore((s) => s.isAuthenticated);

  // Command-palette open state + the drawer openers it shares with the shell.
  const paletteOpen = useShellStore((s) => s.paletteOpen);
  const setPaletteOpen = useShellStore((s) => s.setPaletteOpen);
  const setSettingsOpen = useShellStore((s) => s.setSettingsOpen);
  const openHelp = useOpenHelp();

  useEffect(() => {
    if (!isAuthenticated) {
      return;
    }

    const openCommandPalette = (event: KeyboardEvent): void => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
        event.preventDefault();
        setPaletteOpen(!paletteOpen);
      }
    };

    document.addEventListener('keydown', openCommandPalette);
    return () => document.removeEventListener('keydown', openCommandPalette);
  }, [isAuthenticated, paletteOpen, setPaletteOpen]);

  // Test config lives in the test-store; the routed pages read it via
  // AppContext. The shell drawers read the same store directly.
  const {
    rfc2544Config,
    setRFC2544Config,
    rfc2889Config,
    setRFC2889Config,
    pathCheckConfig,
    setPathCheckConfig,
    rfc6349Config,
    setRFC6349Config,
    twoWayConfig,
    setTwoWayConfig,
    y1564Config,
    setY1564Config,
    probeConfig,
    setProbeConfig,
    tsnConfig,
    setTSNConfig,
    trafficGenConfig,
    setTrafficGenConfig,
    selectedTests,
    toggleTest,
    reflectorProfile,
    setReflectorProfile,
  } = useTestStore();

  // Test/interface/stats orchestration (queries, connection, start/stop).
  const exec = useTestExecution();

  // A sign-out the daemon could not confirm leaves the operator signed in;
  // say so, beside the app until dismissed, rather than leave them believing
  // the session is over.
  const logoutError = useAuthStore((state) => state.logoutError);

  // Logout: the store calls the server, clears the auth flag, and
  // cancel-then-clears the React Query cache (connected follows isAuthenticated).
  const handleLogout = useCallback((): void => {
    void useAuthStore.getState().logout();
  }, []);

  const appContextValue: AppContextValue = {
    rfc2544Config,
    setRFC2544Config,
    rfc2889Config,
    setRFC2889Config,
    pathCheckConfig,
    setPathCheckConfig,
    rfc6349Config,
    setRFC6349Config,
    twoWayConfig,
    setTwoWayConfig,
    y1564Config,
    setY1564Config,
    probeConfig,
    setProbeConfig,
    tsnConfig,
    setTSNConfig,
    trafficGenConfig,
    setTrafficGenConfig,
    selectedTests,
    toggleTest,
    testResult: exec.testResult,
    interfaces: exec.interfaces,
    selectedInterface: exec.selectedInterface,
    setSelectedInterface: exec.setSelectedInterface,
    stats: exec.stats,
    reflectorProfile,
    setReflectorProfile,
    onStartReflector: () => {
      // The Reflector page's Start control means "reflect". Without naming it,
      // the request carried the test selection instead — a Free daemon
      // answered 402 for rfc2544 and the reflector never started.
      exec.handleStartTest(REFLECT_ONLY).catch(reportUnexpected('start'));
    },
    onStopReflector: () => {
      exec.handleStopTest().catch(reportUnexpected('stop'));
    },
    onRefresh: exec.refetchInterfaces,
    isStartingReflector: exec.isStartingTest,
    reflectorStopOutcome: exec.stopOutcome,
    reflectorStartError: exec.testStartError,
    peer: exec.peer,
    setPeer: exec.setPeer,
    peerPort: exec.peerPort,
    setPeerPort: exec.setPeerPort,
    isStartingTest: exec.isStartingTest,
    stopOutcome: exec.stopOutcome,
    testStartError: exec.testStartError,
    testProgress: exec.testProgress,
    onStartTest: (tests) => {
      exec.handleStartTest(tests).catch(reportUnexpected('start'));
    },
    onStopTest: () => {
      exec.handleStopTest().catch(reportUnexpected('stop'));
    },
  };

  const link = exec.interfaces.find((iface) => iface.name === exec.selectedInterface)?.linkSpeed;

  return (
    <BrowserRouter>
      <AppContext.Provider value={appContextValue}>
        <LinkSpeedContext.Provider value={link}>
          {/* Only mount the authenticated shell once signed in. Rendering the
            full SidebarLayout + lazy routes + live TestResults *behind* the
            login modal was the dominant CLS source (Suspense fallback→page
            swap and WebSocket-driven TestResults height changes shifting the
            background). Unauthenticated users get a stable gradient backdrop
            under the auth overlays — also avoids briefly exposing the app
            shell and loading routes they can't access. */}
          {isAuthenticated ? (
            <LicenseProvider startError={exec.testStartError}>
              <AppShell
                version={buildVersion.version}
                testResult={exec.testResult}
                testStatus={exec.stats.testStatus}
                runError={exec.stats}
                status={{
                  state: exec.connected ? 'connected' : 'disconnected',
                  label: exec.connected ? t('status.connected') : t('status.disconnected'),
                  detail: exec.connected
                    ? t('status.connectedDetail')
                    : t('status.disconnectedDetail'),
                }}
                isDark={isDark}
                onToggleTheme={toggleTheme}
                onLogout={handleLogout}
              />
            </LicenseProvider>
          ) : (
            <div className="min-h-screen bg-gradient-to-br from-surface-base via-surface-raised to-surface-deep" />
          )}

          {logoutError ? (
            <div
              className="fixed inset-x-4 bottom-4 z-40 mx-auto max-w-md"
              data-testid="logout-error"
            >
              <ActionErrorNotice error={logoutError} />
              <Button
                variant="secondary"
                size="sm"
                className="mt-2"
                onClick={() => useAuthStore.getState().clearLogoutError()}
              >
                {t('buttons.close')}
              </Button>
            </div>
          ) : null}

          {/* Command palette (⌘K / Ctrl+K) — authenticated feature only. Mounted
            only while open: the shortcut above closes it by flipping the store,
            not through the palette, so unmounting is what clears the query. */}
          {isAuthenticated && paletteOpen ? (
            <Suspense fallback={null}>
              <CommandPalette
                groups={navGroups}
                open={true}
                onOpenChange={setPaletteOpen}
                onOpenSettings={() => setSettingsOpen(true)}
                onOpenHelp={openHelp}
                onToggleTheme={toggleTheme}
                isDark={isDark}
              />
            </Suspense>
          ) : null}
        </LinkSpeedContext.Provider>
      </AppContext.Provider>
    </BrowserRouter>
  );
}

// Wrapper component that provides context
function App(): ReactElement {
  return (
    <RoleProvider>
      <ToastProvider>
        <SignInGate>
          <AppContent />
        </SignInGate>
      </ToastProvider>
    </RoleProvider>
  );
}

export default App;

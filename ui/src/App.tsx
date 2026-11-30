/**
 * @fileoverview Stem - Main Application Component
 * @description Composition root: wires the providers (Role, License,
 *              Router, AppContext), assembles the AppContext surface the routed
 *              pages read, and switches between the authenticated AppShell and
 *              the unauthenticated AuthGate overlays. The orchestration logic
 *              lives in useTestExecution; the UI lives in AppShell / AuthGate.
 * @copyright 2025 Mustard Seed Networks. All rights reserved.
 * @license Proprietary
 */

import { lazy, type ReactElement, Suspense, useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { BrowserRouter } from 'react-router';
import { AppShell } from './AppShell';
import { AuthGate } from './components/auth/AuthGate';
import { ToastProvider } from './components/ui/Toast';
import { useToast } from './components/ui/useToast';
import { AppContext, type AppContextValue } from './contexts/AppContext';
import { LicenseProvider } from './contexts/LicenseContext';
import { RoleProvider } from './contexts/RoleContext';
import { useActionToasts } from './hooks/useActionToasts';
import { useBuildVersion } from './hooks/useBuildVersion';
import { useTestExecution } from './hooks/useTestExecution';
import { useTheme } from './hooks/useTheme';
import { useNavGroups } from './navGroups';
import { useAuthStore } from './stores/auth-store';
import { useShellStore } from './stores/shell-store';
import { useTestStore } from './stores/test-store';
import { useOpenHelp } from './useOpenHelp';

const CommandPalette = lazy(() =>
  import('./components/ui/CommandPalette').then(({ CommandPalette: component }) => ({
    default: component,
  })),
);

/** What the Reflector page's Start control runs, whatever the module pages hold. */
const REFLECT_ONLY = ['reflect'] as const;

function AppContent(): ReactElement {
  const { t } = useTranslation('common');
  const navGroups = useNavGroups();
  const { isDark, toggleTheme } = useTheme();
  const buildVersion = useBuildVersion();
  const isAuthenticated = useAuthStore((s) => s.isAuthenticated);

  // Command-palette open state + the drawer openers it shares with the shell.
  const paletteOpen = useShellStore((s) => s.paletteOpen);
  const [paletteLoaded, setPaletteLoaded] = useState(paletteOpen);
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

  useEffect(() => {
    if (paletteOpen) {
      setPaletteLoaded(true);
    }
  }, [paletteOpen]);

  // Test config lives in the test-store; the routed pages read it via
  // AppContext. The shell drawers read the same store directly.
  const {
    rfc2544Config,
    setRFC2544Config,
    rfc2889Config,
    setRFC2889Config,
    rfc6349Config,
    setRFC6349Config,
    y1564Config,
    setY1564Config,
    y1731Config,
    setY1731Config,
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
  useActionToasts(exec.testStartError, exec.stopOutcome);

  // A sign-out the daemon could not confirm leaves the operator signed in;
  // say so rather than leave them believing the session is over.
  const logoutError = useAuthStore((state) => state.logoutError);
  const { addToast } = useToast();
  useEffect(() => {
    if (logoutError) {
      addToast(logoutError, 'error');
      useAuthStore.getState().clearLogoutError();
    }
  }, [logoutError, addToast]);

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
    rfc6349Config,
    setRFC6349Config,
    y1564Config,
    setY1564Config,
    y1731Config,
    setY1731Config,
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
      exec.handleStartTest(REFLECT_ONLY).catch(() => {
        // Errors surface via testStartError state.
      });
    },
    onStopReflector: () => {
      exec.handleStopTest().catch(() => {
        // Outcomes surface via stopOutcome state.
      });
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
      exec.handleStartTest(tests).catch(() => {
        // Errors surface via testStartError state.
      });
    },
    onStopTest: () => {
      exec.handleStopTest().catch(() => {
        // Outcomes surface via stopOutcome state.
      });
    },
  };

  return (
    <BrowserRouter>
      <AppContext.Provider value={appContextValue}>
        {/* Only mount the authenticated shell once signed in. Rendering the
            full SidebarLayout + lazy routes + live TestResults *behind* the
            login modal was the dominant CLS source (Suspense fallback→page
            swap and WebSocket-driven TestResults height changes shifting the
            background). Unauthenticated users get a stable gradient backdrop
            under the auth overlays — also avoids briefly exposing the app
            shell and loading routes they can't access. */}
        {isAuthenticated ? (
          <AppShell
            version={buildVersion.version}
            testResult={exec.testResult}
            testStatus={exec.stats.testStatus}
            status={{
              state: exec.connected ? 'connected' : 'disconnected',
              label: exec.connected ? t('status.connected') : t('status.disconnected'),
              detail: exec.connected ? t('status.connectedDetail') : t('status.disconnectedDetail'),
            }}
            isDark={isDark}
            onToggleTheme={toggleTheme}
            onLogout={handleLogout}
          />
        ) : (
          <div className="min-h-screen bg-gradient-to-br from-surface-base via-surface-raised to-surface-deep" />
        )}

        {/* Setup / recovery / login overlays — self-contained on the auth-store. */}
        <AuthGate />

        {/* Command palette (⌘K / Ctrl+K) — authenticated feature only */}
        {isAuthenticated && paletteLoaded ? (
          <Suspense fallback={null}>
            <CommandPalette
              groups={navGroups}
              open={paletteOpen}
              onOpenChange={setPaletteOpen}
              onOpenSettings={() => setSettingsOpen(true)}
              onOpenHelp={openHelp}
              onToggleTheme={toggleTheme}
              isDark={isDark}
            />
          </Suspense>
        ) : null}
      </AppContext.Provider>
    </BrowserRouter>
  );
}

// Wrapper component that provides context
function App(): ReactElement {
  return (
    <RoleProvider>
      <LicenseProvider>
        <ToastProvider>
          <AppContent />
        </ToastProvider>
      </LicenseProvider>
    </RoleProvider>
  );
}

export default App;

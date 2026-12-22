/**
 * The signed-out half of Stem: the shared auth gate (auth-ui `signin`) with
 * first-run setup, sign-in, and file and passkey recovery, in Stem's frame.
 * The app renders only once the gate's probe finds a session. A restart an
 * administrator asked for comes first: until the restarted daemon answers,
 * nothing else (sign-in included) can work.
 */

import { PasskeyRecovery } from '@mustardseednetworks/auth-ui/recovery';
import { RestartProgress } from '@mustardseednetworks/auth-ui/restart-progress';
import {
  AuthGate,
  FileRecovery,
  type SignedOutNavigation,
  type SignedOutView,
  SignIn,
  useAuthGate,
} from '@mustardseednetworks/auth-ui/signin';
import { type ReactElement, type ReactNode, useCallback, useEffect, useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { probeVersion } from '../../lib/restart';
import { useAuthStore } from '../../stores/auth-store';
import { ProductMark } from '../../ui/ProductMark';
import { ActionErrorNotice } from '../ActionErrorNotice';
import { FirstRunSetup } from '../setup/FirstRunSetup';
import { TrustCertificate } from '../TrustCertificate';
import {
  createAuthGateAdapter,
  createFileRecoveryAdapter,
  createPasskeyRecoveryAdapter,
  createSignInAdapter,
} from './adapters';

function AuthFrame({ children }: { children: ReactNode }): ReactElement {
  const { t } = useTranslation('common');
  return (
    <div className="fixed inset-0 z-50 flex justify-center overflow-y-auto bg-gradient-to-br from-surface-base via-surface-raised to-surface-deep pad">
      <div className="w-full max-w-md my-auto">
        <div className="mb-6 flex flex-col items-center text-center">
          <ProductMark className="h-12 w-12 rounded-2xl text-base" />
          <h1 className="mt-3 font-display heading-2 text-text-primary">{t('app.title')}</h1>
          <p className="text-sm text-text-muted">{t('app.tagline')}</p>
        </div>
        {children}
      </div>
    </div>
  );
}

/** A session the app loses (authFetch's 401, a sign-out) sends the gate back to its probe. */
function SessionWatch(): null {
  const { recheck } = useAuthGate();
  const signedIn = useAuthStore((s) => s.isAuthenticated);
  useEffect(() => {
    if (!signedIn) {
      recheck();
    }
  }, [signedIn, recheck]);
  return null;
}

function SignedOut({
  view,
  navigation,
}: {
  view: SignedOutView;
  navigation: SignedOutNavigation;
}): ReactElement {
  const { t } = useTranslation(['security', 'recovery', 'settings']);
  const notice = useAuthStore((s) => s.loginNotice);
  const signIn = useMemo(() => createSignInAdapter(t), [t]);
  const fileRecovery = useMemo(() => createFileRecoveryAdapter(t), [t]);
  const { show } = navigation;
  const passkeyRecovery = useMemo(
    () => createPasskeyRecoveryAdapter(t, () => show('sign-in')),
    [t, show],
  );

  switch (view) {
    case 'sign-in':
      return (
        <SignIn
          adapter={signIn}
          onSignedIn={navigation.recheck}
          onForgotPassword={() => show('file-recovery')}
          notice={notice ?? undefined}
          extras={
            <details className="text-xs text-text-muted" data-testid="sign-in-trust-certificate">
              <summary className="cursor-pointer hover:text-brand-primary">
                {t('settings:trustCertificate.signInLink')}
              </summary>
              <div className="mt-2">
                <TrustCertificate />
              </div>
            </details>
          }
        />
      );
    case 'file-recovery':
      return (
        <FileRecovery
          adapter={fileRecovery}
          onSignIn={() => show('sign-in')}
          onUsePasskey={() => show('passkey-recovery')}
        />
      );
    case 'passkey-recovery':
      return <PasskeyRecovery adapter={passkeyRecovery} />;
  }
}

function Setup({ recheck }: { recheck: () => void }): ReactElement {
  const setupError = useAuthStore((s) => s.setupError);
  const signIn = useCallback(
    (username: string, password: string) =>
      useAuthStore.getState().performLogin(username, password),
    [],
  );
  if (setupError !== null) {
    // Setup is pending but the daemon could not write the setup code: its own
    // message and hint say what to do on the host.
    return (
      <AuthFrame>
        <ActionErrorNotice error={setupError} wrapperTestId="setup-unavailable" />
      </AuthFrame>
    );
  }
  return <FirstRunSetup signIn={signIn} onDone={recheck} />;
}

export function SignInGate({ children }: { children: ReactNode }): ReactElement {
  const { t } = useTranslation(['security', 'recovery', 'settings']);
  const restartingSince = useAuthStore((s) => s.restartingSince);
  const finishRestart = useAuthStore((s) => s.finishRestart);
  const adapter = useMemo(() => createAuthGateAdapter(t), [t]);
  const restartCopy = useMemo(
    () => ({
      restarting: t('settings:daemon.restarting'),
      restartingDetail: t('settings:daemon.restartingDetail'),
      slowMessage: t('settings:daemon.restartSlow'),
      slowHint: t('settings:daemon.restartSlowHint'),
      keepWaiting: t('settings:daemon.keepWaiting'),
    }),
    [t],
  );

  if (restartingSince !== null) {
    return (
      <RestartProgress
        since={restartingSince}
        probe={probeVersion}
        onBack={finishRestart}
        copy={restartCopy}
      />
    );
  }
  return (
    <AuthGate
      adapter={adapter}
      renderSetup={(recheck) => <Setup recheck={recheck} />}
      renderSignedOut={(view, navigation) => (
        <AuthFrame>
          <SignedOut view={view} navigation={navigation} />
        </AuthFrame>
      )}
    >
      <SessionWatch />
      {children}
    </AuthGate>
  );
}

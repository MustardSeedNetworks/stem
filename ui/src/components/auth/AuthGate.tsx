/**
 * @fileoverview AuthGate — unauthenticated overlays (setup / recovery / login).
 * @description Renders the first-run SetupWizard, the password RecoveryForm, and
 *              the login + MFA modal. Self-contained on the auth-store: it owns
 *              the login/MFA forms, the focus trap, and the on-mount status
 *              check. Renders nothing once authenticated. Extracted from App.tsx
 *              during the W5.5 providers+routing decomposition.
 * @copyright 2025 Mustard Seed Networks. All rights reserved.
 * @license Proprietary
 */

import { valibotResolver } from '@hookform/resolvers/valibot';
import { Button } from '@mustardseednetworks/ui-shared/Button';
import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { Input } from '@mustardseednetworks/ui-shared/Input';
import { Lock } from 'lucide-react';
import { type ReactElement, useCallback, useEffect } from 'react';
import { useForm } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { useFocusTrap } from '../../hooks/useFocusTrap';
import { LoginSchema, MfaVerifySchema } from '../../schemas/auth';
import { type PerformLoginResult, useAuthStore } from '../../stores/auth-store';
import { ProductMark } from '../../ui/ProductMark';
import { ActionErrorNotice } from '../ActionErrorNotice';
import { RecoveryForm } from '../recovery/RecoveryForm';
import { SetupWizard } from '../setup/SetupWizard';
import { TrustCertificate } from '../TrustCertificate';
import { HostStepCommand } from './HostStepCommand';
import { RestartProgress } from './RestartProgress';

export function AuthGate(): ReactElement {
  const { t } = useTranslation(['security', 'common', 'settings']);
  // Authentication state + flows live in the auth-store (tokens are in httpOnly
  // cookies, inaccessible to JS; the store mirrors a boolean flag to
  // localStorage). Render reads state via selectors; handlers call store
  // actions via useAuthStore.getState().
  const isAuthenticated = useAuthStore((s) => s.isAuthenticated);
  const loginLoading = useAuthStore((s) => s.loginLoading);
  const loginError = useAuthStore((s) => s.loginError);
  const loginNotice = useAuthStore((s) => s.loginNotice);
  const mfaPending = useAuthStore((s) => s.mfaPending);
  const setupStatus = useAuthStore((s) => s.setupStatus);
  const setupChecked = useAuthStore((s) => s.setupChecked);
  const setupError = useAuthStore((s) => s.setupError);
  const recoveryStatus = useAuthStore((s) => s.recoveryStatus);
  const showRecoveryForm = useAuthStore((s) => s.showRecoveryForm);
  const restartingSince = useAuthStore((s) => s.restartingSince);
  const setShowRecoveryForm = useAuthStore((s) => s.setShowRecoveryForm);

  // react-hook-form instances for login + MFA verify (#332).
  const loginForm = useForm<{ username: string; password: string }>({
    resolver: valibotResolver(LoginSchema),
    defaultValues: { username: '', password: '' },
    mode: 'onBlur',
  });
  const mfaForm = useForm<{ code: string }>({
    resolver: valibotResolver(MfaVerifySchema),
    defaultValues: { code: '' },
    mode: 'onBlur',
  });

  // Focus trap for login modal (no onEscape - user must authenticate)
  const loginModalRef = useFocusTrap<HTMLDivElement>({
    isActive: !isAuthenticated,
    autoFocus: true,
    restoreFocus: false, // No element to restore to after login
  });

  // A failed sign-in stays on screen until the operator edits what failed.
  useEffect(() => {
    const clear = (): void => useAuthStore.getState().clearLoginError();
    const subscriptions = [loginForm.watch(clear), mfaForm.watch(clear)];
    return () => {
      for (const subscription of subscriptions) {
        subscription.unsubscribe();
      }
    };
  }, [loginForm, mfaForm]);

  // Check setup + recovery status on mount (store action; before auth check).
  useEffect(() => {
    void useAuthStore.getState().checkStatuses();
  }, []);

  // Login + MFA submit handlers dispatch to the auth-store. The store owns
  // loginLoading / loginError / mfaPending / isAuthenticated, so the JSX reacts.
  const handleLogin = useCallback((values: { username: string; password: string }): void => {
    void useAuthStore.getState().login(values.username, values.password);
  }, []);

  const handlePasskeyLogin = useCallback((): void => {
    void useAuthStore.getState().passkeyLogin();
  }, []);

  const handleMFAVerify = useCallback(
    (values: { code: string }): void => {
      void useAuthStore
        .getState()
        .verifyMfa(values.code)
        .then((result) => {
          if (result.status === 'ok') {
            mfaForm.reset();
          }
        });
    },
    [mfaForm],
  );

  // Silent login used by the setup wizard once it provisions an admin.
  const handleSetupLogin = useCallback(
    (username: string, password: string): Promise<PerformLoginResult> =>
      useAuthStore.getState().performLogin(username, password),
    [],
  );

  // Setup/recovery completion + back-to-login dispatch to the auth-store.
  const handleSetupComplete = useCallback(() => {
    useAuthStore.getState().setSetupStatus(null);
  }, []);

  const handleRecoveryComplete = useCallback(() => {
    const { setRecoveryStatus, setShowRecoveryForm, setLoginNotice } = useAuthStore.getState();
    setRecoveryStatus(null);
    setShowRecoveryForm(false);
    setLoginNotice(t('security:login.passwordReset'));
  }, [t]);

  const handleBackToLogin = useCallback(() => {
    useAuthStore.getState().setShowRecoveryForm(false);
  }, []);

  const handleRestarted = useCallback(() => {
    useAuthStore.getState().finishRestart();
  }, []);

  // A restart an administrator asked for ends every session; until the
  // restarted daemon answers, nothing else (sign-in included) can work.
  if (restartingSince !== null) {
    return <RestartProgress since={restartingSince} onBack={handleRestarted} />;
  }

  return (
    <>
      {/* Setup Wizard - shown before login if initial setup required */}
      {setupChecked && setupStatus?.needsSetup ? (
        <SetupWizard
          onComplete={handleSetupComplete}
          onLogin={handleSetupLogin}
          defaultUsername={setupStatus.defaultUsername}
          setupCodeStep={setupStatus.setupCodeStep}
          expiresAt={setupStatus.expiresAt}
        />
      ) : null}

      {/* Setup is pending but the daemon could not write the setup code:
          its own message and hint say what to do on the host. */}
      {setupChecked && setupError ? (
        <div className="fixed inset-0 z-50 flex-center bg-scrim/60 backdrop-blur-sm">
          <div
            role="dialog"
            aria-modal="true"
            aria-labelledby="setup-unavailable-title"
            className="w-full max-w-md rounded-3xl border border-surface-border bg-surface-raised pad-lg shadow-2xl"
          >
            <h2 id="setup-unavailable-title" className="mb-4 heading-3 text-text-primary">
              {t('common:app.title')}
            </h2>
            <ActionErrorNotice error={setupError} wrapperTestId="setup-unavailable" />
          </div>
        </div>
      ) : null}

      {/* Recovery Form - shown when user clicks "Forgot Password" and recovery is available */}
      {showRecoveryForm && recoveryStatus?.active ? (
        <RecoveryForm
          onRecoveryComplete={handleRecoveryComplete}
          onBackToLogin={handleBackToLogin}
          expiresAt={recoveryStatus.expiresAt}
          tokenStep={recoveryStatus.tokenStep}
        />
      ) : null}

      {/* Login Modal - shown after setup complete or if setup not needed */}
      {/* The recovery condition is repeated rather than reduced to
          !showRecoveryForm: the two branches must be exhaustive. Asking for
          recovery while it is unavailable used to satisfy neither, and the
          operator got an empty page with no way back to the login form. */}
      {!isAuthenticated &&
      setupChecked &&
      !setupError &&
      !setupStatus?.needsSetup &&
      !(showRecoveryForm && recoveryStatus?.active) ? (
        <div className="fixed inset-0 z-50 flex-center bg-scrim/60 backdrop-blur-sm">
          <div
            ref={loginModalRef}
            role="dialog"
            aria-modal="true"
            aria-labelledby="login-dialog-title"
            className="w-full max-w-md rounded-3xl border border-surface-border bg-surface-raised pad-lg shadow-2xl"
          >
            <div className="mb-6 flex flex-col items-center text-center">
              <ProductMark className="h-12 w-12 rounded-2xl text-base" />
              <h1 className="mt-3 font-display heading-2 text-text-primary">
                {t('common:app.title')}
              </h1>
              <p className="text-sm text-text-muted">{t('common:app.tagline')}</p>
            </div>
            <h2
              id="login-dialog-title"
              data-testid="login-title"
              className="flex items-center gap-compact heading-3 text-text-primary"
            >
              <Lock className="w-5 h-5 text-brand-primary" />
              {t('security:login.signInTitle')}
            </h2>
            <p className="text-sm text-text-muted">{t('security:login.signInSubtitle')}</p>
            {mfaPending ? (
              <form className="mt-6 stack-lg" onSubmit={mfaForm.handleSubmit(handleMFAVerify)}>
                <p className="text-sm text-text-muted">{t('security:login.mfaContinue')}</p>
                <FormField
                  id="stem-login-mfa"
                  label={t('security:mfa.setup.codeLabel')}
                  error={mfaForm.formState.errors.code?.message}
                >
                  {(control) => (
                    <Input
                      {...control}
                      type="text"
                      inputMode="numeric"
                      pattern="[0-9]{6}"
                      autoComplete="one-time-code"
                      className="font-mono tracking-widest"
                      {...mfaForm.register('code')}
                    />
                  )}
                </FormField>
                {loginNotice && !loginError ? (
                  <p role="alert" data-testid="login-notice" className="text-xs text-text-muted">
                    {loginNotice}
                  </p>
                ) : null}
                <ActionErrorNotice error={loginError} wrapperTestId="login-error" />
                <Button type="submit" className="w-full" disabled={loginLoading}>
                  {loginLoading ? t('security:login.verifying') : t('security:login.submitButton')}
                </Button>
                <button
                  type="button"
                  onClick={() => {
                    useAuthStore.getState().cancelMfa();
                    mfaForm.reset();
                  }}
                  className="w-full mt-inline text-sm text-text-muted hover:text-brand-primary"
                >
                  {t('security:login.useDifferentAccount')}
                </button>
              </form>
            ) : (
              <form className="mt-6 stack-lg" onSubmit={loginForm.handleSubmit(handleLogin)}>
                <FormField
                  id="stem-login-username"
                  label={t('security:login.username')}
                  error={loginForm.formState.errors.username?.message}
                >
                  {(control) => (
                    <Input
                      {...control}
                      data-testid="login-username"
                      type="text"
                      autoComplete="username"
                      {...loginForm.register('username')}
                    />
                  )}
                </FormField>
                <FormField
                  id="stem-login-password"
                  label={t('security:login.password')}
                  error={loginForm.formState.errors.password?.message}
                >
                  {(control) => (
                    <Input
                      {...control}
                      data-testid="login-password"
                      type="password"
                      autoComplete="current-password"
                      {...loginForm.register('password')}
                    />
                  )}
                </FormField>
                {loginNotice && !loginError ? (
                  <p role="alert" data-testid="login-notice" className="text-xs text-text-muted">
                    {loginNotice}
                  </p>
                ) : null}
                <ActionErrorNotice error={loginError} wrapperTestId="login-error" />
                <Button
                  type="submit"
                  data-testid="login-submit"
                  className="w-full"
                  disabled={loginLoading}
                >
                  {loginLoading ? t('security:login.signingIn') : t('security:login.signInButton')}
                </Button>
                <Button
                  data-testid="passkey-login"
                  variant="secondary"
                  className="w-full"
                  disabled={loginLoading}
                  onClick={handlePasskeyLogin}
                >
                  {t('security:login.passkeyButton')}
                </Button>

                {/* Forgot password: the form while a token is outstanding,
                    otherwise the host command that asks for one. */}
                {recoveryStatus?.active ? (
                  <button
                    type="button"
                    onClick={() => setShowRecoveryForm(true)}
                    className="w-full mt-content text-sm text-text-muted hover:text-brand-primary"
                  >
                    {t('security:login.forgotPassword')}
                  </button>
                ) : recoveryStatus?.triggerStep ? (
                  <details className="text-sm text-text-muted" data-testid="recovery-how-to">
                    <summary className="cursor-pointer hover:text-brand-primary">
                      {t('security:login.forgotPassword')}
                    </summary>
                    <div className="mt-inline">
                      <HostStepCommand
                        step={recoveryStatus.triggerStep}
                        reason={t('security:login.recoveryHowTo')}
                        testId="recovery-trigger-step"
                      />
                    </div>
                  </details>
                ) : null}
              </form>
            )}
            <details
              className="mt-4 text-xs text-text-muted"
              data-testid="sign-in-trust-certificate"
            >
              <summary className="cursor-pointer hover:text-brand-primary">
                {t('settings:trustCertificate.signInLink')}
              </summary>
              <div className="mt-2">
                <TrustCertificate />
              </div>
            </details>
          </div>
        </div>
      ) : null}
    </>
  );
}

/**
 * @fileoverview Initial Setup Wizard Component
 * @description Guides users through the first-time setup process for Stem application.
 */

import { valibotResolver } from '@hookform/resolvers/valibot';
import type { SetupCompleteRequest } from '@mustardseednetworks/auth-ui/firstrun';
import type { HostStep } from '@mustardseednetworks/auth-ui/hoststep';
import { Button } from '@mustardseednetworks/ui-shared/Button';
import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { Input } from '@mustardseednetworks/ui-shared/Input';
import { RadioGroup } from '@mustardseednetworks/ui-shared/RadioGroup';
import { Tooltip } from '@mustardseednetworks/ui-shared/Tooltip';
import { useActionError } from '@mustardseednetworks/ui-shared/useActionError';
import { Activity, Eye, EyeOff, Repeat, Target } from 'lucide-react';
import type { ReactElement } from 'react';
import { useState } from 'react';
import { type SubmitHandler, useForm } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { type StemRole, useRole } from '../../contexts/RoleContext';
import { deadlineFailure, failureFromResponse, toActionError } from '../../lib/apiError';
import { SetupWizardSchema } from '../../schemas/auth';
import type { PerformLoginResult } from '../../stores/auth-store';
import { deadlineExpired, requestDeadline } from '../../utils/http';
import { ActionErrorNotice } from '../ActionErrorNotice';
import { HostStepCommand } from '../auth/HostStepCommand';

/** Minimum password length (matches backend validation) */
const MIN_PASSWORD_LENGTH = 12;

interface SetupFormFields {
  code: string;
  username: string;
  password: string;
  confirmPassword: string;
}

/** Props for SetupWizard component */
interface SetupWizardProps {
  /** Callback invoked when setup is complete and user is logged in */
  onComplete: () => void;
  /** Function to attempt login after password is set */
  onLogin: (username: string, password: string) => Promise<PerformLoginResult>;
  /** The administrator name the form starts with */
  defaultUsername?: string;
  /** How an administrator on the host reads the one-time setup code */
  setupCodeStep?: HostStep;
  /** RFC 3339 time the outstanding setup code stops working */
  expiresAt?: string;
}

/**
 * SetupWizard Component
 *
 * Modal-like component that requires user to set admin password before
 * accessing the main application.
 */
export function SetupWizard({
  onComplete,
  onLogin,
  defaultUsername = 'admin',
  setupCodeStep,
  expiresAt,
}: SetupWizardProps): ReactElement {
  const { t } = useTranslation(['setup', 'help']);
  const { role: currentRole, setRole } = useRole();
  const [selectedRole, setSelectedRole] = useState<StemRole>(currentRole);
  const [showPassword, setShowPassword] = useState(false);

  const {
    register,
    handleSubmit,
    watch,
    formState: { errors, isSubmitting },
  } = useForm<SetupFormFields>({
    resolver: valibotResolver(SetupWizardSchema),
    defaultValues: { code: '', username: defaultUsername, password: '', confirmPassword: '' },
    mode: 'onBlur',
  });

  // A failed submit stays on screen until the operator edits what they sent.
  const {
    error: submitError,
    setError: setSubmitError,
    clear: clearSubmitError,
  } = useActionError(watch(['code', 'username', 'password', 'confirmPassword']));

  const onSubmit: SubmitHandler<SetupFormFields> = async ({ code, username, password }) => {
    clearSubmitError();
    // Declared outside the try so the catch can read it.
    const deadline = requestDeadline();
    try {
      const response = await fetch('/api/v1/setup/complete', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ code, username, password } satisfies SetupCompleteRequest),
        signal: deadline,
      });
      if (!response.ok) {
        setSubmitError(await failureFromResponse(response));
        return;
      }
      // Persist the chosen role to RoleContext + localStorage.
      setRole(selectedRole);
      // Automatically log in with the new password.
      // A failed sign-in is shown on the sign-in screen the wizard hands over
      // to (the store keeps the reason), so the operator is not left here with
      // a setup that already succeeded.
      await onLogin(username, password);
      onComplete();
    } catch (thrown) {
      setSubmitError(deadlineExpired(deadline) ? deadlineFailure().error : toActionError(thrown));
    }
  };

  // Cross-field error (passwords don't match) from valibot v.check().
  const rootErrors = errors.root;
  const crossFieldError = rootErrors
    ? Object.values(rootErrors).find(
        (e): e is { message: string } =>
          typeof e === 'object' && e !== null && 'message' in e && typeof e.message === 'string',
      )
    : undefined;

  // The overlay scrolls when the form is taller than the window, and centres
  // with my-auto rather than align-items, which would clip the top.
  return (
    <div className="fixed inset-0 z-50 flex justify-center overflow-y-auto bg-scrim/60 backdrop-blur-sm pad">
      <div className="w-full max-w-md my-auto">
        {/* Header */}
        <div className="text-center mb-section">
          <div className="w-16 h-16 mx-auto mb-content flex-center rounded-2xl bg-brand-primary text-on-brand">
            <Activity className="w-8 h-8" />
          </div>
          <h1 className="heading-1 text-text-primary">{t('welcome.title')}</h1>
          <p className="text-sm text-text-muted mt-tight">{t('welcome.subtitle')}</p>
        </div>

        {/* Form */}
        <form
          onSubmit={handleSubmit(onSubmit)}
          className="rounded-3xl border border-surface-border bg-surface-raised pad-lg shadow-2xl"
        >
          <FormField
            id="setup-username"
            label={t('username.label')}
            error={errors.username?.message}
            hint={t('username.description')}
            className="mb-section"
          >
            {(control) => (
              <Input
                {...control}
                data-testid="setup-username"
                type="text"
                autoComplete="username"
                {...register('username')}
              />
            )}
          </FormField>

          {/* Setup code: copied from the host, never sent by the server */}
          {setupCodeStep ? (
            <div className="mb-content">
              <HostStepCommand
                step={setupCodeStep}
                reason={t('setupCode.help')}
                testId="setup-code-step"
              />
            </div>
          ) : null}
          <FormField
            id="setup-code"
            label={t('setupCode.label')}
            error={errors.code?.message}
            hint={
              expiresAt
                ? t('setupCode.expires', {
                    time: new Date(expiresAt).toLocaleTimeString([], {
                      hour: '2-digit',
                      minute: '2-digit',
                    }),
                  })
                : undefined
            }
            className="mb-section"
          >
            {(control) => (
              <Input
                {...control}
                data-testid="setup-code"
                type="password"
                autoComplete="off"
                placeholder={t('setupCode.placeholder')}
                {...register('code')}
              />
            )}
          </FormField>

          {/* Role selection */}
          <div className="mb-section">
            <RadioGroup
              label={t('role.title')}
              hint={t('role.subtitle')}
              name="stemRole"
              value={selectedRole}
              onValueChange={(value) =>
                setSelectedRole(value === 'test_master' ? 'test_master' : 'reflector')
              }
              options={[
                {
                  value: 'reflector',
                  label: (
                    <span className="inline-flex items-center gap-2">
                      <Repeat className="h-4 w-4" aria-hidden="true" />
                      {t('role.reflector.title')}
                    </span>
                  ),
                  description: t('role.reflector.description'),
                },
                {
                  value: 'test_master',
                  label: (
                    <span className="inline-flex items-center gap-2">
                      <Target className="h-4 w-4" aria-hidden="true" />
                      {t('role.testMaster.title')}
                    </span>
                  ),
                  description: t('role.testMaster.description'),
                },
              ]}
            />
          </div>

          {/* Password fields: a password manager can generate one here */}
          <FormField
            id="setup-password"
            label={t('password.label')}
            error={errors.password?.message}
            hint={
              errors.password ? undefined : t('password.minLength', { count: MIN_PASSWORD_LENGTH })
            }
            className="mb-content"
          >
            {(control) => (
              <div className="relative">
                <Input
                  {...control}
                  data-testid="setup-password"
                  type={showPassword ? 'text' : 'password'}
                  autoComplete="new-password"
                  className="pr-10"
                  placeholder={t('password.placeholder')}
                  {...register('password')}
                />
                <Tooltip
                  text={
                    showPassword ? t('help:tooltips.hidePassword') : t('help:tooltips.showPassword')
                  }
                >
                  <button
                    type="button"
                    onClick={() => setShowPassword(!showPassword)}
                    className="absolute right-2 top-1/2 -translate-y-1/2 text-text-muted hover:text-text-primary"
                    aria-label={showPassword ? 'Hide password' : 'Show password'}
                  >
                    {showPassword ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
                  </button>
                </Tooltip>
              </div>
            )}
          </FormField>

          <FormField
            id="setup-confirm-password"
            label={t('password.confirm.label')}
            error={errors.confirmPassword?.message}
            className="mb-section"
          >
            {(control) => (
              <Input
                {...control}
                data-testid="setup-confirm-password"
                type={showPassword ? 'text' : 'password'}
                autoComplete="new-password"
                placeholder={t('password.confirm.placeholder')}
                {...register('confirmPassword')}
              />
            )}
          </FormField>

          {/* Cross-field error (passwords don't match) */}
          {crossFieldError ? (
            <div
              role="alert"
              className="mb-content pad-sm rounded-xl bg-status-error/10 border border-status-error/20 text-sm text-status-error-strong"
            >
              {crossFieldError.message}
            </div>
          ) : null}

          {/* Submit error (network / server) */}
          <ActionErrorNotice
            error={submitError}
            className="mb-content"
            wrapperTestId="setup-error"
          />

          {/* Submit button */}
          <Button
            type="submit"
            data-testid="setup-submit"
            disabled={isSubmitting}
            className="w-full"
          >
            {isSubmitting ? t('buttons.settingUp') : t('buttons.completeSetup')}
          </Button>
        </form>

        {/* Footer */}
        <p className="text-xs text-text-muted text-center mt-content">
          {t('footer.copyright', { year: new Date().getFullYear() })}
        </p>
      </div>
    </div>
  );
}

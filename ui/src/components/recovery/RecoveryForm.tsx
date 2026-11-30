import { failureFromResponse, toActionError } from '../../lib/apiError';
import { FormField } from '../../shared/FormField';
import { Input } from '../../shared/Input';
import { Tooltip } from '../../shared/Tooltip';
import { useActionError } from '../../shared/useActionError';
import { logError, logWarn } from '../../utils/logger';
import { ActionErrorNotice } from '../ActionErrorNotice';
/**
 * @fileoverview Password Recovery Form Component
 * @description Allows admin to recover password using filesystem-based token.
 *              Migrated to react-hook-form + valibot per #332. Schema lives
 *              at src/schemas/auth.ts (RecoveryCompleteSchema).
 */

import { valibotResolver } from '@hookform/resolvers/valibot';
import { ArrowLeft, Eye, EyeOff, KeyRound, Lock, Timer } from 'lucide-react';
import type { ReactElement } from 'react';
import { useEffect, useState } from 'react';
import {
  type FieldError,
  type SubmitHandler,
  type UseFormRegisterReturn,
  useForm,
} from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import {
  parseRecoveryInstructions,
  RecoveryCompleteSchema,
  type RecoveryInstructions,
} from '../../schemas/auth';
import { alert, button, cn, icon, layout, radius, spacing, status } from '../../styles/theme';

/** Props for RecoveryForm component */
interface RecoveryFormProps {
  /** Callback when recovery is complete */
  onRecoveryComplete: () => void;
  /** Callback to return to login */
  onBackToLogin: () => void;
  /** Remaining time in seconds */
  remainingTime?: number;
  /** File path instructions */
  tokenFilePath?: string;
}

interface RecoveryFormFields {
  token: string;
  password: string;
  confirmPassword: string;
}

interface PasswordFieldProps {
  id: string;
  label: string;
  placeholder: string;
  register: UseFormRegisterReturn;
  showPassword: boolean;
  onToggleVisibility: () => void;
  showPasswordLabel: string;
  hidePasswordLabel: string;
  helperText?: string;
  fieldError?: FieldError;
}

/** Reusable password input with visibility toggle. Accepts react-hook-form's
 * UseFormRegisterReturn so the parent can wire register('password') in one
 * line and we get refs / onChange / onBlur for free. */
function PasswordField({
  id,
  label,
  placeholder,
  register,
  showPassword,
  onToggleVisibility,
  showPasswordLabel,
  hidePasswordLabel,
  helperText,
  fieldError,
}: PasswordFieldProps): ReactElement {
  return (
    <FormField
      id={id}
      label={label}
      error={fieldError?.message}
      hint={fieldError ? undefined : helperText}
    >
      {(control) => (
        <div className="relative">
          <Lock className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-text-muted" />
          <Input
            {...control}
            type={showPassword ? 'text' : 'password'}
            className="pl-10 pr-10"
            placeholder={placeholder}
            {...register}
          />
          <Tooltip text={showPassword ? hidePasswordLabel : showPasswordLabel}>
            <button
              type="button"
              onClick={onToggleVisibility}
              className="absolute right-2 top-1/2 -translate-y-1/2 text-text-muted hover:text-text-primary"
              aria-label={showPassword ? hidePasswordLabel : showPasswordLabel}
            >
              {showPassword ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
            </button>
          </Tooltip>
        </div>
      )}
    </FormField>
  );
}

interface InstructionsPanelProps {
  instructions: RecoveryInstructions;
  tokenFilePath: string;
  title: string;
  tokenFileLabel: string;
}

function InstructionsPanel({
  instructions,
  tokenFilePath,
  title,
  tokenFileLabel,
}: InstructionsPanelProps): ReactElement {
  return (
    <div
      className={cn(
        'bg-surface-sunken border border-surface-border',
        radius.xl,
        spacing.pad.default,
        spacing.margin.bottom.content,
      )}
    >
      <h3 className={cn('heading-4', spacing.margin.bottom.inline)}>{title}</h3>
      <ol className="caption text-text-muted stack-xs list-decimal list-inside">
        {instructions.steps.map((step) => (
          <li key={step}>{step}</li>
        ))}
      </ol>
      {tokenFilePath !== '' && (
        <p className={cn('caption text-text-muted', spacing.margin.top.inline)}>
          {tokenFileLabel}: <code className="code">{tokenFilePath}</code>
        </p>
      )}
    </div>
  );
}

export function RecoveryForm({
  onRecoveryComplete,
  onBackToLogin,
  remainingTime: initialRemainingTime = 0,
  tokenFilePath = '',
}: RecoveryFormProps): ReactElement {
  const { t } = useTranslation('recovery');
  const [showPassword, setShowPassword] = useState(false);
  const [showConfirmPassword, setShowConfirmPassword] = useState(false);
  const [remainingTime, setRemainingTime] = useState(initialRemainingTime);
  const [instructions, setInstructions] = useState<RecoveryInstructions | null>(null);

  const {
    register,
    handleSubmit,
    watch,
    formState: { errors, isSubmitting },
  } = useForm<RecoveryFormFields>({
    resolver: valibotResolver(RecoveryCompleteSchema),
    defaultValues: { token: '', password: '', confirmPassword: '' },
    mode: 'onBlur',
  });

  // A refused recovery stays on screen until the token or password is edited.
  const {
    error: submitError,
    setError: setSubmitError,
    clear: clearSubmitError,
  } = useActionError(watch(['token', 'password', 'confirmPassword']));

  // Fetch recovery instructions on mount
  useEffect(() => {
    const fetchInstructions = async (): Promise<void> => {
      try {
        const response = await fetch('/api/v1/recovery/instructions');
        if (response.ok) {
          // Validated, not cast: the panel renders steps directly, so a 200
          // whose body lacks it took the whole form down. A malformed body is
          // treated the same as an unavailable endpoint -- no panel.
          setInstructions(parseRecoveryInstructions(await response.json()));
        }
      } catch (error) {
        // Instructions are optional: the form works without the panel.
        logWarn('Recovery instructions unavailable', {
          component: 'RecoveryForm',
          additionalData: { error: error instanceof Error ? error.message : 'request failed' },
        });
      }
    };
    fetchInstructions().catch((error: unknown) => logError(error, { component: 'RecoveryForm' }));
  }, []);

  // Countdown timer for token expiry
  useEffect(() => {
    if (remainingTime <= 0) {
      return;
    }
    const interval = setInterval(() => {
      setRemainingTime((prev) => {
        if (prev <= 1) {
          clearInterval(interval);
          return 0;
        }
        return prev - 1;
      });
    }, 1000);
    return () => clearInterval(interval);
  }, [remainingTime]);

  const formatTime = (seconds: number): string => {
    const mins = Math.floor(seconds / 60);
    const secs = seconds % 60;
    return `${mins}:${secs.toString().padStart(2, '0')}`;
  };

  const onSubmit: SubmitHandler<RecoveryFormFields> = async ({ token, password }) => {
    clearSubmitError();
    try {
      const response = await fetch('/api/v1/recovery/complete', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ token: token.trim(), password }),
      });
      if (!response.ok) {
        setSubmitError(await failureFromResponse(response));
        return;
      }
      // A 200 that is not `success: true` is a refusal (removed by D-STEM-82).
      const data = (await response.json()) as {
        success?: boolean;
        message?: string;
        error?: string;
      };
      if (data.success === true) {
        onRecoveryComplete();
      } else {
        setSubmitError({
          code: 'invalid_input',
          message: data.message || data.error || t('errors.recoveryFailed'),
        });
      }
    } catch (thrown) {
      setSubmitError(toActionError(thrown));
    }
  };

  return (
    <div
      className={cn('fixed inset-0 z-50 bg-scrim/60 backdrop-blur-sm', layout.flex.center, 'pad')}
    >
      <div className="w-full max-w-md">
        {/* Header */}
        <div className={cn('text-center', spacing.margin.bottom.section)}>
          <div
            className={cn(
              cn('w-16 h-16 mx-auto rounded-2xl text-text-inverse', status.bg.warning),
              layout.flex.center,
              spacing.margin.bottom.content,
            )}
          >
            <KeyRound className={icon.size.xl} />
          </div>
          <h1 className="heading-2 text-text-primary">{t('title')}</h1>
          <p className={cn('body-small text-text-muted', spacing.margin.top.inline)}>
            {t('subtitle')}
          </p>
        </div>

        {/* Timer Warning */}
        {remainingTime > 0 && (
          <div
            className={cn(
              alert.base,
              remainingTime < 120 ? alert.variant.warning : alert.variant.info,
              spacing.margin.bottom.content,
              layout.flex.center,
            )}
          >
            <Timer className={icon.size.sm} />
            <span className="body-small ml-inline">
              {t('timeRemaining')}: {formatTime(remainingTime)}
            </span>
          </div>
        )}

        {/* Instructions Panel */}
        {instructions !== null && (
          <InstructionsPanel
            instructions={instructions}
            tokenFilePath={tokenFilePath}
            title={t('instructions.title')}
            tokenFileLabel={t('instructions.tokenFile')}
          />
        )}

        {/* Form */}
        <form
          onSubmit={handleSubmit(onSubmit)}
          className={cn(
            'bg-surface-raised border border-surface-border shadow-2xl',
            radius.xl,
            spacing.pad.lg,
            spacing.stack.lg,
          )}
        >
          {/* Token Input */}
          <FormField id="recovery-token" label={t('token.label')} error={errors.token?.message}>
            {(control) => (
              <div className="relative">
                <KeyRound className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-text-muted" />
                <Input
                  {...control}
                  type="text"
                  className="pl-10 font-mono"
                  placeholder={t('token.placeholder')}
                  autoComplete="off"
                  spellCheck={false}
                  {...register('token')}
                />
              </div>
            )}
          </FormField>

          {/* New Password Input */}
          <PasswordField
            id="recovery-password"
            label={t('password.label')}
            register={register('password')}
            showPassword={showPassword}
            onToggleVisibility={() => setShowPassword(!showPassword)}
            placeholder={t('password.placeholder')}
            showPasswordLabel={t('buttons.showPassword')}
            hidePasswordLabel={t('buttons.hidePassword')}
            helperText={t('password.minLength', { count: 12 })}
            fieldError={errors.password}
          />

          {/* Confirm Password Input */}
          <PasswordField
            id="recovery-confirm-password"
            label={t('password.confirmLabel')}
            register={register('confirmPassword')}
            showPassword={showConfirmPassword}
            onToggleVisibility={() => setShowConfirmPassword(!showConfirmPassword)}
            placeholder={t('password.confirmPlaceholder')}
            showPasswordLabel={t('buttons.showPassword')}
            hidePasswordLabel={t('buttons.hidePassword')}
            fieldError={errors.confirmPassword}
          />

          {/* Submit error (network / server) */}
          <ActionErrorNotice error={submitError} wrapperTestId="recovery-error" />

          {/* Submit button */}
          <button
            type="submit"
            disabled={isSubmitting}
            className={cn(
              'w-full',
              button.size.md,
              'bg-brand-primary text-on-brand',
              radius.md,
              'font-medium hover:bg-brand-accent',
              'focus:outline-none focus:ring-2 focus:ring-brand-primary',
              'focus:ring-offset-2 focus:ring-offset-surface-base',
              'disabled:opacity-50 disabled:cursor-not-allowed',
            )}
          >
            {isSubmitting ? t('buttons.submitting') : t('buttons.submit')}
          </button>

          {/* Back to Login */}
          <button
            type="button"
            onClick={onBackToLogin}
            className={cn(
              'w-full',
              button.size.sm,
              'text-text-muted hover:text-text-primary',
              layout.flex.center,
            )}
          >
            <ArrowLeft className={icon.size.sm} />
            <span className="ml-inline">{t('buttons.backToLogin')}</span>
          </button>
        </form>

        {/* Security Note */}
        <p className={cn('caption text-text-muted text-center', spacing.margin.top.content)}>
          {t('securityNote')}
        </p>
      </div>
    </div>
  );
}

/**
 * Account tab of the Settings drawer.
 *
 * Wave 3 (#85) introduces MFA + WebAuthn. This is the user-facing surface
 * for enrolling / disabling the second factor and for adding passkeys. It was
 * a page of its own under an Account rail group with one item; it is account
 * configuration, so it lives in Settings. Kept intentionally compact — the
 * dominant UX is the login flow. The status loads each time the tab opens.
 */

import { valibotResolver } from '@hookform/resolvers/valibot';
import { Button } from '@mustardseednetworks/ui-shared/Button';
import { Card } from '@mustardseednetworks/ui-shared/Card';
import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { Input } from '@mustardseednetworks/ui-shared/Input';
import { Modal } from '@mustardseednetworks/ui-shared/Modal';
import { StatusPill } from '@mustardseednetworks/ui-shared/StatusPill';
import { useActionError } from '@mustardseednetworks/ui-shared/useActionError';
import { type ReactElement, useCallback, useEffect, useState } from 'react';
import { type SubmitHandler, useForm } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { type ApiError, toActionError } from '../../lib/apiError';
import { registerPasskey } from '../../lib/webauthn-register';
import { TotpDisableSchema } from '../../schemas/auth';
import { ActionErrorNotice } from '../ActionErrorNotice';
import { type MFAStatusResponse, mfaApi, type TotpSetupResponse } from './mfaApi';
import { TotpSetupModal } from './TotpSetupModal';

export function AccountSection(): ReactElement {
  const { t } = useTranslation(['security', 'common']);
  const [status, setStatus] = useState<MFAStatusResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<ApiError | null>(null);
  const [setupOpen, setSetupOpen] = useState(false);
  const [setupData, setSetupData] = useState<TotpSetupResponse | null>(null);
  const [passkeyBusy, setPasskeyBusy] = useState(false);
  const [passkeyMsg, setPasskeyMsg] = useState<string | null>(null);

  const refresh = useCallback(async (): Promise<void> => {
    try {
      const s = await mfaApi.status();
      setStatus(s);
      setError(null);
    } catch (err) {
      setError(toActionError(err));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    refresh().catch((err: unknown) => setError(toActionError(err)));
  }, [refresh]);

  const handleEnableTOTP = useCallback(async (): Promise<void> => {
    setError(null);
    try {
      const data = await mfaApi.totpSetup();
      setSetupData(data);
      setSetupOpen(true);
    } catch (err) {
      setError(toActionError(err));
    }
  }, []);

  const handleSetupComplete = useCallback(async (): Promise<void> => {
    setSetupOpen(false);
    setSetupData(null);
    await refresh();
  }, [refresh]);

  const handleAddPasskey = useCallback(async (): Promise<void> => {
    setPasskeyBusy(true);
    setPasskeyMsg(null);
    setError(null);
    try {
      await registerPasskey();
      setPasskeyMsg(t('passkeys.successMessage'));
      await refresh();
    } catch (err) {
      setError(toActionError(err));
    } finally {
      setPasskeyBusy(false);
    }
  }, [refresh, t]);

  if (loading) {
    return <div className="text-text-muted">{t('common:status.loading')}</div>;
  }

  return (
    <section className="stack-lg" data-testid="account-section">
      <ActionErrorNotice error={error} wrapperTestId="account-error" />

      <Card
        title={t('mfa.heading')}
        headerAction={
          status?.totpEnabled ? (
            <DisableTotpButton onDisabled={refresh} />
          ) : (
            <Button variant="primary" onClick={handleEnableTOTP}>
              {t('mfa.enableButton')}
            </Button>
          )
        }
      >
        <div className="mb-2">
          <StatusPill
            tone={status?.totpEnabled ? 'success' : 'unknown'}
            label={status?.totpEnabled ? t('mfa.statusEnabled') : t('mfa.statusDisabled')}
          />
        </div>
        <p className="text-sm text-text-muted">{t('mfa.description')}</p>
      </Card>

      <Card
        title={t('passkeys.heading')}
        headerAction={
          <Button variant="secondary" onClick={handleAddPasskey} loading={passkeyBusy}>
            {passkeyBusy ? t('passkeys.addingButton') : t('passkeys.addButton')}
          </Button>
        }
      >
        <p className="text-sm text-text-muted">{t('passkeys.description')}</p>
        <p data-testid="passkey-count" className="mt-1 text-xs text-text-muted">
          {t('passkeys.countLabel', { count: status?.webauthnCredentialCount ?? 0 })}
        </p>
        {passkeyMsg ? (
          <p className="mt-1 text-xs text-status-success-strong">{passkeyMsg}</p>
        ) : null}
      </Card>

      {setupOpen && setupData ? (
        <TotpSetupModal
          setup={setupData}
          onComplete={handleSetupComplete}
          onCancel={() => setSetupOpen(false)}
        />
      ) : null}
    </section>
  );
}

interface DisableTotpButtonProps {
  onDisabled: () => Promise<void>;
}

interface TotpDisableForm {
  password: string;
  code: string;
}

function DisableTotpButton({ onDisabled }: DisableTotpButtonProps): ReactElement {
  const { t } = useTranslation('security');
  const { t: tCommon } = useTranslation('common');
  const [open, setOpen] = useState(false);
  const {
    register,
    handleSubmit,
    reset,
    watch,
    formState: { errors, isSubmitting },
  } = useForm<TotpDisableForm>({
    resolver: valibotResolver(TotpDisableSchema),
    defaultValues: { password: '', code: '' },
    mode: 'onBlur',
  });

  // A refused disable stays in the dialog until the password or code is edited.
  const {
    error: submitError,
    setError: setSubmitError,
    clear,
  } = useActionError(watch(['password', 'code']));

  const onSubmit: SubmitHandler<TotpDisableForm> = async ({ password, code }) => {
    clear();
    try {
      await mfaApi.totpDisable(password, code);
      setOpen(false);
      reset();
      await onDisabled();
    } catch (err) {
      setSubmitError(toActionError(err));
    }
  };

  return (
    <>
      <Button variant="destructive" onClick={() => setOpen(true)}>
        {t('mfa.disableButton')}
      </Button>
      <Modal
        open={open}
        onClose={() => setOpen(false)}
        title={t('mfa.disable.title')}
        closeLabel={tCommon('buttons.close')}
        busy={isSubmitting}
        footer={
          <>
            <Button variant="secondary" onClick={() => setOpen(false)} disabled={isSubmitting}>
              {t('mfa.disable.cancelButton')}
            </Button>
            <Button
              type="submit"
              form="totp-disable-form"
              variant="destructive"
              loading={isSubmitting}
            >
              {t('mfa.disable.confirmButton')}
            </Button>
          </>
        }
      >
        <p className="text-sm text-text-muted">{t('mfa.disable.instructions')}</p>
        <form id="totp-disable-form" className="mt-4 stack-lg" onSubmit={handleSubmit(onSubmit)}>
          <FormField label={t('mfa.disable.passwordLabel')} error={errors.password?.message}>
            {(control) => (
              <Input
                {...control}
                type="password"
                autoComplete="current-password"
                {...register('password')}
              />
            )}
          </FormField>
          <FormField label={t('mfa.disable.codeLabel')} error={errors.code?.message}>
            {(control) => (
              <Input
                {...control}
                type="text"
                inputMode="numeric"
                pattern="[0-9]{6}"
                className="font-mono tracking-widest"
                {...register('code')}
              />
            )}
          </FormField>
          <ActionErrorNotice error={submitError} wrapperTestId="totp-disable-error" />
        </form>
      </Modal>
    </>
  );
}

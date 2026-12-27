/**
 * Confirms an update action that replaces Stem on the host (Install, Roll
 * back) with the administrator's password, like Restart (ADR-0013), and posts
 * it with the step-up grant.
 */

import { Button } from '@mustardseednetworks/ui-shared/Button';
import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { Input } from '@mustardseednetworks/ui-shared/Input';
import { Modal } from '@mustardseednetworks/ui-shared/Modal';
import { type ReactElement, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { type ApiError, failureFromResponse, toActionError } from '../../lib/apiError';
import { stepUpHeaders } from '../../lib/stepUp';
import { authFetch } from '../../stores/auth-store';
import type { UpdateState } from '../../types/generated/update-state';
import { ActionErrorNotice } from '../ActionErrorNotice';

interface UpdateStepUpDialogProps {
  open: boolean;
  endpoint: string;
  /** The version a rollback goes back to, as the dialog shows it. */
  version?: string;
  title: string;
  warning: string;
  confirmLabel: string;
  /** Prefix of the dialog's test IDs: `<testId>-dialog`, `-password`, `-confirm`, `-error`. */
  testId: string;
  onClose: () => void;
  onDone: (state: UpdateState) => void;
  /** Whether the card now says why the action was refused, and the dialog is closed. */
  onRefused: () => Promise<boolean>;
}

export function UpdateStepUpDialog({
  open,
  endpoint,
  version,
  title,
  warning,
  confirmLabel,
  testId,
  onClose,
  onDone,
  onRefused,
}: UpdateStepUpDialogProps): ReactElement {
  const { t } = useTranslation(['settings', 'common']);
  const [password, setPassword] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ApiError | null>(null);

  const close = (): void => {
    setPassword('');
    setError(null);
    onClose();
  };
  const confirm = async (): Promise<void> => {
    if (password === '' || busy) return;
    const entered = password;
    setPassword('');
    setBusy(true);
    setError(null);
    try {
      const headers = await stepUpHeaders(entered);
      const response = await authFetch(endpoint, {
        method: 'POST',
        body: JSON.stringify({ version }),
        headers,
      });
      if (!response.ok) {
        if (await onRefused()) return;
        setError(await failureFromResponse(response));
        return;
      }
      onDone((await response.json()) as UpdateState);
    } catch (thrown) {
      setError(toActionError(thrown));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open={open}
      onClose={close}
      title={title}
      closeLabel={t('common:buttons.close')}
      busy={busy}
      closeOnBackdrop={false}
      data-testid={`${testId}-dialog`}
      footer={
        <>
          <Button onClick={close} disabled={busy} data-autofocus="">
            {t('common:buttons.cancel')}
          </Button>
          <Button
            onClick={() => void confirm()}
            loading={busy}
            disabled={password === ''}
            data-testid={`${testId}-confirm`}
          >
            {confirmLabel}
          </Button>
        </>
      }
    >
      <form
        className="stack"
        onSubmit={(event) => {
          event.preventDefault();
          void confirm();
        }}
      >
        <p>{warning}</p>
        <FormField
          id={`${testId}-password`}
          label={t('settings:daemon.passwordLabel')}
          hint={t('settings:daemon.passwordHint')}
        >
          {(control) => (
            <Input
              {...control}
              type="password"
              autoComplete="current-password"
              value={password}
              disabled={busy}
              onChange={(event) => setPassword(event.target.value)}
              data-testid={`${testId}-password`}
            />
          )}
        </FormField>
        <ActionErrorNotice error={error} wrapperTestId={`${testId}-error`} />
      </form>
    </Modal>
  );
}

/**
 * Approve a host interface for test traffic, confirmed with the
 * administrator's password (D-STEM-95, ADR-0013). Opened by choosing an
 * interface the interface list marks as needing approval.
 */

import { Button } from '@mustardseednetworks/ui-shared/Button';
import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { Input } from '@mustardseednetworks/ui-shared/Input';
import { Modal } from '@mustardseednetworks/ui-shared/Modal';
import { type ReactElement, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { type ApiError, toActionError } from '../lib/apiError';
import { approveInterface } from '../lib/interfaceApproval';
import { ActionErrorNotice } from './ActionErrorNotice';

interface ApproveInterfaceDialogProps {
  /** The interface to approve; null keeps the dialog closed. */
  name: string | null;
  onApproved: (name: string) => void;
  onClose: () => void;
}

export function ApproveInterfaceDialog({
  name,
  onApproved,
  onClose,
}: ApproveInterfaceDialogProps): ReactElement {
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
    if (name === null || password === '' || busy) return;
    const entered = password;
    setPassword('');
    setBusy(true);
    setError(null);
    try {
      await approveInterface(name, entered);
      onApproved(name);
    } catch (err) {
      setError(toActionError(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open={name !== null}
      onClose={close}
      title={t('settings:interface.approveTitle', { name })}
      closeLabel={t('common:buttons.close')}
      busy={busy}
      closeOnBackdrop={false}
      data-testid="approve-interface-dialog"
      footer={
        <>
          <Button onClick={close} disabled={busy} data-autofocus="">
            {t('common:buttons.cancel')}
          </Button>
          <Button
            variant="primary"
            onClick={() => void confirm()}
            loading={busy}
            disabled={password === ''}
            data-testid="approve-interface-confirm"
          >
            {t('settings:interface.approveConfirm', { name })}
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
        <p>{t('settings:interface.approveBody', { name })}</p>
        <FormField
          id="approve-interface-password"
          label={t('settings:daemon.passwordLabel')}
          hint={t('settings:interface.approvePasswordHint')}
        >
          {(control) => (
            <Input
              {...control}
              type="password"
              autoComplete="current-password"
              value={password}
              disabled={busy}
              onChange={(event) => setPassword(event.target.value)}
              data-testid="approve-interface-password"
            />
          )}
        </FormField>
        <ActionErrorNotice error={error} wrapperTestId="approve-interface-error" />
      </form>
    </Modal>
  );
}

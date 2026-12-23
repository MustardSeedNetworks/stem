/**
 * Pair a device with its reflector by the code made there (ADR-0017), confirmed
 * with the administrator's password: it decides which device results are about.
 */

import { Button } from '@mustardseednetworks/ui-shared/Button';
import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { Input } from '@mustardseednetworks/ui-shared/Input';
import { Modal } from '@mustardseednetworks/ui-shared/Modal';
import { type ReactElement, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { type ApiError, toActionError } from '../../lib/apiError';
import { type Device, pairDevice } from '../../lib/devices';
import { ActionErrorNotice } from '../ActionErrorNotice';

const FORM_ID = 'pair-device-form';

interface PairDeviceDialogProps {
  device: Device;
  onClose: () => void;
  onPaired: () => void;
}

export function PairDeviceDialog({
  device,
  onClose,
  onPaired,
}: PairDeviceDialogProps): ReactElement {
  const { t } = useTranslation(['common', 'settings']);
  const [code, setCode] = useState('');
  const [password, setPassword] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ApiError | null>(null);

  const ready = code.trim() !== '' && password !== '' && !busy;
  const pair = async (): Promise<void> => {
    if (!ready) return;
    const entered = password;
    setPassword('');
    setBusy(true);
    setError(null);
    try {
      await pairDevice(device.id, code.trim(), entered);
      onPaired();
    } catch (thrown) {
      setError(toActionError(thrown));
      setBusy(false);
    }
  };

  return (
    <Modal
      open
      onClose={onClose}
      title={t('paired.dialogTitle', { name: device.name })}
      closeLabel={t('buttons.close')}
      busy={busy}
      closeOnBackdrop={false}
      data-testid="pair-device-dialog"
      footer={
        <>
          <Button onClick={onClose} disabled={busy} data-testid="pair-device-cancel">
            {t('buttons.cancel')}
          </Button>
          <Button
            variant="primary"
            type="submit"
            form={FORM_ID}
            loading={busy}
            disabled={!ready}
            data-testid="pair-device-confirm"
          >
            {t('paired.pair')}
          </Button>
        </>
      }
    >
      <form
        id={FORM_ID}
        className="stack"
        onSubmit={(event) => {
          event.preventDefault();
          void pair();
        }}
      >
        <p>{t('paired.dialogBody')}</p>
        <FormField label={t('paired.codeLabel')} hint={t('paired.codeHint')}>
          {(control) => (
            <Input
              {...control}
              // The code holds a secret, so it is not shown or remembered.
              type="password"
              autoComplete="off"
              value={code}
              disabled={busy}
              onChange={(event) => setCode(event.target.value)}
              data-autofocus=""
              data-testid="pair-device-code"
            />
          )}
        </FormField>
        <FormField label={t('settings:daemon.passwordLabel')} hint={t('paired.passwordHint')}>
          {(control) => (
            <Input
              {...control}
              type="password"
              autoComplete="current-password"
              value={password}
              disabled={busy}
              onChange={(event) => setPassword(event.target.value)}
              data-testid="pair-device-password"
            />
          )}
        </FormField>
        <ActionErrorNotice error={error} wrapperTestId="pair-device-error" />
      </form>
    </Modal>
  );
}

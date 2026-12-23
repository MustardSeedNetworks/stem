/**
 * Adds a device, or changes one. The daemon decides what a valid device is; a
 * refusal that names a field is shown at that field.
 */

import { Button } from '@mustardseednetworks/ui-shared/Button';
import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { Input } from '@mustardseednetworks/ui-shared/Input';
import { Modal } from '@mustardseednetworks/ui-shared/Modal';
import { type ReactElement, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { type ApiError, toActionError } from '../../lib/apiError';
import { type Device, saveDevice } from '../../lib/devices';
import { ActionErrorNotice } from '../ActionErrorNotice';

const MAX_NAME_LENGTH = 64;
const MAX_PORT = 65535;
const REFLECTOR_PORT = '3842';
const FORM_ID = 'device-form';
const FIELDS = ['name', 'address', 'port'];

interface DeviceDialogProps {
  /** The device to change; absent to add one. */
  device?: Device;
  onClose: () => void;
  onSaved: () => void;
}

export function DeviceDialog({ device, onClose, onSaved }: DeviceDialogProps): ReactElement {
  const { t } = useTranslation(['pages', 'common']);
  const [name, setName] = useState(device?.name ?? '');
  const [address, setAddress] = useState(device?.address ?? '');
  const [port, setPort] = useState(device ? String(device.port) : REFLECTOR_PORT);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ApiError | null>(null);

  const portNumber = Number(port);
  const portValid = Number.isInteger(portNumber) && portNumber >= 1 && portNumber <= MAX_PORT;
  const ready = name.trim() !== '' && address.trim() !== '' && portValid && !busy;

  const save = async (): Promise<void> => {
    if (!ready) return;
    setBusy(true);
    setError(null);
    try {
      await saveDevice(
        { name: name.trim(), address: address.trim(), port: portNumber },
        device?.id,
      );
      onSaved();
    } catch (err) {
      setError(toActionError(err));
      setBusy(false);
    }
  };

  const at = (field: string): { error?: string } =>
    error?.field === field ? { error: [error.message, error.hint].filter(Boolean).join(' ') } : {};
  const atField = FIELDS.includes(error?.field ?? '');

  return (
    <Modal
      open
      onClose={onClose}
      title={device ? t('pages:devices.editTitle') : t('pages:devices.addTitle')}
      closeLabel={t('common:buttons.close')}
      busy={busy}
      closeOnBackdrop={false}
      data-testid="device-dialog"
      footer={
        <>
          <Button onClick={onClose} disabled={busy} data-testid="device-cancel">
            {t('common:buttons.cancel')}
          </Button>
          <Button
            variant="primary"
            type="submit"
            form={FORM_ID}
            loading={busy}
            disabled={!ready}
            data-testid="device-save"
          >
            {t('pages:devices.save')}
          </Button>
        </>
      }
    >
      <form
        id={FORM_ID}
        className="stack-lg"
        onSubmit={(event) => {
          event.preventDefault();
          void save();
        }}
      >
        <FormField
          label={t('pages:devices.name')}
          hint={t('pages:devices.nameHint')}
          required
          {...at('name')}
        >
          {(control) => (
            <Input
              {...control}
              value={name}
              maxLength={MAX_NAME_LENGTH}
              disabled={busy}
              onChange={(event) => setName(event.target.value)}
              data-autofocus=""
              data-testid="device-name"
            />
          )}
        </FormField>
        <FormField
          label={t('pages:devices.address')}
          hint={t('pages:devices.addressHint')}
          required
          {...at('address')}
        >
          {(control) => (
            <Input
              {...control}
              value={address}
              disabled={busy}
              onChange={(event) => setAddress(event.target.value)}
              data-testid="device-address"
            />
          )}
        </FormField>
        <FormField
          label={t('pages:devices.port')}
          hint={t('pages:devices.portHint')}
          required
          {...(portValid ? at('port') : { error: t('pages:devices.badPort') })}
        >
          {(control) => (
            <Input
              {...control}
              type="number"
              min={1}
              max={MAX_PORT}
              value={port}
              disabled={busy}
              onChange={(event) => setPort(event.target.value)}
              data-testid="device-port"
            />
          )}
        </FormField>
        <ActionErrorNotice error={atField ? null : error} wrapperTestId="device-error" />
      </form>
    </Modal>
  );
}

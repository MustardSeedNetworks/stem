/**
 * Make a reflector's pairing code, confirmed with the administrator's password
 * (ADR-0017, ADR-0013). It says what replacing a code ends before it does.
 */

import { Button } from '@mustardseednetworks/ui-shared/Button';
import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { Input } from '@mustardseednetworks/ui-shared/Input';
import { Modal } from '@mustardseednetworks/ui-shared/Modal';
import { type ReactElement, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { type ApiError, toActionError } from '../lib/apiError';
import { makePairingCode } from '../lib/pairing';
import type { ReflectorPairingCode } from '../types/generated/reflector-pairing-code';
import { ActionErrorNotice } from './ActionErrorNotice';

interface MakePairingCodeDialogProps {
  open: boolean;
  /** A code is in use and stops working. */
  replaces: boolean;
  onMade: (answer: ReflectorPairingCode) => void;
  onClose: () => void;
}

export function MakePairingCodeDialog({
  open,
  replaces,
  onMade,
  onClose,
}: MakePairingCodeDialogProps): ReactElement {
  const { t } = useTranslation(['common', 'settings']);
  // The address this page came from is one that reaches this computer.
  const [host, setHost] = useState(() => window.location.hostname);
  const [limit, setLimit] = useState('');
  const [password, setPassword] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ApiError | null>(null);

  const close = (): void => {
    setPassword('');
    setError(null);
    onClose();
  };
  const ready = host.trim() !== '' && password !== '';
  const confirm = async (): Promise<void> => {
    if (!ready || busy) return;
    const entered = password;
    setPassword('');
    setBusy(true);
    setError(null);
    try {
      onMade(await makePairingCode(host.trim(), Number(limit), entered));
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
      title={replaces ? t('pairing.replace') : t('pairing.make')}
      closeLabel={t('buttons.close')}
      busy={busy}
      closeOnBackdrop={false}
      data-testid="make-pairing-code-dialog"
      footer={
        <>
          <Button onClick={close} disabled={busy} data-autofocus="">
            {t('buttons.cancel')}
          </Button>
          <Button
            variant="primary"
            onClick={() => void confirm()}
            loading={busy}
            disabled={!ready}
            data-testid="make-pairing-code-confirm"
          >
            {replaces ? t('pairing.replace') : t('pairing.make')}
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
        <p>{replaces ? t('pairing.replaceBody') : t('pairing.makeBody')}</p>
        <FormField id="pairing-host" label={t('pairing.hostLabel')} hint={t('pairing.hostHint')}>
          {(control) => (
            <Input
              {...control}
              value={host}
              disabled={busy}
              onChange={(event) => setHost(event.target.value)}
              data-testid="make-pairing-code-host"
            />
          )}
        </FormField>
        <FormField id="pairing-limit" label={t('pairing.limitLabel')} hint={t('pairing.limitHint')}>
          {(control) => (
            <Input
              {...control}
              type="number"
              min={1}
              value={limit}
              disabled={busy}
              onChange={(event) => setLimit(event.target.value)}
              data-testid="make-pairing-code-limit"
            />
          )}
        </FormField>
        <FormField
          id="pairing-password"
          label={t('settings:daemon.passwordLabel')}
          hint={t('pairing.passwordHint')}
        >
          {(control) => (
            <Input
              {...control}
              type="password"
              autoComplete="current-password"
              value={password}
              disabled={busy}
              onChange={(event) => setPassword(event.target.value)}
              data-testid="make-pairing-code-password"
            />
          )}
        </FormField>
        <ActionErrorNotice error={error} wrapperTestId="make-pairing-code-error" />
      </form>
    </Modal>
  );
}

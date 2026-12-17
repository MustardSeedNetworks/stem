/**
 * Restart Stem from Settings > Daemon, confirmed with the administrator's
 * password (ADR-0013). The dialog says first that restarting signs everyone
 * out and stops a running test; once the daemon accepts, AuthGate shows the
 * restart screen until Stem is back.
 */

import { Button } from '@mustardseednetworks/ui-shared/Button';
import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { Input } from '@mustardseednetworks/ui-shared/Input';
import { Modal } from '@mustardseednetworks/ui-shared/Modal';
import { type ReactElement, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { type ApiError, toActionError } from '../../lib/apiError';
import { restartStem } from '../../lib/restart';
import { useAuthStore } from '../../stores/auth-store';
import { ActionErrorNotice } from '../ActionErrorNotice';

export function RestartStem(): ReactElement {
  const { t } = useTranslation(['settings', 'common']);
  const [open, setOpen] = useState(false);
  const [password, setPassword] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ApiError | null>(null);

  const close = (): void => {
    setPassword('');
    setError(null);
    setOpen(false);
  };
  const confirm = async (): Promise<void> => {
    if (password === '' || busy) return;
    const entered = password;
    setPassword('');
    setBusy(true);
    setError(null);
    try {
      const since = await restartStem(entered);
      setOpen(false);
      useAuthStore.getState().beginRestart(since);
    } catch (err) {
      setError(toActionError(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="stack-sm" data-testid="restart-stem">
      <p className="text-xs text-text-muted">{t('settings:daemon.restartWhat')}</p>
      <div>
        <Button
          variant="secondary"
          size="sm"
          onClick={() => setOpen(true)}
          data-testid="restart-stem-open"
        >
          {t('settings:daemon.restart')}
        </Button>
      </div>
      <Modal
        open={open}
        onClose={close}
        title={t('settings:daemon.restartTitle')}
        closeLabel={t('common:buttons.close')}
        busy={busy}
        closeOnBackdrop={false}
        data-testid="restart-stem-dialog"
        footer={
          <>
            <Button onClick={close} disabled={busy} data-autofocus="">
              {t('common:buttons.cancel')}
            </Button>
            <Button
              variant="destructive"
              onClick={() => void confirm()}
              loading={busy}
              disabled={password === ''}
              data-testid="restart-stem-confirm"
            >
              {t('settings:daemon.restartConfirm')}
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
          <p data-testid="restart-stem-warning">{t('settings:daemon.restartWarning')}</p>
          <FormField
            id="restart-stem-password"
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
                data-testid="restart-stem-password"
              />
            )}
          </FormField>
          <ActionErrorNotice error={error} wrapperTestId="restart-stem-error" />
        </form>
      </Modal>
    </div>
  );
}

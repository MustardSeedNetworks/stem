/**
 * BackupSection — download the settings, and put a backup back. The restore
 * confirms with the password. Every page reads the settings it replaces, so
 * the dialog ends with a reload.
 */

import { Alert } from '@mustardseednetworks/ui-shared/Alert';
import { Button } from '@mustardseednetworks/ui-shared/Button';
import { Card } from '@mustardseednetworks/ui-shared/Card';
import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { Input } from '@mustardseednetworks/ui-shared/Input';
import { Modal } from '@mustardseednetworks/ui-shared/Modal';
import { type ReactElement, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { type ApiError, toActionError } from '../../lib/apiError';
import { downloadFile, restoreSettings, SETTINGS_BACKUP_ENDPOINT } from '../../lib/maintenance';
import { ActionErrorNotice } from '../ActionErrorNotice';

export function BackupSection(): ReactElement {
  const { t } = useTranslation('settings');
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ApiError | null>(null);

  const download = async (): Promise<void> => {
    setBusy(true);
    setError(null);
    try {
      await downloadFile(SETTINGS_BACKUP_ENDPOINT, 'stem-settings.json');
    } catch (err) {
      setError(toActionError(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Card title={t('backup.title')} data-testid="settings-backup">
      <div className="stack-sm">
        <p className="text-xs text-text-muted">{t('backup.what')}</p>
        <div className="flex flex-wrap gap-2">
          <Button
            variant="secondary"
            size="sm"
            loading={busy}
            onClick={() => void download()}
            data-testid="backup-download"
          >
            {t('backup.download')}
          </Button>
          <Button
            variant="secondary"
            size="sm"
            onClick={() => setOpen(true)}
            data-testid="restore-open"
          >
            {t('backup.restore')}
          </Button>
        </div>
        <ActionErrorNotice error={error} wrapperTestId="backup-error" />
      </div>
      {open ? <RestoreDialog onClose={() => setOpen(false)} /> : null}
    </Card>
  );
}

function RestoreDialog({ onClose }: { onClose: () => void }): ReactElement {
  const { t } = useTranslation(['settings', 'common']);
  const [file, setFile] = useState<File | null>(null);
  const [password, setPassword] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ApiError | null>(null);
  // What did not carry over; null until the restore succeeded.
  const [warning, setWarning] = useState<string | null>(null);
  const restored = warning !== null;

  const confirm = async (): Promise<void> => {
    if (file === null || password === '' || busy || restored) return;
    const entered = password;
    setPassword('');
    setBusy(true);
    setError(null);
    try {
      setWarning(await restoreSettings(await file.text(), entered));
    } catch (err) {
      setError(toActionError(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open
      onClose={onClose}
      title={t('settings:backup.restoreTitle')}
      closeLabel={t('common:buttons.close')}
      busy={busy || restored}
      closeOnBackdrop={false}
      data-testid="restore-dialog"
      footer={
        restored ? (
          <Button
            variant="primary"
            onClick={() => window.location.reload()}
            data-testid="restore-reload"
          >
            {t('settings:backup.reload')}
          </Button>
        ) : (
          <>
            <Button onClick={onClose} disabled={busy}>
              {t('common:buttons.cancel')}
            </Button>
            <Button
              variant="destructive"
              onClick={() => void confirm()}
              loading={busy}
              disabled={file === null || password === ''}
              data-testid="restore-confirm"
            >
              {t('settings:backup.restoreConfirm')}
            </Button>
          </>
        )
      }
    >
      {restored ? (
        <div className="stack" data-testid="restore-done">
          <p>{t('settings:backup.restored')}</p>
          {warning === '' ? null : <Alert tone="warning">{warning}</Alert>}
        </div>
      ) : (
        <form
          className="stack"
          onSubmit={(event) => {
            event.preventDefault();
            void confirm();
          }}
        >
          <p>{t('settings:backup.restoreWarning')}</p>
          <FormField id="restore-file" label={t('settings:backup.file')}>
            {(control) => (
              <Input
                {...control}
                type="file"
                accept="application/json,.json"
                disabled={busy}
                onChange={(event) => setFile(event.target.files?.[0] ?? null)}
                data-testid="restore-file"
              />
            )}
          </FormField>
          <FormField id="restore-password" label={t('settings:daemon.passwordLabel')}>
            {(control) => (
              <Input
                {...control}
                type="password"
                autoComplete="current-password"
                value={password}
                disabled={busy}
                onChange={(event) => setPassword(event.target.value)}
                data-testid="restore-password"
              />
            )}
          </FormField>
          <ActionErrorNotice error={error} wrapperTestId="restore-error" />
        </form>
      )}
    </Modal>
  );
}

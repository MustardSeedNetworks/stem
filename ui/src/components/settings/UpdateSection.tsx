/**
 * UpdateSection Component
 *
 * Settings > Updates (ADR-0012): two opt-ins, both off until an operator
 * turns them on. With checking on, the daemon looks for a newer release and
 * this card shows it with an Install button; Install asks for the password
 * (ADR-0013) and hands the install to the root-owned update trigger. The
 * daemon itself never installs.
 */

import { Button } from '@mustardseednetworks/ui-shared/Button';
import { Card } from '@mustardseednetworks/ui-shared/Card';
import { FormField } from '@mustardseednetworks/ui-shared/FormField';
import { Input } from '@mustardseednetworks/ui-shared/Input';
import { Modal } from '@mustardseednetworks/ui-shared/Modal';
import { Toggle } from '@mustardseednetworks/ui-shared/Toggle';
import { useActionError } from '@mustardseednetworks/ui-shared/useActionError';
import type { ReactElement } from 'react';
import { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { type ApiError, failureFromResponse, toActionError } from '../../lib/apiError';
import { stepUpHeaders } from '../../lib/stepUp';
import { authFetch } from '../../stores/auth-store';
import type { Status, UpdateState } from '../../types/generated/update-state';
import { ActionErrorNotice } from '../ActionErrorNotice';

export const UPDATE_ENDPOINT = '/api/v1/update';
export const UPDATE_SETTINGS_ENDPOINT = '/api/v1/update/settings';
export const UPDATE_CHECK_ENDPOINT = '/api/v1/update/check';
export const UPDATE_INSTALL_ENDPOINT = '/api/v1/update/install';

type Opt = { check: boolean; automatic: boolean };

export function UpdateSection(): ReactElement {
  const { t } = useTranslation(['common', 'settings', 'errors']);
  const [state, setState] = useState<UpdateState | null>(null);
  const [busy, setBusy] = useState(false);
  const [loadError, setLoadError] = useState<ApiError | null>(null);
  const [installOpen, setInstallOpen] = useState(false);
  // A failed action stays beside the card until the opt-ins change again.
  const {
    error: actionError,
    setError: setActionError,
    clear: clearActionError,
  } = useActionError([state?.settings.check, state?.settings.automatic]);

  const load = useCallback(async (): Promise<void> => {
    try {
      const response = await authFetch(UPDATE_ENDPOINT);
      if (!response.ok) {
        setLoadError(await failureFromResponse(response));
        return;
      }
      setState((await response.json()) as UpdateState);
      setLoadError(null);
    } catch (thrown) {
      setLoadError(toActionError(thrown));
    }
  }, []);

  useEffect(() => {
    load().catch((thrown: unknown) => setLoadError(toActionError(thrown)));
  }, [load]);

  // send runs one update action and shows the state the daemon answers with.
  const send = async (url: string, init: RequestInit): Promise<boolean> => {
    setBusy(true);
    clearActionError();
    try {
      const response = await authFetch(url, init);
      if (!response.ok) {
        setActionError(await failureFromResponse(response));
        return false;
      }
      setState((await response.json()) as UpdateState);
      return true;
    } catch (thrown) {
      setActionError(toActionError(thrown));
      return false;
    } finally {
      setBusy(false);
    }
  };

  const save = (opt: Opt): void => {
    void send(UPDATE_SETTINGS_ENDPOINT, { method: 'PUT', body: JSON.stringify(opt) });
  };

  // outcomeText says how the last update attempt ended. The verb writes an
  // outcome the UI does not know only if the two disagree; it is shown as is.
  const outcomeText = (attempt: Status): string => {
    const vars = {
      from: attempt.from,
      to: attempt.to ?? '',
      at: new Date(attempt.at).toLocaleString(),
    };
    switch (attempt.outcome) {
      case 'installed':
        return t('settings:update.outcome.installed', vars);
      case 'up_to_date':
        return t('settings:update.outcome.up_to_date', vars);
      case 'rolled_back':
        return t('settings:update.outcome.rolled_back', vars);
      case 'failed':
        return t('settings:update.outcome.failed', vars);
      case 'run_active':
        return t('settings:update.outcome.run_active', vars);
      default:
        return attempt.outcome;
    }
  };

  const settings = state?.settings;
  const availability = state?.availability ?? null;
  const attempt = state?.lastAttempt ?? null;

  return (
    <Card title={t('settings:update.sectionTitle')}>
      <div className="stack" data-testid="settings-update-section">
        {state && settings ? (
          <>
            <Toggle
              label={t('settings:update.check')}
              description={t('settings:update.checkDesc')}
              checked={settings.check}
              disabled={busy}
              onChange={(check): void => save({ check, automatic: check && settings.automatic })}
              data-testid="settings-update-check"
            />
            <Toggle
              label={t('settings:update.automatic')}
              description={t('settings:update.automaticDesc')}
              checked={settings.automatic}
              disabled={busy || !settings.check}
              onChange={(automatic): void => save({ check: settings.check, automatic })}
              data-testid="settings-update-automatic"
            />
            <div className="flex justify-between text-sm">
              <span className="text-text-muted">{t('settings:update.source')}</span>
              <span className="font-mono text-xs" data-testid="settings-update-source">
                {settings.source}
              </span>
            </div>
            {settings.check && (
              <div className="stack-sm" data-testid="settings-update-availability">
                <p className="text-sm">
                  {availability === null
                    ? t('settings:update.notChecked')
                    : availability.error
                      ? t('settings:update.checkFailed', { error: availability.error })
                      : availability.available
                        ? t('settings:update.available', { version: availability.latest })
                        : t('settings:update.upToDate', { version: availability.running })}
                </p>
                {availability?.available && availability.notesUrl && (
                  <a
                    href={availability.notesUrl}
                    target="_blank"
                    rel="noreferrer"
                    className="text-sm underline"
                    data-testid="settings-update-notes"
                  >
                    {t('settings:update.notes')}
                  </a>
                )}
                {state.requestPending && (
                  <p className="text-sm text-text-muted" data-testid="settings-update-pending">
                    {state.runActive
                      ? t('settings:update.waitingForRun')
                      : t('settings:update.installing')}
                  </p>
                )}
                <div className="flex gap-2">
                  <Button
                    variant="secondary"
                    size="sm"
                    loading={busy}
                    onClick={() => void send(UPDATE_CHECK_ENDPOINT, { method: 'POST', body: '{}' })}
                    data-testid="settings-update-check-now"
                  >
                    {t('settings:update.checkNow')}
                  </Button>
                  {availability?.available && !state.requestPending && (
                    <Button
                      size="sm"
                      disabled={busy}
                      onClick={() => setInstallOpen(true)}
                      data-testid="settings-update-install"
                    >
                      {t('settings:update.install', { version: availability.latest })}
                    </Button>
                  )}
                </div>
              </div>
            )}
            {attempt && (
              <p className="text-xs text-text-muted" data-testid="settings-update-last-attempt">
                {outcomeText(attempt)}
                {attempt.error ? ` ${attempt.error}` : ''}
              </p>
            )}
          </>
        ) : (
          !loadError && (
            <div className="text-sm text-text-muted">{t('settings:update.loading')}</div>
          )
        )}
        <ActionErrorNotice error={actionError ?? loadError} wrapperTestId="settings-update-error" />
      </div>
      {availability?.available && (
        <InstallDialog
          open={installOpen}
          version={availability.latest ?? ''}
          onClose={() => setInstallOpen(false)}
          onInstalled={(next) => {
            setState(next);
            setInstallOpen(false);
          }}
        />
      )}
    </Card>
  );
}

type InstallDialogProps = {
  open: boolean;
  version: string;
  onClose: () => void;
  onInstalled: (state: UpdateState) => void;
};

// InstallDialog confirms Install with the administrator's password: the
// install replaces stem on the host, like Restart (ADR-0013).
function InstallDialog({ open, version, onClose, onInstalled }: InstallDialogProps): ReactElement {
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
      const response = await authFetch(UPDATE_INSTALL_ENDPOINT, {
        method: 'POST',
        body: '{}',
        headers,
      });
      if (!response.ok) {
        setError(await failureFromResponse(response));
        return;
      }
      onInstalled((await response.json()) as UpdateState);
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
      title={t('settings:update.installTitle', { version })}
      closeLabel={t('common:buttons.close')}
      busy={busy}
      closeOnBackdrop={false}
      data-testid="settings-update-install-dialog"
      footer={
        <>
          <Button onClick={close} disabled={busy} data-autofocus="">
            {t('common:buttons.cancel')}
          </Button>
          <Button
            onClick={() => void confirm()}
            loading={busy}
            disabled={password === ''}
            data-testid="settings-update-install-confirm"
          >
            {t('settings:update.installConfirm')}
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
        <p>{t('settings:update.installWarning')}</p>
        <FormField
          id="settings-update-install-password"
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
              data-testid="settings-update-install-password"
            />
          )}
        </FormField>
        <ActionErrorNotice error={error} wrapperTestId="settings-update-install-error" />
      </form>
    </Modal>
  );
}

/**
 * UpdateSection Component
 *
 * Settings > Updates (ADR-0012): the update mode, Off, Check and notify (the
 * default) or Install automatically. While updates are on, the daemon looks
 * for a newer release and this card shows it with its release notes and an
 * Install button. After an update, Roll back restores the previous release
 * and its data. Both ask for the password (ADR-0013) and hand the work to the
 * root-owned update trigger. The daemon itself never installs.
 */

import { Alert } from '@mustardseednetworks/ui-shared/Alert';
import { Button } from '@mustardseednetworks/ui-shared/Button';
import { Card } from '@mustardseednetworks/ui-shared/Card';
import { RadioGroup } from '@mustardseednetworks/ui-shared/RadioGroup';
import { useActionError } from '@mustardseednetworks/ui-shared/useActionError';
import { useLocale } from '@mustardseednetworks/ui-shared/useLocale';
import type { ReactElement } from 'react';
import { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { type ApiError, failureFromResponse, toActionError } from '../../lib/apiError';
import { authFetch } from '../../stores/auth-store';
import type { Status, UpdateSettings, UpdateState } from '../../types/generated/update-state';
import { logWarn } from '../../utils/logger';
import { ActionErrorNotice } from '../ActionErrorNotice';
import { UndoneUpdateSection } from './UndoneUpdateSection';
import { UpdateChangelog } from './UpdateChangelog';
import { UpdaterDown } from './UpdaterDown';
import { UpdateStepUpDialog } from './UpdateStepUpDialog';

export const UPDATE_ENDPOINT = '/api/v1/update';
export const UPDATE_SETTINGS_ENDPOINT = '/api/v1/update/settings';
export const UPDATE_CHECK_ENDPOINT = '/api/v1/update/check';
export const UPDATE_INSTALL_ENDPOINT = '/api/v1/update/install';
export const UPDATE_ROLLBACK_ENDPOINT = '/api/v1/update/rollback';

type Mode = NonNullable<UpdateSettings['mode']>;
type Dialog = 'install' | 'rollback' | null;

const modes: readonly Mode[] = ['off', 'check', 'automatic'];

function isMode(value: string): value is Mode {
  return (modes as readonly string[]).includes(value);
}

// The undone notice says the same and more, so the attempt that led to it, or
// that passed the release over since, is not repeated below it. Another copy that
// had the data is news that the notice does not have.
function attemptBesideUndone({ lastAttempt, undone }: UpdateState): Status | null {
  const told =
    lastAttempt?.cause !== 'in_use' &&
    (lastAttempt?.outcome === 'held' || lastAttempt?.cause !== undefined);
  return told && undone !== null && lastAttempt?.to === undone.version ? null : lastAttempt;
}

function LastAttempt({
  attempt,
  waiting,
}: {
  attempt: Status | null;
  waiting: boolean;
}): ReactElement | null {
  const { t } = useTranslation('settings');
  const locale = useLocale();
  if (attempt === null) {
    return null;
  }

  // outcomeText says how the last update attempt ended. The
  // daemon sends an outcome the UI does not know only if the two disagree; it
  // is shown as is.
  const outcomeText = (): string => {
    const vars = {
      from: attempt.from,
      to: attempt.to ?? '',
      at: new Date(attempt.at).toLocaleString(locale),
    };
    switch (attempt.outcome) {
      case 'installed':
        return t('update.outcome.installed', vars);
      case 'up_to_date':
        return t('update.outcome.up_to_date', vars);
      case 'rolled_back':
        return t('update.outcome.rolled_back', vars);
      case 'failed':
        return t('update.outcome.failed', vars);
      case 'run_active':
        return t('update.outcome.run_active', vars);
      case 'reverted':
        return t('update.outcome.reverted', vars);
      case 'rollback_refused':
        return t('update.outcome.rollback_refused', vars);
      case 'held':
        return t('update.outcome.held', vars);
      case 'unsettled':
        return waiting ? t('update.waiting', vars) : t('update.outcome.unsettled', vars);
      case 'not_taken':
        return t('update.outcome.not_taken', vars);
      default:
        return attempt.outcome;
    }
  };

  const reason = (): string => {
    if (attempt.cause !== 'in_use') {
      return attempt.error ?? '';
    }
    return attempt.process
      ? t('update.outcome.in_use_process', { process: String(attempt.process) })
      : t('update.outcome.in_use');
  };

  return (
    <p className="text-xs text-text-muted" data-testid="settings-update-last-attempt">
      {outcomeText()} {reason()}
    </p>
  );
}

export function UpdateSection(): ReactElement {
  const { t } = useTranslation(['common', 'settings', 'errors']);
  const locale = useLocale();
  const [state, setState] = useState<UpdateState | null>(null);
  const [busy, setBusy] = useState(false);
  const [loadError, setLoadError] = useState<ApiError | null>(null);
  const [dialog, setDialog] = useState<Dialog>(null);
  // A failed action stays beside the card until the mode changes again.
  const {
    error: actionError,
    setError: setActionError,
    clear: clearActionError,
  } = useActionError([state?.settings.mode], { normalise: toActionError });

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
  const send = async (url: string, init: RequestInit): Promise<void> => {
    setBusy(true);
    clearActionError();
    try {
      const response = await authFetch(url, init);
      if (!response.ok) {
        setActionError(await failureFromResponse(response));
        return;
      }
      setState((await response.json()) as UpdateState);
    } catch (thrown) {
      setActionError(toActionError(thrown));
    } finally {
      setBusy(false);
    }
  };

  const pendingText = (current: UpdateState): string => {
    if (current.pendingAction === 'rollback') {
      return t('settings:update.rollingBack');
    }
    if (current.waitingFor === 'reflector_in_use') {
      return t('settings:update.waitingForReflectorIdle');
    }
    return current.runActive ? t('settings:update.waitingForRun') : t('settings:update.installing');
  };

  const modeOptions = [
    {
      value: 'off',
      label: t('settings:update.mode.off'),
      description: t('settings:update.mode.offDesc'),
      'data-testid': 'settings-update-mode-off',
    },
    {
      value: 'check',
      label: t('settings:update.mode.check'),
      description: t('settings:update.mode.checkDesc'),
      'data-testid': 'settings-update-mode-check',
    },
    {
      value: 'automatic',
      label: t('settings:update.mode.automatic'),
      description: t('settings:update.mode.automaticDesc'),
      'data-testid': 'settings-update-mode-automatic',
    },
  ];

  const settings = state?.settings;
  const availability = state?.availability ?? null;
  const attempt = state?.lastAttempt ?? null;
  const rollback = state?.rollback ?? null;
  // An automatic install a run blocked stays queued even when nothing is
  // newer; it finds nothing to install, so it is not shown as waiting.
  const pending =
    state?.pendingAction === 'install' && !availability?.available
      ? null
      : (state?.pendingAction ?? null);
  const done = (next: UpdateState): void => {
    setState(next);
    setDialog(null);
  };
  // A refusal because nothing on the host would start the update is part of the
  // state, which says what helps in the user's language: the card shows that.
  const refused = async (): Promise<boolean> => {
    try {
      const response = await authFetch(UPDATE_ENDPOINT);
      if (!response.ok) return false;
      const next = (await response.json()) as UpdateState;
      if (!next.updater) return false;
      done(next);
      return true;
    } catch (error) {
      // The dialog shows the refusal it already has.
      logWarn('update-state-after-refusal', {
        component: 'UpdateSection',
        additionalData: { error: error instanceof Error ? error.message : 'read failed' },
      });
      return false;
    }
  };

  return (
    <Card title={t('settings:update.sectionTitle')}>
      <div className="stack" data-testid="settings-update-section">
        {state && settings ? (
          <>
            {state.cutShort && attempt && (
              <Alert
                tone="error"
                title={t('settings:update.cutShort')}
                data-testid="settings-update-cut-short"
              >
                <p>{t('settings:update.cutShortDesc', { to: attempt.to ?? '' })}</p>
              </Alert>
            )}
            {settings.mode === null && (
              <Alert
                tone="warning"
                title={t('settings:update.chooseAgain')}
                data-testid="settings-update-choose-again"
              >
                <p>{t('settings:update.chooseAgainDesc')}</p>
              </Alert>
            )}
            <RadioGroup
              label={t('settings:update.mode.label')}
              name="updateMode"
              value={settings.mode ?? ''}
              disabled={busy}
              onValueChange={(value) => {
                if (isMode(value) && value !== settings.mode) {
                  void send(UPDATE_SETTINGS_ENDPOINT, {
                    method: 'PUT',
                    body: JSON.stringify({ mode: value }),
                  });
                }
              }}
              options={modeOptions}
            />
            <div className="flex justify-between text-sm">
              <span className="text-text-muted">{t('settings:update.source')}</span>
              <span className="font-mono text-xs" data-testid="settings-update-source">
                {settings.source}
              </span>
            </div>
            {state.undone && (
              <UndoneUpdateSection undone={state.undone} mode={settings.mode ?? 'off'} />
            )}
            {settings.mode !== null && settings.mode !== 'off' && (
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
                {availability?.available && availability.latest ? (
                  <UpdateChangelog target={availability.latest} />
                ) : null}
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
                  {availability?.available && pending === null && (
                    <Button
                      size="sm"
                      disabled={busy}
                      onClick={() => setDialog('install')}
                      data-testid="settings-update-install"
                    >
                      {t('settings:update.install', { version: availability.latest })}
                    </Button>
                  )}
                </div>
              </div>
            )}
            {pending !== null && (
              <p className="text-sm text-text-muted" data-testid="settings-update-pending">
                {pendingText(state)}
              </p>
            )}
            {rollback && pending === null && (
              <div>
                <Button
                  variant="secondary"
                  size="sm"
                  disabled={busy || state.runActive}
                  onClick={() => setDialog('rollback')}
                  data-testid="settings-update-rollback"
                >
                  {t('settings:update.rollback', { version: rollback.version })}
                </Button>
                {state.runActive && (
                  <p
                    className="text-xs text-text-muted"
                    data-testid="settings-update-rollback-run-active"
                  >
                    {t('settings:update.rollbackRunActive')}
                  </p>
                )}
              </div>
            )}
            <UpdaterDown state={state} />
            <LastAttempt attempt={attemptBesideUndone(state)} waiting={state.waiting} />
          </>
        ) : (
          !loadError && (
            <div className="text-sm text-text-muted">{t('settings:update.loading')}</div>
          )
        )}
        <ActionErrorNotice error={actionError ?? loadError} wrapperTestId="settings-update-error" />
      </div>
      {availability?.available && (
        <UpdateStepUpDialog
          open={dialog === 'install'}
          endpoint={UPDATE_INSTALL_ENDPOINT}
          title={t('settings:update.installTitle', { version: availability.latest ?? '' })}
          warning={t('settings:update.installWarning')}
          confirmLabel={t('settings:update.installConfirm')}
          testId="settings-update-install"
          onClose={() => setDialog(null)}
          onDone={done}
          onRefused={refused}
        />
      )}
      {rollback && (
        <UpdateStepUpDialog
          open={dialog === 'rollback'}
          endpoint={UPDATE_ROLLBACK_ENDPOINT}
          version={rollback.version}
          title={t('settings:update.rollbackTitle', { version: rollback.version })}
          warning={t('settings:update.rollbackWarning', {
            version: rollback.version,
            at: new Date(rollback.at).toLocaleString(locale),
          })}
          confirmLabel={t('settings:update.rollbackConfirm')}
          testId="settings-update-rollback"
          onClose={() => setDialog(null)}
          onDone={done}
          onRefused={refused}
        />
      )}
    </Card>
  );
}

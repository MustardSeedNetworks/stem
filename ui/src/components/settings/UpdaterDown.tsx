/**
 * Why the updater on this host would not take Install or Roll back, and what
 * helps: the package again, the command that switches it on, or its log and the
 * command that starts it again. Shown only where one of the two is offered.
 */

import { Alert } from '@mustardseednetworks/ui-shared/Alert';
import { HostCommand } from '@mustardseednetworks/ui-shared/HostCommand';
import type { ReactElement } from 'react';
import { useTranslation } from 'react-i18next';
import type { UpdateState } from '../../types/generated/update-state';

export function UpdaterDown({ state }: { state: UpdateState }): ReactElement | null {
  const { t } = useTranslation(['settings', 'common']);
  const { availability, rollback, updater } = state;
  if (!updater || !(availability?.available || rollback)) {
    return null;
  }
  const { name, fix, log, shell } = updater;
  const text = {
    missing: t('update.updater.missing', { name }),
    off: t('update.updater.off', { name }),
    failed: t('update.updater.failed', { name }),
  }[updater.state];
  const host = {
    where:
      shell === 'powershell-admin' ? t('update.updater.powershell') : t('update.updater.terminal'),
    labels: {
      copy: t('common:actionError.copy'),
      copied: t('common:actionError.copied'),
      failed: t('common:actionError.copyFailed'),
    },
  };
  return (
    <Alert
      tone="error"
      title={t('update.updater.title')}
      data-testid="settings-update-updater-down"
    >
      <div className="stack-sm">
        <p>{text}</p>
        {log ? (
          <>
            <p>{t('update.updater.log')}</p>
            <HostCommand {...host} command={log} data-testid="settings-update-updater-log" />
          </>
        ) : null}
        {fix ? (
          <>
            {log ? <p>{t('update.updater.again')}</p> : null}
            <HostCommand {...host} command={fix} data-testid="settings-update-updater-fix" />
          </>
        ) : null}
        <p>{t('update.updater.retry')}</p>
      </div>
    </Alert>
  );
}

import { Alert } from '@mustardseednetworks/ui-shared/Alert';
import type { ConnectionState } from '@mustardseednetworks/ui-shared/useConnectionStatus';
import type { ReactElement } from 'react';
import { useTranslation } from 'react-i18next';

/**
 * Banner shown while the daemon does not answer. It renders nothing in any
 * other state, including the first check, so a slow start does not flash it.
 */
export function DaemonUnreachableBanner({
  status,
}: {
  status: ConnectionState;
}): ReactElement | null {
  const { t } = useTranslation('common');
  if (status !== 'disconnected') {
    return null;
  }
  return (
    <Alert tone="error" className="mb-4" data-testid="daemon-unreachable-banner">
      {t('connection.unreachable')}
    </Alert>
  );
}

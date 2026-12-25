/**
 * A paid license that ends within 30 days or has ended, on every page: without
 * it the first sign is a test that no longer starts. From 7 days on it is an
 * alert, and only before that can it be closed, for this browser session.
 */

import { Alert } from '@mustardseednetworks/ui-shared/Alert';
import { useLocale } from '@mustardseednetworks/ui-shared/useLocale';
import { type ReactElement, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useLicense } from '../contexts/LicenseContext';
import type { LicenseStatus } from '../types/generated/license-status';

/** Holds the end of the license whose notice was closed: another one gets its own. */
const CLOSED_KEY = 'stem-license-notice-closed';

/** When the license ends or ended, what still works then, and how to renew. */
export function LicenseTerm({ status }: { status: LicenseStatus }): ReactElement | null {
  const { t } = useTranslation('common');
  const locale = useLocale();
  if (!status.expiresAt || !status.term || status.term === 'active') {
    return null;
  }
  // In UTC, as on the command line.
  const date = new Date(status.expiresAt).toLocaleDateString(locale, { timeZone: 'UTC' });
  return (
    <div className="stack-xs text-sm" data-testid="license-term">
      <p>
        {status.term === 'expired'
          ? t('license.notice.expired', { date })
          : t('license.notice.ending', { date, count: Math.max(status.daysRemaining, 1) })}
      </p>
      <p>{t('license.notice.renew')}</p>
    </div>
  );
}

export function LicenseNotice(): ReactElement | null {
  const { t } = useTranslation('common');
  const { status } = useLicense();
  const [closed, setClosed] = useState(() => sessionStorage.getItem(CLOSED_KEY));
  if (!status?.term || status.term === 'active') {
    return null;
  }
  const shared = { className: 'mb-4', 'data-testid': 'license-notice' };
  if (status.term !== 'ending') {
    return (
      <Alert tone="error" {...shared}>
        <LicenseTerm status={status} />
      </Alert>
    );
  }
  const end = status.expiresAt ?? '';
  if (closed === end) {
    return null;
  }
  return (
    <Alert
      tone="warning"
      {...shared}
      dismissLabel={t('license.notice.close')}
      onDismiss={() => {
        sessionStorage.setItem(CLOSED_KEY, end);
        setClosed(end);
      }}
    >
      <LicenseTerm status={status} />
    </Alert>
  );
}

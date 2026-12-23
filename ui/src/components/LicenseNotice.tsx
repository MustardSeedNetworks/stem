/**
 * A paid license that ends within 30 days or has ended, on every page: without
 * it the first sign is a test that no longer starts. From 7 days on it is an
 * alert.
 */

import { Alert } from '@mustardseednetworks/ui-shared/Alert';
import { useLocale } from '@mustardseednetworks/ui-shared/useLocale';
import type { ReactElement } from 'react';
import { useTranslation } from 'react-i18next';
import { useLicense } from '../contexts/LicenseContext';
import type { LicenseStatus } from '../types/generated/license-status';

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
          : t('license.notice.ending', { date, count: status.daysRemaining })}
      </p>
      <p>{t('license.notice.renew')}</p>
    </div>
  );
}

export function LicenseNotice(): ReactElement | null {
  const { status } = useLicense();
  if (!status?.term || status.term === 'active') {
    return null;
  }
  return (
    <Alert
      tone={status.term === 'ending' ? 'warning' : 'error'}
      className="mb-4"
      data-testid="license-notice"
    >
      <LicenseTerm status={status} />
    </Alert>
  );
}

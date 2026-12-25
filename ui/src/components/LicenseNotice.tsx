/**
 * One notice about the license on every page: that it or the trial does not
 * work, or else that it ends within 30 days. Without it the first sign is a
 * test that no longer starts. Two can be closed: the end more than 7 days
 * ahead, for this browser session, and a trial that ended, in this browser.
 */

import { Alert } from '@mustardseednetworks/ui-shared/Alert';
import { useLocale } from '@mustardseednetworks/ui-shared/useLocale';
import { type ReactElement, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useLicense } from '../contexts/LicenseContext';
import { licenseEnd } from '../lib/licenseEnd';
import { licenseReason } from '../lib/licenseReason';
import type { LicenseStatus } from '../types/generated/license-status';

/** When the license ends or ended, what still works then, and how to renew. */
export function LicenseTerm({ status }: { status: LicenseStatus }): ReactElement | null {
  const { t } = useTranslation('common');
  const locale = useLocale();
  if (!status.expiresAt || !status.term || status.term === 'active') {
    return null;
  }
  const date = licenseEnd(status.expiresAt, locale);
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

/** A hint with its commands in the code font: the text font draws `--` as one dash. */
function HintText({ text }: { text: string }): ReactElement {
  const parts = text.split('`').map((part, index) => ({ part, command: index % 2 === 1 }));
  return (
    <p>
      {parts.map(({ part, command }) =>
        command ? (
          <code key={part} className="break-words rounded bg-surface-sunken px-1 font-mono text-xs">
            {part}
          </code>
        ) : (
          part
        ),
      )}
    </p>
  );
}

/** Why the saved license or trial is not in force; LicenseTerm says when one expired. */
export function LicenseProblem({ status }: { status: LicenseStatus }): ReactElement | null {
  const { t } = useTranslation('errors');
  const reason = licenseReason(status.reason);
  if (status.activated || status.term === 'expired' || !reason) {
    return null;
  }
  return (
    <div className="stack-xs text-sm" data-testid="license-problem">
      <p>{t(`license.reason.${reason}.message`)}</p>
      <HintText text={t(`license.reason.${reason}.hint`)} />
    </div>
  );
}

interface Notice {
  tone: 'error' | 'warning';
  /** Where closing it is kept, if it can be closed. */
  closing?: { store: Storage; key: string; forGood: boolean };
}

function noticeFor(status: LicenseStatus): Notice | null {
  if (!status.activated) {
    // A host that never had a license has lost nothing.
    if (!(status.saved && status.reason)) {
      return null;
    }
    return status.reason === 'trial_ended'
      ? {
          tone: 'warning',
          closing: { store: localStorage, key: 'stem-trial-notice-closed', forGood: true },
        }
      : { tone: 'error' };
  }
  switch (status.term) {
    case 'ending':
      return {
        tone: 'warning',
        closing: { store: sessionStorage, key: 'stem-license-notice-closed', forGood: false },
      };
    case 'last_days':
      return { tone: 'error' };
    default:
      return null;
  }
}

export function LicenseNotice(): ReactElement | null {
  const { t } = useTranslation('common');
  const { status } = useLicense();
  const [, setClosed] = useState('');
  const notice = status && noticeFor(status);
  if (!notice) {
    return null;
  }
  const { tone, closing } = notice;
  // The end of what was closed is kept: another license or trial gets its own notice.
  const end = status.expiresAt ?? '';
  if (closing?.store.getItem(closing.key) === end) {
    return null;
  }
  const dismissal = closing
    ? {
        dismissLabel: closing.forGood ? t('license.notice.closeTrial') : t('license.notice.close'),
        onDismiss: (): void => {
          closing.store.setItem(closing.key, end);
          setClosed(end);
        },
      }
    : {};
  return (
    <Alert tone={tone} className="mb-4" data-testid="license-notice" {...dismissal}>
      <LicenseTerm status={status} />
      <LicenseProblem status={status} />
    </Alert>
  );
}

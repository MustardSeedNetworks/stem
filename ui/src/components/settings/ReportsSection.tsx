/**
 * ReportsSection — the fingerprint of the key that signs this Stem's PDF
 * reports, for the owner to give to whoever checks one.
 */

import { Card } from '@mustardseednetworks/ui-shared/Card';
import { Fragment, type ReactElement, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { type ApiError, toActionError } from '../../lib/apiError';
import { readReportKey } from '../../lib/maintenance';
import { ActionErrorNotice } from '../ActionErrorNotice';

/** The fingerprint with places to break a line, none of them inside a byte. */
function breakable(fingerprint: string): ReactElement[] {
  return fingerprint.split(/(?<=:)/).map((byte, position) => (
    <Fragment key={`${position}-${byte}`}>
      {byte}
      <wbr />
    </Fragment>
  ));
}

export function ReportsSection(): ReactElement {
  const { t } = useTranslation('settings');
  const [fingerprint, setFingerprint] = useState('');
  const [error, setError] = useState<ApiError | null>(null);

  useEffect(() => {
    const controller = new AbortController();
    readReportKey(controller.signal)
      .then((key) => setFingerprint(key.fingerprint))
      .catch((err: unknown) => {
        if (!controller.signal.aborted) setError(toActionError(err));
      });
    return () => controller.abort();
  }, []);

  return (
    <Card title={t('reports.title')} data-testid="settings-reports">
      <div className="stack-sm">
        <p className="text-xs text-text-muted">{t('reports.what')}</p>
        {fingerprint ? (
          <dl className="text-sm">
            <dt className="text-text-muted">{t('reports.fingerprint')}</dt>
            <dd className="figure text-text-primary" data-testid="report-key-fingerprint">
              {breakable(fingerprint)}
            </dd>
          </dl>
        ) : null}
        <ActionErrorNotice error={error} wrapperTestId="report-key-error" />
      </div>
    </Card>
  );
}

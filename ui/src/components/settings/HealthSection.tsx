/**
 * HealthSection — the daemon's own readiness checks, and the support bundle
 * an operator downloads when something is wrong. Stem sends it nowhere.
 */

import { Button } from '@mustardseednetworks/ui-shared/Button';
import { Card } from '@mustardseednetworks/ui-shared/Card';
import { StatusPill } from '@mustardseednetworks/ui-shared/StatusPill';
import { type ReactElement, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { type ApiError, toActionError } from '../../lib/apiError';
import { downloadFile, readReadiness, SUPPORT_BUNDLE_ENDPOINT } from '../../lib/maintenance';
import type { ReadinessResponse } from '../../types/generated/readiness';
import { ActionErrorNotice } from '../ActionErrorNotice';

export function HealthSection(): ReactElement {
  const { t } = useTranslation('settings');
  const [report, setReport] = useState<ReadinessResponse | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ApiError | null>(null);

  useEffect(() => {
    const controller = new AbortController();
    readReadiness(controller.signal)
      .then(setReport)
      .catch((err: unknown) => {
        if (!controller.signal.aborted) setError(toActionError(err));
      });
    return () => controller.abort();
  }, []);

  const download = async (): Promise<void> => {
    setBusy(true);
    setError(null);
    try {
      await downloadFile(SUPPORT_BUNDLE_ENDPOINT, 'stem-support.tar.gz');
    } catch (err) {
      setError(toActionError(err));
    } finally {
      setBusy(false);
    }
  };

  const checkName = (id: string): string =>
    ({
      auth: t('health.checks.auth'),
      license: t('health.checks.license'),
      server: t('health.checks.server'),
      reflector: t('health.checks.reflector'),
    })[id] ?? id;

  return (
    <Card title={t('health.title')} data-testid="settings-health">
      <div className="stack-sm">
        {report ? (
          <ul className="stack-sm text-sm">
            {Object.entries(report.checks).map(([id, check]) => (
              <li
                key={id}
                className="flex flex-wrap items-center gap-2"
                data-testid={`health-${id}`}
              >
                <StatusPill
                  tone={check.status === 'ok' ? 'success' : 'error'}
                  label={check.status === 'ok' ? t('health.ok') : t('health.failed')}
                />
                <span className="text-text-primary">{checkName(id)}</span>
                {check.error ? <span className="text-text-muted">{check.error}</span> : null}
              </li>
            ))}
          </ul>
        ) : null}
        <p className="text-xs text-text-muted">{t('health.bundleWhat')}</p>
        <div>
          <Button
            variant="secondary"
            size="sm"
            loading={busy}
            onClick={() => void download()}
            data-testid="support-bundle-download"
          >
            {t('health.bundleDownload')}
          </Button>
        </div>
        <ActionErrorNotice error={error} wrapperTestId="health-error" />
      </div>
    </Card>
  );
}

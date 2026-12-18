/**
 * Host readiness (ADR-0014 §5): what about this host limits latency —
 * power saving, a container's real-time priority and memory-lock limits,
 * and the approved interfaces' interrupt coalescing. Read once per visit;
 * these change only when the host is reconfigured.
 */

import { Card } from '@mustardseednetworks/ui-shared/Card';
import type { ReactElement } from 'react';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { type ApiError, failureFromResponse, toActionError } from '../lib/apiError';
import { authFetch } from '../stores/auth-store';
import type { HostReadiness } from '../types/api';
import { ActionErrorNotice } from './ActionErrorNotice';

export const HOST_READINESS_ENDPOINT = '/api/v1/host/readiness';

export function HostReadinessCard(): ReactElement {
  const { t } = useTranslation('common');
  const [report, setReport] = useState<HostReadiness | null>(null);
  const [loadError, setLoadError] = useState<ApiError | null>(null);

  useEffect(() => {
    let cancelled = false;
    (async () => {
      try {
        const response = await authFetch(HOST_READINESS_ENDPOINT);
        const failure = response.ok ? null : await failureFromResponse(response);
        const body = response.ok ? ((await response.json()) as HostReadiness) : null;
        if (!cancelled) {
          setLoadError(failure);
          setReport(body);
        }
      } catch (thrown) {
        if (!cancelled) {
          setLoadError(toActionError(thrown));
        }
      }
    })();
    return () => {
      cancelled = true;
    };
  }, []);

  return (
    <Card title={t('reflector.hostReadiness.title')} data-testid="host-readiness">
      <ActionErrorNotice error={loadError} />
      {report && report.items.length === 0 ? (
        <p className="text-sm text-text-secondary" data-testid="host-readiness-ready">
          {t('reflector.hostReadiness.ready')}
        </p>
      ) : null}
      {report && report.items.length > 0 ? (
        <ul className="flex flex-col gap-default text-sm">
          {report.items.map((item) => (
            <li
              key={`${item.id}-${item.interface ?? ''}`}
              data-testid={`host-readiness-${item.id}`}
              className="flex flex-col gap-tight"
            >
              <span className="font-medium text-text-primary">
                {t(`reflector.hostReadiness.item.${item.id}`)}
                {item.interface ? ` (${item.interface})` : ''}
              </span>
              <span className="text-text-secondary">{item.detail}</span>
            </li>
          ))}
        </ul>
      ) : null}
    </Card>
  );
}

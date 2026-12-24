/**
 * One campaign: what each device came to, and what can be done with it. Only for a
 * paired device does it say which reflector that was.
 */

import { Alert } from '@mustardseednetworks/ui-shared/Alert';
import { Button } from '@mustardseednetworks/ui-shared/Button';
import { Card } from '@mustardseednetworks/ui-shared/Card';
import { StatusPill } from '@mustardseednetworks/ui-shared/StatusPill';
import { useLocale } from '@mustardseednetworks/ui-shared/useLocale';
import type { ReactElement } from 'react';
import { useTranslation } from 'react-i18next';
import {
  type Campaign,
  campaignOutcome,
  deviceOutcome,
  isOpen,
  timeTaken,
} from '../../lib/campaigns';

interface CampaignDetailProps {
  campaign: Campaign;
  /** A request to end this campaign is on its way. */
  cancelling: boolean;
  onCancel: () => void;
  onReport: () => void;
  onDelete: () => void;
}

export function CampaignDetail({
  campaign,
  cancelling,
  onCancel,
  onReport,
  onDelete,
}: CampaignDetailProps): ReactElement {
  const { t } = useTranslation(['pages', 'common']);
  const locale = useLocale();
  const moment = (iso: string | undefined): string =>
    iso ? new Date(iso).toLocaleString(locale) : '—';
  const facts = [
    { label: t('pages:campaigns.plannedStart'), value: moment(campaign.startAt) },
    { label: t('pages:history.started'), value: moment(campaign.startedAt) },
    { label: t('pages:campaigns.ended'), value: moment(campaign.endedAt) },
    {
      label: t('pages:campaigns.took'),
      value: timeTaken(campaign.startedAt, campaign.endedAt) ?? '—',
    },
    { label: t('pages:history.interface'), value: campaign.interface },
    {
      label: t('pages:history.startedBy'),
      value: campaign.apiToken
        ? t('pages:history.byToken', { user: campaign.startedBy, token: campaign.apiToken })
        : campaign.startedBy || '—',
    },
  ];
  return (
    <Card
      title={moment(campaign.startAt)}
      headerAction={<StatusPill {...campaignOutcome(t, campaign)} />}
      data-testid="campaign-detail"
    >
      <div className="stack">
        {campaign.reason ? <Alert tone="warning">{campaign.reason}</Alert> : null}
        <dl className="grid gap-3 sm:grid-cols-2">
          {facts.map(({ label, value }) => (
            <div key={label}>
              <dt className="kicker">{label}</dt>
              <dd className="figure text-sm text-text-primary">{value}</dd>
            </div>
          ))}
        </dl>
        <ul className="divide-y divide-hairline" aria-label={t('pages:campaigns.devices')}>
          {campaign.devices.map((device) => {
            const took = timeTaken(device.startedAt, device.endedAt);
            return (
              <li
                key={device.deviceId}
                className="py-2"
                data-testid={`campaign-outcome-${device.deviceId}`}
              >
                <div className="flex flex-wrap items-center gap-2">
                  <span className="break-words font-medium text-text-primary">{device.name}</span>
                  <span className="figure text-sm text-text-muted">
                    {device.address}:{device.port}
                  </span>
                  <StatusPill {...deviceOutcome(t, device)} />
                  {took ? <span className="figure text-sm text-text-muted">{took}</span> : null}
                </div>
                {device.fingerprint ? (
                  <p className="figure break-all text-sm text-text-muted">
                    {t('pages:campaigns.certificate', { fingerprint: device.fingerprint })}
                  </p>
                ) : null}
                {device.reason && device.reason !== campaign.reason ? (
                  <p className="break-words text-sm text-text-secondary">{device.reason}</p>
                ) : null}
              </li>
            );
          })}
        </ul>
        {campaign.devices.some((device) => device.identity === 'address_only') ? (
          <p className="text-sm text-text-muted">{t('pages:campaigns.addressOnly')}</p>
        ) : null}
        <div className="flex flex-wrap items-center gap-2">
          {isOpen(campaign) ? (
            <Button
              variant="destructive"
              size="sm"
              onClick={onCancel}
              loading={cancelling}
              data-testid="campaign-cancel"
            >
              {t('pages:campaigns.cancel')}
            </Button>
          ) : (
            <>
              <Button size="sm" onClick={onReport} data-testid="campaign-report">
                {t('pages:history.report.open')}
              </Button>
              <Button
                variant="destructive"
                size="sm"
                onClick={onDelete}
                data-testid="campaign-delete"
              >
                {t('pages:campaigns.delete')}
              </Button>
            </>
          )}
        </div>
      </div>
    </Card>
  );
}

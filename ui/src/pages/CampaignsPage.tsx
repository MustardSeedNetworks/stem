/**
 * CampaignsPage — one test plan run against several saved devices: plan it, for
 * now or for a set time, watch it, and make one report of it.
 */

import { Alert } from '@mustardseednetworks/ui-shared/Alert';
import { ConfirmDialog } from '@mustardseednetworks/ui-shared/ConfirmDialog';
import { DataTable, type DataTableColumn } from '@mustardseednetworks/ui-shared/DataTable';
import { EmptyState } from '@mustardseednetworks/ui-shared/EmptyState';
import { PageLoader } from '@mustardseednetworks/ui-shared/PageLoader';
import { StatusPill } from '@mustardseednetworks/ui-shared/StatusPill';
import { useLocale } from '@mustardseednetworks/ui-shared/useLocale';
import { useTableLabels } from '@mustardseednetworks/ui-shared/useTableLabels';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { type ReactElement, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ActionErrorNotice } from '../components/ActionErrorNotice';
import { CampaignDetail } from '../components/campaigns/CampaignDetail';
import { NewCampaign } from '../components/campaigns/NewCampaign';
import { RoleGuard } from '../components/RoleGuard';
import { RunReportDialog } from '../components/RunReportDialog';
import { useAppContext } from '../contexts/AppContext';
import { useLicense } from '../contexts/LicenseContext';
import { type ApiError, toActionError } from '../lib/apiError';
import {
  CAMPAIGNS_QUERY_KEY,
  type CampaignSummary,
  campaignOutcome,
  campaignPath,
  cancelCampaign,
  deleteCampaign,
  fetchCampaign,
  fetchCampaigns,
  isOpen,
} from '../lib/campaigns';
import { DEVICES_FEATURE, DEVICES_QUERY_KEY, fetchDevices } from '../lib/devices';
import { RefreshAction } from '../ui/PageActions';

/** How often a campaign that has yet to end is read again. */
const WATCH_MS = 2000;

export function CampaignsPage(): ReactElement {
  const { t } = useTranslation(['pages', 'common']);
  const locale = useLocale();
  const { hasFeature, loading: licenseLoading } = useLicense();
  const { onRefresh } = useAppContext();
  const client = useQueryClient();
  const devices = useQuery({
    queryKey: DEVICES_QUERY_KEY,
    queryFn: ({ signal }) => fetchDevices(signal),
    refetchOnMount: 'always',
  });
  const campaigns = useQuery({
    queryKey: CAMPAIGNS_QUERY_KEY,
    queryFn: ({ signal }) => fetchCampaigns(signal),
    refetchOnMount: 'always',
    refetchInterval: ({ state }) => (state.data?.campaigns.some(isOpen) ? WATCH_MS : false),
  });
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [cancelling, setCancelling] = useState<string | null>(null);
  const [confirming, setConfirming] = useState<{ what: 'cancel' | 'delete'; id: string } | null>(
    null,
  );
  const [reportOf, setReportOf] = useState<CampaignSummary | null>(null);
  const [error, setError] = useState<ApiError | null>(null);

  const licensed = hasFeature(DEVICES_FEATURE);
  const list = campaigns.data?.campaigns ?? [];
  const leftOut = campaigns.data?.leftOut;
  const selected = list.find((c) => c.id === selectedId) ?? list[0] ?? null;
  const detail = useQuery({
    // The status is in the key, so the end the list saw is read at once.
    queryKey: [...CAMPAIGNS_QUERY_KEY, selected?.id, selected?.status],
    queryFn: ({ signal }) => fetchCampaign(selected?.id ?? '', signal),
    enabled: selected !== null,
    refetchInterval: ({ state }) => (state.data && isOpen(state.data) ? WATCH_MS : false),
  });

  const reload = (): Promise<void> => client.invalidateQueries({ queryKey: CAMPAIGNS_QUERY_KEY });
  const act = async (action: () => Promise<void>): Promise<void> => {
    setError(null);
    try {
      await action();
    } catch (err) {
      setError(toActionError(err));
    }
    await reload();
  };

  const tableLabels = useTableLabels<CampaignSummary>({
    selectRow: (row) =>
      t('common:table.selectRow', { name: new Date(row.startAt).toLocaleString(locale) }),
  });
  const columns: DataTableColumn<CampaignSummary>[] = [
    {
      key: 'startAt',
      header: t('pages:campaigns.plannedStart'),
      cell: (c) => <span className="figure">{new Date(c.startAt).toLocaleString(locale)}</span>,
      sortValue: (c) => new Date(c.startAt).getTime(),
    },
    {
      key: 'result',
      header: t('pages:campaigns.result'),
      cell: (c) => <StatusPill {...campaignOutcome(t, c)} />,
      sortValue: (c) => campaignOutcome(t, c).label,
    },
    {
      key: 'devices',
      header: t('pages:campaigns.devices'),
      cell: (c) => <span className="figure">{c.deviceCount}</span>,
      sortValue: (c) => c.deviceCount,
    },
  ];

  const readError = campaigns.error ?? devices.error ?? detail.error;
  return (
    <RoleGuard requires="test_master" moduleName={t('pages:campaigns.label')}>
      <RefreshAction
        onRefresh={() => {
          setError(null);
          onRefresh();
          void client.invalidateQueries({ queryKey: DEVICES_QUERY_KEY });
          void reload();
        }}
      />
      {licensed || licenseLoading ? null : (
        <p className="text-sm text-text-secondary" data-testid="campaigns-need-pro">
          {t('pages:campaigns.needsPro')}
        </p>
      )}
      <ActionErrorNotice
        error={readError ? toActionError(readError) : error}
        wrapperTestId="campaigns-error"
      />
      {devices.isPending || campaigns.isPending ? (
        <PageLoader label={t('pages:campaigns.loading')} />
      ) : (
        <div className="stack-lg">
          {leftOut ? (
            <Alert tone="warning">
              <p data-testid="campaigns-left-out">{t('pages:campaigns.leftOut', { ...leftOut })}</p>
            </Alert>
          ) : null}
          {devices.data ? (
            <NewCampaign
              devices={devices.data.devices}
              licensed={licensed}
              onStarted={(campaign) => {
                setSelectedId(campaign.id);
                setError(null);
                void reload();
              }}
            />
          ) : null}
          {campaigns.data && !(leftOut && list.length === 0) ? (
            <DataTable
              rows={list}
              columns={columns}
              getRowKey={(c) => c.id}
              caption={t('pages:campaigns.caption')}
              empty={
                <EmptyState
                  title={t('pages:campaigns.emptyTitle')}
                  hint={t('pages:campaigns.emptyHint')}
                />
              }
              labels={tableLabels}
              defaultSort={{ key: 'startAt', direction: 'desc' }}
              onRowClick={(c) => setSelectedId(c.id)}
              {...(selected ? { selectedRowKey: selected.id } : {})}
              data-testid="campaigns-table"
            />
          ) : null}
          {selected && detail.data ? (
            <CampaignDetail
              campaign={detail.data}
              cancelling={cancelling === selected.id}
              onCancel={() => setConfirming({ what: 'cancel', id: selected.id })}
              onReport={() => setReportOf(selected)}
              onDelete={() => setConfirming({ what: 'delete', id: selected.id })}
            />
          ) : null}
        </div>
      )}
      {reportOf === null ? null : (
        <RunReportDialog
          endpoint={`${campaignPath(reportOf.id)}/report`}
          subject={t('pages:campaigns.reportSubject', {
            when: new Date(reportOf.startAt).toLocaleString(locale),
          })}
          onClose={() => setReportOf(null)}
        />
      )}
      <ConfirmDialog
        open={confirming?.what === 'cancel'}
        title={t('pages:campaigns.cancelTitle')}
        message={t('pages:campaigns.cancelMessage')}
        confirmLabel={t('pages:campaigns.cancel')}
        cancelLabel={t('pages:campaigns.keep')}
        closeLabel={t('common:buttons.close')}
        onCancel={() => setConfirming(null)}
        onConfirm={() => {
          if (!confirming) return;
          const { id } = confirming;
          setConfirming(null);
          setCancelling(id);
          void act(() => cancelCampaign(id)).finally(() => setCancelling(null));
        }}
      />
      <ConfirmDialog
        open={confirming?.what === 'delete'}
        title={t('pages:campaigns.deleteTitle')}
        message={t('pages:campaigns.deleteMessage')}
        confirmLabel={t('pages:campaigns.delete')}
        cancelLabel={t('common:buttons.cancel')}
        closeLabel={t('common:buttons.close')}
        onCancel={() => setConfirming(null)}
        onConfirm={() => {
          if (!confirming) return;
          const { id } = confirming;
          setConfirming(null);
          void act(() => deleteCampaign(id));
        }}
      />
    </RoleGuard>
  );
}

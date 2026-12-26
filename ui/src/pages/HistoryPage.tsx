/**
 * HistoryPage — a table of completed runs and the selected run's detail.
 *
 * Every completed run is a record: the table carries test type, module, time
 * and verdict; the detail card carries the verdict, the error when there is
 * one, and the run's metrics. The runs are the daemon's (lib/runHistory), so
 * every browser shows the same ones.
 *
 * The archive used to live in a drawer while this page showed only the last
 * result. One thing, two surfaces — so the drawer is gone and the page owns
 * it, which is also what the shell convention says (History is a nav item).
 */

import { Alert } from '@mustardseednetworks/ui-shared/Alert';
import { Button } from '@mustardseednetworks/ui-shared/Button';
import { Card } from '@mustardseednetworks/ui-shared/Card';
import { ConfirmDialog } from '@mustardseednetworks/ui-shared/ConfirmDialog';
import { DataTable, type DataTableColumn } from '@mustardseednetworks/ui-shared/DataTable';
import { EmptyState } from '@mustardseednetworks/ui-shared/EmptyState';
import { PageLoader } from '@mustardseednetworks/ui-shared/PageLoader';
import { SegmentedControl } from '@mustardseednetworks/ui-shared/SegmentedControl';
import { StatusPill } from '@mustardseednetworks/ui-shared/StatusPill';
import { useLocale } from '@mustardseednetworks/ui-shared/useLocale';
import { useTableLabels } from '@mustardseednetworks/ui-shared/useTableLabels';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { History } from 'lucide-react';
import { type JSX, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ActionErrorNotice } from '../components/ActionErrorNotice';
import { DscpResultNote } from '../components/DscpResultNote';
import { RunReportDialog } from '../components/RunReportDialog';
import { TagNote } from '../components/TagNote';
import { PathsDifferNote, TestPacketPath } from '../components/TestPacketPath';
import { type ApiError, toActionError } from '../lib/apiError';
import { failureText } from '../lib/failureText';
import { downloadFile, exportFileName, historyToCsv, historyToJson } from '../lib/history-export';
import { linkSpeedText } from '../lib/linkSpeedText';
import {
  clearRuns,
  deleteRun,
  fetchRun,
  fetchRuns,
  type HistoricalResult,
  type HistoricalStep,
  type Metrics,
  RUNS_QUERY_KEY,
  runReportEndpoint,
} from '../lib/runHistory';
import { useModuleLabel } from '../lib/useModuleLabel';
import { isFailure, runOutcome, stepOutcome } from '../lib/verdict';
import { RefreshAction } from '../ui/PageActions';

type Facet = 'all' | 'failed';

/** A reflector's run: it measures nothing, so there is nothing to report. */
const REFLECT = 'reflect';

function formatDuration(ms?: number): string {
  if (ms === undefined) {
    return '—';
  }
  if (ms < 1000) {
    return `${ms}ms`;
  }
  if (ms < 60000) {
    return `${(ms / 1000).toFixed(1)}s`;
  }
  const minutes = Math.floor(ms / 60000);
  const seconds = ((ms % 60000) / 1000).toFixed(0);
  return `${minutes}m ${seconds}s`;
}

function formatWhen(iso: string | undefined, locale: string): string {
  return iso ? new Date(iso).toLocaleString(locale) : '—';
}

/** Where the run sent its traffic, as `address:port`; a reflector sent none. */
function peerOf({ peer, peerPort }: HistoricalResult): string {
  if (!peer) {
    return '—';
  }
  return peer.includes(':') ? `[${peer}]:${peerPort}` : `${peer}:${peerPort}`;
}

export function HistoryPage(): JSX.Element {
  const { t } = useTranslation('pages');
  const locale = useLocale();
  const { t: tCommon } = useTranslation('common');
  const moduleLabel = useModuleLabel();
  const client = useQueryClient();
  const history = useQuery({
    queryKey: RUNS_QUERY_KEY,
    queryFn: ({ signal }) => fetchRuns({ signal }),
    refetchOnMount: 'always',
  });
  const results = history.data?.runs ?? [];
  const [actionError, setActionError] = useState<ApiError | null>(null);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [facet, setFacet] = useState<Facet>('all');
  const [confirm, setConfirm] = useState<'delete' | 'clear' | null>(null);
  const [reportOf, setReportOf] = useState<HistoricalResult | null>(null);
  const tableLabels = useTableLabels<HistoricalResult>({
    selectRow: (row) => tCommon('table.selectRow', { name: row.testType }),
  });

  const failedCount = results.filter((r) => isFailure(r.verdict)).length;
  const shown = facet === 'failed' ? results.filter((r) => isFailure(r.verdict)) : results;
  const selected = shown.find((r) => r.id === selectedId) ?? shown[0] ?? null;
  // The list carries summaries; the selected run's measurements are read here.
  const full = useQuery({
    queryKey: [...RUNS_QUERY_KEY, selected?.id],
    queryFn: ({ signal }) => fetchRun(selected?.id ?? '', signal),
    enabled: selected !== null,
  });

  const reload = (): void => {
    setActionError(null);
    void client.invalidateQueries({ queryKey: RUNS_QUERY_KEY });
  };
  const act = async (action: () => Promise<void>): Promise<void> => {
    setActionError(null);
    try {
      await action();
    } catch (error) {
      setActionError(toActionError(error));
    }
  };
  const exportRuns = (extension: 'csv' | 'json'): Promise<void> =>
    act(async () => {
      const { runs } = await fetchRuns({ results: true });
      const name = exportFileName(new Date(), extension);
      if (extension === 'csv') {
        downloadFile(name, 'text/csv;charset=utf-8', historyToCsv(runs));
      } else {
        downloadFile(name, 'application/json', historyToJson(runs));
      }
    });
  // Read again even after a failure: a partial clear has removed some runs.
  const removeRuns = async (remove: () => Promise<void>): Promise<void> => {
    await act(remove);
    await client.invalidateQueries({ queryKey: RUNS_QUERY_KEY, exact: true });
  };

  const columns: DataTableColumn<HistoricalResult>[] = [
    {
      key: 'testType',
      header: t('history.colTest'),
      cell: (r) => <span className="font-medium text-text-primary">{r.testType}</span>,
      sortValue: (r) => r.testType,
    },
    {
      key: 'module',
      header: t('history.colModule'),
      cell: (r) => moduleLabel(r.module),
      sortValue: (r) => moduleLabel(r.module),
    },
    {
      key: 'completedAt',
      header: t('history.colCompleted'),
      cell: (r) => <span className="figure">{formatWhen(r.completedAt, locale)}</span>,
      sortValue: (r) => r.completedAt ?? '',
    },
    {
      key: 'verdict',
      header: t('history.colVerdict'),
      cell: (r) => <StatusPill {...runOutcome(tCommon, r)} />,
      sortValue: (r) => runOutcome(tCommon, r).label,
    },
  ];

  if (history.isPending) {
    return <PageLoader label={t('history.loading')} />;
  }

  const leftOut = history.data?.leftOut;
  const notice = (
    <>
      <ActionErrorNotice
        error={history.error ? toActionError(history.error) : actionError}
        wrapperTestId="history-error"
      />
      {leftOut ? (
        <Alert tone="warning">
          <p data-testid="history-left-out">{t('history.leftOut', { ...leftOut })}</p>
        </Alert>
      ) : null}
    </>
  );

  if (results.length === 0) {
    return (
      <>
        <RefreshAction onRefresh={reload} />
        {notice}
        {history.error || leftOut ? null : (
          <EmptyState
            icon={<History className="h-6 w-6" />}
            title={t('history.emptyNoRunsTitle')}
            hint={t('history.emptyNoRuns')}
          />
        )}
      </>
    );
  }

  return (
    <>
      <RefreshAction onRefresh={reload} />
      {notice}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-sm text-text-secondary" data-testid="history-scope">
          {t('history.scope', { count: results.length, max: history.data?.limit })}
        </p>
        <div className="flex flex-wrap items-center gap-2">
          <Button
            variant="secondary"
            size="sm"
            data-testid="history-export-csv"
            onClick={(): void => void exportRuns('csv')}
          >
            {t('history.exportCsv')}
          </Button>
          <Button
            variant="secondary"
            size="sm"
            data-testid="history-export-json"
            onClick={(): void => void exportRuns('json')}
          >
            {t('history.exportJson')}
          </Button>
          <Button
            variant="destructive"
            size="sm"
            data-testid="history-clear"
            onClick={(): void => setConfirm('clear')}
          >
            {t('history.clear')}
          </Button>
        </div>
      </div>

      <SegmentedControl
        label={t('history.filterLabel')}
        value={facet}
        onChange={(value): void => setFacet(value as Facet)}
        options={[
          { value: 'all', label: `${t('history.filterAll')} (${results.length})` },
          { value: 'failed', label: `${t('history.filterFailed')} (${failedCount})` },
        ]}
      />

      <DataTable
        rows={shown}
        columns={columns}
        getRowKey={(r) => r.id}
        caption={t('history.caption')}
        empty={<EmptyState title={t('history.emptyNoMatch')} />}
        labels={tableLabels}
        defaultSort={{ key: 'completedAt', direction: 'desc' }}
        onRowClick={(r): void => setSelectedId(r.id)}
        {...(selected ? { selectedRowKey: selected.id } : {})}
        data-testid="history-table"
      />

      {selected ? (
        <Card
          title={selected.testType}
          headerAction={<StatusPill {...runOutcome(tCommon, selected)} />}
          data-testid="history-detail"
        >
          <p className="mb-3 text-sm text-text-muted">
            {t('history.selectedRun')} · {moduleLabel(selected.module)} ·{' '}
            {formatWhen(selected.completedAt, locale)}
          </p>
          {selected.testType === REFLECT ? null : (
            <Button
              size="sm"
              className="mb-3"
              data-testid="history-create-report"
              onClick={(): void => setReportOf(selected)}
            >
              {t('history.report.open')}
            </Button>
          )}
          {selected.error ? (
            <Alert
              tone={selected.verdict === 'notJudged' ? 'warning' : 'error'}
              title={
                selected.verdict === 'notJudged' ? tCommon('status.notJudged') : t('history.error')
              }
              className="mb-3"
            >
              {failureText(selected.failure, { message: selected.error }, selected.why).message}
            </Alert>
          ) : null}

          <dl className="grid gap-3 sm:grid-cols-2">
            {[
              { label: t('history.status'), value: selected.status || '—' },
              { label: t('history.duration'), value: formatDuration(selected.duration) },
              { label: t('history.started'), value: formatWhen(selected.startedAt, locale) },
              { label: t('history.completed'), value: formatWhen(selected.completedAt, locale) },
              { label: t('history.interface'), value: selected.interface || '—' },
              {
                label: t('history.linkSpeed'),
                value: selected.linkSpeed ? linkSpeedText(tCommon, selected.linkSpeed) : '—',
              },
              { label: t('history.peer'), value: peerOf(selected) },
              {
                label: t('history.startedBy'),
                value: selected.apiToken
                  ? t('history.byToken', { user: selected.startedBy, token: selected.apiToken })
                  : selected.startedBy || '—',
              },
              { label: t('history.version'), value: selected.stemVersion || '—' },
            ].map((item) => (
              <div key={item.label}>
                <dt className="kicker">{item.label}</dt>
                <dd className="figure text-sm text-text-primary">{item.value}</dd>
              </div>
            ))}
          </dl>

          <ActionErrorNotice error={full.error ? toActionError(full.error) : null} />
          <Measurements title={t('history.metrics')} values={full.data?.metrics} />
          <PathsDifferNote differ={full.data?.packetPathsDiffer} />
          {full.data?.steps?.map((step, index) => (
            <StepDetail
              key={`${step.testType}-${index}`}
              step={step}
              pathsDiffer={full.data.packetPathsDiffer}
            />
          ))}

          <div className="mt-4 border-t border-hairline pt-3">
            <Button
              variant="destructive"
              size="sm"
              data-testid="history-delete-run"
              onClick={(): void => setConfirm('delete')}
            >
              {t('history.deleteRun')}
            </Button>
          </div>
        </Card>
      ) : null}

      {reportOf === null ? null : (
        <RunReportDialog
          endpoint={runReportEndpoint(reportOf.id)}
          subject={`${reportOf.testType} · ${formatWhen(reportOf.completedAt, locale)}`}
          onClose={(): void => setReportOf(null)}
        />
      )}

      <ConfirmDialog
        open={confirm !== null}
        title={
          confirm === 'clear' ? t('history.confirmClearTitle') : t('history.confirmDeleteTitle')
        }
        message={
          confirm === 'clear' ? t('history.confirmClearMessage') : t('history.confirmDeleteMessage')
        }
        confirmLabel={confirm === 'clear' ? t('history.clear') : t('history.deleteRun')}
        cancelLabel={tCommon('buttons.cancel')}
        closeLabel={tCommon('buttons.close')}
        onCancel={(): void => setConfirm(null)}
        onConfirm={(): void => {
          if (confirm === 'clear') {
            void removeRuns(clearRuns);
          } else if (selected) {
            void removeRuns(() => deleteRun(selected.id));
          }
          setSelectedId(null);
          setConfirm(null);
        }}
      />
    </>
  );
}

/** One test of the run: its verdict and reason, its limits, its measurements. */
function StepDetail({
  step,
  pathsDiffer,
}: {
  step: HistoricalStep;
  pathsDiffer: boolean | undefined;
}): JSX.Element {
  const { t } = useTranslation('pages');
  const { t: tCommon } = useTranslation('common');
  const moduleLabel = useModuleLabel();
  const reason = failureText(step.failure, { message: step.reason }, step.why).message;
  return (
    <section className="mt-4 border-t border-hairline pt-3" data-testid="history-step">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="font-medium text-text-primary">
          {step.testType}
          <span className="ml-2 text-sm text-text-muted">{moduleLabel(step.module)}</span>
        </h3>
        <StatusPill {...stepOutcome(tCommon, step)} />
      </div>
      {reason ? <p className="mt-1 text-sm text-text-muted">{reason}</p> : null}
      {step.farEndUnchecked ? (
        <p className="mt-1 text-sm text-text-muted">{tCommon('link.farEndUnchecked')}</p>
      ) : null}
      <TestPacketPath path={step.packetPath} differs={pathsDiffer} />
      <TagNote tag={step.vlan} />
      <DscpResultNote dscp={step.dscp} />
      <Measurements title={t('history.criteria')} values={step.criteria} />
      <Measurements title={t('history.metrics')} values={step.metrics} />
    </section>
  );
}

/** Label and value pairs under a heading; nothing without any. */
function Measurements({ title, values }: { title: string; values?: Metrics }): JSX.Element | null {
  const entries = Object.entries(values ?? {});
  if (entries.length === 0) {
    return null;
  }
  return (
    <div className="mt-4 border-t border-hairline pt-3">
      <p className="kicker mb-2">{title}</p>
      <dl className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
        {entries.map(([key, value]) => (
          <div key={key}>
            <dt className="text-xs capitalize text-text-muted">{key.replace(/_/g, ' ')}</dt>
            <dd className="figure text-sm text-text-primary">{String(value)}</dd>
          </div>
        ))}
      </dl>
    </div>
  );
}

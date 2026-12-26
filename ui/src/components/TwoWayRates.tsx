/**
 * What both directions of a two-way test did: at the rates entered and, when those
 * did not hold, at the highest ones found that do.
 */
import { DataTable, type DataTableColumn } from '@mustardseednetworks/ui-shared/DataTable';
import { useLocale } from '@mustardseednetworks/ui-shared/useLocale';
import { useTableLabels } from '@mustardseednetworks/ui-shared/useTableLabels';
import type { ReactElement } from 'react';
import { useTranslation } from 'react-i18next';
import { failureText } from '../lib/failureText';
import type { Why } from '../types/generated/test-result';

interface Rate {
  mbps: number;
  sentMbps: number;
  deliveredMbps: number;
  sent: number;
  notSent: number;
  received: number;
  lossPct: number;
  /** null: that computer cannot tell. */
  receiverDropped: number | null;
}

interface Course {
  asked: Rate;
  held?: Rate;
}

export interface TwoWayResult {
  up: Course;
  down: Course;
  sharedCapacity: boolean;
  notFound?: Why;
}

interface Row {
  name: string;
  up: string;
  down: string;
}

export function TwoWayRates({
  result: { up, down, sharedCapacity, notFound },
  failed,
}: {
  result: TwoWayResult;
  /** Otherwise the verdict's own reason says why no rates were found. */
  failed: boolean;
}): ReactElement {
  const { t } = useTranslation('common');
  const heldElsewhere =
    up.held !== undefined &&
    down.held !== undefined &&
    (up.held.mbps !== up.asked.mbps || down.held.mbps !== down.asked.mbps);
  const why = failed ? failureText(undefined, {}, notFound).message : undefined;
  return (
    <div className="stack-sm mt-2">
      <Trial name="asked" up={up.asked} down={down.asked} />
      {heldElsewhere && up.held && down.held ? (
        <Trial name="held" up={up.held} down={down.held} />
      ) : null}
      {why ? (
        <p className="text-sm text-text-muted">{t('results.twoWay.noLowerRates', { why })}</p>
      ) : null}
      {sharedCapacity ? (
        <p className="text-sm text-text-muted">{t('results.twoWay.sharedCapacity')}</p>
      ) : null}
    </div>
  );
}

function Trial({ name, up, down }: { name: 'asked' | 'held'; up: Rate; down: Rate }) {
  const { t } = useTranslation('common');
  const locale = useLocale();
  const labels = useTableLabels();
  const count = (value: number): string => value.toLocaleString(locale);
  const figure = (value: number, unit: string, digits: number): string =>
    `${value.toLocaleString(locale, { maximumFractionDigits: digits })}\u00a0${unit}`;
  const row = (key: RowKey, show: (rate: Rate) => string): Row => ({
    name: t(`results.twoWay.${key}`),
    up: show(up),
    down: show(down),
  });
  const rows = [
    row('target', (r) => figure(r.mbps, 'Mbps', 2)),
    row('sentRate', (r) => figure(r.sentMbps, 'Mbps', 2)),
    row('arrivedRate', (r) => figure(r.deliveredMbps, 'Mbps', 2)),
    row('sent', (r) => count(r.sent)),
    row('notSent', (r) => count(r.notSent)),
    row('arrived', (r) => count(r.received)),
    row('loss', (r) => figure(shownLoss(r.lossPct), '%', 4)),
    row('receiverDropped', (r) =>
      r.receiverDropped === null ? t('results.twoWay.notKnown') : count(r.receiverDropped),
    ),
  ];
  const column = (key: 'up' | 'down', header: string): DataTableColumn<Row> => ({
    key,
    header,
    cell: (r) => <span className="figure">{r[key]}</span>,
  });
  const title = t(`results.twoWay.${name}`);
  return (
    <div>
      <p className="text-sm font-medium text-text-primary">{title}</p>
      <DataTable
        rows={rows}
        columns={[
          { key: 'name', header: t('results.twoWay.figure'), cell: (r) => r.name },
          column('up', t('results.twoWay.toReflector')),
          column('down', t('results.twoWay.fromReflector')),
        ]}
        getRowKey={(r) => r.name}
        caption={title}
        empty={null}
        labels={labels}
        data-testid={`two-way-${name}`}
      />
    </div>
  );
}

type RowKey =
  | 'target'
  | 'sentRate'
  | 'arrivedRate'
  | 'sent'
  | 'notSent'
  | 'arrived'
  | 'loss'
  | 'receiverDropped';

/** Rounded up, so that a small loss never reads as none. */
function shownLoss(pct: number): number {
  return Math.max(0, Math.ceil(pct * 1e4 - 1e-9) / 1e4);
}
